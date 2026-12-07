package backup

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Service performs periodic PostgreSQL backups using pg_dump.
// It writes binary (custom-format) dumps that can be restored with pg_restore.
type Service struct {
	pgDumpPath string
	host       string
	port       string
	user       string
	password   string
	dbname     string
	backupDir  string
	interval   time.Duration
	maxBackups int
	stopCh     chan struct{}
}

// NewService creates a PostgreSQL backup service.
func NewService(pgDumpPath, host, port, user, password, dbname, backupDir string, interval time.Duration, maxBackups int) *Service {
	return &Service{
		pgDumpPath: pgDumpPath,
		host:       host,
		port:       port,
		user:       user,
		password:   password,
		dbname:     dbname,
		backupDir:  backupDir,
		interval:   interval,
		maxBackups: maxBackups,
		stopCh:     make(chan struct{}),
	}
}

// Start begins the backup loop. Call it with `go svc.Start()`.
func (s *Service) Start() {
	if err := os.MkdirAll(s.backupDir, 0700); err != nil {
		log.Printf("[نسخ احتياطي] فشل إنشاء مجلد النسخ: %v", err)
		return
	}

	log.Printf("[نسخ احتياطي] تم البدء — نسخ PostgreSQL كل %v | الاحتفاظ بآخر %d نسخة", s.interval, s.maxBackups)

	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			s.dump()
		case <-s.stopCh:
			log.Println("[نسخ احتياطي] تم إيقاف الخدمة")
			return
		}
	}
}

// Stop signals the backup loop to exit gracefully.
func (s *Service) Stop() {
	close(s.stopCh)
}

// dump creates a single pg_dump custom-format backup.
func (s *Service) dump() {
	timestamp := time.Now().Format("2006-01-02_15-04-05")
	backupName := fmt.Sprintf("aams_db_%s.dump", timestamp)
	backupPath := filepath.Join(s.backupDir, backupName)

	args := []string{
		"-h", s.host,
		"-p", s.port,
		"-U", s.user,
		"-d", s.dbname,
		"-Fc", // custom (compressed) format — restorable via pg_restore
		"-f", backupPath,
	}

	cmd := exec.Command(s.pgDumpPath, args...)
	cmd.Env = append(os.Environ(), "PGPASSWORD="+s.password)

	if out, err := cmd.CombinedOutput(); err != nil {
		log.Printf("[نسخ احتياطي] فشل pg_dump: %v: %s", err, strings.TrimSpace(string(out)))
		return
	}
	_ = os.Chmod(backupPath, 0600)

	log.Printf("[نسخ احتياطي] تم إنشاء نسخة: %s", backupName)
	s.cleanOldBackups()
}

// cleanOldBackups removes the oldest backup files (by modification time) when the count exceeds maxBackups.
func (s *Service) cleanOldBackups() {
	if s.maxBackups <= 0 {
		return
	}

	entries, err := os.ReadDir(s.backupDir)
	if err != nil {
		return
	}

	type backupFile struct {
		name    string
		modTime time.Time
	}

	var backups []backupFile
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".dump" {
			continue
		}
		info, err := e.Info()
		if err != nil {
			log.Printf("[نسخ احتياطي] تعذر قراءة بيانات النسخة %s: %v", e.Name(), err)
			continue
		}
		backups = append(backups, backupFile{
			name:    e.Name(),
			modTime: info.ModTime(),
		})
	}

	if len(backups) <= s.maxBackups {
		return
	}

	// Sort by modification time — oldest first (prevents prefix changes like delivery_db_ -> aams_db_ from deleting newer dumps)
	sort.Slice(backups, func(i, j int) bool {
		if !backups[i].modTime.Equal(backups[j].modTime) {
			return backups[i].modTime.Before(backups[j].modTime)
		}
		return backups[i].name < backups[j].name
	})

	toDelete := len(backups) - s.maxBackups
	for i := 0; i < toDelete; i++ {
		path := filepath.Join(s.backupDir, backups[i].name)
		if err := os.Remove(path); err != nil {
			log.Printf("[نسخ احتياطي] فشل حذف النسخة القديمة %s: %v", backups[i].name, err)
		} else {
			log.Printf("[نسخ احتياطي] تم حذف نسخة قديمة: %s", backups[i].name)
		}
	}
}
