package target

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"delivery-backend/internal/domain"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestTarget_BranchIsolationOnListAndLink(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := db.AutoMigrate(&domain.Branch{}, &domain.Employee{}, &Identifier{}, &Driver{}, &IdentifierDriver{}, &DailyOrder{}, &ImportBatch{}, &TargetAlert{}, &TargetSetting{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	branchA := uuid.New()
	branchB := uuid.New()
	_ = db.Create(&domain.Branch{ID: branchA, Name: "الرياض"}).Error
	_ = db.Create(&domain.Branch{ID: branchB, Name: "جدة"}).Error
	_ = db.Create(&Identifier{ID: uuid.New(), Name: "ID-A", AppName: "NINJA", Branch: "الرياض", IsActive: true}).Error
	_ = db.Create(&Identifier{ID: uuid.New(), Name: "ID-B", AppName: "NINJA", Branch: "جدة", IsActive: true}).Error

	empB := uuid.New()
	_ = db.Create(&domain.Employee{ID: empB, Name: "Emp B", NationalID: "2000000022", BranchID: &branchB}).Error

	mod := NewModule(db)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("admin_role", "SUPERVISOR")
		c.Set("branch_id", &branchA)
		c.Next()
	})
	mod.RegisterRoutes(r.Group("/api/v1"))

	// 1. Spoofed ?branch=جدة must be ignored and scoped to الرياض
	req := httptest.NewRequest(http.MethodGet, "/api/v1/target/identifiers?branch=جدة", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var list []IdentifierPerformanceDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, item := range list {
		if item.Branch == "جدة" {
			t.Fatalf("cross-branch identifier leaked to Riyadh supervisor: %+v", item)
		}
	}

	// 2. Unscoped supervisor fails closed
	rUnscoped := gin.New()
	rUnscoped.Use(func(c *gin.Context) {
		c.Set("admin_role", "SUPERVISOR")
		c.Next()
	})
	mod.RegisterRoutes(rUnscoped.Group("/api/v1"))
	uReq := httptest.NewRequest(http.MethodGet, "/api/v1/target/dashboard", nil)
	uRec := httptest.NewRecorder()
	rUnscoped.ServeHTTP(uRec, uReq)
	if uRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for unscoped supervisor, got %d", uRec.Code)
	}

	// 3. M1: Branch-scoped ADMIN blocked from global Excel import & settings updates
	rBranchAdmin := gin.New()
	rBranchAdmin.Use(func(c *gin.Context) {
		c.Set("admin_role", "ADMIN")
		c.Set("branch_id", &branchA)
		c.Set("admin", &domain.Admin{ID: uuid.New(), Role: "ADMIN", BranchID: &branchA})
		c.Next()
	})
	mod.RegisterRoutes(rBranchAdmin.Group("/api/v1"))

	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/v1/target/import/preview", `{}`},
		{http.MethodPost, "/api/v1/target/import/confirm", `{}`},
		{http.MethodPut, "/api/v1/target/settings", `{"default_monthly_target":500,"default_daily_target":20}`},
	} {
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		rBranchAdmin.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for branch-scoped ADMIN %s %s, got %d (%s)", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	// 4. M1: Unbranched identifier (Branch == "") fails closed for branch-scoped caller
	unbranched := Identifier{ID: uuid.New(), Name: "ID-UNBRANCHED", AppName: "NINJA", Branch: "", IsActive: true}
	_ = db.Create(&unbranched).Error
	ubReq := httptest.NewRequest(http.MethodPatch, "/api/v1/target/identifiers/"+unbranched.ID.String()+"/block", bytes.NewBufferString(`{"is_blocked":true}`))
	ubReq.Header.Set("Content-Type", "application/json")
	ubRec := httptest.NewRecorder()
	rBranchAdmin.ServeHTTP(ubRec, ubReq)
	if ubRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for unbranched identifier mutation by branch-scoped caller, got %d (%s)", ubRec.Code, ubRec.Body.String())
	}

	// 5. M1: CreateIdentifier stamps caller's branch automatically for branch-scoped caller
	cReq := httptest.NewRequest(http.MethodPost, "/api/v1/target/identifiers", bytes.NewBufferString(`{"name":"ID-NEW","app_name":"NINJA","branch":"جدة"}`))
	cReq.Header.Set("Content-Type", "application/json")
	cRec := httptest.NewRecorder()
	r.ServeHTTP(cRec, cReq)
	if cRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for CreateIdentifier, got %d (%s)", cRec.Code, cRec.Body.String())
	}
	var created Identifier
	if err := json.Unmarshal(cRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("unmarshal created: %v", err)
	}
	if created.Branch != "الرياض" {
		t.Fatalf("expected created identifier branch to be stamped to الرياض, got %q", created.Branch)
	}
}
