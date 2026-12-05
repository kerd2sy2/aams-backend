package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"runtime/debug"
	"strings"
	"time"

	"delivery-backend/internal/domain"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type operationVideoPurgeService interface {
	PurgeExpiredVideos(ctx context.Context, uploadBaseDir string) (int, error)
}

func runSafeBackgroundTask(taskName string, fn func()) {
	defer func() {
		if rec := recover(); rec != nil {
			log.Printf("[BULKHEAD_CRON][task=%s] Recovered panic: %v\n%s", taskName, rec, string(debug.Stack()))
		}
	}()
	fn()
}

func startIqamaExpirationChecker(db *gorm.DB) {
	ticker := time.NewTicker(24 * time.Hour)
	go func() {
		runSafeBackgroundTask("iqama_expiration_checker", func() {
			checkIqamaExpirations(db)
		})
		for range ticker.C {
			runSafeBackgroundTask("iqama_expiration_checker", func() {
				checkIqamaExpirations(db)
			})
		}
	}()
}

func checkIqamaExpirations(db *gorm.DB) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var emps []domain.Employee
	threshold := time.Now().AddDate(0, 0, 60)

	if err := db.WithContext(ctx).Where("iqama_expiration_date IS NOT NULL AND iqama_expiration_date <= ?", threshold).Find(&emps).Error; err != nil {
		log.Printf("[Cron] Error checking iqama expirations: %v", err)
		return
	}

	todayStr := time.Now().Format("2006-01-02")
	count := 0

	for _, emp := range emps {
		var existing domain.Notification
		err := db.WithContext(ctx).Where("employee_id = ? AND type = ? AND DATE(created_at) = ?", emp.ID, "iqama_expiry", todayStr).First(&existing).Error
		if err != nil {
			expTime := time.Now()
			if emp.IqamaExpirationDate != nil {
				if parsed, parseErr := time.Parse("2006-01-02", *emp.IqamaExpirationDate); parseErr == nil {
					expTime = parsed
				}
			}
			daysLeft := int(time.Until(expTime).Hours() / 24)

			title := "تنبيه اقتراب انتهاء إقامة"
			body := "إقامة الموظف " + emp.Name + " تنتهي بعد " + fmt.Sprintf("%d", daysLeft) + " يوم."
			if daysLeft <= 0 {
				title = "تنبيه انتهاء إقامة"
				body = "إقامة الموظف " + emp.Name + " منتهية!"
			}

			notif := domain.Notification{
				BranchID:   emp.BranchID,
				EmployeeID: &emp.ID,
				Title:      title,
				Body:       body,
				Type:       "iqama_expiry",
				Status:     "unread",
			}
			db.WithContext(ctx).Create(&notif)
			count++
		}
	}

	if count > 0 {
		log.Printf("[Cron] Generated %d iqama expiration notifications", count)
	}
}

func seedDemoReviewer(db *gorm.DB) {
	if !strings.EqualFold(strings.TrimSpace(os.Getenv("ENABLE_DEMO_REVIEWER")), "true") {
		return
	}
	runSafeBackgroundTask("seed_demo_reviewer", func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		demoID := uuid.MustParse("00000000-0000-0000-0000-000001234596")
		var emp domain.Employee
		if err := db.WithContext(ctx).Where("national_id = ?", "1234596").First(&emp).Error; err != nil {
			hash, _ := bcrypt.GenerateFromPassword([]byte("1234"), bcrypt.DefaultCost)
			demoEmployee := domain.Employee{
				ID:               demoID,
				Name:             "تست جوجل",
				NationalID:       "1234596",
				PasswordHash:     string(hash),
				EmployeeNumber:   "EMP-1234596",
				JobRole:          "DRIVER",
				Phone:            "0500000000",
				MotorcycleNumber: "7777",
				KeyNumber:        "KEY-01",
				VehicleType:      "motorcycle",
				Shift:            "morning",
			}
			if createErr := db.WithContext(ctx).Create(&demoEmployee).Error; createErr == nil {
				log.Println("[Seed] Created Google Play Demo Reviewer account (NationalID: 1234596 / Pass: 1234)")
			}
		} else {
			_ = db.WithContext(ctx).Model(&emp).Update("name", "تست جوجل").Error
		}
	})
}

func startOperationVideoCleanupWorker(svc operationVideoPurgeService, uploadDir string) {
	ticker := time.NewTicker(24 * time.Hour)
	go func() {
		runPurge := func() {
			runSafeBackgroundTask("operation_video_purge", func() {
				ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				defer cancel()
				if purged, err := svc.PurgeExpiredVideos(ctx, uploadDir); err != nil {
					log.Printf("[Cron-OperationVideo] Purge error: %v", err)
				} else if purged > 0 {
					log.Printf("[Cron-OperationVideo] Removed %d expired videos", purged)
				}
			})
		}

		runPurge()
		for range ticker.C {
			runPurge()
		}
	}()
}

// startNotificationArchiver moves notifications older than 40 days from the hot
// `notifications` table into `notifications_archive` in bounded atomic batches (2,000 rows/batch).
// Zero data loss: all archived records remain preserved in `notifications_archive`.
func startNotificationArchiver(db *gorm.DB) {
	if db == nil || db.Name() != "postgres" {
		return
	}
	go func() {
		time.Sleep(10 * time.Second)
		runArchive := func() {
			runSafeBackgroundTask("notification_archiver_40d", func() {
				archiveOldNotifications(db, 40)
			})
		}
		runArchive()
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		for range ticker.C {
			runArchive()
		}
	}()
}

func archiveOldNotifications(db *gorm.DB, retentionDays int) {
	if retentionDays <= 0 {
		retentionDays = 40
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	// Ensure archive table and indexes exist (idempotent)
	ddlStatements := []string{
		`CREATE TABLE IF NOT EXISTS notifications_archive (LIKE notifications INCLUDING DEFAULTS)`,
		`ALTER TABLE notifications_archive ADD COLUMN IF NOT EXISTS archived_at timestamptz NOT NULL DEFAULT NOW()`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_notifications_archive_id ON notifications_archive (id)`,
		`CREATE INDEX IF NOT EXISTS idx_notifications_archive_created ON notifications_archive (created_at DESC)`,
	}
	for _, stmt := range ddlStatements {
		if err := db.WithContext(ctx).Exec(stmt).Error; err != nil {
			log.Printf("[Cron-NotifArchive] DDL error: %v", err)
			return
		}
	}

	const batchSize = 2000
	const maxBatchesPerRun = 50
	cutoff := time.Now().AddDate(0, 0, -retentionDays)
	var totalArchived int64

	moveSQL := `
WITH batch AS (
	SELECT id FROM notifications
	WHERE created_at < ?
	ORDER BY created_at ASC
	LIMIT ?
),
moved AS (
	DELETE FROM notifications n
	USING batch b
	WHERE n.id = b.id
	RETURNING n.id, n.branch_id, n.admin_id, n.employee_id, n.title, n.body, n.type, n.status, n.created_at, n.updated_at, n.image_url
)
INSERT INTO notifications_archive (id, branch_id, admin_id, employee_id, title, body, type, status, created_at, updated_at, image_url, archived_at)
SELECT id, branch_id, admin_id, employee_id, title, body, type, status, created_at, updated_at, image_url, NOW()
FROM moved
ON CONFLICT (id) DO NOTHING`

	for i := 0; i < maxBatchesPerRun; i++ {
		res := db.WithContext(ctx).Exec(moveSQL, cutoff, batchSize)
		if res.Error != nil {
			log.Printf("[Cron-NotifArchive] Batch %d error: %v", i+1, res.Error)
			break
		}
		totalArchived += res.RowsAffected
		if res.RowsAffected < batchSize {
			break
		}
	}

	if totalArchived > 0 {
		log.Printf("[Cron-NotifArchive] Archived %d notifications older than %d days into notifications_archive", totalArchived, retentionDays)
	}
}
