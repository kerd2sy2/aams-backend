package service

import (
	"context"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// MediaDriveIndex maps a legacy /uploads/<rel_path> to its daily-partitioned path on Google Drive.
type MediaDriveIndex struct {
	RelPath      string    `gorm:"primaryKey;type:text"`
	DriveRelPath string    `gorm:"type:text;not null"`
	MediaKind    string    `gorm:"type:varchar(20);not null"`
	FileSize     int64     `gorm:"default:0"`
	DayFolder    string    `gorm:"type:varchar(16);index"`
	UploadedAt   time.Time `gorm:"autoCreateTime"`
}

func (MediaDriveIndex) TableName() string {
	return "media_drive_index"
}

type ramCacheEntry struct {
	data        []byte
	contentType string
	storedAt    time.Time
}

// DriveMediaService offloads uploaded files from local disk to Google Drive daily folders
// and transparently proxies /uploads/* requests from a local rclone HTTP server + RAM cache.
type DriveMediaService struct {
	db          *gorm.DB
	uploadsDir  string
	remoteBase  string
	serveURL    string
	enabled     bool
	minAge      time.Duration
	httpClient  *http.Client
	indexCache  sync.Map // relPath -> driveRelPath
	inFlight    sync.Map // relPath -> bool
	createdDirs sync.Map // driveDir -> bool
	mkdirMu     sync.Mutex
	stopCh      chan struct{}
	stopOnce    sync.Once
	scanMu      sync.Mutex
	ramMu       sync.RWMutex
	ramEntries  map[string]ramCacheEntry
	ramOrder    []string
	ramBytes    int64
	ramMaxBytes int64
}

var (
	globalDriveMediaMu sync.RWMutex
	globalDriveMedia   *DriveMediaService
)

func SetGlobalDriveMedia(svc *DriveMediaService) {
	globalDriveMediaMu.Lock()
	globalDriveMedia = svc
	globalDriveMediaMu.Unlock()
}

func GetGlobalDriveMedia() *DriveMediaService {
	globalDriveMediaMu.RLock()
	defer globalDriveMediaMu.RUnlock()
	return globalDriveMedia
}

var driveVideoExts = map[string]bool{
	".mp4": true, ".mov": true, ".m4v": true, ".mkv": true, ".webm": true, ".avi": true, ".3gp": true,
}

func NewDriveMediaService(db *gorm.DB, uploadsDir string) *DriveMediaService {
	if uploadsDir == "" {
		uploadsDir = "./uploads"
	}
	remoteBase := strings.TrimSpace(os.Getenv("GDRIVE_REMOTE_BASE"))
	if remoteBase == "" {
		remoteBase = "gdrive:AAMS"
	}
	serveURL := strings.TrimRight(strings.TrimSpace(os.Getenv("GDRIVE_SERVE_URL")), "/")
	if serveURL == "" {
		serveURL = "http://127.0.0.1:8095"
	}
	minAgeSec := 12
	if v := strings.TrimSpace(os.Getenv("GDRIVE_OFFLOAD_MIN_AGE_SEC")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 3 {
			minAgeSec = n
		}
	}

	enabledEnv := strings.ToLower(strings.TrimSpace(os.Getenv("GDRIVE_MEDIA_ENABLED")))
	enabled := enabledEnv != "false" && enabledEnv != "0"
	if enabled {
		if _, err := exec.LookPath("rclone"); err != nil {
			log.Printf("[DriveMedia] rclone not found in PATH; Drive offload disabled")
			enabled = false
		}
	}

	svc := &DriveMediaService{
		db:          db,
		uploadsDir:  uploadsDir,
		remoteBase:  remoteBase,
		serveURL:    serveURL,
		enabled:     enabled,
		minAge:      time.Duration(minAgeSec) * time.Second,
		httpClient:  &http.Client{Timeout: 60 * time.Second},
		stopCh:      make(chan struct{}),
		ramEntries:  make(map[string]ramCacheEntry),
		ramMaxBytes: 64 * 1024 * 1024, // 64MB pure-RAM cache (0 bytes on disk)
	}

	if db != nil {
		if err := db.AutoMigrate(&MediaDriveIndex{}); err != nil {
			log.Printf("[DriveMedia] AutoMigrate warning: %v", err)
		} else {
			svc.preloadIndex()
		}
	}

	return svc
}

func (s *DriveMediaService) preloadIndex() {
	var rows []MediaDriveIndex
	if err := s.db.Select("rel_path, drive_rel_path").Find(&rows).Error; err != nil {
		log.Printf("[DriveMedia] preloadIndex error: %v", err)
		return
	}
	for _, r := range rows {
		s.indexCache.Store(r.RelPath, r.DriveRelPath)
	}
	log.Printf("[DriveMedia] Loaded %d indexed Google Drive media entries into memory", len(rows))
}

func (s *DriveMediaService) Start() {
	if !s.enabled {
		return
	}
	log.Printf("[DriveMedia] Starting automatic Google Drive offload worker (remote=%s, serve=%s, minAge=%s)", s.remoteBase, s.serveURL, s.minAge)
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		// Run an initial scan shortly after startup
		select {
		case <-time.After(5 * time.Second):
			s.scanAndOffload()
		case <-s.stopCh:
			return
		}
		for {
			select {
			case <-ticker.C:
				s.scanAndOffload()
			case <-s.stopCh:
				return
			}
		}
	}()
}

func (s *DriveMediaService) Stop() {
	s.stopOnce.Do(func() {
		close(s.stopCh)
	})
}

func (s *DriveMediaService) scanAndOffload() {
	if !s.scanMu.TryLock() {
		return
	}
	defer s.scanMu.Unlock()

	type candidate struct {
		fullPath string
		relPath  string
		size     int64
		modTime  time.Time
	}

	var candidates []candidate
	now := time.Now()
	_ = filepath.Walk(s.uploadsDir, func(fullPath string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return nil
		}
		name := info.Name()
		if strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".tmp") || strings.HasPrefix(name, "silent_") {
			return nil
		}
		if now.Sub(info.ModTime()) < s.minAge {
			return nil
		}
		rel, err := filepath.Rel(s.uploadsDir, fullPath)
		if err != nil {
			return nil
		}
		rel = strings.TrimPrefix(filepath.ToSlash(rel), "./")
		if _, busy := s.inFlight.Load(rel); busy {
			return nil
		}
		candidates = append(candidates, candidate{
			fullPath: fullPath,
			relPath:  rel,
			size:     info.Size(),
			modTime:  info.ModTime(),
		})
		return nil
	})

	if len(candidates) == 0 {
		return
	}

	// Prioritize newest uploads first so fresh photos/videos appear on Drive within seconds,
	// even while any historical backlog is still draining.
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].modTime.After(candidates[j].modTime)
	})
	if len(candidates) > 60 {
		candidates = candidates[:60]
	}

	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for _, c := range candidates {
		if _, loaded := s.inFlight.LoadOrStore(c.relPath, true); loaded {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(item candidate) {
			defer wg.Done()
			defer func() {
				<-sem
				s.inFlight.Delete(item.relPath)
			}()
			s.offloadSingle(item.fullPath, item.relPath, item.size, item.modTime)
		}(c)
	}
	wg.Wait()
}

func (s *DriveMediaService) ensureDriveDir(driveDir string) {
	if driveDir == "" || driveDir == "." {
		return
	}
	if _, ok := s.createdDirs.Load(driveDir); ok {
		return
	}
	s.mkdirMu.Lock()
	defer s.mkdirMu.Unlock()
	if _, ok := s.createdDirs.Load(driveDir); ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "rclone", "mkdir", fmt.Sprintf("%s/%s", s.remoteBase, driveDir))
	if err := cmd.Run(); err == nil {
		s.createdDirs.Store(driveDir, true)
	}
}

func (s *DriveMediaService) offloadSingle(fullPath, relPath string, size int64, modTime time.Time) {
	ext := strings.ToLower(filepath.Ext(relPath))
	kind := "photo"
	kindFolder := "photos"
	if driveVideoExts[ext] {
		kind = "video"
		kindFolder = "videos"
	}

	dayFolder := modTime.In(time.Local).Format("2006-01-02")
	driveRelPath := fmt.Sprintf("%s/%s/%s", dayFolder, kindFolder, relPath)
	s.ensureDriveDir(filepath.ToSlash(filepath.Dir(driveRelPath)))
	remoteDest := fmt.Sprintf("%s/%s", s.remoteBase, driveRelPath)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, "rclone", "copyto", fullPath, remoteDest, "--retries", "3", "--low-level-retries", "5")
	if out, err := cmd.CombinedOutput(); err != nil {
		log.Printf("[DriveMedia] rclone upload failed for %s -> %s: %v (%s)", relPath, remoteDest, err, strings.TrimSpace(string(out)))
		return
	}

	if s.db != nil {
		entry := MediaDriveIndex{
			RelPath:      relPath,
			DriveRelPath: driveRelPath,
			MediaKind:    kind,
			FileSize:     size,
			DayFolder:    dayFolder,
		}
		if err := s.db.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "rel_path"}},
			DoUpdates: clause.AssignmentColumns([]string{"drive_rel_path", "media_kind", "file_size", "day_folder"}),
		}).Create(&entry).Error; err != nil {
			log.Printf("[DriveMedia] DB index failed for %s: %v", relPath, err)
			return
		}
	}

	s.indexCache.Store(relPath, driveRelPath)
	s.forgetDriveDir(filepath.ToSlash(filepath.Dir(driveRelPath)))
	if err := os.Remove(fullPath); err != nil && !os.IsNotExist(err) {
		log.Printf("[DriveMedia] failed to delete local file %s after upload: %v", fullPath, err)
		return
	}
	log.Printf("[DriveMedia] Offloaded & cleaned local file: %s -> %s", relPath, driveRelPath)
}

func (s *DriveMediaService) lookupDrivePath(relPath string) (string, bool) {
	clean := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(relPath)), "/")
	if v, ok := s.indexCache.Load(clean); ok {
		return v.(string), true
	}
	if s.db == nil {
		return "", false
	}
	var row MediaDriveIndex
	if err := s.db.Select("drive_rel_path").Where("rel_path = ?", clean).First(&row).Error; err == nil && row.DriveRelPath != "" {
		s.indexCache.Store(clean, row.DriveRelPath)
		return row.DriveRelPath, true
	}
	return "", false
}

// LookupByPrefix finds the first indexed rel_path matching a prefix (e.g. "operation_videos/<uuid>.").
func (s *DriveMediaService) LookupByPrefix(prefix string) (string, bool) {
	if s.db == nil {
		return "", false
	}
	var row MediaDriveIndex
	if err := s.db.Select("rel_path, drive_rel_path").Where("rel_path LIKE ?", prefix+"%").First(&row).Error; err == nil && row.RelPath != "" {
		s.indexCache.Store(row.RelPath, row.DriveRelPath)
		return row.RelPath, true
	}
	return "", false
}

func (s *DriveMediaService) forgetDriveDir(driveDir string) {
	rcURL := strings.TrimRight(strings.TrimSpace(os.Getenv("GDRIVE_RC_URL")), "/")
	if rcURL == "" {
		rcURL = "http://127.0.0.1:8096"
	}
	u := fmt.Sprintf("%s/vfs/forget?dir=%s", rcURL, url.QueryEscape(driveDir))
	req, err := http.NewRequest(http.MethodPost, u, nil)
	if err != nil {
		return
	}
	resp, err := s.httpClient.Do(req)
	if err == nil && resp != nil {
		_ = resp.Body.Close()
	}
}

func encodeDriveURLPath(driveRelPath string) string {
	parts := strings.Split(driveRelPath, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

func (s *DriveMediaService) getRAM(key string) (ramCacheEntry, bool) {
	s.ramMu.RLock()
	e, ok := s.ramEntries[key]
	s.ramMu.RUnlock()
	return e, ok
}

func (s *DriveMediaService) putRAM(key string, data []byte, contentType string) {
	if int64(len(data)) > 2*1024*1024 {
		return
	}
	s.ramMu.Lock()
	defer s.ramMu.Unlock()
	if prev, exists := s.ramEntries[key]; exists {
		s.ramBytes -= int64(len(prev.data))
	} else {
		s.ramOrder = append(s.ramOrder, key)
	}
	s.ramEntries[key] = ramCacheEntry{data: data, contentType: contentType, storedAt: time.Now()}
	s.ramBytes += int64(len(data))
	for s.ramBytes > s.ramMaxBytes && len(s.ramOrder) > 0 {
		evictKey := s.ramOrder[0]
		s.ramOrder = s.ramOrder[1:]
		if ev, ok := s.ramEntries[evictKey]; ok {
			s.ramBytes -= int64(len(ev.data))
			delete(s.ramEntries, evictKey)
		}
	}
}

// ServeUpload serves /uploads/*filepath (or /api/v1/uploads/*filepath) from local disk if present,
// otherwise transparently from Google Drive via local rclone HTTP server + RAM cache.
func (s *DriveMediaService) ServeUpload(c *gin.Context) {
	raw := strings.TrimPrefix(c.Param("filepath"), "/")
	if raw == "" || strings.Contains(raw, "..") {
		c.Status(http.StatusNotFound)
		return
	}
	relPath := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(raw)), "/")
	if relPath == "" || relPath == "." || strings.HasPrefix(relPath, "..") {
		c.Status(http.StatusNotFound)
		return
	}
	s.ServeRelPath(c, relPath, false)
}

// ServeRelPath serves a relative path under uploads/ from local disk or Google Drive.
func (s *DriveMediaService) ServeRelPath(c *gin.Context, relPath string, isPrivateVideo bool) bool {
	cleanRel := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(relPath)), "/")
	localPath := filepath.Join(s.uploadsDir, filepath.FromSlash(cleanRel))
	if fi, err := os.Stat(localPath); err == nil && !fi.IsDir() {
		if isPrivateVideo {
			c.Header("Content-Type", "video/mp4")
			c.Header("Cache-Control", "private, no-cache, no-store, must-revalidate")
		} else {
			c.Header("Cache-Control", "public, max-age=31536000, immutable")
		}
		c.File(localPath)
		return true
	}

	if !isPrivateVideo && c.GetHeader("Range") == "" && c.Request.Method == http.MethodGet {
		if cached, ok := s.getRAM(cleanRel); ok {
			c.Header("Cache-Control", "public, max-age=31536000, immutable")
			c.Header("X-Media-Source", "gdrive-ram")
			c.Data(http.StatusOK, cached.contentType, cached.data)
			return true
		}
	}

	driveRelPath, found := s.lookupDrivePath(cleanRel)
	if !found {
		c.Status(http.StatusNotFound)
		return false
	}

	targetURL := fmt.Sprintf("%s/%s", s.serveURL, encodeDriveURLPath(driveRelPath))
	req, err := http.NewRequestWithContext(c.Request.Context(), c.Request.Method, targetURL, nil)
	if err != nil {
		c.Status(http.StatusBadGateway)
		return false
	}
	if rng := c.GetHeader("Range"); rng != "" {
		req.Header.Set("Range", rng)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		log.Printf("[DriveMedia] proxy error for %s (%s): %v", cleanRel, targetURL, err)
		c.Status(http.StatusBadGateway)
		return false
	}
	if resp.StatusCode == http.StatusNotFound {
		_ = resp.Body.Close()
		s.forgetDriveDir(filepath.ToSlash(filepath.Dir(driveRelPath)))
		retryReq, rErr := http.NewRequestWithContext(c.Request.Context(), c.Request.Method, targetURL, nil)
		if rErr == nil {
			if rng := c.GetHeader("Range"); rng != "" {
				retryReq.Header.Set("Range", rng)
			}
			if retryResp, dErr := s.httpClient.Do(retryReq); dErr == nil {
				resp = retryResp
			} else {
				c.Status(http.StatusNotFound)
				return false
			}
		} else {
			c.Status(http.StatusNotFound)
			return false
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		c.Status(http.StatusNotFound)
		return false
	}

	contentType := resp.Header.Get("Content-Type")
	if contentType == "" || contentType == "application/octet-stream" {
		if guessed := mime.TypeByExtension(filepath.Ext(cleanRel)); guessed != "" {
			contentType = guessed
		}
	}

	if isPrivateVideo {
		c.Header("Cache-Control", "private, no-cache, no-store, must-revalidate")
	} else {
		c.Header("Cache-Control", "public, max-age=31536000, immutable")
	}
	c.Header("X-Media-Source", "gdrive")

	for _, hdr := range []string{"Content-Range", "Accept-Ranges", "ETag", "Last-Modified"} {
		if v := resp.Header.Get(hdr); v != "" {
			c.Header(hdr, v)
		}
	}

	if c.Request.Method == http.MethodHead {
		if cl := resp.Header.Get("Content-Length"); cl != "" {
			c.Header("Content-Length", cl)
		}
		if contentType != "" {
			c.Header("Content-Type", contentType)
		}
		c.Status(resp.StatusCode)
		return true
	}

	// Cache small public images in RAM for instant repeat loads
	if !isPrivateVideo && resp.StatusCode == http.StatusOK && c.GetHeader("Range") == "" && resp.ContentLength > 0 && resp.ContentLength <= 2*1024*1024 {
		bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024+1))
		if readErr == nil && len(bodyBytes) <= 2*1024*1024 {
			s.putRAM(cleanRel, bodyBytes, contentType)
			c.Data(http.StatusOK, contentType, bodyBytes)
			return true
		}
	}

	if cl := resp.Header.Get("Content-Length"); cl != "" {
		c.Header("Content-Length", cl)
	}
	if contentType != "" {
		c.Header("Content-Type", contentType)
	}
	c.Status(resp.StatusCode)
	_, _ = io.Copy(c.Writer, resp.Body)
	return true
}
