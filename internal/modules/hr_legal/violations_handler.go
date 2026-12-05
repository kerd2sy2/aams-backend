package hr_legal

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func (h *HRLegalHandler) CreateViolation(c *gin.Context) {
	scope, ok := resolveHRBranchScope(c)
	if !ok {
		return
	}
	var req CreateTrafficViolationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}

	if req.EmployeeID != nil && *req.EmployeeID != uuid.Nil {
		if !h.verifyEmployeeBranchAccess(c, scope, *req.EmployeeID) {
			return
		}
	}
	if !scope.IsGlobal {
		req.BranchID = scope.BranchID
	} else if req.BranchID == nil && scope.BranchID != nil {
		req.BranchID = scope.BranchID
	}

	v, err := h.svc.CreateViolation(c.Request.Context(), req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, v)
}

func (h *HRLegalHandler) UpdateViolation(c *gin.Context) {
	scope, ok := resolveHRBranchScope(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف غير صالح"})
		return
	}
	existing, err := h.svc.GetViolationByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "المخالفة غير موجودة"})
		return
	}
	if !scope.IsGlobal {
		targetBranch := existing.BranchID
		if targetBranch == nil && existing.EmployeeID != nil {
			targetBranch = h.svc.GetEmployeeBranchID(c.Request.Context(), *existing.EmployeeID)
		}
		if !scope.AllowsBranch(targetBranch) {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح بتعديل مخالفة فرع آخر"})
			return
		}
	}

	var req UpdateTrafficViolationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}
	if req.EmployeeID != nil && *req.EmployeeID != uuid.Nil {
		if !h.verifyEmployeeBranchAccess(c, scope, *req.EmployeeID) {
			return
		}
	}

	v, err := h.svc.UpdateViolation(c.Request.Context(), id, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, v)
}

func (h *HRLegalHandler) DeleteViolation(c *gin.Context) {
	scope, ok := resolveHRBranchScope(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف غير صالح"})
		return
	}
	existing, err := h.svc.GetViolationByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "المخالفة غير موجودة"})
		return
	}
	if !scope.IsGlobal {
		targetBranch := existing.BranchID
		if targetBranch == nil && existing.EmployeeID != nil {
			targetBranch = h.svc.GetEmployeeBranchID(c.Request.Context(), *existing.EmployeeID)
		}
		if !scope.AllowsBranch(targetBranch) {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح بحذف مخالفة فرع آخر"})
			return
		}
	}

	if err := h.svc.DeleteViolation(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "تم حذف المخالفة بنجاح"})
}

func (h *HRLegalHandler) GetAllViolations(c *gin.Context) {
	var filter TrafficViolationFilter
	if err := c.ShouldBindQuery(&filter); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "فلاتر غير صالحة"})
		return
	}

	var adminBranchID *uuid.UUID
	if empID, isEmp := isEmployeeCaller(c); isEmp {
		if empID == uuid.Nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "غير مصرح"})
			return
		}
		filter.EmployeeID = &empID
		filter.BranchID = nil
	} else {
		scope, ok := resolveHRBranchScope(c)
		if !ok {
			return
		}
		if empStr := c.Query("employee_id"); empStr != "" {
			if parsed, err := uuid.Parse(empStr); err == nil {
				filter.EmployeeID = &parsed
			}
		}
		if scope.IsGlobal {
			if branchStr := c.Query("branch_id"); branchStr != "" {
				if parsed, err := uuid.Parse(branchStr); err == nil {
					filter.BranchID = &parsed
				}
			}
			adminBranchID = scope.BranchID
		} else {
			adminBranchID = scope.BranchID
			filter.BranchID = scope.BranchID
		}
	}

	list, total, totalAmount, deductedAmount, err := h.svc.GetAllViolations(c.Request.Context(), filter, adminBranchID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر جلب المخالفات"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data":            list,
		"total":           total,
		"total_amount":    totalAmount,
		"deducted_amount": deductedAmount,
		"total_count":     total,
		"page":            filter.Page,
		"limit":           filter.GetEffectiveLimit(),
	})
}
