package service

import (
	"context"
	"fmt"
	"log"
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

	transport := &http.Transport{
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: 64,
		IdleConnTimeout:     90 * time.Second,
	}

	svc := &DriveMediaService{
		db:          db,
		uploadsDir:  uploadsDir,
		remoteBase:  remoteBase,
		serveURL:    serveURL,
		enabled:     enabled,
		minAge:      time.Duration(minAgeSec) * time.Second,
		httpClient:  &http.Client{Timeout: 60 * time.Second, Transport: transport},
		stopCh:      make(chan struct{}),
		ramEntries:  make(map[string]ramCacheEntry),
		ramMaxBytes: 256 * 1024 * 1024, // 256MB hot-media RAM cache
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
