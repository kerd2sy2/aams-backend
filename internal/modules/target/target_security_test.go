package target

import (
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
}
