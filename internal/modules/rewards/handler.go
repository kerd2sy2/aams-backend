package rewards

import (
	"errors"
	"net/http"
	"strings"

	"delivery-backend/pkg/middleware"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type RewardsHandler struct {
	svc RewardsService
}

func NewRewardsHandler(svc RewardsService) *RewardsHandler {
	return &RewardsHandler{svc: svc}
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
func (h *RewardsHandler) GetMyActiveRewards(c *gin.Context) {
	empID, ok := getAuthenticatedEmployeeID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "غير مصرح"})
		return
	}

	list, err := h.svc.GetMyActiveRewards(c.Request.Context(), empID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر تحميل المكافآت"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": list})
}

// ScratchMyReward marks an employee's PENDING scratch card as SCRATCHED.
func (h *RewardsHandler) ScratchMyReward(c *gin.Context) {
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

	reward, err := h.svc.ScratchMyReward(c.Request.Context(), rewardID, empID)
	if err != nil {
		switch {
		case errors.Is(err, ErrNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		case errors.Is(err, ErrAlreadyPaid):
			c.JSON(http.StatusGone, gin.H{"error": err.Error()})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر تحديث حالة المكافأة"})
		}
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": reward})
}

// ListRewards returns scratch rewards scoped to the caller's branch.
func (h *RewardsHandler) ListRewards(c *gin.Context) {
	branchScope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "تعذر تحديد نطاق الفرع"})
		return
	}

	var branchID *uuid.UUID
	if (!branchScope.IsGlobal || branchScope.HasBranch) && branchScope.BranchID != nil {
		branchID = branchScope.BranchID
	}

	list, err := h.svc.ListRewards(c.Request.Context(), branchID, c.Query("status"), c.Query("search"))
	if err != nil {
		if errors.Is(err, ErrInvalidStatus) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر تحميل سجل المكافآت"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": list, "total": len(list)})
}

// CreateRewards issues scratch card rewards to one or more specific employees.
func (h *RewardsHandler) CreateRewards(c *gin.Context) {
	branchScope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "تعذر تحديد نطاق الفرع"})
		return
	}

	var req CreateRewardsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "يرجى اختيار موظف واحد على الأقل وإدخال مبلغ صحيح"})
		return
	}

	var branchID *uuid.UUID
	if branchScope.HasBranch && branchScope.BranchID != nil {
		branchID = branchScope.BranchID
	}

	actorID, actorName := getActorAdminInfo(c)
	created, err := h.svc.CreateRewards(c.Request.Context(), req, branchID, actorID, actorName)
	if err != nil {
		switch {
		case errors.Is(err, ErrTooManyEmployees), errors.Is(err, ErrInvalidAmount), errors.Is(err, ErrNoValidEmployees):
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		case errors.Is(err, ErrEmployeesMissing):
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر إصدار المكافآت"})
		}
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": created, "count": len(created)})
}

// ConfirmPayout marks a scratch reward as PAID by the supervisor.
func (h *RewardsHandler) ConfirmPayout(c *gin.Context) {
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

	actorID, actorName := getActorAdminInfo(c)
	reward, err := h.svc.ConfirmPayout(c.Request.Context(), rewardID, branchScope.AllowsBranch, actorID, actorName)
	if err != nil {
		switch {
		case errors.Is(err, ErrNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		case errors.Is(err, ErrForbiddenBranch):
			c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر تأكيد صرف المكافأة"})
		}
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": reward})
}

// DeleteReward removes an unpaid reward (branch-scoped).
func (h *RewardsHandler) DeleteReward(c *gin.Context) {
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

	if err := h.svc.DeleteReward(c.Request.Context(), rewardID, branchScope.AllowsBranch); err != nil {
		switch {
		case errors.Is(err, ErrNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		case errors.Is(err, ErrForbiddenBranch):
			c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		case errors.Is(err, ErrCannotDeletePaid):
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر حذف المكافأة"})
		}
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "تم حذف المكافأة"})
}
