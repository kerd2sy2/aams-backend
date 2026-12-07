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
		{
			name:       "H2: non-employee accountant cannot read session via /work/sessions/:id",
			method:     http.MethodGet,
			path:       "/api/v1/work/sessions/" + sessB.ID.String(),
			role:       "ACCOUNTANT",
			isEmp:      false,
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

func TestH2_L1_WorkSessionNilEmployeeAndCrossBranchPlateQueries(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupWorkSecurityTestDB(t)

	branchA := uuid.New()
	branchB := uuid.New()
	empA := uuid.New()
	supA := uuid.New()

	_ = db.Create(&domain.Employee{ID: empA, Name: "Driver A", NationalID: "2000000011", BranchID: &branchA}).Error
	_ = db.Create(&domain.Vehicle{ID: uuid.New(), PlateNumber: "5555 BBB", VehicleType: "motorcycle", CurrentKM: 900, BranchID: &branchB}).Error
	_ = db.Create(&domain.Vehicle{ID: uuid.New(), PlateNumber: "1111 AAA", VehicleType: "motorcycle", CurrentKM: 400, BranchID: &branchA}).Error

	nilEmpSess := WorkSession{
		ID:         uuid.New(),
		EmployeeID: nil,
		StartKM:    100,
		Status:     "ACTIVE",
	}
	_ = db.Create(&nilEmpSess).Error

	mod := NewModule(db, nil)

	// 1. H2: Branch-scoped supervisor denied when session.EmployeeID == nil
	rSup := gin.New()
	rSup.Use(func(c *gin.Context) {
		c.Set("admin_id", supA)
		c.Set("admin_role", "SUPERVISOR")
		c.Set("branch_id", &branchA)
		c.Next()
	})
	mod.RegisterRoutes(rSup.Group("/api/v1"))

	w1 := httptest.NewRecorder()
	rSup.ServeHTTP(w1, httptest.NewRequest(http.MethodGet, "/api/v1/work/sessions/"+nilEmpSess.ID.String(), nil))
	if w1.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for branch-scoped supervisor on nil-employee session, got %d", w1.Code)
	}

	// 2. L1: Branch-scoped supervisor denied cross-branch plate in GetLastKM & GetOilHistory
	w2 := httptest.NewRecorder()
	rSup.ServeHTTP(w2, httptest.NewRequest(http.MethodGet, "/api/v1/work/last-km?plate=5555+BBB", nil))
	if w2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-branch GetLastKM, got %d (%s)", w2.Code, w2.Body.String())
	}

	w3 := httptest.NewRecorder()
	rSup.ServeHTTP(w3, httptest.NewRequest(http.MethodGet, "/api/v1/work/oil-history?plate=5555+BBB", nil))
	if w3.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-branch GetOilHistory, got %d (%s)", w3.Code, w3.Body.String())
	}

	// Own-branch plate succeeds for supervisor
	w4 := httptest.NewRecorder()
	rSup.ServeHTTP(w4, httptest.NewRequest(http.MethodGet, "/api/v1/work/last-km?plate=1111+AAA", nil))
	if w4.Code != http.StatusOK {
		t.Fatalf("expected 200 for own-branch GetLastKM, got %d (%s)", w4.Code, w4.Body.String())
	}

	// 3. L1: Driver denied cross-branch plate in GetLastKM, allowed own-branch plate
	rDrv := gin.New()
	rDrv.Use(func(c *gin.Context) {
		c.Set("is_employee", true)
		c.Set("employee_id", empA)
		c.Set("admin_role", "DRIVER")
		c.Set("branch_id", &branchA)
		c.Next()
	})
	mod.RegisterRoutes(rDrv.Group("/api/v1"))

	w5 := httptest.NewRecorder()
	rDrv.ServeHTTP(w5, httptest.NewRequest(http.MethodGet, "/api/v1/work/last-km?plate=5555+BBB", nil))
	if w5.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for driver querying cross-branch plate in GetLastKM, got %d", w5.Code)
	}

	w6 := httptest.NewRecorder()
	rDrv.ServeHTTP(w6, httptest.NewRequest(http.MethodGet, "/api/v1/work/last-km?plate=1111+AAA", nil))
	if w6.Code != http.StatusOK {
		t.Fatalf("expected 200 for driver querying own-branch plate in GetLastKM, got %d", w6.Code)
	}
}
