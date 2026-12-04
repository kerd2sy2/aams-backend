package system

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// testAccountCleanupTables lists every transactional table linked to employee_id
// whose rows belonging to is_test_account=true employees are auto-purged after 48 hours.
// The employees row itself is NEVER deleted so the test account remains usable.
var testAccountCleanupTables = []string{
	"work_sessions",
	"attendances",
	"fuel_logs",
	"leave_requests",
	"support_tickets",
	"traffic_violations",
	"investigations",
	"maintenance_requests",
	"maintenance_logs",
	"inventory_transactions",
	"scratch_rewards",
	"notifications",
	"notifications_archive",
	"broadcast_reads",
	"broadcast_votes",
	"operation_videos",
	"otp_requests",
	"plate_training_data",
	"plate_training_samples",
}

// PurgeExpiredTestAccountData deletes transactional records older than retention (e.g. 48h)
// strictly for employees flagged with is_test_account = true.
func PurgeExpiredTestAccountData(ctx context.Context, db *gorm.DB, retention time.Duration) (int64, error) {
	if db == nil {
		return 0, nil
	}
	var testIDs []uuid.UUID
	if err := db.WithContext(ctx).
		Table("employees").
		Where("is_test_account = ? AND deleted_at IS NULL", true).
		Pluck("id", &testIDs).Error; err != nil {
		return 0, err
	}
	if len(testIDs) == 0 {
		return 0, nil
	}

	cutoff := time.Now().Add(-retention)
	var totalDeleted int64

	for _, table := range testAccountCleanupTables {
		// Safe allowlisted table name; hard delete only rows older than cutoff for test accounts
		res := db.WithContext(ctx).
			Exec(fmt.Sprintf("DELETE FROM %s WHERE employee_id IN ? AND created_at < ?", table), testIDs, cutoff)
		if res.Error != nil {
			// Skip gracefully if a table doesn't exist in an older/SQLite environment
			continue
		}
		totalDeleted += res.RowsAffected
	}

	return totalDeleted, nil
}

// StartTestAccountCleanupWorker launches a background goroutine that purges transactional data
// older than 2 days (48h) for all is_test_account=true employees on startup and every 6 hours.
func StartTestAccountCleanupWorker(db *gorm.DB) func() {
	stopCh := make(chan struct{})
	const retention = 48 * time.Hour

	go func() {
		// Initial pass shortly after boot
		select {
		case <-time.After(15 * time.Second):
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			if deleted, err := PurgeExpiredTestAccountData(ctx, db, retention); err == nil && deleted > 0 {
				log.Printf("🧹 [TestAccountCleanup] Purged %d stale rows (>48h) for test accounts", deleted)
			}
			cancel()
		case <-stopCh:
			return
		}

		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				if deleted, err := PurgeExpiredTestAccountData(ctx, db, retention); err == nil && deleted > 0 {
					log.Printf("🧹 [TestAccountCleanup] Purged %d stale rows (>48h) for test accounts", deleted)
				}
				cancel()
			case <-stopCh:
				return
			}
		}
	}()

	return func() {
		close(stopCh)
	}
}
