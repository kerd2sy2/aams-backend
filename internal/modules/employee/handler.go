package employee

import (
	"mime/multipart"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"delivery-backend/pkg/middleware"
)

func isExecutiveScopeRole(role string) bool {
	r := strings.ToUpper(strings.TrimSpace(role))
	return r == "SUPER_ADMIN" || r == "OWNER" || r == "GENERAL_MANAGER"
}

func hasNonEmptyPermissions(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	return trimmed != "" && trimmed != "[]" && trimmed != "null"
}

func isAllowedDriverJobRole(role string) bool {
	r := strings.ToUpper(strings.TrimSpace(role))
	return r == "" || r == "DRIVER" || r == "EMPLOYEE"
}

type StorageProvider interface {
	SaveImage(file *multipart.FileHeader, category string) (string, error)
	SaveBase64Image(base64Str string, category string) (string, error)
}

type EmployeeHandler struct {
	svc     EmployeeService
	storage StorageProvider
}

func NewEmployeeHandler(svc EmployeeService, storage StorageProvider) *EmployeeHandler {
	return &EmployeeHandler{
		svc:     svc,
		storage: storage,
	}
}

func (h *EmployeeHandler) Create(c *gin.Context) {
	var req CreateEmployeeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}

	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	if !isExecutiveScopeRole(scope.Role) {
		if req.RoleID != nil || strings.TrimSpace(req.RoleName) != "" ||
			hasNonEmptyPermissions(string(req.Permissions)) || !isAllowedDriverJobRole(req.JobRole) {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح بتعيين الأدوار أو الصلاحيات الإدارية"})
			return
		}
	}

	if !scope.IsGlobal {
		req.BranchID = scope.BranchID
	} else if req.BranchID == nil && scope.BranchID != nil {
		req.BranchID = scope.BranchID
	}

	emp, err := h.svc.Create(c.Request.Context(), req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"message": "تم إنشاء الموظف بنجاح",
		"data":    emp,
	})
}

func (h *EmployeeHandler) GetAll(c *gin.Context) {
	var filter EmployeeFilter
	if err := c.ShouldBindQuery(&filter); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معاملات البحث غير صالحة"})
		return
	}

	if filter.BranchIDStr != "" {
		if parsed, err := uuid.Parse(strings.TrimSpace(filter.BranchIDStr)); err == nil && parsed != uuid.Nil {
			filter.BranchID = &parsed
		}
	}

	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	if !scope.IsGlobal {
		filter.BranchID = scope.BranchID
	} else {
		if filter.BranchID == nil {
			if headerBid := c.GetHeader("X-Branch-ID"); headerBid != "" {
				if parsedBid, err := uuid.Parse(headerBid); err == nil && parsedBid != uuid.Nil {
					filter.BranchID = &parsedBid
				}
			}
		}
		if filter.BranchID == nil && scope.BranchID != nil {
			filter.BranchID = scope.BranchID
		}
	}

	emps, total, err := h.svc.FindAll(c.Request.Context(), filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في جلب بيانات الموظفين"})
		return
	}

	limit := filter.Limit
	if limit <= 0 {
		limit = 10
	} else if limit > 200 {
		limit = 200
	}
	totalPages := int((total + int64(limit) - 1) / int64(limit))

	c.JSON(http.StatusOK, PaginatedEmployeeResponse{
		Data:       emps,
		Total:      total,
		Page:       filter.Page,
		Limit:      limit,
		TotalPages: totalPages,
	})
}

func (h *EmployeeHandler) Search(c *gin.Context) {
	q := c.Query("q")
	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	var branchFilter *uuid.UUID
	if !scope.IsGlobal {
		branchFilter = scope.BranchID
	} else if scope.BranchID != nil && c.Query("all_branches") != "true" {
		branchFilter = scope.BranchID
	}

	emps, err := h.svc.Search(c.Request.Context(), q, branchFilter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في البحث عن الموظفين"})
		return
	}

	c.JSON(http.StatusOK, emps)
}

func (h *EmployeeHandler) GetWorking(c *gin.Context) {
	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	var branchFilter *uuid.UUID
	if !scope.IsGlobal || scope.BranchID != nil {
		branchFilter = scope.BranchID
	}

	emps, err := h.svc.GetWorkingEmployees(c.Request.Context(), branchFilter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في جلب الموظفين النشطين"})
		return
	}

	c.JSON(http.StatusOK, emps)
}

func (h *EmployeeHandler) GetByID(c *gin.Context) {
	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الموظف غير صالح"})
		return
	}

	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	if isEmp, _ := c.Get("is_employee"); isEmp == true {
		if authEmpID, exists := c.Get("employee_id"); exists {
			if aUUID, ok := authEmpID.(uuid.UUID); ok && aUUID != id {
				c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: لا يمكنك عرض بيانات موظف آخر"})
				return
			}
		}
	}

	emp, err := h.svc.FindByID(c.Request.Context(), id)
	if err != nil || emp == nil || !scope.AllowsBranch(emp.BranchID) {
		c.JSON(http.StatusNotFound, gin.H{"error": "الموظف غير موجود"})
		return
	}

	c.JSON(http.StatusOK, emp)
}

func (h *EmployeeHandler) Update(c *gin.Context) {
	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الموظف غير صالح"})
		return
	}

	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	existingEmp, err := h.svc.FindByID(c.Request.Context(), id)
	if err != nil || existingEmp == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "الموظف غير موجود"})
		return
	}
	if !scope.AllowsBranch(existingEmp.BranchID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "لا تملك صلاحية تعديل موظف في فرع آخر"})
		return
	}

	var req UpdateEmployeeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}

	// Block privilege/role/permission mass-assignment by non-executive callers
	if !isExecutiveScopeRole(scope.Role) {
		clearRoleChanged := req.ClearRole && existingEmp.RoleID != nil
		roleIDChanged := req.RoleID != nil && (existingEmp.RoleID == nil || *req.RoleID != *existingEmp.RoleID)
		roleNameChanged := strings.TrimSpace(req.RoleName) != "" && !strings.EqualFold(strings.TrimSpace(req.RoleName), strings.TrimSpace(existingEmp.RoleName))
		jobRoleChanged := strings.TrimSpace(req.JobRole) != "" && !strings.EqualFold(strings.TrimSpace(req.JobRole), strings.TrimSpace(existingEmp.JobRole)) && !isAllowedDriverJobRole(req.JobRole)
		permsChanged := hasNonEmptyPermissions(string(req.Permissions)) && strings.TrimSpace(string(req.Permissions)) != strings.TrimSpace(existingEmp.Permissions)
		if clearRoleChanged || roleIDChanged || roleNameChanged || jobRoleChanged || permsChanged {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح بتعديل الأدوار أو الصلاحيات"})
			return
		}
	}

	if !scope.IsGlobal {
		if req.ClearBranch && existingEmp.BranchID != nil {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح بإزالة فرع الموظف"})
			return
		}
		if req.BranchID != nil && !scope.AllowsBranch(req.BranchID) {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح بنقل الموظف إلى فرع آخر"})
			return
		}
	}

	emp, err := h.svc.Update(c.Request.Context(), id, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "تم تحديث بيانات الموظف بنجاح",
		"data":    emp,
	})
}

func (h *EmployeeHandler) Delete(c *gin.Context) {
	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الموظف غير صالح"})
		return
	}

	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	existingEmp, err := h.svc.FindByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "الموظف غير موجود"})
		return
	}
	if !scope.AllowsBranch(existingEmp.BranchID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "لا تملك صلاحية تعديل موظف في فرع آخر"})
		return
	}

	if err := h.svc.Delete(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر حذف الموظف"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "تم حذف الموظف بنجاح"})
}
