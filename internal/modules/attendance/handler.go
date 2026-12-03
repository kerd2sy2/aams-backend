package attendance

import (
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type AttendanceHandler struct {
	svc AttendanceService
}

func NewAttendanceHandler(svc AttendanceService) *AttendanceHandler {
	return &AttendanceHandler{svc: svc}
}

func attendanceBranchID(c *gin.Context) *uuid.UUID {
	if bid, exists := c.Get("branch_id"); exists && bid != nil {
		if val, ok := bid.(*uuid.UUID); ok && val != nil {
			return val
		}
		if val, ok := bid.(uuid.UUID); ok && val != uuid.Nil {
			return &val
		}
	}
	if s := c.Query("branch_id"); s != "" {
		if id, err := uuid.Parse(s); err == nil {
			return &id
		}
	}
	return nil
}

func (h *AttendanceHandler) GetMyMonthAttendance(c *gin.Context) {
	var empID uuid.UUID
	if isEmp, _ := c.Get("is_employee"); isEmp == true {
		if authEmpID, exists := c.Get("employee_id"); exists {
			if aUUID, ok := authEmpID.(uuid.UUID); ok && aUUID != uuid.Nil {
				empID = aUUID
			}
		}
	}
	if empID == uuid.Nil {
		if qID := c.Query("employee_id"); qID != "" {
			if parsed, err := uuid.Parse(qID); err == nil {
				empID = parsed
			}
		}
	}
	if empID == uuid.Nil {
		c.JSON(http.StatusOK, gin.H{"data": []AttendanceStatusDTO{}})
		return
	}
	month := c.DefaultQuery("month", time.Now().Format("2006-01"))
	list, err := h.svc.GetEmployeeMonthAttendance(c.Request.Context(), empID, month)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"month": month, "data": list})
}

func (h *AttendanceHandler) GetMonthAttendance(c *gin.Context) {
	riyadh := time.FixedZone("Asia/Riyadh", 3*60*60)
	month := c.DefaultQuery("month", time.Now().In(riyadh).Format("2006-01"))
	branchID := attendanceBranchID(c)

	list, err := h.svc.GetMonthAttendance(c.Request.Context(), month, branchID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": fmt.Sprintf("فشل في جلب سجل حضور الشهر: %v", err)})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"month": month,
		"data":  list,
	})
}

func (h *AttendanceHandler) GetAttendance(c *gin.Context) {
	date := c.DefaultQuery("date", time.Now().Format("2006-01-02"))
	branchID := attendanceBranchID(c)

	attendance, err := h.svc.GetAttendance(c.Request.Context(), date, branchID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": fmt.Sprintf("فشل في جلب بيانات الحضور: %v", err)})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"date": date,
		"data": attendance,
	})
}

func (h *AttendanceHandler) ToggleAttendance(c *gin.Context) {
	employeeIDStr := c.Param("employee_id")
	employeeID, err := uuid.Parse(employeeIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الموظف غير صالح"})
		return
	}

	var req ToggleAttendanceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("بيانات غير صالحة: %v", err)})
		return
	}

	allowedStatuses := map[string]bool{
		"present":             true,
		"absent":              true,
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
		c.JSON(http.StatusInternalServerError, gin.H{"error": fmt.Sprintf("فشل في تحديث الحضور: %v", err)})
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": result})
}
