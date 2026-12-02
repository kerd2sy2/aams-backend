package rewards

import (
	"math"
	"net/http"
	"strings"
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

func getActorAdminInfo(c *gin.Context) (*uuid.UUID, string) {
	var actorID *uuid.UUID
	if val, ok := c.Get("admin_id"); ok && val != nil {
		if id, okCast := val.(uuid.UUID); okCast && id != uuid.Nil {
			actorID = &id
		}
	}
	if actorID == nil {
		if id, ok := getAuthenticatedEmployeeID(c); ok {
			actorID = &id
		}
	}
	name := strings.TrimSpace(c.GetString("admin_name"))
	if name == "" {
		name = strings.TrimSpace(c.GetString("employee_name"))
	}
	if name == "" {
		name = "المشرف"
	}
	return actorID, name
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
		reward.Status = "SCRATCHED"
		reward.ScratchedAt = &now
		if err := m.db.Save(&reward).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر تحديث حالة المكافأة"})
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{"data": reward})
}

// ListRewards returns scratch rewards scoped to the caller's branch.
func (m *Module) ListRewards(c *gin.Context) {
	branchScope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "تعذر تحديد نطاق الفرع"})
		return
	}

	statusFilter := strings.ToUpper(strings.TrimSpace(c.Query("status")))
	search := strings.TrimSpace(c.Query("search"))

	q := m.db.Model(&domain.ScratchReward{}).Preload("Employee")
	if branchScope.HasBranch && branchScope.BranchID != nil {
		q = q.Where("branch_id = ?", *branchScope.BranchID)
	}
	if statusFilter != "" && statusFilter != "ALL" {
		q = q.Where("status = ?", statusFilter)
	}
	if search != "" {
		like := "%" + search + "%"
		q = q.Where("employee_name ILIKE ? OR note ILIKE ? OR title ILIKE ?", like, like, like)
	}

	var list []domain.ScratchReward
	if err := q.Order("created_at DESC").Limit(300).Find(&list).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر تحميل سجل المكافآت"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": list, "total": len(list)})
}

type createRewardsRequest struct {
	EmployeeIDs []string `json:"employee_ids" binding:"required,min=1"`
	Amount      float64  `json:"amount" binding:"required"`
	Title       string   `json:"title"`
	Note        string   `json:"note"`
}

// CreateRewards issues scratch card rewards to one or more specific employees.
func (m *Module) CreateRewards(c *gin.Context) {
	branchScope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "تعذر تحديد نطاق الفرع"})
		return
	}

	var req createRewardsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "يرجى اختيار موظف واحد على الأقل وإدخال مبلغ صحيح"})
		return
	}

	if math.IsNaN(req.Amount) || math.IsInf(req.Amount, 0) || req.Amount <= 0 || req.Amount > 50000 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "قيمة المكافأة يجب أن تكون أكبر من 0 وأقل من 50,000 ر.س"})
		return
	}

	parsedIDs := make([]uuid.UUID, 0, len(req.EmployeeIDs))
	seen := make(map[uuid.UUID]struct{}, len(req.EmployeeIDs))
	for _, rawID := range req.EmployeeIDs {
		uid, parseErr := uuid.Parse(strings.TrimSpace(rawID))
		if parseErr != nil || uid == uuid.Nil {
			continue
		}
		if _, dup := seen[uid]; dup {
			continue
		}
		seen[uid] = struct{}{}
		parsedIDs = append(parsedIDs, uid)
	}
	if len(parsedIDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "لم يتم العثور على معرّفات موظفين صالحة"})
		return
	}

	var employees []domain.Employee
	empQuery := m.db.Where("id IN ?", parsedIDs)
	if branchScope.HasBranch && branchScope.BranchID != nil {
		empQuery = empQuery.Where("branch_id = ?", *branchScope.BranchID)
	}
	if err := empQuery.Find(&employees).Error; err != nil || len(employees) == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "لم يتم العثور على الموظفين المحددين ضمن نطاق الفرع"})
		return
	}

	actorID, actorName := getActorAdminInfo(c)
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = "مكافأة خاصة"
	}
	note := strings.TrimSpace(req.Note)

	created := make([]domain.ScratchReward, 0, len(employees))
	if err := m.db.Transaction(func(tx *gorm.DB) error {
		for _, emp := range employees {
			item := domain.ScratchReward{
				BranchID:         emp.BranchID,
				EmployeeID:       emp.ID,
				EmployeeName:     emp.Name,
				Amount:           math.Round(req.Amount*100) / 100,
				Title:            title,
				Note:             note,
				Status:           "PENDING",
				CreatedByAdminID: actorID,
				CreatedByName:    actorName,
			}
			if err := tx.Create(&item).Error; err != nil {
				return err
			}
			created = append(created, item)
		}
		return nil
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر إصدار المكافآت"})
		return
	}

	c.JSON(http.StatusCreated, gin.H{"data": created, "count": len(created)})
}

// ConfirmPayout marks a scratch reward as PAID by the supervisor, removing it from the employee's active app view.
func (m *Module) ConfirmPayout(c *gin.Context) {
	branchScope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "تعذر تحديد نطاق الفرع"})
		return
	}

	rewardID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرّف المكافأة غير صالح"})
		return
	}

	var reward domain.ScratchReward
	if err := m.db.Where("id = ?", rewardID).First(&reward).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "المكافأة غير موجودة"})
		return
	}

	if !branchScope.AllowsBranch(reward.BranchID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "لا تملك صلاحية على هذا الفرع"})
		return
	}

	if reward.Status == "PAID" {
		c.JSON(http.StatusOK, gin.H{"data": reward})
		return
	}

	actorID, actorName := getActorAdminInfo(c)
	now := time.Now()
	if reward.ScratchedAt == nil {
		reward.ScratchedAt = &now
	}
	reward.Status = "PAID"
	reward.PaidByAdminID = actorID
	reward.PaidByName = actorName
	reward.PaidAt = &now

	if err := m.db.Save(&reward).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر تأكيد صرف المكافأة"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": reward})
}

// DeleteReward removes an unpaid reward (branch-scoped).
func (m *Module) DeleteReward(c *gin.Context) {
	branchScope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "تعذر تحديد نطاق الفرع"})
		return
	}

	rewardID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرّف المكافأة غير صالح"})
		return
	}

	var reward domain.ScratchReward
	if err := m.db.Where("id = ?", rewardID).First(&reward).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "المكافأة غير موجودة"})
		return
	}

	if !branchScope.AllowsBranch(reward.BranchID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "لا تملك صلاحية على هذا الفرع"})
		return
	}

	if err := m.db.Delete(&reward).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر حذف المكافأة"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "تم حذف المكافأة"})
}
