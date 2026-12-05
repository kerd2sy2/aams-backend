package maintenance

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"delivery-backend/internal/domain"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestMaintenance_BranchIsolationAndOwnership(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := db.AutoMigrate(&MaintenanceLog{}, &MaintenanceRequest{}, &domain.Employee{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	branchA := uuid.New()
	branchB := uuid.New()
	driverA := uuid.New()
	driverB := uuid.New()
	_ = db.Create(&domain.Employee{ID: driverA, Name: "Driver A", NationalID: "2000000010", BranchID: &branchA}).Error
	_ = db.Create(&domain.Employee{ID: driverB, Name: "Driver B", NationalID: "2000000011", BranchID: &branchB}).Error

	reqB := MaintenanceRequest{ID: uuid.New(), VehiclePlate: "9999 BB", BranchID: &branchB, Status: "OPEN"}
	_ = db.Create(&reqB).Error

	mod := NewModule(db)

	tests := []struct {
		name       string
		method     string
		path       string
		body       string
		role       string
		isEmp      bool
		branchID   *uuid.UUID
		empID      *uuid.UUID
		wantStatus int
	}{
		{
			name:       "supervisor A cannot update branch B request",
			method:     http.MethodPut,
			path:       "/api/v1/maintenance-requests/" + reqB.ID.String(),
			body:       `{"status":"CLOSED"}`,
			role:       "SUPERVISOR",
			branchID:   &branchA,
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "supervisor A cannot query branch B employee logs",
			method:     http.MethodGet,
			path:       "/api/v1/maintenance/employee-logs?employee_id=" + driverB.String(),
			role:       "SUPERVISOR",
			branchID:   &branchA,
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "supervisor A create ignores spoofed branch B",
			method:     http.MethodPost,
			path:       "/api/v1/maintenance-requests",
			body:       `{"vehicle_plate":"1111 AA","issue_description":"brakes","branch_id":"` + branchB.String() + `"}`,
			role:       "SUPERVISOR",
			branchID:   &branchA,
			wantStatus: http.StatusCreated,
		},
		{
			name:       "unscoped supervisor fails closed",
			method:     http.MethodGet,
			path:       "/api/v1/maintenance-requests",
			role:       "SUPERVISOR",
			branchID:   nil,
			wantStatus: http.StatusForbidden,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := gin.New()
			r.Use(func(c *gin.Context) {
				c.Set("admin_role", tc.role)
				c.Set("is_employee", tc.isEmp)
				if tc.branchID != nil {
					c.Set("branch_id", tc.branchID)
				}
				if tc.empID != nil {
					c.Set("employee_id", *tc.empID)
				}
				c.Next()
			})
			mod.RegisterRoutes(r.Group("/api/v1"))

			req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("got status %d, want %d; body=%s", rec.Code, tc.wantStatus, rec.Body.String())
			}
		})
	}
}
