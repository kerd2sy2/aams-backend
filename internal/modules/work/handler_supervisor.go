package work

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"delivery-backend/pkg/middleware"
)

func (h *WorkHandler) UpdateWorkSession(c *gin.Context) {
	idStr := c.Param("id")
	sessionID, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الشفت غير صالح"})
		return
	}

	scope, scopeErr := middleware.ResolveBranchScope(c)
	if scopeErr != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
		return
	}

	existing, err := h.svc.GetSessionByID(c.Request.Context(), sessionID)
	if err != nil || existing == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "جلسة العمل غير موجودة"})
		return
	}
	if !scope.IsGlobal {
		if existing.EmployeeID == nil || !scope.AllowsBranch(h.svc.GetEmployeeBranchID(c.Request.Context(), *existing.EmployeeID)) {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: الشفت تابع لفرع آخر"})
			return
		}
	}

	var req UpdateWorkSessionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("بيانات غير صالحة: %v", err)})
		return
	}

	if !scope.IsGlobal && strings.TrimSpace(req.EmployeeID) != "" {
		if newEmpID, parseErr := uuid.Parse(strings.TrimSpace(req.EmployeeID)); parseErr == nil && newEmpID != uuid.Nil {
			if !scope.AllowsBranch(h.svc.GetEmployeeBranchID(c.Request.Context(), newEmpID)) {
				c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: لا يمكن نقل الشفت لموظف في فرع آخر"})
				return
			}
		}
	}

	_, adminName := getAdminInfo(c)
	session, err := h.svc.UpdateWorkSession(c.Request.Context(), sessionID, req, adminName)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, session)
}

func (h *WorkHandler) DeleteWorkSession(c *gin.Context) {
	idStr := c.Param("id")
	sessionID, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الشفت غير صالح"})
		return
	}

	scope, scopeErr := middleware.ResolveBranchScope(c)
	if scopeErr != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
		return
	}

	var branchFilter *uuid.UUID
	if !scope.IsGlobal || scope.BranchID != nil {
		branchFilter = scope.BranchID
	}

	_, adminName := getAdminInfo(c)
	deleted, err := h.svc.DeleteWorkSession(c.Request.Context(), sessionID, branchFilter, adminName)
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "غير مصرح") {
			status = http.StatusForbidden
		}
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}

	if h.audit != nil {
		_ = h.audit.LogAction(
			c.Request.Context(),
			adminName,
			"DELETE_WORK_SESSION",
			fmt.Sprintf("حذف شفت (%s) — الطلبات: %d", sessionID.String(), deleted.OrdersCount),
			c.ClientIP(),
			branchFilter,
		)
	}

	c.JSON(http.StatusOK, gin.H{"message": "تم حذف الشفت بنجاح", "id": sessionID})
}

func (h *WorkHandler) ReviewWorkSession(c *gin.Context) {
	idStr := c.Param("id")
	sessionID, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الشفت غير صالح"})
		return
	}

	scope, scopeErr := middleware.ResolveBranchScope(c)
	if scopeErr != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
		return
	}

	existing, err := h.svc.GetSessionByID(c.Request.Context(), sessionID)
	if err != nil || existing == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "جلسة العمل غير موجودة"})
		return
	}
	if !scope.IsGlobal {
		if existing.EmployeeID == nil || !scope.AllowsBranch(h.svc.GetEmployeeBranchID(c.Request.Context(), *existing.EmployeeID)) {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: الشفت تابع لفرع آخر"})
			return
		}
	}

	var req ReviewWorkSessionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("بيانات غير صالحة: %v", err)})
		return
	}

	adminID, adminName := getAdminInfo(c)
	if adminID == nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: هذه العملية مخصصة للمشرفين فقط"})
		return
	}
	session, err := h.svc.ReviewSession(c.Request.Context(), sessionID, req, adminID, adminName)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, session)
}


func (h *WorkHandler) SupervisorStartShift(c *gin.Context) {
	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	if isEmpVal, ok := c.Get("is_employee"); ok {
		if b, okBool := isEmpVal.(bool); okBool && b && !isSupervisorOrAdminRole(scope.Role) {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: بدء دوام المشرف مخصص لحسابات الإشراف والإدارة فقط"})
			return
		}
	}
	if strings.EqualFold(scope.Role, "DRIVER") || strings.EqualFold(scope.Role, "EMPLOYEE") {
		c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح للسائقين ببدء دوام المشرف أو تنفيذ تجاوزات"})
		return
	}

	var req SupervisorStartShiftRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("بيانات غير صالحة: %v", err)})
		return
	}

	adminIDVal, exists := c.Get("admin_id")
	if !exists || adminIDVal == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "جلسة المشرف غير صالحة"})
		return
	}
	supervisorID, _ := adminIDVal.(uuid.UUID)
	supervisorName := c.GetString("admin_name")
	if supervisorName == "" {
		supervisorName = "Supervisor"
	}

	session, err := h.svc.SupervisorStartShift(c.Request.Context(), req, supervisorID, supervisorName, scope.Role, scope.BranchID)
	if err != nil {
		if errors.Is(err, ErrActiveSessionExists) {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			return
		}
		if errors.Is(err, ErrCrossBranchForbidden) {
			c.JSON(http.StatusNotFound, gin.H{"error": "الموظف غير موجود"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if h.audit != nil {
		targetDesc := "دوام المشرف الشخصي"
		if req.EmployeeID != "" {
			targetDesc = fmt.Sprintf("تجاوز دوام للموظف %s", req.EmployeeID)
		}
		details := fmt.Sprintf("بدء %s (بداية العداد: %.0f) - السبب: %s", targetDesc, session.StartKM, req.OverrideReason)
		_ = h.audit.LogAction(c.Request.Context(), supervisorName, "بدء شفت مشرف / تجاوز", details, c.ClientIP(), scope.BranchID)
	}

	c.JSON(http.StatusCreated, gin.H{
		"message": "تم بدء الشفت بنجاح",
		"data":    session,
	})
}

func (h *WorkHandler) SupervisorEndShift(c *gin.Context) {
	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	if isEmpVal, ok := c.Get("is_employee"); ok {
		if b, okBool := isEmpVal.(bool); okBool && b && !isSupervisorOrAdminRole(scope.Role) {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: إنهاء دوام المشرف مخصص لحسابات الإشراف والإدارة فقط"})
			return
		}
	}
	if strings.EqualFold(scope.Role, "DRIVER") || strings.EqualFold(scope.Role, "EMPLOYEE") {
		c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح للسائقين بإنهاء دوام المشرف أو تنفيذ تجاوزات"})
		return
	}

	var req SupervisorEndShiftRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("بيانات غير صالحة: %v", err)})
		return
	}

	adminIDVal, exists := c.Get("admin_id")
	if !exists || adminIDVal == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "جلسة المشرف غير صالحة"})
		return
	}
	supervisorID, _ := adminIDVal.(uuid.UUID)
	supervisorName := c.GetString("admin_name")
	if supervisorName == "" {
		supervisorName = "Supervisor"
	}

	session, err := h.svc.SupervisorEndShift(c.Request.Context(), req, supervisorID, supervisorName, scope.Role, scope.BranchID)
	if err != nil {
		if errors.Is(err, ErrNoActiveSession) {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		if errors.Is(err, ErrCrossBranchForbidden) {
			c.JSON(http.StatusNotFound, gin.H{"error": "الموظف غير موجود"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if h.audit != nil {
		targetDesc := "دوام المشرف الشخصي"
		if req.EmployeeID != "" {
			targetDesc = fmt.Sprintf("تجاوز دوام للموظف %s", req.EmployeeID)
		}
		details := fmt.Sprintf("إنهاء %s (نهاية العداد: %.0f، المسافة: %.0f كم، الطلبات: %d) - السبب: %s", targetDesc, session.EndKM, session.Distance, session.OrdersCount, req.OverrideReason)
		_ = h.audit.LogAction(c.Request.Context(), supervisorName, "إنهاء شفت مشرف / تجاوز", details, c.ClientIP(), scope.BranchID)
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "تم إنهاء الشفت بنجاح",
		"data":    session,
	})
}

func (h *WorkHandler) SaveManualEntries(c *gin.Context) {
	scope, scopeErr := middleware.ResolveBranchScope(c)
	if scopeErr != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
		return
	}

	var req ManualWorkEntryRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("بيانات غير صالحة: %v", err)})
		return
	}

	if !scope.IsGlobal {
		targetEmpID, parseErr := uuid.Parse(strings.TrimSpace(req.EmployeeID))
		if parseErr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الموظف غير صالح"})
			return
		}
		if !scope.AllowsBranch(h.svc.GetEmployeeBranchID(c.Request.Context(), targetEmpID)) {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: الموظف تابع لفرع آخر"})
			return
		}
	}

	adminID, adminName := getAdminInfo(c)
	if adminName == "" {
		adminName = "المدير"
	}

	saved, err := h.svc.SaveManualEntries(c.Request.Context(), req, adminID, adminName)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if h.audit != nil {
		details := fmt.Sprintf("إدخال يدوي لعدد (%d) أيام عمل للموظف %s", len(saved), req.EmployeeID)
		_ = h.audit.LogAction(c.Request.Context(), adminName, "إدخال طلبات وشفتات يدوي", details, c.ClientIP(), scope.BranchID)
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "تم حفظ بيانات الطلبات والشفتات بنجاح",
		"data":    saved,
		"count":   len(saved),
	})
}



