package fleet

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

func TestSearchByPlate_BranchIsolated(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := db.AutoMigrate(&Vehicle{}, &domain.Employee{}, &domain.WorkSession{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	branchA := uuid.New()
	branchB := uuid.New()
	_ = db.Create(&Vehicle{ID: uuid.New(), PlateNumber: "5544 AB", BranchID: &branchA, Status: VehicleStatusAvailable}).Error
	_ = db.Create(&Vehicle{ID: uuid.New(), PlateNumber: "5544 XY", BranchID: &branchB, Status: VehicleStatusAvailable}).Error
	_ = db.Create(&domain.Employee{ID: uuid.New(), Name: "Driver B", NationalID: "2000000001", Phone: "0555555555", MotorcycleNumber: "5544 XY", BranchID: &branchB}).Error

	mod := NewModule(db, nil, nil, nil)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("admin_role", "SUPERVISOR")
		c.Set("branch_id", &branchA)
		c.Next()
	})
	mod.RegisterRoutes(r.Group("/api/v1"))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/vehicles/search-plates?q=5544", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Data []VehicleResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(resp.Data) != 1 || resp.Data[0].Vehicle.PlateNumber != "5544 AB" {
		t.Fatalf("expected only branch A vehicle 5544 AB, got %+v", resp.Data)
	}
}
