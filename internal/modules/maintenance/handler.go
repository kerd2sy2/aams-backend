package maintenance

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"delivery-backend/pkg/middleware"
)

type MaintenanceHandler struct {
	service MaintenanceService
}

func NewMaintenanceHandler(service MaintenanceService) *MaintenanceHandler {
	return &MaintenanceHandler{service: service}
}

func isMaintenanceManagerRole(role string) bool {
	switch strings.ToUpper(strings.TrimSpace(role)) {
	case "SUPER_ADMIN", "ADMIN", "SUPERVISOR", "OWNER", "GENERAL_MANAGER", "OPERATIONS_MANAGER", "ACCOUNTANT":
		return true
	default:
		return false
	}
}

// GetEmployeeLogs handles GET /maintenance/employee-logs
func (h *MaintenanceHandler) GetEmployeeLogs(c *gin.Context) {
	scope, scopeErr := middleware.ResolveBranchScope(c)
	if scopeErr != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
		return
	}

	var empID uuid.UUID
	isEmp, _ := c.Get("is_employee")
	if isEmp == true || !isMaintenanceManagerRole(scope.Role) {
		authEmpID, exists := c.Get("employee_id")
		aUUID, ok := authEmpID.(uuid.UUID)
		if !exists || !ok || aUUID == uuid.Nil {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: هوية الموظف غير صالحة"})
			return
		}
		empID = aUUID
	} else {
		empIDStr := c.Query("employee_id")
		if empIDStr == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الموظف مطلوب"})
			return
		}
		parsed, err := uuid.Parse(empIDStr)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الموظف غير صالح"})
			return
		}
		if !scope.IsGlobal {
			empBranchID, bErr := h.service.GetEmployeeBranchID(c.Request.Context(), parsed)
			if bErr != nil || !scope.AllowsBranch(empBranchID) {
				c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: الموظف تابع لفرع آخر"})
				return
			}
		}
		empID = parsed
	}

	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "10"))
	logs, err := h.service.GetEmployeeLogs(c.Request.Context(), empID, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل جلب سجلات الصيانة"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": logs})
}

// GetAllLogs handles GET /maintenance/logs
func (h *MaintenanceHandler) GetAllLogs(c *gin.Context) {
	scope, scopeErr := middleware.ResolveBranchScope(c)
	if scopeErr != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
		return
	}

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))

	var branchFilter *uuid.UUID
	if !scope.IsGlobal {
		branchFilter = scope.BranchID
	}

	logs, total, err := h.service.GetAllLogs(c.Request.Context(), page, limit, branchFilter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل جلب سجلات الصيانة"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"data":  logs,
		"total": total,
		"page":  page,
		"limit": limit,
	})
}

// CreateRequest handles POST /maintenance-requests
func (h *MaintenanceHandler) CreateRequest(c *gin.Context) {
	scope, scopeErr := middleware.ResolveBranchScope(c)
	if scopeErr != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
		return
	}

	var req CreateMaintenanceRequestRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات الطلب غير صالحة"})
		return
	}

	var adminBranchID *uuid.UUID
	if !scope.IsGlobal {
		adminBranchID = scope.BranchID
		if req.EmployeeID != nil && *req.EmployeeID != uuid.Nil {
			empBranchID, bErr := h.service.GetEmployeeBranchID(c.Request.Context(), *req.EmployeeID)
			if bErr != nil || !scope.AllowsBranch(empBranchID) {
				c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: الموظف تابع لفرع آخر"})
				return
			}
		}
	}

	isEmp, _ := c.Get("is_employee")
	if isEmp == true || !isMaintenanceManagerRole(scope.Role) {
		authEmpID, exists := c.Get("employee_id")
		aUUID, ok := authEmpID.(uuid.UUID)
		if !exists || !ok || aUUID == uuid.Nil {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: هوية الموظف غير صالحة"})
			return
		}
		req.EmployeeID = &aUUID
		req.EstimatedCost = 0
		req.ActualCost = 0
		if !strings.EqualFold(req.Status, "PENDING") {
			req.Status = "OPEN"
		}
	}

	res, err := h.service.CreateRequest(c.Request.Context(), req, adminBranchID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, gin.H{"data": res})
}

// UpdateRequest handles PUT /maintenance-requests/:id
func (h *MaintenanceHandler) UpdateRequest(c *gin.Context) {
	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الطلب غير صالح"})
		return
	}

	scope, scopeErr := middleware.ResolveBranchScope(c)
	if scopeErr != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
		return
	}

	existing, err := h.service.GetRequestByID(c.Request.Context(), id)
	if err != nil || !scope.AllowsBranch(existing.BranchID) {
		c.JSON(http.StatusNotFound, gin.H{"error": "طلب الصيانة غير موجود"})
		return
	}

	var req UpdateMaintenanceRequestRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات التحديث غير صالحة"})
		return
	}

	if !scope.IsGlobal && req.BranchID != nil && !scope.AllowsBranch(req.BranchID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح بنقل طلب الصيانة إلى فرع آخر"})
		return
	}

	res, err := h.service.UpdateRequest(c.Request.Context(), id, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": res})
}

// DeleteRequest handles DELETE /maintenance-requests/:id
func (h *MaintenanceHandler) DeleteRequest(c *gin.Context) {
	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الطلب غير صالح"})
		return
	}

	scope, scopeErr := middleware.ResolveBranchScope(c)
	if scopeErr != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
		return
	}

	existing, err := h.service.GetRequestByID(c.Request.Context(), id)
	if err != nil || !scope.AllowsBranch(existing.BranchID) {
		c.JSON(http.StatusNotFound, gin.H{"error": "طلب الصيانة غير موجود"})
		return
	}

	if err := h.service.DeleteRequest(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل حذف طلب الصيانة"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "تم حذف طلب الصيانة بنجاح"})
}

// GetAllRequests handles GET /maintenance-requests
func (h *MaintenanceHandler) GetAllRequests(c *gin.Context) {
	scope, scopeErr := middleware.ResolveBranchScope(c)
	if scopeErr != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
		return
	}

	var filter MaintenanceRequestFilter
	if err := c.ShouldBindQuery(&filter); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معاملات البحث غير صالحة"})
		return
	}

	var adminBranchID *uuid.UUID
	if !scope.IsGlobal {
		adminBranchID = scope.BranchID
	}

	isEmp, _ := c.Get("is_employee")
	if isEmp == true || !isMaintenanceManagerRole(scope.Role) {
		authEmpID, exists := c.Get("employee_id")
		aUUID, ok := authEmpID.(uuid.UUID)
		if !exists || !ok || aUUID == uuid.Nil {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: هوية الموظف غير صالحة"})
			return
		}
		filter.EmployeeID = &aUUID
	}

	reqs, total, err := h.service.GetAllRequests(c.Request.Context(), filter, adminBranchID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل جلب طلبات الصيانة"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"data":  reqs,
		"total": total,
	})
}
