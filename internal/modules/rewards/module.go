package rewards

import (
	"delivery-backend/pkg/middleware"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Module struct {
	Service RewardsService
	Handler *RewardsHandler
}

func NewModule(db *gorm.DB) *Module {
	repo := NewRewardsRepository(db)
	svc := NewRewardsService(repo)
	handler := NewRewardsHandler(svc)
	return &Module{
		Service: svc,
		Handler: handler,
	}
}

func (m *Module) RegisterRoutes(rg *gin.RouterGroup) {
	// Employee self-service routes (strictly bound to JWT employee_id)
	rg.GET("/rewards/me", m.Handler.GetMyActiveRewards)
	rg.POST("/rewards/:id/scratch", m.Handler.ScratchMyReward)

	// Management / Supervisor routes (strict RBAC + branch isolation)
	mgmtRoles := middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR", "OWNER", "GENERAL_MANAGER")
	rg.GET("/rewards", mgmtRoles, m.Handler.ListRewards)
	rg.POST("/rewards", mgmtRoles, m.Handler.CreateRewards)
	rg.POST("/rewards/:id/confirm-payout", mgmtRoles, m.Handler.ConfirmPayout)
	rg.DELETE("/rewards/:id", mgmtRoles, m.Handler.DeleteReward)
}
