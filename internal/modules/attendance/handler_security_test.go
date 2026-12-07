package attendance

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"delivery-backend/internal/domain"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type stubEmpFinder struct {
	branches map[uuid.UUID]*uuid.UUID
}

func (s *stubEmpFinder) FindAllEmployees(_ context.Context, _ *uuid.UUID) ([]EmployeeInfo, error) {
	return nil, nil
}

func (s *stubEmpFinder) FindEmployeeByID(_ context.Context, id uuid.UUID) (*EmployeeInfo, error) {
	b, ok := s.branches[id]
	if !ok {
		return nil, ErrEmployeeNotFound
	}
	return &EmployeeInfo{ID: id, Name: "Test", BranchID: b}, nil
}

func (s *stubEmpFinder) FindDailyWorkActivity(_ context.Context, _ string, _ *uuid.UUID) (map[uuid.UUID]*DailyWorkActivity, error) {
	return map[uuid.UUID]*DailyWorkActivity{}, nil
}

func (s *stubEmpFinder) FindLastShiftStartsBefore(_ context.Context, _ []uuid.UUID, _ time.Time) (map[uuid.UUID]time.Time, error) {
	return map[uuid.UUID]time.Time{}, nil
}

func TestAttendance_BranchIsolationAndDateValidation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("sqlite open failed: %v", err)
	}
	if err := db.AutoMigrate(&Attendance{}); err != nil {
		t.Fatalf("automigrate failed: %v", err)
	}

	branchA := uuid.New()
	branchB := uuid.New()
	empB := uuid.New()
	empA := uuid.New()

	repo := NewAttendanceRepository(db)
	finder := &stubEmpFinder{branches: map[uuid.UUID]*uuid.UUID{empA: &branchA, empB: &branchB}}
	svc := NewAttendanceService(repo, finder)
	h := NewAttendanceHandler(svc)

	// 1. Cross-branch ToggleAttendance must return 403
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/attendance/"+empB.String(), bytes.NewBufferString(`{"date":"2026-12-01","status":"present"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "employee_id", Value: empB.String()}}
	c.Set("admin_role", "SUPERVISOR")
	c.Set("branch_id", &branchA)
	c.Set("admin", &domain.Admin{ID: uuid.New(), Role: "SUPERVISOR", BranchID: &branchA})
	h.ToggleAttendance(c)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on cross-branch ToggleAttendance, got %d", w.Code)
	}

	// 2. Cross-branch GetMyMonthAttendance?employee_id=empB by branchA supervisor must return 403
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Request = httptest.NewRequest(http.MethodGet, "/attendance/my-month?employee_id="+empB.String()+"&month=2026-12", nil)
	c2.Set("admin_role", "SUPERVISOR")
	c2.Set("is_employee", false)
	c2.Set("branch_id", &branchA)
	c2.Set("admin", &domain.Admin{ID: uuid.New(), Role: "SUPERVISOR", BranchID: &branchA})
	h.GetMyMonthAttendance(c2)
	if w2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on cross-branch GetMyMonthAttendance, got %d", w2.Code)
	}

	// 3. Invalid month format with LIKE wildcard must return 400
	w3 := httptest.NewRecorder()
	c3, _ := gin.CreateTestContext(w3)
	c3.Request = httptest.NewRequest(http.MethodGet, "/attendance/month?month=2026-%25%25", nil)
	c3.Set("admin_role", "SUPERVISOR")
	c3.Set("branch_id", &branchA)
	c3.Set("admin", &domain.Admin{ID: uuid.New(), Role: "SUPERVISOR", BranchID: &branchA})
	h.GetMonthAttendance(c3)
	if w3.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid month format, got %d", w3.Code)
	}
}
