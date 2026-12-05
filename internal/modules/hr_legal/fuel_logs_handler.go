package hr_legal

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func (h *HRLegalHandler) CreateFuelLog(c *gin.Context) {
	var req CreateFuelLogRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}

	var branchID *uuid.UUID
	if empID, isEmp := isEmployeeCaller(c); isEmp {
		if empID == uuid.Nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "غير مصرح"})
			return
		}
		req.EmployeeID = &empID
		empBranch := h.svc.GetEmployeeBranchID(c.Request.Context(), empID)
		req.BranchID = empBranch
		branchID = empBranch
	} else {
		scope, ok := resolveHRBranchScope(c)
		if !ok {
			return
		}
		if req.EmployeeID != nil && *req.EmployeeID != uuid.Nil {
			if !h.verifyEmployeeBranchAccess(c, scope, *req.EmployeeID) {
				return
			}
		}
		if !scope.IsGlobal {
			req.BranchID = scope.BranchID
			branchID = scope.BranchID
		} else {
			branchID = scope.BranchID
		}
	}

	log, err := h.svc.CreateFuelLog(c.Request.Context(), req, branchID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, log)
}

func (h *HRLegalHandler) UpdateFuelLog(c *gin.Context) {
	scope, ok := resolveHRBranchScope(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف غير صالح"})
		return
	}
	existing, err := h.svc.GetFuelLogByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "سجل الوقود غير موجود"})
		return
	}
	if !scope.IsGlobal {
		targetBranch := existing.BranchID
		if targetBranch == nil && existing.EmployeeID != nil {
			targetBranch = h.svc.GetEmployeeBranchID(c.Request.Context(), *existing.EmployeeID)
		}
		if !scope.AllowsBranch(targetBranch) {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح بتعديل سجل وقود لفرع آخر"})
			return
		}
	}

	var req UpdateFuelLogRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}
	if req.EmployeeID != nil && *req.EmployeeID != uuid.Nil {
		if !h.verifyEmployeeBranchAccess(c, scope, *req.EmployeeID) {
			return
		}
	}

	log, err := h.svc.UpdateFuelLog(c.Request.Context(), id, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, log)
}

func (h *HRLegalHandler) DeleteFuelLog(c *gin.Context) {
	scope, ok := resolveHRBranchScope(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف غير صالح"})
		return
	}
	existing, err := h.svc.GetFuelLogByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "سجل الوقود غير موجود"})
		return
	}
	if !scope.IsGlobal {
		targetBranch := existing.BranchID
		if targetBranch == nil && existing.EmployeeID != nil {
			targetBranch = h.svc.GetEmployeeBranchID(c.Request.Context(), *existing.EmployeeID)
		}
		if !scope.AllowsBranch(targetBranch) {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح بحذف سجل وقود لفرع آخر"})
			return
		}
	}

	if err := h.svc.DeleteFuelLog(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "تم حذف سجل الوقود بنجاح"})
}

func (h *HRLegalHandler) GetAllFuelLogs(c *gin.Context) {
	var filter FuelLogFilter
	if err := c.ShouldBindQuery(&filter); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "فلاتر غير صالحة"})
		return
	}

	var branchID *uuid.UUID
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
		if !scope.IsGlobal || scope.BranchID != nil {
			branchID = scope.BranchID
		}
	}

	list, total, err := h.svc.GetAllFuelLogs(c.Request.Context(), filter, branchID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر جلب سجلات الوقود"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data":  list,
		"total": total,
		"page":  filter.Page,
		"limit": filter.GetEffectiveLimit(),
	})
}
