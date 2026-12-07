package work

import (
	"log"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"delivery-backend/pkg/middleware"
)

func (h *WorkHandler) GetLastKM(c *gin.Context) {
	empIDStr := c.Query("employee_id")
	empID, _ := uuid.Parse(empIDStr)
	role := strings.ToUpper(c.GetString("admin_role"))
	isEmp, _ := c.Get("is_employee")

	motorcycleNumber := strings.TrimSpace(c.Query("motorcycle_number"))
	if motorcycleNumber == "" {
		motorcycleNumber = strings.TrimSpace(c.Query("plate"))
	}

	if isEmp == true || !isSupervisorOrAdminRole(role) {
		authEmpID, exists := c.Get("employee_id")
		aUUID, ok := authEmpID.(uuid.UUID)
		if !exists || !ok || aUUID == uuid.Nil {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: هوية الموظف غير صالحة"})
			return
		}
		empID = aUUID
		if motorcycleNumber != "" {
			if vehBranchID, found := h.svc.GetVehicleBranchID(c.Request.Context(), motorcycleNumber); found && vehBranchID != nil && *vehBranchID != uuid.Nil {
				empBranchID := h.svc.GetEmployeeBranchID(c.Request.Context(), empID)
				if empBranchID != nil && *empBranchID != uuid.Nil && *empBranchID != *vehBranchID {
					c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: المركبة تابعة لفرع آخر"})
					return
				}
			}
		}
	} else {
		scope, scopeErr := middleware.ResolveBranchScope(c)
		if scopeErr != nil {
			c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
			return
		}
		if !scope.IsGlobal {
			if empID != uuid.Nil && !scope.AllowsBranch(h.svc.GetEmployeeBranchID(c.Request.Context(), empID)) {
				c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: الموظف تابع لفرع آخر"})
				return
			}
			if motorcycleNumber != "" {
				if vehBranchID, found := h.svc.GetVehicleBranchID(c.Request.Context(), motorcycleNumber); found && !scope.AllowsBranch(vehBranchID) {
					c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: المركبة تابعة لفرع آخر"})
					return
				}
			}
		}
	}

	resp, err := h.svc.GetLastSessionOrVehicleKM(c.Request.Context(), empID, motorcycleNumber)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"last_end_km":        0,
			"last_start_km":      0,
			"is_odometer_broken": false,
		})
		return
	}

	c.JSON(http.StatusOK, resp)
}

func (h *WorkHandler) ScanPlate(c *gin.Context) {
	var req struct {
		Image string `json:"image" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "يجب إرفاق الصورة"})
		return
	}

	res, err := h.svc.ScanPlateImage(c.Request.Context(), req.Image)
	if err != nil {
		log.Printf("[Work] ScanPlate error: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر قراءة لوحة المركبة"})
		return
	}

	c.JSON(http.StatusOK, res)
}

func (h *WorkHandler) PlateFeedback(c *gin.Context) {
	var req PlateFeedbackRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات التغذية الراجعة غير صالحة"})
		return
	}
	_ = h.svc.RecordPlateFeedback(c.Request.Context(), req)
	c.JSON(http.StatusOK, gin.H{"success": true})
}

func (h *WorkHandler) TodayCount(c *gin.Context) {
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
	} else {
		parsed, err := uuid.Parse(c.Query("employee_id"))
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
	}

	count, err := h.svc.CountTodaySessions(c.Request.Context(), empID)
	if err != nil {
		log.Printf("[Work] TodayCount error: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر تحميل عدد ورديات اليوم"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"count": count, "today_count": count})
}

func (h *WorkHandler) CheckOilChange(c *gin.Context) {
	empIDStr := c.Query("employee_id")
	empID, _ := uuid.Parse(empIDStr)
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
	} else if empID != uuid.Nil {
		scope, scopeErr := middleware.ResolveBranchScope(c)
		if scopeErr != nil {
			c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
			return
		}
		if !scope.IsGlobal && !scope.AllowsBranch(h.svc.GetEmployeeBranchID(c.Request.Context(), empID)) {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: الموظف تابع لفرع آخر"})
			return
		}
	}

	motorcycleNumber := c.Query("motorcycle_number")
	res, err := h.svc.CheckOilChange(c.Request.Context(), empID, motorcycleNumber)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, res)
}

func (h *WorkHandler) GetOilHistory(c *gin.Context) {
	empIDStr := c.Query("employee_id")
	empID, _ := uuid.Parse(empIDStr)
	role := strings.ToUpper(c.GetString("admin_role"))
	isEmp, _ := c.Get("is_employee")
	isDriverView := isEmp == true || !isSupervisorOrAdminRole(role)

	motorcycleNumber := strings.TrimSpace(c.Query("motorcycle_number"))
	if motorcycleNumber == "" {
		motorcycleNumber = strings.TrimSpace(c.Query("plate"))
	}

	if isDriverView {
		authEmpID, exists := c.Get("employee_id")
		aUUID, ok := authEmpID.(uuid.UUID)
		if !exists || !ok || aUUID == uuid.Nil {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: هوية الموظف غير صالحة"})
			return
		}
		empID = aUUID
		if motorcycleNumber != "" {
			if vehBranchID, found := h.svc.GetVehicleBranchID(c.Request.Context(), motorcycleNumber); found && vehBranchID != nil && *vehBranchID != uuid.Nil {
				empBranchID := h.svc.GetEmployeeBranchID(c.Request.Context(), empID)
				if empBranchID != nil && *empBranchID != uuid.Nil && *empBranchID != *vehBranchID {
					c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: المركبة تابعة لفرع آخر"})
					return
				}
			}
		}
	} else {
		scope, scopeErr := middleware.ResolveBranchScope(c)
		if scopeErr != nil {
			c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
			return
		}
		if !scope.IsGlobal {
			if empID != uuid.Nil && !scope.AllowsBranch(h.svc.GetEmployeeBranchID(c.Request.Context(), empID)) {
				c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: الموظف تابع لفرع آخر"})
				return
			}
			if motorcycleNumber != "" {
				if vehBranchID, found := h.svc.GetVehicleBranchID(c.Request.Context(), motorcycleNumber); found && !scope.AllowsBranch(vehBranchID) {
					c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: المركبة تابعة لفرع آخر"})
					return
				}
			}
		}
	}

	res, err := h.svc.GetOilChangeHistory(c.Request.Context(), empID, motorcycleNumber)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if isDriverView && res != nil {
		for i := range res.Events {
			if res.Events[i].IsOtherDriver {
				res.Events[i].DriverName = "مندوب آخر"
				res.Events[i].OrdersCount = 0
				res.Events[i].FuelCost = 0
				res.Events[i].Notes = ""
			}
		}
	}

	c.JSON(http.StatusOK, res)
}

