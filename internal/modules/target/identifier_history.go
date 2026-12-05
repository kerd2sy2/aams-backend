package target

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"delivery-backend/pkg/middleware"
)

type IdentifierAssignmentItem struct {
	ID             string     `json:"id"`
	IdentifierCode string     `json:"identifier_code"`
	AppName        string     `json:"app_name"`
	EmployeeID     string     `json:"employee_id"`
	EmployeeName   string     `json:"employee_name"`
	StartedAt      time.Time  `json:"started_at"`
	EndedAt        *time.Time `json:"ended_at,omitempty"`
	AssignedBy     string     `json:"assigned_by,omitempty"`
	Notes          string     `json:"notes,omitempty"`
}

type IdentifierSessionLogItem struct {
	ID           string     `json:"id"`
	EmployeeID   string     `json:"employee_id"`
	EmployeeName string     `json:"employee_name"`
	StartTime    time.Time  `json:"start_time"`
	EndTime      *time.Time `json:"end_time,omitempty"`
	OrdersCount  int        `json:"orders_count"`
	Status       string     `json:"status"`
}

// GetIdentifierHistory returns the full timestamped custody handover log + shifts for an identifier.
func (h *TargetHandler) GetIdentifierHistory(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		scope, scopeErr := middleware.ResolveBranchScope(c)
		if scopeErr != nil {
			c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
			return
		}

		code := strings.TrimSpace(c.Query("code"))
		if code == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "رقم المعرف مطلوب"})
			return
		}
		app := strings.TrimSpace(c.Query("app"))

		var assignments []IdentifierAssignmentItem
		q := db.WithContext(c.Request.Context()).
			Table("identifier_assignments ia").
			Select("ia.id, ia.identifier_code, ia.app_name, ia.employee_id, ia.employee_name, ia.started_at, ia.ended_at, ia.assigned_by, ia.notes").
			Where("ia.identifier_code = ?", code)
		if !scope.IsGlobal && scope.BranchID != nil {
			q = q.Joins("JOIN employees e ON e.id::text = ia.employee_id").Where("e.branch_id = ?", *scope.BranchID)
		}
		if app != "" {
			q = q.Where("LOWER(ia.app_name) = LOWER(?)", app)
		}
		_ = q.Order("ia.started_at DESC").Limit(50).Scan(&assignments).Error

		var sessions []IdentifierSessionLogItem
		sq := db.WithContext(c.Request.Context()).
			Table("work_sessions ws").
			Select("ws.id, ws.employee_id, COALESCE(e.name, '') AS employee_name, ws.start_time, ws.end_time, ws.orders_count, ws.status").
			Joins("LEFT JOIN employees e ON e.id = ws.employee_id").
			Where("ws.deleted_at IS NULL AND ws.application_id = ?", code)
		if !scope.IsGlobal && scope.BranchID != nil {
			sq = sq.Where("e.branch_id = ?", *scope.BranchID)
		}
		_ = sq.Order("ws.start_time DESC").
			Limit(30).
			Scan(&sessions).Error

		if assignments == nil {
			assignments = []IdentifierAssignmentItem{}
		}
		if sessions == nil {
			sessions = []IdentifierSessionLogItem{}
		}

		c.JSON(http.StatusOK, gin.H{
			"code":        code,
			"app_name":    app,
			"assignments": assignments,
			"sessions":    sessions,
		})
	}
}
