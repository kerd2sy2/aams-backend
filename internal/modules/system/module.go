package system

import (
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"delivery-backend/pkg/middleware"
)

type Module struct {
	DashboardService    DashboardService
	ReportService       ReportService
	AuditService        AuditService
	SettingService      SettingService
	NotificationService NotificationService
	ArchiveService      ArchiveService

	DashboardHandler    *DashboardHandler
	ReportHandler       *ReportHandler
	AuditHandler        *AuditHandler
	SettingHandler      *SettingHandler
	NotificationHandler *NotificationHandler
	ArchiveHandler      *ArchiveHandler
}

func NewModule(db *gorm.DB) *Module {
	repo := NewSystemRepository(db)

	dashSvc := NewDashboardService(repo)
	repSvc := NewReportService(repo)
	auditSvc := NewAuditService(repo)
	settingSvc := NewSettingService(repo)
	notifSvc := NewNotificationService(repo)
	archiveSvc := NewArchiveService(repo)

	return &Module{
		DashboardService:    dashSvc,
		ReportService:       repSvc,
		AuditService:        auditSvc,
		SettingService:      settingSvc,
		NotificationService: notifSvc,
		ArchiveService:      archiveSvc,

		DashboardHandler:    NewDashboardHandler(dashSvc),
		ReportHandler:       NewReportHandler(repSvc),
		AuditHandler:        NewAuditHandler(auditSvc),
		SettingHandler:      NewSettingHandler(settingSvc),
		NotificationHandler: NewNotificationHandler(notifSvc),
		ArchiveHandler:      NewArchiveHandler(archiveSvc),
	}
}

// RegisterPublicRoutes registers unauthenticated public system routes with bulkhead isolation
func (m *Module) RegisterPublicRoutes(r *gin.Engine) {
	pubGroup := r.Group("")
	pubGroup.Use(
		middleware.ModuleIsolationMiddleware("system"),
		middleware.ModuleTimeoutMiddleware(10*time.Second),
	)
	pubGroup.GET("/api/v1/settings/public", m.SettingHandler.GetPublicSettings)
}

// RegisterRoutes registers protected routes under the authenticated /api/v1 router group
func (m *Module) RegisterRoutes(rg *gin.RouterGroup) {
	// Analytics & Dashboard - Management and Supervisors
	rg.GET("/dashboard", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR", "ACCOUNTANT"), m.DashboardHandler.GetStats)

	// Reports - Viewing allowed for Management, Supervisors, and Field Employees/Drivers (restricted to own records)
	reports := rg.Group("/reports")
	{
		reports.GET("", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR", "ACCOUNTANT", "DRIVER", "EMPLOYEE", "DELEGATE"), m.ReportHandler.GetReports)
		reports.GET("/export", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR", "ACCOUNTANT"), m.ReportHandler.ExportReports)
		reports.GET("/daily", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR", "ACCOUNTANT"), m.ReportHandler.GetDailyReport)
		reports.GET("/daily/export", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR", "ACCOUNTANT"), m.ReportHandler.ExportDailyReport)
	}

	// Audit Logs - Executive roles, ADMIN (View), or audit_logs.view permission. Clear/Bulk allowed for ADMIN/OWNER/SUPER_ADMIN.
	auditLogs := rg.Group("/audit-logs")
	{
		auditLogs.GET("", middleware.RequireRolesOrPermission([]string{"SUPER_ADMIN", "ADMIN", "OWNER", "GENERAL_MANAGER"}, "audit_logs.view"), m.AuditHandler.GetLogs)
		auditLogs.DELETE("/clear", middleware.RequireRolesOrPermission([]string{"SUPER_ADMIN", "ADMIN", "OWNER", "GENERAL_MANAGER"}, "audit_logs.delete"), m.AuditHandler.ClearLogs)
		auditLogs.DELETE("/bulk", middleware.RequireRolesOrPermission([]string{"SUPER_ADMIN", "ADMIN", "OWNER", "GENERAL_MANAGER"}, "audit_logs.delete"), m.AuditHandler.BulkDeleteLogs)
		auditLogs.DELETE("/:id", middleware.RequireRolesOrPermission([]string{"SUPER_ADMIN", "ADMIN", "OWNER", "GENERAL_MANAGER"}, "audit_logs.delete"), m.AuditHandler.DeleteLog)
	}

	// Settings - Viewing allowed, Updating strictly Executive roles, ADMIN, or settings.manage permission
	rg.GET("/settings", m.SettingHandler.GetSettings)
	rg.PUT("/settings", middleware.RequireRolesOrPermission([]string{"SUPER_ADMIN", "ADMIN", "OWNER", "GENERAL_MANAGER"}, "settings.manage"), m.SettingHandler.UpdateSettings)

	// Notifications - Personal
	rg.GET("/notifications", m.NotificationHandler.GetMyNotifications)
	rg.GET("/notifications/preferences", m.NotificationHandler.GetPreferences)
	rg.PUT("/notifications/preferences", m.NotificationHandler.UpdatePreferences)
	rg.PUT("/notifications/read-all", m.NotificationHandler.MarkAllAsRead)
	rg.PUT("/notifications/:id/read", m.NotificationHandler.MarkAsRead)
	rg.DELETE("/notifications/clear-all", m.NotificationHandler.ClearAll)

	// Broadcast & Survey Notifications - Sending/deleting restricted to Management/Supervisors
	rg.POST("/notifications/broadcast", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR"), m.NotificationHandler.SendBroadcast)
	rg.GET("/notifications/broadcasts", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR"), m.NotificationHandler.GetBroadcasts)
	rg.DELETE("/notifications/broadcasts/:id", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR"), m.NotificationHandler.DeleteBroadcast)
	rg.GET("/notifications/broadcasts/:id/votes", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR"), m.NotificationHandler.GetBroadcastVotes)
	rg.GET("/notifications/employee/broadcasts", m.NotificationHandler.GetEmployeeBroadcasts)
	rg.GET("/notifications/employee/unread", m.NotificationHandler.GetEmployeeUnreadBroadcasts)
	rg.POST("/notifications/employee/read/:id", m.NotificationHandler.MarkEmployeeBroadcastRead)
	rg.POST("/notifications/employee/read-all", m.NotificationHandler.MarkAllEmployeeBroadcastsRead)
	rg.POST("/notifications/employee/vote/:id", m.NotificationHandler.SubmitVote)
	rg.POST("/employees/me/push-token", m.NotificationHandler.SaveEmployeePushToken)

	// Archive & Trash - Respects explicit archive.view / archive.restore / archive.delete / archive.manage permissions
	archive := rg.Group("/archive")
	{
		archive.GET("", middleware.RequireRolesOrPermission([]string{"SUPER_ADMIN", "ADMIN", "OWNER", "GENERAL_MANAGER"}, "archive.view", "archive.manage"), m.ArchiveHandler.GetArchived)
		archive.POST("/restore", middleware.RequireRolesOrPermission([]string{"SUPER_ADMIN", "ADMIN", "OWNER", "GENERAL_MANAGER"}, "archive.restore", "archive.manage"), m.ArchiveHandler.Restore)
		archive.DELETE("/permanent", middleware.RequireRolesOrPermission([]string{"SUPER_ADMIN", "ADMIN", "OWNER", "GENERAL_MANAGER"}, "archive.delete", "archive.manage"), m.ArchiveHandler.PermanentDelete)
		archive.POST("/restore-bulk", middleware.RequireRolesOrPermission([]string{"SUPER_ADMIN", "ADMIN", "OWNER", "GENERAL_MANAGER"}, "archive.restore", "archive.manage"), m.ArchiveHandler.BulkRestore)
		archive.DELETE("/permanent-bulk", middleware.RequireRolesOrPermission([]string{"SUPER_ADMIN", "ADMIN", "OWNER", "GENERAL_MANAGER"}, "archive.delete", "archive.manage"), m.ArchiveHandler.BulkPermanentDelete)
	}
}
