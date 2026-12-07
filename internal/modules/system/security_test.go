package system

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"delivery-backend/internal/domain"
)

func setupSystemTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	if err := db.AutoMigrate(&domain.Branch{}, &domain.Employee{}, &AuditLog{}, &AppSetting{}, &Notification{}, &domain.WorkSession{}); err != nil {
		t.Fatalf("automigrate failed: %v", err)
	}
	return db
}

func TestSystemBranchIsolationAndIDORs(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupSystemTestDB(t)
	repo := NewSystemRepository(db)
	archiveSvc := NewArchiveService(repo)
	auditSvc := NewAuditService(repo)
	notifSvc := NewNotificationService(repo)
	dashSvc := NewDashboardService(repo)
	reportSvc := NewReportService(repo)

	archiveH := NewArchiveHandler(archiveSvc)
	auditH := NewAuditHandler(auditSvc)
	notifH := NewNotificationHandler(notifSvc)
	dashH := NewDashboardHandler(dashSvc)
	reportH := NewReportHandler(reportSvc)

	branchA := uuid.New()
	branchB := uuid.New()
	empA := uuid.New()
	empB := uuid.New()

	db.Create(&domain.Employee{ID: empA, Name: "Emp A", NationalID: "1111111111", BranchID: &branchA, JobRole: "DRIVER"})
	db.Create(&domain.Employee{ID: empB, Name: "Emp B", NationalID: "2222222222", BranchID: &branchB, JobRole: "DRIVER"})
	db.Delete(&domain.Employee{}, "id = ?", empB)

	logB := &AuditLog{ID: uuid.New(), AdminName: "B", Action: "ACT", BranchID: &branchB, CreatedAt: time.Now()}
	db.Create(logB)

	notifB := &Notification{ID: uuid.New(), EmployeeID: &empB, BranchID: &branchB, Title: "Private B", Body: "Secret", Type: "INFO", Status: "unread"}
	db.Create(notifB)

	t.Run("supervisor without branch fails closed on dashboard and forged X-Branch-ID", func(t *testing.T) {
		r := gin.New()
		r.GET("/dashboard", func(c *gin.Context) {
			c.Set("admin_role", "SUPERVISOR")
			c.Set("admin", &domain.Admin{ID: uuid.New(), Role: "SUPERVISOR", BranchID: nil})
			c.Next()
		}, dashH.GetStats)

		req := httptest.NewRequest(http.MethodGet, "/dashboard", nil)
		req.Header.Set("X-Branch-ID", branchB.String())
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("expected 403 fail-closed when supervisor lacks branch, got %d", w.Code)
		}
	})

	t.Run("cross-branch archive restore is blocked", func(t *testing.T) {
		r := gin.New()
		r.POST("/archive/restore", func(c *gin.Context) {
			c.Set("admin_role", "ADMIN")
			c.Set("branch_id", &branchA)
			c.Set("admin", &domain.Admin{ID: uuid.New(), Role: "ADMIN", BranchID: &branchA})
			c.Next()
		}, archiveH.Restore)

		body, _ := json.Marshal(RestoreArchiveRequest{Type: "employees", ID: empB})
		req := httptest.NewRequest(http.MethodPost, "/archive/restore", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code == http.StatusOK {
			t.Fatalf("expected cross-branch archive restore to be rejected, got 200")
		}
	})

	t.Run("cross-branch audit log delete is blocked", func(t *testing.T) {
		r := gin.New()
		r.DELETE("/audit-logs/:id", func(c *gin.Context) {
			c.Set("admin_role", "ADMIN")
			c.Set("branch_id", &branchA)
			c.Set("admin", &domain.Admin{ID: uuid.New(), Role: "ADMIN", BranchID: &branchA})
			c.Next()
		}, auditH.DeleteLog)

		req := httptest.NewRequest(http.MethodDelete, "/audit-logs/"+logB.ID.String(), nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code == http.StatusOK {
			t.Fatalf("expected cross-branch audit log delete to be rejected, got 200")
		}
	})

	t.Run("notification MarkAsRead cannot mutate another user's notification", func(t *testing.T) {
		r := gin.New()
		r.PUT("/notifications/:id/read", func(c *gin.Context) {
			c.Set("admin_id", empA)
			c.Set("employee_id", empA)
			c.Set("admin_role", "DRIVER")
			c.Set("branch_id", &branchA)
			c.Next()
		}, notifH.MarkAsRead)

		req := httptest.NewRequest(http.MethodPut, "/notifications/"+notifB.ID.String()+"/read", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		var updated Notification
		db.First(&updated, "id = ?", notifB.ID)
		if updated.Status != "unread" {
			t.Fatalf("expected notifB status to remain unread, got %q", updated.Status)
		}
	})

	t.Run("SaveEmployeePushToken blocks ?employee_id= targeting another employee", func(t *testing.T) {
		r := gin.New()
		r.POST("/employees/me/push-token", func(c *gin.Context) {
			c.Set("admin_id", uuid.New())
			c.Set("admin_role", "ADMIN")
			c.Next()
		}, notifH.SaveEmployeePushToken)

		body, _ := json.Marshal(PushTokenRequest{PushToken: "ExponentPushToken[evil]"})
		req := httptest.NewRequest(http.MethodPost, "/employees/me/push-token?employee_id="+empB.String(), bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for hijacking another employee's push token, got %d", w.Code)
		}
	})

	t.Run("GetReports rejects invalid date filter cleanly", func(t *testing.T) {
		r := gin.New()
		r.GET("/reports", func(c *gin.Context) {
			c.Set("admin_role", "ADMIN")
			c.Set("branch_id", &branchA)
			c.Set("admin", &domain.Admin{ID: uuid.New(), Role: "ADMIN", BranchID: &branchA})
			c.Next()
		}, reportH.GetReports)

		req := httptest.NewRequest(http.MethodGet, "/reports?start_date=not-a-date", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for malformed start_date, got %d", w.Code)
		}
	})

	t.Run("ExportReports neutralizes CSV formula injection", func(t *testing.T) {
		db.Create(&domain.Employee{ID: empA, Name: "Safe", NationalID: "1", BranchID: &branchA})
		db.Model(&domain.Employee{}).Where("id = ?", empA).Update("name", "=CMD|'/C calc'!A0")
		wsID := uuid.New()
		db.Create(&domain.WorkSession{
			ID:         wsID,
			EmployeeID: &empA,
			StartTime:  time.Now(),
			Status:     "ACTIVE",
		})
		csvBytes, err := reportSvc.ExportReports(context.Background(), ReportFilter{BranchID: &branchA})
		if err != nil {
			t.Fatalf("ExportReports failed: %v", err)
		}
		if !strings.Contains(string(csvBytes), "'=CMD") {
			t.Fatalf("expected formula prefix to be neutralized with leading single quote, got: %s", string(csvBytes))
		}
	})
}

func TestAuditLogsRoutesAreAppendOnly(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupSystemTestDB(t)
	mod := NewModule(db)

	branchA := uuid.New()
	r := gin.New()
	api := r.Group("/api/v1")
	api.Use(func(c *gin.Context) {
		c.Set("admin_role", "SUPER_ADMIN")
		c.Set("branch_id", &branchA)
		c.Set("admin", &domain.Admin{ID: uuid.New(), Role: "SUPER_ADMIN", BranchID: &branchA})
		c.Next()
	})
	mod.RegisterRoutes(api)

	// GET /api/v1/audit-logs must remain accessible
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/audit-logs", nil)
	getW := httptest.NewRecorder()
	r.ServeHTTP(getW, getReq)
	if getW.Code != http.StatusOK {
		t.Fatalf("expected GET /api/v1/audit-logs to return 200, got %d", getW.Code)
	}

	// Destructive DELETE routes must no longer be registered
	for _, path := range []string{
		"/api/v1/audit-logs/clear",
		"/api/v1/audit-logs/bulk",
		"/api/v1/audit-logs/" + uuid.New().String(),
	} {
		req := httptest.NewRequest(http.MethodDelete, path, nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusNotFound && w.Code != http.StatusMethodNotAllowed {
			t.Fatalf("expected DELETE %s to be disallowed (404/405), got %d", path, w.Code)
		}
	}
}
