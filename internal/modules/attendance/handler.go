package attendance

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"delivery-backend/pkg/middleware"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type AttendanceHandler struct {
	svc AttendanceService
}

func NewAttendanceHandler(svc AttendanceService) *AttendanceHandler {
	return &AttendanceHandler{svc: svc}
}

func resolveAttendanceBranchScope(c *gin.Context) (*middleware.BranchScope, bool) {
	scope, err := middleware.ResolveBranchScope(c)
	if err != nil || scope == nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح بالوصول إلى بيانات هذا الفرع"})
		return nil, false
	}
	return scope, true
}

func (h *AttendanceHandler) GetMyMonthAttendance(c *gin.Context) {
	var empID uuid.UUID
	isEmp, _ := c.Get("is_employee")
	role := strings.ToUpper(strings.TrimSpace(c.GetString("admin_role")))
	isDriverOrEmp := isEmp == true || role == "DRIVER" || role == "EMPLOYEE"

	if authEmpID, exists := c.Get("employee_id"); exists {
		if aUUID, ok := authEmpID.(uuid.UUID); ok && aUUID != uuid.Nil {
			empID = aUUID
		}
	}

	if !isDriverOrEmp {
		if qID := strings.TrimSpace(c.Query("employee_id")); qID != "" {
			parsed, err := uuid.Parse(qID)
			if err != nil || parsed == uuid.Nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الموظف غير صالح"})
				return
			}
			scope, ok := resolveAttendanceBranchScope(c)
			if !ok {
				return
			}
			targetBranchID, err := h.svc.GetEmployeeBranchID(c.Request.Context(), parsed)
			if err != nil {
				c.JSON(http.StatusNotFound, gin.H{"error": "الموظف غير موجود"})
				return
			}
			if !scope.AllowsBranch(targetBranchID) {
				c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح بالوصول إلى سجل حضور فرع آخر"})
				return
			}
			empID = parsed
		}
	}

	if empID == uuid.Nil {
		c.JSON(http.StatusOK, gin.H{"data": []AttendanceStatusDTO{}})
		return
	}

	month := c.DefaultQuery("month", time.Now().Format("2006-01"))
	list, err := h.svc.GetEmployeeMonthAttendance(c.Request.Context(), empID, month)
	if err != nil {
		if errors.Is(err, ErrInvalidDate) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في جلب سجل حضور الشهر"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"month": month, "data": list})
}

func (h *AttendanceHandler) GetMonthAttendance(c *gin.Context) {
	scope, ok := resolveAttendanceBranchScope(c)
	if !ok {
		return
	}
	riyadh := time.FixedZone("Asia/Riyadh", 3*60*60)
	month := c.DefaultQuery("month", time.Now().In(riyadh).Format("2006-01"))

	var branchID *uuid.UUID
	if !scope.IsGlobal || scope.BranchID != nil {
		branchID = scope.BranchID
	}

	list, err := h.svc.GetMonthAttendance(c.Request.Context(), month, branchID)
	if err != nil {
		if errors.Is(err, ErrInvalidDate) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في جلب سجل حضور الشهر"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"month": month,
		"data":  list,
	})
}

func (h *AttendanceHandler) GetAttendance(c *gin.Context) {
	scope, ok := resolveAttendanceBranchScope(c)
	if !ok {
		return
	}
	date := strings.TrimSpace(c.Query("date"))
	var branchID *uuid.UUID
	if !scope.IsGlobal || scope.BranchID != nil {
		branchID = scope.BranchID
	}

	attendance, err := h.svc.GetAttendance(c.Request.Context(), date, branchID)
	if err != nil {
		if errors.Is(err, ErrInvalidDate) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في جلب بيانات الحضور"})
		return
	}

	resolvedDate := date
	if resolvedDate == "" {
		resolvedDate, _ = normalizeDateYMD("")
	}

	c.JSON(http.StatusOK, gin.H{
		"date": resolvedDate,
		"data": attendance,
	})
}

func (h *AttendanceHandler) ToggleAttendance(c *gin.Context) {
	scope, ok := resolveAttendanceBranchScope(c)
	if !ok {
		return
	}

	employeeIDStr := c.Param("employee_id")
	employeeID, err := uuid.Parse(employeeIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الموظف غير صالح"})
		return
	}

	targetBranchID, err := h.svc.GetEmployeeBranchID(c.Request.Context(), employeeID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "الموظف غير موجود"})
		return
	}
	if !scope.AllowsBranch(targetBranchID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح بتعديل حضور موظف في فرع آخر"})
		return
	}

	var req ToggleAttendanceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}

	allowedStatuses := map[string]bool{
		"present":             true,
		"absent":              true,
		"excused":             true,
		"no_shift":            true,
		"sick_with_report":    true,
		"sick_without_report": true,
		"doc_issue":           true,
	}
	if !allowedStatuses[req.Status] {
		c.JSON(http.StatusBadRequest, gin.H{"error": "حالة الحضور غير صالحة"})
		return
	}

	result, err := h.svc.ToggleAttendance(c.Request.Context(), uuid.Nil, employeeID, req.Date, req.Status, req.Note)
	if err != nil {
		if errors.Is(err, ErrInvalidDate) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في تحديث الحضور"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": result})
}
