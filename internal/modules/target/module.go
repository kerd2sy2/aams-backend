package target

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"delivery-backend/pkg/middleware"
)

type Module struct {
	TargetService      TargetService
	ExcelImportService ExcelImportService
	Handler            *TargetHandler
	db                 *gorm.DB
}

func NewModule(db *gorm.DB) *Module {
	repo := NewTargetRepository(db)
	targetSvc := NewTargetService(repo)
	excelSvc := NewExcelImportService(repo)
	handler := NewTargetHandler(targetSvc, excelSvc)

	return &Module{
		TargetService:      targetSvc,
		ExcelImportService: excelSvc,
		Handler:            handler,
		db:                 db,
	}
}

func (m *Module) RegisterRoutes(rg *gin.RouterGroup) {
	// 10. Identifier Target & Excel Import System
	targetRoutes := rg.Group("/target")
	targetRoutes.Use(middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR", "ACCOUNTANT", "OWNER", "GENERAL_MANAGER"))
	{
		// Read & Dashboard access for Management, Supervisors, and Accountants only
		targetRoutes.GET("/dashboard", m.Handler.GetDashboardSummary)
		targetRoutes.GET("/identifiers", m.Handler.ListIdentifiers)
		targetRoutes.GET("/identifiers/monthly-target", m.Handler.GetIdentifiersMonthlyTarget(m.db))
		targetRoutes.GET("/identifiers/history", m.Handler.GetIdentifierHistory(m.db))
		targetRoutes.GET("/identifiers/:id", m.Handler.GetIdentifierDetails)
		targetRoutes.GET("/drivers", m.Handler.ListDrivers)
		targetRoutes.GET("/alerts", m.Handler.ListAlerts)
		targetRoutes.PATCH("/alerts/resolve-all", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR"), m.Handler.ResolveAllAlerts)
		targetRoutes.PATCH("/alerts/:id/resolve", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR"), m.Handler.ResolveAlert)
		targetRoutes.GET("/settings", m.Handler.GetTargetSettings)
		targetRoutes.GET("/batches", m.Handler.ListImportBatches)

		// Supervisor & Admin identifier creation / update / employee linking
		supervisorTarget := targetRoutes.Group("")
		supervisorTarget.Use(middleware.RequireRoles("ADMIN", "SUPER_ADMIN", "SUPERVISOR"))
		{
			supervisorTarget.POST("/identifiers", m.Handler.CreateIdentifier)
			supervisorTarget.PUT("/identifiers/:id", m.Handler.UpdateIdentifier)
			supervisorTarget.PATCH("/identifiers/:id/link-employee", m.Handler.LinkIdentifierEmployee)
		}

		// Admin-only management routes
		adminTarget := targetRoutes.Group("")
		adminTarget.Use(middleware.RequireRoles("ADMIN", "SUPER_ADMIN"))
		{
			adminTarget.POST("/import/preview", m.Handler.PreviewExcelImport)
			adminTarget.POST("/import/confirm", m.Handler.ConfirmExcelImport)
			adminTarget.DELETE("/batches/:id", m.Handler.DeleteImportBatch)
			adminTarget.DELETE("/batches/date/:orderDate", m.Handler.DeleteSheetByDate)
			adminTarget.PATCH("/identifiers/:id/block", m.Handler.BlockIdentifier)
			adminTarget.DELETE("/identifiers", m.Handler.DeleteAllIdentifiers)
			adminTarget.DELETE("/identifiers/wipe-all", m.Handler.DeleteAllIdentifiers)
			adminTarget.DELETE("/identifiers/:id", m.Handler.DeleteIdentifier)
			adminTarget.PUT("/settings", m.Handler.UpdateTargetSettings)
		}
	}

	// Alias for /api/v1/admin/target/import
	adminImport := rg.Group("/admin/target/import")
	adminImport.Use(middleware.RequireRoles("ADMIN", "SUPER_ADMIN"))
	{
		adminImport.POST("/preview", m.Handler.PreviewExcelImport)
		adminImport.POST("/confirm", m.Handler.ConfirmExcelImport)
		adminImport.GET("/batches", m.Handler.ListImportBatches)
		adminImport.DELETE("/batches/:id", m.Handler.DeleteImportBatch)
		adminImport.DELETE("/batches/date/:orderDate", m.Handler.DeleteSheetByDate)
	}
}
