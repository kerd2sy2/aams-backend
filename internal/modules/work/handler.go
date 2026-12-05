package work

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"delivery-backend/pkg/middleware"
)

type WorkHandler struct {
	svc   WorkService
	audit IAuditContract
}

func NewWorkHandler(svc WorkService, audit ...IAuditContract) *WorkHandler {
	var a IAuditContract
	if len(audit) > 0 {
		a = audit[0]
	}
	return &WorkHandler{svc: svc, audit: a}
}

func getAdminInfo(c *gin.Context) (*uuid.UUID, string) {
	role := strings.ToUpper(c.GetString("admin_role"))
	// Drivers and regular couriers without supervisor/admin roles cannot act as supervisor
	if role == "DRIVER" || role == "EMPLOYEE" || role == "" {
		return nil, ""
	}

	var adminID *uuid.UUID
	if idVal, exists := c.Get("admin_id"); exists && idVal != nil {
		if id, ok := idVal.(uuid.UUID); ok && id != uuid.Nil {
			adminID = &id
		}
	}
	if adminID == nil {
		if idVal, exists := c.Get("employee_id"); exists && idVal != nil {
			if id, ok := idVal.(uuid.UUID); ok && id != uuid.Nil {
				adminID = &id
			}
		}
	}
	adminName := c.GetString("admin_name")
	return adminID, adminName
}

func (h *WorkHandler) StartWork(c *gin.Context) {
	var req StartWorkRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات بدء الشفت غير صالحة"})
		return
	}

	role := strings.ToUpper(c.GetString("admin_role"))
	isEmp, _ := c.Get("is_employee")
	if isEmp == true || !isSupervisorOrAdminRole(role) {
		authEmpID, exists := c.Get("employee_id")
		aUUID, ok := authEmpID.(uuid.UUID)
		if !exists || !ok || aUUID == uuid.Nil {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: هوية الموظف غير صالحة"})
			return
		}
		req.EmployeeID = aUUID.String()
	} else {
		scope, scopeErr := middleware.ResolveBranchScope(c)
		if scopeErr != nil {
			c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
			return
		}
		if !scope.IsGlobal {
			targetEmpID, parseErr := uuid.Parse(strings.TrimSpace(req.EmployeeID))
			if parseErr != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الموظف غير صالح"})
				return
			}
			empBranchID := h.svc.GetEmployeeBranchID(c.Request.Context(), targetEmpID)
			if !scope.AllowsBranch(empBranchID) {
				c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: الموظف تابع لفرع آخر"})
				return
			}
		}
	}

	session, err := h.svc.StartWork(c.Request.Context(), req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, session)
}

func (h *WorkHandler) EndWork(c *gin.Context) {
	var req EndWorkRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات إنهاء الشفت غير صالحة"})
		return
	}

	role := strings.ToUpper(c.GetString("admin_role"))
	isEmp, _ := c.Get("is_employee")
	var adminID *uuid.UUID
	var adminName string
	isSupervisor := false

	if isEmp == true || !isSupervisorOrAdminRole(role) {
		authEmpID, exists := c.Get("employee_id")
		aUUID, ok := authEmpID.(uuid.UUID)
		if !exists || !ok || aUUID == uuid.Nil {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: هوية الموظف غير صالحة"})
			return
		}
		req.EmployeeID = aUUID.String()
	} else {
		scope, scopeErr := middleware.ResolveBranchScope(c)
		if scopeErr != nil {
			c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
			return
		}
		if !scope.IsGlobal {
			targetEmpID, parseErr := uuid.Parse(strings.TrimSpace(req.EmployeeID))
			if parseErr != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الموظف غير صالح"})
				return
			}
			empBranchID := h.svc.GetEmployeeBranchID(c.Request.Context(), targetEmpID)
			if !scope.AllowsBranch(empBranchID) {
				c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: الموظف تابع لفرع آخر"})
				return
			}
		}
		adminID, adminName = getAdminInfo(c)
		isSupervisor = adminID != nil
	}

	session, err := h.svc.EndWork(c.Request.Context(), req, adminID, adminName, isSupervisor)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, session)
}

func (h *WorkHandler) SwapVehicle(c *gin.Context) {
	var req SwapVehicleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات تبديل الدباب غير صالحة"})
		return
	}

	role := strings.ToUpper(c.GetString("admin_role"))
	isEmp, _ := c.Get("is_employee")
	isSupervisor := isEmp != true && isSupervisorOrAdminRole(role)

	var branchID *uuid.UUID
	var actorName string
	if isSupervisor {
		scope, scopeErr := middleware.ResolveBranchScope(c)
		if scopeErr != nil {
			c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
			return
		}
		if !scope.IsGlobal {
			branchID = scope.BranchID
		}
		_, actorName = getAdminInfo(c)
	} else {
		authEmpID, exists := c.Get("employee_id")
		aUUID, ok := authEmpID.(uuid.UUID)
		if !exists || !ok || aUUID == uuid.Nil {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: هوية الموظف غير صالحة"})
			return
		}
		req.EmployeeID = aUUID.String()
	}

	if actorName == "" {
		actorName = "المندوب"
	}

	session, err := h.svc.SwapVehicle(c.Request.Context(), req, actorName, role, branchID, isSupervisor)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if h.audit != nil && isSupervisor {
		_ = h.audit.LogAction(c.Request.Context(), actorName, "SWAP_VEHICLE",
			fmt.Sprintf("تبديل دباب المندوب %s إلى %s (نهاية القديم: %.0f، بداية الجديد: %.0f)", req.EmployeeID, session.MotorcycleNumber, req.OldEndKM, session.StartKM),
			c.ClientIP(), branchID)
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "تم تغيير الدباب بنجاح مع استمرار الوردية",
		"data":    session,
	})
}

func (h *WorkHandler) GetSessionByID(c *gin.Context) {
	idStr := c.Param("id")
	sessionID, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الشفت غير صالح"})
		return
	}

	session, err := h.svc.GetSessionByID(c.Request.Context(), sessionID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "الشفت غير موجود"})
		return
	}

	// Strict IDOR Check: Regular employees can only view their own shift; branch-scoped supervisors only their own branch
	role := strings.ToUpper(c.GetString("admin_role"))
	isSupervisorOrAdmin := role == "SUPERVISOR" || role == "ADMIN" || role == "SUPER_ADMIN" || role == "OWNER" || role == "GENERAL_MANAGER" || role == "OPERATIONS_MANAGER"
	if !isSupervisorOrAdmin {
		if isEmp, _ := c.Get("is_employee"); isEmp == true {
			if authEmpID, exists := c.Get("employee_id"); exists {
				if aUUID, ok := authEmpID.(uuid.UUID); ok && aUUID != uuid.Nil {
					if session.EmployeeID == nil || *session.EmployeeID != aUUID {
						c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: لا يمكنك عرض تفاصيل شفت موظف آخر"})
						return
					}
				}
			}
		}
	} else {
		scope, scopeErr := middleware.ResolveBranchScope(c)
		if scopeErr != nil {
			c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
			return
		}
		if !scope.IsGlobal && session.EmployeeID != nil {
			empBranchID := h.svc.GetEmployeeBranchID(c.Request.Context(), *session.EmployeeID)
			if !scope.AllowsBranch(empBranchID) {
				c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: لا يمكنك عرض شفت لفرع آخر"})
				return
			}
		}
	}

	c.JSON(http.StatusOK, session)
}

func (h *WorkHandler) GetActiveSession(c *gin.Context) {
	var empID uuid.UUID
	role := strings.ToUpper(c.GetString("admin_role"))
	isEmp, _ := c.Get("is_employee")

	if isEmp == true || !isSupervisorOrAdminRole(role) {
		authEmpID, exists := c.Get("employee_id")
		aUUID, ok := authEmpID.(uuid.UUID)
		if !exists || !ok || aUUID == uuid.Nil {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: هوية الموظف غير صالحة"})
			return
		}
		empID = aUUID
	} else if empIDStr := c.Query("employee_id"); empIDStr != "" {
		parsed, err := uuid.Parse(empIDStr)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الموظف غير صالح"})
			return
		}
		scope, scopeErr := middleware.ResolveBranchScope(c)
		if scopeErr != nil {
			c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
			return
		}
		if !scope.IsGlobal && !scope.AllowsBranch(h.svc.GetEmployeeBranchID(c.Request.Context(), parsed)) {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: الموظف تابع لفرع آخر"})
			return
		}
		empID = parsed
	} else {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الموظف مطلوب"})
		return
	}

	session, err := h.svc.GetActiveSession(c.Request.Context(), empID)
	if err != nil || session == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "لا يوجد شفت نشط حالياً"})
		return
	}

	c.JSON(http.StatusOK, session)
}


func isSupervisorOrAdminRole(role string) bool {
	switch strings.ToUpper(strings.TrimSpace(role)) {
	case "SUPERVISOR", "ADMIN", "SUPER_ADMIN", "OWNER", "GENERAL_MANAGER", "OPERATIONS_MANAGER":
		return true
	default:
		return false
	}
}

