package backup

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func createBackupFileWithModTime(t *testing.T, dir, name string, modTime time.Time) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("dump-data"), 0600); err != nil {
		t.Fatalf("failed to create %s: %v", name, err)
	}
	if err := os.Chtimes(p, modTime, modTime); err != nil {
		t.Fatalf("failed to set modtime on %s: %v", name, err)
	}
}

func TestCleanOldBackups_SortsByModTimeNotFilename(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().Truncate(time.Second)

	// Older legacy prefix ("delivery_db_" sorts lexicographically AFTER "aams_db_")
	createBackupFileWithModTime(t, dir, "delivery_db_2025-12-01_00-00-00.dump", now.Add(-72*time.Hour))
	createBackupFileWithModTime(t, dir, "delivery_db_2025-12-02_00-00-00.dump", now.Add(-48*time.Hour))
	createBackupFileWithModTime(t, dir, "delivery_db_2025-12-03_00-00-00.dump", now.Add(-24*time.Hour))

	// Newer current prefix ("aams_db_" sorts lexicographically BEFORE "delivery_db_")
	createBackupFileWithModTime(t, dir, "aams_db_2026-01-01_00-00-00.dump", now.Add(-2*time.Hour))
	createBackupFileWithModTime(t, dir, "aams_db_2026-01-02_00-00-00.dump", now.Add(-1*time.Hour))

	// Non-dump file must never be deleted
	createBackupFileWithModTime(t, dir, "notes.txt", now.Add(-100*time.Hour))

	svc := NewService("pg_dump", "localhost", "5432", "postgres", "", "aams", dir, time.Hour, 3)
	svc.cleanOldBackups()

	expectedKept := []string{
		"aams_db_2026-01-01_00-00-00.dump",
		"aams_db_2026-01-02_00-00-00.dump",
		"delivery_db_2025-12-03_00-00-00.dump",
		"notes.txt",
	}
	for _, name := range expectedKept {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("expected %s to be kept, but stat failed: %v", name, err)
		}
	}

	expectedPruned := []string{
		"delivery_db_2025-12-01_00-00-00.dump",
		"delivery_db_2025-12-02_00-00-00.dump",
	}
	for _, name := range expectedPruned {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("expected old backup %s to be pruned, but it still exists", name)
		}
	}
}

func TestCleanOldBackups_NoOpWhenWithinLimitOrZero(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().Truncate(time.Second)

	createBackupFileWithModTime(t, dir, "aams_db_2026-01-01_00-00-00.dump", now.Add(-2*time.Hour))
	createBackupFileWithModTime(t, dir, "aams_db_2026-01-02_00-00-00.dump", now.Add(-1*time.Hour))

	svcWithin := NewService("pg_dump", "localhost", "5432", "postgres", "", "aams", dir, time.Hour, 5)
	svcWithin.cleanOldBackups()

	svcZero := NewService("pg_dump", "localhost", "5432", "postgres", "", "aams", dir, time.Hour, 0)
	svcZero.cleanOldBackups()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir failed: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 backups to remain, got %d", len(entries))
	}
}
