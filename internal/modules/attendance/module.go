package attendance

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"delivery-backend/pkg/middleware"
)

type Module struct {
	Service AttendanceService
	Handler *AttendanceHandler
}

func NewModule(db *gorm.DB) *Module {
	repo := NewAttendanceRepository(db)
	finder := &gormEmployeeFinder{db: db}
	svc := NewAttendanceService(repo, finder)
	handler := NewAttendanceHandler(svc)
	return &Module{
		Service: svc,
		Handler: handler,
	}
}

func (m *Module) RegisterRoutes(rg *gin.RouterGroup) {
	rg.GET("/attendance/my-month", m.Handler.GetMyMonthAttendance)
	rg.GET("/attendance/month", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR"), m.Handler.GetMonthAttendance)
	rg.GET("/attendance", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR"), m.Handler.GetAttendance)
	rg.POST("/attendance/:employee_id", middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR"), m.Handler.ToggleAttendance)
}
