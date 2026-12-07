package grocery

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type GroceryRepository interface {
	WithTransaction(ctx context.Context, fn func(txRepo GroceryRepository) error) error
	List(ctx context.Context, branchID *uuid.UUID, ownerID uuid.UUID, txType string, limit int) ([]GroceryTransaction, error)
	Summary(ctx context.Context, branchID *uuid.UUID, ownerID uuid.UUID) (GrocerySummary, error)
	FindByID(ctx context.Context, id uuid.UUID) (*GroceryTransaction, error)
	Create(ctx context.Context, tx *GroceryTransaction) error
	Update(ctx context.Context, tx *GroceryTransaction) error
	Delete(ctx context.Context, id uuid.UUID, ownerID uuid.UUID) error
}

type groceryRepository struct {
	db *gorm.DB
}

func NewGroceryRepository(db *gorm.DB) GroceryRepository {
	return &groceryRepository{db: db}
}

func (r *groceryRepository) WithTransaction(ctx context.Context, fn func(txRepo GroceryRepository) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(&groceryRepository{db: tx})
	})
}

func (r *groceryRepository) List(ctx context.Context, branchID *uuid.UUID, ownerID uuid.UUID, txType string, limit int) ([]GroceryTransaction, error) {
	if ownerID == uuid.Nil {
		return nil, errors.New("معرّف المستخدم مطلوب")
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	q := r.db.WithContext(ctx).Model(&GroceryTransaction{}).Where("created_by_id = ?", ownerID)
	if branchID != nil && *branchID != uuid.Nil {
		q = q.Where("branch_id = ?", *branchID)
	}
	if t := strings.ToUpper(strings.TrimSpace(txType)); t == "PURCHASE" || t == "PAYMENT" {
		q = q.Where("type = ?", t)
	}
	var items []GroceryTransaction
	err := q.Order("date DESC, created_at DESC").Limit(limit).Find(&items).Error
	return items, err
}

func (r *groceryRepository) Summary(ctx context.Context, branchID *uuid.UUID, ownerID uuid.UUID) (GrocerySummary, error) {
	if ownerID == uuid.Nil {
		return GrocerySummary{}, errors.New("معرّف المستخدم مطلوب")
	}
	type row struct {
		Type  string
		Total float64
		Count int64
	}
	q := r.db.WithContext(ctx).Model(&GroceryTransaction{}).
		Select("type, COALESCE(SUM(amount), 0) AS total, COUNT(*) AS count").
		Where("created_by_id = ?", ownerID)
	if branchID != nil && *branchID != uuid.Nil {
		q = q.Where("branch_id = ?", *branchID)
	}
	var rows []row
	if err := q.Group("type").Scan(&rows).Error; err != nil {
		return GrocerySummary{}, err
	}
	var s GrocerySummary
	for _, rw := range rows {
		switch strings.ToUpper(rw.Type) {
		case "PURCHASE":
			s.TotalPurchases += rw.Total
			s.TransactionCount += rw.Count
		case "PAYMENT":
			s.TotalPayments += rw.Total
			s.TransactionCount += rw.Count
		}
	}
	s.BalanceOwed = s.TotalPurchases - s.TotalPayments
	return s, nil
}

func (r *groceryRepository) FindByID(ctx context.Context, id uuid.UUID) (*GroceryTransaction, error) {
	var item GroceryTransaction
	if err := r.db.WithContext(ctx).Where("id = ?", id).First(&item).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

func (r *groceryRepository) Create(ctx context.Context, item *GroceryTransaction) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r *groceryRepository) Update(ctx context.Context, item *GroceryTransaction) error {
	return r.db.WithContext(ctx).Save(item).Error
}

func (r *groceryRepository) Delete(ctx context.Context, id uuid.UUID, ownerID uuid.UUID) error {
	if ownerID == uuid.Nil {
		return errors.New("معرّف المستخدم مطلوب")
	}
	return r.db.WithContext(ctx).Where("id = ? AND created_by_id = ?", id, ownerID).Delete(&GroceryTransaction{}).Error
}
