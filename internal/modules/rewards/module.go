package rewards

import (
	"net/http"
	"time"

	"delivery-backend/internal/domain"
	"delivery-backend/pkg/middleware"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Module struct {
	db *gorm.DB
}

func NewModule(db *gorm.DB) *Module {
	return &Module{db: db}
}

func (m *Module) RegisterRoutes(rg *gin.RouterGroup) {
	// Employee self-service routes (strictly bound to JWT employee_id)
	rg.GET("/rewards/me", m.GetMyActiveRewards)
	rg.POST("/rewards/:id/scratch", m.ScratchMyReward)

	// Management / Supervisor routes (strict RBAC + branch isolation)
	mgmtRoles := middleware.RequireRoles("SUPER_ADMIN", "ADMIN", "SUPERVISOR", "OWNER", "GENERAL_MANAGER")
	rg.GET("/rewards", mgmtRoles, m.ListRewards)
	rg.POST("/rewards", mgmtRoles, m.CreateRewards)
	rg.POST("/rewards/:id/confirm-payout", mgmtRoles, m.ConfirmPayout)
	rg.DELETE("/rewards/:id", mgmtRoles, m.DeleteReward)
}

func getAuthenticatedEmployeeID(c *gin.Context) (uuid.UUID, bool) {
	if val, ok := c.Get("employee_id"); ok && val != nil {
		if id, okCast := val.(uuid.UUID); okCast && id != uuid.Nil {
			return id, true
		}
		if str, okStr := val.(string); okStr {
			if id, err := uuid.Parse(str); err == nil && id != uuid.Nil {
				return id, true
			}
		}
	}
	return uuid.Nil, false
}

// GetMyActiveRewards returns only unpaid rewards (PENDING or SCRATCHED) for the logged-in employee.
// Once a supervisor confirms payout (PAID), the reward automatically disappears from this endpoint.
func (m *Module) GetMyActiveRewards(c *gin.Context) {
	empID, ok := getAuthenticatedEmployeeID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "غير مصرح"})
		return
	}

	var list []domain.ScratchReward
	if err := m.db.
		Where("employee_id = ? AND status IN ?", empID, []string{"PENDING", "SCRATCHED"}).
		Order("created_at DESC").
		Find(&list).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر تحميل المكافآت"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": list})
}

// ScratchMyReward marks an employee's PENDING scratch card as SCRATCHED.
func (m *Module) ScratchMyReward(c *gin.Context) {
	empID, ok := getAuthenticatedEmployeeID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "غير مصرح"})
		return
	}

	rewardID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرّف المكافأة غير صالح"})
		return
	}

	var reward domain.ScratchReward
	if err := m.db.Where("id = ? AND employee_id = ?", rewardID, empID).First(&reward).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "المكافأة غير موجودة"})
		return
	}

	if reward.Status == "PAID" {
		c.JSON(http.StatusGone, gin.H{"error": "تم صرف هذه المكافأة بالفعل"})
		return
	}

	if reward.Status == "PENDING" {
		now := time.Now()
		res := m.db.Model(&domain.ScratchReward{}).
			Where("id = ? AND employee_id = ? AND status = ?", rewardID, empID, "PENDING").
			Updates(map[string]interface{}{
				"status":       "SCRATCHED",
				"scratched_at": &now,
				"updated_at":   now,
			})
		if res.Error != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر تحديث حالة المكافأة"})
			return
		}
		if err := m.db.Where("id = ? AND employee_id = ?", rewardID, empID).First(&reward).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر تحديث حالة المكافأة"})
			return
		}
		if reward.Status == "PAID" {
			c.JSON(http.StatusGone, gin.H{"error": "تم صرف هذه المكافأة بالفعل"})
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{"data": reward})
}
