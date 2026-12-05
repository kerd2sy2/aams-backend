package work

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

func setupWorkSecurityTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open sqlite memory db: %v", err)
	}
	if err := db.AutoMigrate(&domain.Branch{}, &domain.Employee{}, &domain.Vehicle{}, &WorkSession{}); err != nil {
		t.Fatalf("failed to migrate: %v", err)
	}
	return db
}

func TestWorkVehicleAdapter_ParameterizedOrderByBlocksSQLi(t *testing.T) {
	db := setupWorkSecurityTestDB(t)
	v := domain.Vehicle{
		ID:          uuid.New(),
		PlateNumber: "1234 ABC",
		VehicleType: "motorcycle",
		CurrentKM:   500,
	}
	if err := db.Create(&v).Error; err != nil {
		t.Fatalf("create vehicle failed: %v", err)
	}

	adapter := &gormVehicleAdapter{db: db}
	payloads := []string{
		"' OR 1=1 --",
		"1234' THEN 0 ELSE (SELECT 1) END --",
		`9999" OR ""="`,
	}
	for _, p := range payloads {
		_, err := adapter.GetVehicleInfo(t.Context(), p)
		// Expected record not found (never SQL syntax error or leaked match)
		if err == nil {
			t.Fatalf("expected no match for SQLi payload %q", p)
		}
		if err != gorm.ErrRecordNotFound {
			t.Fatalf("unexpected SQL error for payload %q: %v", p, err)
		}
	}
}

func TestWorkHandlers_RBACAndBranchIsolation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupWorkSecurityTestDB(t)

	branchA := uuid.New()
	branchB := uuid.New()
	empB := uuid.New()
	supA := uuid.New()

	_ = db.Create(&domain.Employee{ID: empB, Name: "Driver B", NationalID: "2000000002", BranchID: &branchB}).Error
	sessB := WorkSession{
		ID:         uuid.New(),
		EmployeeID: &empB,
		StartKM:    100,
		Status:     "ACTIVE",
	}
	_ = db.Create(&sessB).Error

	mod := NewModule(db, nil)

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
			name:       "supervisor A cannot review branch B session",
			method:     http.MethodPut,
			path:       "/api/v1/work/" + sessB.ID.String() + "/review",
			body:       `{"is_reviewed":true,"orders_count":10}`,
			role:       "SUPERVISOR",
			branchID:   &branchA,
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "supervisor A cannot update branch B session",
			method:     http.MethodPut,
			path:       "/api/v1/work/" + sessB.ID.String(),
			body:       `{"orders_count":99}`,
			role:       "SUPERVISOR",
			branchID:   &branchA,
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "supervisor A cannot manual-entry branch B employee",
			method:     http.MethodPost,
			path:       "/api/v1/work/manual-entry",
			body:       `{"employee_id":"` + empB.String() + `","entries":[{"date":"2026-12-01","orders_count":5}]}`,
			role:       "SUPERVISOR",
			branchID:   &branchA,
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "accountant cannot end another employee shift via /work/end",
			method:     http.MethodPost,
			path:       "/api/v1/work/end",
			body:       `{"employee_id":"` + empB.String() + `","end_km":120,"orders_count":5}`,
			role:       "ACCOUNTANT",
			branchID:   &branchB,
			wantStatus: http.StatusForbidden,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := gin.New()
			r.Use(func(c *gin.Context) {
				c.Set("admin_id", supA)
				c.Set("admin_name", "Sup A")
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

func TestEndWork_ValidationRejectsNegativeAndZeroOnWorkingOdometer(t *testing.T) {
	empID := uuid.New()
	repo := &fakeWorkRepo{
		session: &WorkSession{
			ID:               uuid.New(),
			EmployeeID:       &empID,
			StartKM:          1000,
			MotorcycleNumber: "1234 AB",
			Status:           "ACTIVE",
		},
	}
	svc := NewWorkService(repo, &fakeEmpProv{emp: &EmployeeData{ID: empID}}, &fakeVehicleProv{}, nil)

	for _, tc := range []struct {
		name string
		req  EndWorkRequest
	}{
		{name: "negative orders", req: EndWorkRequest{EmployeeID: empID.String(), EndKM: 1010, OrdersCount: -1}},
		{name: "negative fuel", req: EndWorkRequest{EmployeeID: empID.String(), EndKM: 1010, FuelCost: -5}},
		{name: "zero end_km on working odometer", req: EndWorkRequest{EmployeeID: empID.String(), EndKM: 0, OrdersCount: 5}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.EndWork(t.Context(), tc.req, nil, "", false)
			if err == nil {
				t.Fatalf("expected validation error for %s", tc.name)
			}
		})
	}
	_ = json.Marshal
}
