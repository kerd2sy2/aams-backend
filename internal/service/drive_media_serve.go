package service

import (
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

type ramCacheEntry struct {
	data        []byte
	contentType string
	storedAt    time.Time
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
	if int64(len(data)) > 5*1024*1024 {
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

func isSensitiveMediaPath(cleanRel string) bool {
	lower := strings.ToLower(strings.TrimPrefix(filepath.ToSlash(cleanRel), "/"))
	for _, seg := range strings.Split(lower, "/") {
		switch seg {
		case "national_id", "license", "investigation":
			return true
		}
	}
	return false
}

func setMediaCacheHeaders(c *gin.Context, isPrivateVideo, isSensitive bool) {
	if isPrivateVideo {
		c.Header("Cache-Control", "private, no-cache, no-store, must-revalidate")
		return
	}
	if isSensitive {
		c.Header("Cache-Control", "private, no-store, must-revalidate")
		c.Header("X-Robots-Tag", "noindex, nofollow")
		return
	}
	c.Header("Cache-Control", "public, max-age=31536000, immutable")
}

// ServeRelPath serves a relative path under uploads/ from local disk or Google Drive.
func (s *DriveMediaService) ServeRelPath(c *gin.Context, relPath string, isPrivateVideo bool) bool {
	cleanRel := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(relPath)), "/")
	isSensitive := isSensitiveMediaPath(cleanRel)
	localPath := filepath.Join(s.uploadsDir, filepath.FromSlash(cleanRel))
	if fi, err := os.Stat(localPath); err == nil && !fi.IsDir() {
		if isPrivateVideo {
			c.Header("Content-Type", "video/mp4")
		}
		setMediaCacheHeaders(c, isPrivateVideo, isSensitive)
		c.File(localPath)
		return true
	}

	if !isPrivateVideo && !isSensitive && c.GetHeader("Range") == "" && c.Request.Method == http.MethodGet {
		if cached, ok := s.getRAM(cleanRel); ok {
			setMediaCacheHeaders(c, false, false)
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
	defer func() { _ = resp.Body.Close() }()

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

	setMediaCacheHeaders(c, isPrivateVideo, isSensitive)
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
	if !isPrivateVideo && !isSensitive && resp.StatusCode == http.StatusOK && c.GetHeader("Range") == "" && resp.ContentLength > 0 && resp.ContentLength <= 2*1024*1024 {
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
