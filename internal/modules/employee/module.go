package employee

import (
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	sharedRepo "delivery-backend/internal/repository"
	"delivery-backend/pkg/middleware"
)

type Module struct {
	Service EmployeeService
	Handler *EmployeeHandler
	Repo    EmployeeRepository
}

func NewModule(db *gorm.DB, storage StorageProvider) *Module {
	repo := NewEmployeeRepository(db)
	adminRepo := sharedRepo.NewAdminRepository(db)
	svc := NewEmployeeService(repo, adminRepo)
	handler := NewEmployeeHandler(svc, storage)

	return &Module{
		Service: svc,
		Handler: handler,
		Repo:    repo,
	}
}

func (m *Module) RegisterRoutes(rg *gin.RouterGroup) {
	// Management & Supervisor Employee Administration
	rg.POST("/employees", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR"), m.Handler.Create)
	rg.GET("/employees", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR", "ACCOUNTANT"), m.Handler.GetAll)
	rg.GET("/employees/search", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR", "ACCOUNTANT"), m.Handler.Search)
	rg.GET("/employees/working", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR", "ACCOUNTANT"), m.Handler.GetWorking)
	rg.GET("/employees/locations", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR"), m.Handler.GetLocations)
	rg.GET("/employees/gatherings", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR"), m.Handler.GetGatherings)
	rg.GET("/employees/:id/route", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR"), m.Handler.GetEmployeeRoute)
	rg.POST("/employees/batch-oil-setup", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR"), m.Handler.BatchSetOilChange)
	rg.GET("/employees/:id", m.Handler.GetByID) // Handles self-view if employee, full branch view if supervisor
	rg.PUT("/employees/:id", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR"), m.Handler.Update)
	rg.DELETE("/employees/:id", middleware.RequireRolesOrPermission([]string{"SUPER_ADMIN", "ADMIN"}, "employees.delete", "employees:delete", "employees.manage"), m.Handler.Delete)
	rg.PUT("/employees/:id/phone", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR"), m.Handler.SetPhone)
	rg.PATCH("/employees/:id/work-status", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR"), m.Handler.SetWorkStatus)
	rg.POST("/employees/:id/reset-password", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR"), m.Handler.ResetPassword)
	rg.GET("/employees/:id/barcode", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR"), m.Handler.GetBarcode)
	rg.GET("/employees/:id/qrcode", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR"), m.Handler.GetQRCode)
	rg.GET("/employees/:id/print-card", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR"), m.Handler.GetPrintCard)

	// Self-service (Open to authenticated employees / couriers)
	rg.POST("/employees/me/change-password", m.Handler.ChangeMyPassword)
	rg.POST("/employees/me/phone", m.Handler.SetMyPhone)
	rg.POST("/employees/me/localized-name", m.Handler.SetMyLocalizedName)
	rg.POST("/employees/me/profile", m.Handler.UpdateMyProfile)
	rg.POST("/employees/me/vehicle-registration", m.Handler.UploadMyVehicleRegistration)
	rg.POST("/employees/scan-document", middleware.UserRateLimiter(15, time.Hour), m.Handler.ScanDocument)
	rg.POST("/employees/me/location", m.Handler.SetMyLocation)
	rg.POST("/employees/me/location/batch", m.Handler.SetMyLocationBatch)
	rg.POST("/upload", middleware.UserRateLimiter(60, time.Minute), m.Handler.UploadImage)
	rg.POST("/upload-file", middleware.UserRateLimiter(30, time.Minute), m.Handler.UploadFile)
}
