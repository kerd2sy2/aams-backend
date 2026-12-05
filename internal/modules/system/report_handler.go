package system

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type ReportHandler struct {
	svc ReportService
}

func NewReportHandler(svc ReportService) *ReportHandler {
	return &ReportHandler{svc: svc}
}

func (h *ReportHandler) GetReports(c *gin.Context) {
	var filter ReportFilter
	if err := c.ShouldBindQuery(&filter); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "فلاتر غير صالحة"})
		return
	}

	if filter.StartDate != "" {
		if _, err := time.Parse("2006-01-02", filter.StartDate); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "صيغة تاريخ البداية غير صالحة"})
			return
		}
	}
	if filter.EndDate != "" {
		if _, err := time.Parse("2006-01-02", filter.EndDate); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "صيغة تاريخ النهاية غير صالحة"})
			return
		}
	}
	if filter.EmployeeID != "" {
		if _, err := uuid.Parse(filter.EmployeeID); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الموظف غير صالح"})
			return
		}
	}
	if filter.Page <= 0 {
		filter.Page = 1
	}

	// Strict IDOR Prevention & Field Ownership Enforcement:
	// If caller is a field employee/driver/delegate (and NOT a supervisor/admin), bind filter to their verified identity
	isEmp, _ := c.Get("is_employee")
	role := strings.ToUpper(strings.TrimSpace(c.GetString("admin_role")))
	isSupervisorOrAdmin := role == "SUPERVISOR" || role == "ADMIN" || role == "SUPER_ADMIN" ||
		role == "OWNER" || role == "GENERAL_MANAGER" || role == "OPERATIONS_MANAGER" || role == "ACCOUNTANT"

	maxLimit := 200
	if isSupervisorOrAdmin {
		maxLimit = 5000
	}
	if filter.Limit <= 0 {
		filter.Limit = 50
	} else if filter.Limit > maxLimit {
		filter.Limit = maxLimit
	}
	if !isSupervisorOrAdmin && (isEmp == true || role == "DRIVER" || role == "EMPLOYEE" || role == "DELEGATE") {
		if authEmpID, exists := c.Get("employee_id"); exists {
			if aUUID, ok := authEmpID.(uuid.UUID); ok && aUUID != uuid.Nil {
				filter.EmployeeID = aUUID.String()
				filter.BranchID = nil // Avoid branch filter restricting employee's records
			}
		} else {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح"})
			return
		}
	} else {
		_, branchID, err := resolveSystemBranchScope(c)
		if err != nil {
			c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
			return
		}
		filter.BranchID = branchID
	}

	reports, total, err := h.svc.GetReports(c.Request.Context(), filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل جلب التقارير"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"data":  reports,
		"total": total,
		"page":  filter.Page,
		"limit": filter.Limit,
	})
}

func (h *ReportHandler) ExportReports(c *gin.Context) {
	_, branchID, err := resolveSystemBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	var filter ReportFilter
	_ = c.ShouldBindQuery(&filter)
	if filter.StartDate != "" {
		if _, err := time.Parse("2006-01-02", filter.StartDate); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "صيغة تاريخ البداية غير صالحة"})
			return
		}
	}
	if filter.EndDate != "" {
		if _, err := time.Parse("2006-01-02", filter.EndDate); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "صيغة تاريخ النهاية غير صالحة"})
			return
		}
	}
	if filter.EmployeeID != "" {
		if _, err := uuid.Parse(filter.EmployeeID); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الموظف غير صالح"})
			return
		}
	}
	filter.BranchID = branchID

	csvData, err := h.svc.ExportReports(c.Request.Context(), filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل تصدير التقارير"})
		return
	}

	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=work_reports_%s.csv", time.Now().Format("2006-01-02")))
	c.Data(http.StatusOK, "text/csv; charset=utf-8", csvData)
}

func (h *ReportHandler) GetDailyReport(c *gin.Context) {
	_, branchID, err := resolveSystemBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	dateStr := c.Query("date")
	if dateStr != "" {
		if _, err := time.Parse("2006-01-02", dateStr); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "صيغة التاريخ غير صالحة"})
			return
		}
	}

	rep, err := h.svc.GetDailyReport(c.Request.Context(), dateStr, branchID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل جلب التقرير اليومي"})
		return
	}

	c.JSON(http.StatusOK, rep)
}

func (h *ReportHandler) ExportDailyReport(c *gin.Context) {
	_, branchID, err := resolveSystemBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	dateStr := c.Query("date")
	if dateStr == "" {
		dateStr = time.Now().Format("2006-01-02")
	} else if _, err := time.Parse("2006-01-02", dateStr); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "صيغة التاريخ غير صالحة"})
		return
	}

	xlsxData, err := h.svc.ExportDailyReport(c.Request.Context(), dateStr, branchID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل تصدير التقرير اليومي"})
		return
	}

	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=\"daily_report_%s.xlsx\"", dateStr))
	c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", xlsxData)
}
