package hr_legal

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func (h *HRLegalHandler) CreateLeaveRequest(c *gin.Context) {
	var req CreateLeaveRequestRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}

	if empID, isEmp := isEmployeeCaller(c); isEmp {
		if empID == uuid.Nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "غير مصرح"})
			return
		}
		req.EmployeeID = empID
	} else {
		scope, ok := resolveHRBranchScope(c)
		if !ok {
			return
		}
		if !h.verifyEmployeeBranchAccess(c, scope, req.EmployeeID) {
			return
		}
	}

	leave, err := h.svc.CreateLeaveRequest(c.Request.Context(), req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, leave)
}

func (h *HRLegalHandler) UpdateLeaveRequestStatus(c *gin.Context) {
	scope, ok := resolveHRBranchScope(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف غير صالح"})
		return
	}
	existing, err := h.svc.GetLeaveRequestByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "طلب الإجازة غير موجود"})
		return
	}
	if !h.verifyEmployeeBranchAccess(c, scope, existing.EmployeeID) {
		return
	}

	var req UpdateLeaveRequestStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}

	if req.ApprovedByName == "" {
		req.ApprovedByName = c.GetString("admin_name")
	}

	leave, err := h.svc.UpdateLeaveRequestStatus(c.Request.Context(), id, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, leave)
}

func (h *HRLegalHandler) ApproveLeaveRequest(c *gin.Context) {
	scope, ok := resolveHRBranchScope(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف غير صالح"})
		return
	}
	existing, err := h.svc.GetLeaveRequestByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "طلب الإجازة غير موجود"})
		return
	}
	if !h.verifyEmployeeBranchAccess(c, scope, existing.EmployeeID) {
		return
	}

	adminName := c.GetString("admin_name")
	leave, err := h.svc.UpdateLeaveRequestStatus(c.Request.Context(), id, UpdateLeaveRequestStatusRequest{
		Status:         "APPROVED",
		ApprovedByName: adminName,
	})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, leave)
}

func (h *HRLegalHandler) RejectLeaveRequest(c *gin.Context) {
	scope, ok := resolveHRBranchScope(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف غير صالح"})
		return
	}
	existing, err := h.svc.GetLeaveRequestByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "طلب الإجازة غير موجود"})
		return
	}
	if !h.verifyEmployeeBranchAccess(c, scope, existing.EmployeeID) {
		return
	}

	adminName := c.GetString("admin_name")
	leave, err := h.svc.UpdateLeaveRequestStatus(c.Request.Context(), id, UpdateLeaveRequestStatusRequest{
		Status:         "REJECTED",
		ApprovedByName: adminName,
	})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, leave)
}

func (h *HRLegalHandler) DeleteLeaveRequest(c *gin.Context) {
	scope, ok := resolveHRBranchScope(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف غير صالح"})
		return
	}
	existing, err := h.svc.GetLeaveRequestByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "طلب الإجازة غير موجود"})
		return
	}
	if !h.verifyEmployeeBranchAccess(c, scope, existing.EmployeeID) {
		return
	}

	if err := h.svc.DeleteLeaveRequest(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "تم حذف طلب الإجازة بنجاح"})
}

func (h *HRLegalHandler) GetAllLeaveRequests(c *gin.Context) {
	var filter LeaveRequestFilter
	if err := c.ShouldBindQuery(&filter); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "فلاتر غير صالحة"})
		return
	}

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
			filter.BranchID = scope.BranchID
		}
	}

	list, total, err := h.svc.GetAllLeaveRequests(c.Request.Context(), filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر جلب طلبات الإجازة"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data":  list,
		"total": total,
		"page":  filter.Page,
		"limit": filter.GetEffectiveLimit(),
	})
}

func (h *HRLegalHandler) GetPendingLeaveCount(c *gin.Context) {
	scope, ok := resolveHRBranchScope(c)
	if !ok {
		return
	}
	var branchID *uuid.UUID
	if !scope.IsGlobal || scope.BranchID != nil {
		branchID = scope.BranchID
	}
	count, err := h.svc.GetPendingLeaveCount(c.Request.Context(), branchID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر جلب عدد الإجازات المعلقة"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"pending_count": count})
}
