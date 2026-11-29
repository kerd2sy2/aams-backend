package hr_legal

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"delivery-backend/internal/domain"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type stubIDORService struct {
	HRLegalService
	inv      *InvestigationResponse
	branchID *uuid.UUID
}

func (s *stubIDORService) GetInvestigationByID(_ context.Context, _ uuid.UUID) (*InvestigationResponse, error) {
	return s.inv, nil
}

func (s *stubIDORService) GetEmployeeBranchID(_ context.Context, _ uuid.UUID) *uuid.UUID {
	return s.branchID
}

func TestGetInvestigationByID_CrossBranchBlocked(t *testing.T) {
	gin.SetMode(gin.TestMode)
	branch1 := uuid.New()
	branch2 := uuid.New()
	invID := uuid.New()
	empID := uuid.New()

	svc := &stubIDORService{
		inv:      &InvestigationResponse{ID: invID, EmployeeID: empID},
		branchID: &branch1,
	}
	h := NewHRLegalHandler(svc)

	runReq := func(role string, callerBranch *uuid.UUID) int {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/investigations/"+invID.String(), nil)
		c.Params = gin.Params{{Key: "id", Value: invID.String()}}
		c.Set("admin_role", role)
		c.Set("branch_id", callerBranch)
		c.Set("admin", &domain.Admin{ID: uuid.New(), Role: role, BranchID: callerBranch})
		h.GetInvestigationByID(c)
		return w.Code
	}

	if code := runReq("SUPERVISOR", &branch2); code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-branch supervisor, got %d", code)
	}
	if code := runReq("SUPERVISOR", &branch1); code != http.StatusOK {
		t.Fatalf("expected 200 for same-branch supervisor, got %d", code)
	}
	if code := runReq("SUPER_ADMIN", &branch2); code != http.StatusOK {
		t.Fatalf("expected 200 for SUPER_ADMIN, got %d", code)
	}
}
