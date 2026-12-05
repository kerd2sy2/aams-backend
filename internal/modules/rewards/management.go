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
	"gorm.io/gorm/clause"
)

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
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
	if !branchScope.IsGlobal && branchScope.BranchID != nil {
		q = q.Where("branch_id = ?", *branchScope.BranchID)
	} else if branchScope.HasBranch && branchScope.BranchID != nil {
		q = q.Where("branch_id = ?", *branchScope.BranchID)
	}
	if statusFilter != "" && statusFilter != "ALL" {
		switch statusFilter {
		case "PENDING", "SCRATCHED", "PAID":
			q = q.Where("status = ?", statusFilter)
		default:
			c.JSON(http.StatusBadRequest, gin.H{"error": "حالة الفلتر غير صالحة"})
			return
		}
	}
	if search != "" {
		like := "%" + escapeLike(search) + "%"
		op := "LIKE"
		if m.db.Name() == "postgres" {
			op = "ILIKE"
		}
		q = q.Where("employee_name "+op+" ? OR note "+op+" ? OR title "+op+" ?", like, like, like)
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

	if len(req.EmployeeIDs) > 200 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "الحد الأقصى لإصدار المكافآت في الدفعة الواحدة 200 موظف"})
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
	} else if len([]rune(title)) > 120 {
		title = string([]rune(title)[:120])
	}
	note := strings.TrimSpace(req.Note)
	if len([]rune(note)) > 1000 {
		note = string([]rune(note)[:1000])
	}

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
	var errStatus int
	var errMsg string

	txErr := m.db.Transaction(func(tx *gorm.DB) error {
		q := tx.Where("id = ?", rewardID)
		if tx.Name() == "postgres" {
			q = q.Clauses(clause.Locking{Strength: "UPDATE"})
		}
		if err := q.First(&reward).Error; err != nil {
			errStatus = http.StatusNotFound
			errMsg = "المكافأة غير موجودة"
			return err
		}
		if !branchScope.AllowsBranch(reward.BranchID) {
			errStatus = http.StatusForbidden
			errMsg = "لا تملك صلاحية على هذا الفرع"
			return gorm.ErrRecordNotFound
		}
		if reward.Status == "PAID" {
			return nil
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

		res := tx.Model(&domain.ScratchReward{}).
			Where("id = ? AND status != ?", rewardID, "PAID").
			Updates(map[string]interface{}{
				"status":           "PAID",
				"scratched_at":     reward.ScratchedAt,
				"paid_by_admin_id": actorID,
				"paid_by_name":     actorName,
				"paid_at":          &now,
				"updated_at":       now,
			})
		if res.Error != nil {
			errStatus = http.StatusInternalServerError
			errMsg = "تعذر تأكيد صرف المكافأة"
			return res.Error
		}
		return tx.Where("id = ?", rewardID).First(&reward).Error
	})
	if txErr != nil {
		if errStatus == 0 {
			errStatus = http.StatusInternalServerError
			errMsg = "تعذر تأكيد صرف المكافأة"
		}
		c.JSON(errStatus, gin.H{"error": errMsg})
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

	if reward.Status == "PAID" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "لا يمكن حذف مكافأة تم صرفها بالفعل"})
		return
	}

	if err := m.db.Delete(&reward).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر حذف المكافأة"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "تم حذف المكافأة"})
}
