package hr_legal

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"delivery-backend/pkg/middleware"
)

type HRLegalHandler struct {
	svc HRLegalService
}

func NewHRLegalHandler(svc HRLegalService) *HRLegalHandler {
	return &HRLegalHandler{svc: svc}
}

func resolveHRBranchScope(c *gin.Context) (*middleware.BranchScope, bool) {
	scope, err := middleware.ResolveBranchScope(c)
	if err != nil || scope == nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح بالوصول إلى بيانات هذا الفرع"})
		return nil, false
	}
	return scope, true
}

func (h *HRLegalHandler) verifyEmployeeBranchAccess(c *gin.Context, scope *middleware.BranchScope, empID uuid.UUID) bool {
	if scope == nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح"})
		return false
	}
	if scope.IsGlobal {
		return true
	}
	empBranchID := h.svc.GetEmployeeBranchID(c.Request.Context(), empID)
	if !scope.AllowsBranch(empBranchID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح بالوصول إلى سجل فرع آخر"})
		return false
	}
	return true
}

func isEmployeeCaller(c *gin.Context) (uuid.UUID, bool) {
	isEmp, _ := c.Get("is_employee")
	role := strings.ToUpper(strings.TrimSpace(c.GetString("admin_role")))
	if isEmp != true && role != "DRIVER" && role != "EMPLOYEE" {
		return uuid.Nil, false
	}
	if empIDVal, exists := c.Get("employee_id"); exists {
		if empID, ok := empIDVal.(uuid.UUID); ok && empID != uuid.Nil {
			return empID, true
		}
	}
	return uuid.Nil, true
}

// ------------------------------------------------------------------
// 1. Investigation Endpoints
// ------------------------------------------------------------------