package rewards

import (
	"context"
	"time"

	"delivery-backend/internal/domain"
	"delivery-backend/pkg/database"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type RewardsRepository interface {
	FindActiveByEmployee(ctx context.Context, empID uuid.UUID) ([]domain.ScratchReward, error)
	FindByIDAndEmployee(ctx context.Context, rewardID, empID uuid.UUID) (*domain.ScratchReward, error)
	MarkScratched(ctx context.Context, rewardID, empID uuid.UUID, now time.Time) error
	List(ctx context.Context, filter ListRewardsFilter) ([]domain.ScratchReward, error)
	FindEmployeesByIDs(ctx context.Context, ids []uuid.UUID, branchID *uuid.UUID) ([]domain.Employee, error)
	CreateBatch(ctx context.Context, items []domain.ScratchReward) ([]domain.ScratchReward, error)
	FindByID(ctx context.Context, rewardID uuid.UUID) (*domain.ScratchReward, error)
	Delete(ctx context.Context, reward *domain.ScratchReward) error
	ConfirmPayoutTx(ctx context.Context, rewardID uuid.UUID, allowsBranch func(*uuid.UUID) bool, actorID *uuid.UUID, actorName string, now time.Time) (*domain.ScratchReward, error)
}

type gormRewardsRepository struct {
	db *gorm.DB
}

func NewRewardsRepository(db *gorm.DB) RewardsRepository {
	return &gormRewardsRepository{db: db}
}

func (r *gormRewardsRepository) FindActiveByEmployee(ctx context.Context, empID uuid.UUID) ([]domain.ScratchReward, error) {
	var list []domain.ScratchReward
	err := r.db.WithContext(ctx).
		Where("employee_id = ? AND status IN ?", empID, []string{"PENDING", "SCRATCHED"}).
		Order("created_at DESC").
		Find(&list).Error
	return list, err
}

func (r *gormRewardsRepository) FindByIDAndEmployee(ctx context.Context, rewardID, empID uuid.UUID) (*domain.ScratchReward, error) {
	var reward domain.ScratchReward
	if err := r.db.WithContext(ctx).Where("id = ? AND employee_id = ?", rewardID, empID).First(&reward).Error; err != nil {
		return nil, err
	}
	return &reward, nil
}

func (r *gormRewardsRepository) MarkScratched(ctx context.Context, rewardID, empID uuid.UUID, now time.Time) error {
	return r.db.WithContext(ctx).Model(&domain.ScratchReward{}).
		Where("id = ? AND employee_id = ? AND status = ?", rewardID, empID, "PENDING").
		Updates(map[string]interface{}{
			"status":       "SCRATCHED",
			"scratched_at": &now,
			"updated_at":   now,
		}).Error
}

func (r *gormRewardsRepository) List(ctx context.Context, filter ListRewardsFilter) ([]domain.ScratchReward, error) {
	q := r.db.WithContext(ctx).Model(&domain.ScratchReward{}).Preload("Employee")
	if filter.BranchID != nil {
		q = q.Where("branch_id = ?", *filter.BranchID)
	}
	if filter.Status != "" {
		q = q.Where("status = ?", filter.Status)
	}
	if filter.Search != "" {
		like := "%" + database.EscapeLike(filter.Search) + "%"
		op := "LIKE"
		if r.db.Name() == "postgres" {
			op = "ILIKE"
		}
		q = q.Where("employee_name "+op+" ? OR note "+op+" ? OR title "+op+" ?", like, like, like)
	}

	var list []domain.ScratchReward
	err := q.Order("created_at DESC").Limit(300).Find(&list).Error
	return list, err
}

func (r *gormRewardsRepository) FindEmployeesByIDs(ctx context.Context, ids []uuid.UUID, branchID *uuid.UUID) ([]domain.Employee, error) {
	var employees []domain.Employee
	q := r.db.WithContext(ctx).Where("id IN ?", ids)
	if branchID != nil {
		q = q.Where("branch_id = ?", *branchID)
	}
	err := q.Find(&employees).Error
	return employees, err
}

func (r *gormRewardsRepository) CreateBatch(ctx context.Context, items []domain.ScratchReward) ([]domain.ScratchReward, error) {
	created := make([]domain.ScratchReward, 0, len(items))
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, item := range items {
			if err := tx.Create(&item).Error; err != nil {
				return err
			}
			created = append(created, item)
		}
		return nil
	})
	return created, err
}

func (r *gormRewardsRepository) FindByID(ctx context.Context, rewardID uuid.UUID) (*domain.ScratchReward, error) {
	var reward domain.ScratchReward
	if err := r.db.WithContext(ctx).Where("id = ?", rewardID).First(&reward).Error; err != nil {
		return nil, err
	}
	return &reward, nil
}

func (r *gormRewardsRepository) Delete(ctx context.Context, reward *domain.ScratchReward) error {
	return r.db.WithContext(ctx).Delete(reward).Error
}

func (r *gormRewardsRepository) ConfirmPayoutTx(
	ctx context.Context,
	rewardID uuid.UUID,
	allowsBranch func(*uuid.UUID) bool,
	actorID *uuid.UUID,
	actorName string,
	now time.Time,
) (*domain.ScratchReward, error) {
	var reward domain.ScratchReward
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		q := tx.Where("id = ?", rewardID)
		if tx.Name() == "postgres" {
			q = q.Clauses(clause.Locking{Strength: "UPDATE"})
		}
		if err := q.First(&reward).Error; err != nil {
			return ErrNotFound
		}
		if !allowsBranch(reward.BranchID) {
			return ErrForbiddenBranch
		}
		if reward.Status == "PAID" {
			return nil
		}

		if reward.ScratchedAt == nil {
			reward.ScratchedAt = &now
		}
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
			return res.Error
		}
		return tx.Where("id = ?", rewardID).First(&reward).Error
	})
	if err != nil {
		return nil, err
	}
	return &reward, nil
}
