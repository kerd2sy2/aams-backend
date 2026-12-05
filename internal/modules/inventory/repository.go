package inventory

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

type InventoryRepository interface {
	CreateItem(ctx context.Context, item *InventoryItem) error
	UpdateItem(ctx context.Context, item *InventoryItem) error
	DeleteItem(ctx context.Context, id uuid.UUID) error
	FindItemByID(ctx context.Context, id uuid.UUID) (*InventoryItem, error)
	LockItemForUpdate(ctx context.Context, id uuid.UUID) error
	LockOilItemsForUpdate(ctx context.Context) error
	FindByBarcode(ctx context.Context, barcode string) (*InventoryItem, error)
	FindAllItems(ctx context.Context, itemType string) ([]InventoryItem, error)
	GetStockByBranch(ctx context.Context, branchID *uuid.UUID) (map[uuid.UUID]int, error)
	GetItemStock(ctx context.Context, itemID uuid.UUID, branchID *uuid.UUID) (int, error)
	FindOilItemsWithStock(ctx context.Context, branchID *uuid.UUID) ([]InventoryItem, error)

	CreateTransaction(ctx context.Context, tx *InventoryTransaction) error
	FindTransactionByID(ctx context.Context, id uuid.UUID) (*InventoryTransaction, error)
	FindTransactions(ctx context.Context, itemID *uuid.UUID, branchID *uuid.UUID, txType string, page, limit int) ([]InventoryTransaction, int64, error)
	DeleteTransaction(ctx context.Context, id uuid.UUID) error
	DeleteAllTransactions(ctx context.Context) error
	HasRecentOilDispense(ctx context.Context, plateNumber string, window time.Duration) (bool, error)
	WithTransaction(ctx context.Context, fn func(repo InventoryRepository) error) error

	CreatePurchaseInvoice(ctx context.Context, invoice *PurchaseInvoice, stockTxs []*InventoryTransaction) error
	FindPurchaseInvoices(ctx context.Context, branchID *uuid.UUID, search string, page, limit int) ([]PurchaseInvoice, int64, error)
	FindPurchaseInvoiceByID(ctx context.Context, id uuid.UUID) (*PurchaseInvoice, error)
	DeletePurchaseInvoice(ctx context.Context, id uuid.UUID) error
	UpdateVehicleOilKM(ctx context.Context, plateNumber string, currentKM float64, branchID *uuid.UUID) error
	FindVehicleByPlateOrID(ctx context.Context, id *uuid.UUID, plateNumber string, branchID *uuid.UUID) (*VehicleInfo, error)
	FindDriversForOilNotify(ctx context.Context, employeeID *uuid.UUID, plateNumber string) ([]BikeDriverNotifyInfo, error)
	SaveOilNotification(ctx context.Context, empID uuid.UUID, branchID *uuid.UUID, title, body string) error
}

type BikeDriverNotifyInfo struct {
	ID            uuid.UUID  `gorm:"column:id"`
	Name          string     `gorm:"column:name"`
	PushToken     string     `gorm:"column:push_token"`
	PreferredLang string     `gorm:"column:language"`
	BranchID      *uuid.UUID `gorm:"column:branch_id"`
}

type VehicleInfo struct {
	ID          uuid.UUID  `gorm:"column:id"`
	PlateNumber string     `gorm:"column:plate_number"`
	CurrentKM   float64    `gorm:"column:current_km"`
	BranchID    *uuid.UUID `gorm:"column:branch_id"`
}

type gormInventoryRepository struct {
	db *gorm.DB
}

func NewInventoryRepository(db *gorm.DB) InventoryRepository {
	return &gormInventoryRepository{db: db}
}

func (r *gormInventoryRepository) likeOp() string {
	if r.db.Name() == "postgres" {
		return "ILIKE"
	}
	return "LIKE"
}

func (r *gormInventoryRepository) CreateItem(ctx context.Context, item *InventoryItem) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r *gormInventoryRepository) UpdateItem(ctx context.Context, item *InventoryItem) error {
	return r.db.WithContext(ctx).Save(item).Error
}

func (r *gormInventoryRepository) DeleteItem(ctx context.Context, id uuid.UUID) error {
	return r.db.WithContext(ctx).Delete(&InventoryItem{}, "id = ?", id).Error
}

func (r *gormInventoryRepository) FindItemByID(ctx context.Context, id uuid.UUID) (*InventoryItem, error) {
	var item InventoryItem
	if err := r.db.WithContext(ctx).First(&item, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

func (r *gormInventoryRepository) LockItemForUpdate(ctx context.Context, id uuid.UUID) error {
	if r.db.Name() != "postgres" {
		return nil
	}
	var item InventoryItem
	return r.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).First(&item, "id = ?", id).Error
}

func (r *gormInventoryRepository) LockOilItemsForUpdate(ctx context.Context) error {
	if r.db.Name() != "postgres" {
		return nil
	}
	var ids []uuid.UUID
	return r.db.WithContext(ctx).Model(&InventoryItem{}).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("LOWER(type) = ?", "oil").
		Pluck("id", &ids).Error
}

func (r *gormInventoryRepository) FindByBarcode(ctx context.Context, barcode string) (*InventoryItem, error) {
	var item InventoryItem
	if err := r.db.WithContext(ctx).Where("barcode = ?", barcode).First(&item).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

func (r *gormInventoryRepository) FindAllItems(ctx context.Context, itemType string) ([]InventoryItem, error) {
	var items []InventoryItem
	query := r.db.WithContext(ctx).Order("created_at DESC")
	if itemType != "" {
		query = query.Where("type = ?", itemType)
	}
	if err := query.Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

func (r *gormInventoryRepository) GetStockByBranch(ctx context.Context, branchID *uuid.UUID) (map[uuid.UUID]int, error) {
	type row struct {
		ItemID   uuid.UUID
		Quantity int
	}
	var rows []row

	query := r.db.WithContext(ctx).
		Model(&InventoryTransaction{}).
		Select("item_id, SUM(CASE WHEN type = 'in' THEN quantity ELSE -quantity END) as quantity")

	if branchID != nil {
		query = query.Where("branch_id = ?", *branchID)
	}
	query = query.Group("item_id")

	if err := query.Find(&rows).Error; err != nil {
		return nil, err
	}

	result := make(map[uuid.UUID]int, len(rows))
	for _, r := range rows {
		result[r.ItemID] = r.Quantity
	}
	return result, nil
}

func (r *gormInventoryRepository) GetItemStock(ctx context.Context, itemID uuid.UUID, branchID *uuid.UUID) (int, error) {
	var total int64

	query := r.db.WithContext(ctx).
		Model(&InventoryTransaction{}).
		Select("COALESCE(SUM(CASE WHEN type = 'in' THEN quantity ELSE -quantity END), 0)").
		Where("item_id = ?", itemID)

	if branchID != nil {
		query = query.Where("branch_id = ?", *branchID)
	}

	if err := query.Scan(&total).Error; err != nil {
		return 0, err
	}
	return int(total), nil
}

func (r *gormInventoryRepository) FindOilItemsWithStock(ctx context.Context, branchID *uuid.UUID) ([]InventoryItem, error) {
	var oilItems []InventoryItem
	// Only true oil items (never match spare parts like "فلتر زيت" by name substring)
	if err := r.db.WithContext(ctx).Where("LOWER(type) = ?", "oil").Find(&oilItems).Error; err != nil {
		return nil, err
	}

	stock, err := r.GetStockByBranch(ctx, branchID)
	if err != nil {
		return nil, err
	}

	var result []InventoryItem
	for _, item := range oilItems {
		if qty, ok := stock[item.ID]; ok && qty > 0 {
			result = append(result, item)
		}
	}
	return result, nil
}

func (r *gormInventoryRepository) WithTransaction(ctx context.Context, fn func(repo InventoryRepository) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(&gormInventoryRepository{db: tx})
	})
}

func (r *gormInventoryRepository) HasRecentOilDispense(ctx context.Context, plateNumber string, window time.Duration) (bool, error) {
	clean := strings.TrimSpace(plateNumber)
	if clean == "" {
		return false, nil
	}
	cutoff := time.Now().Add(-window)
	var count int64
	like := r.likeOp()
	err := r.db.WithContext(ctx).
		Model(&InventoryTransaction{}).
		Where("type = ? AND created_at >= ? AND notes "+like+" ?", "out", cutoff, "%"+escapeLike(clean)+"%").
		Count(&count).Error
	return count > 0, err
}

func (r *gormInventoryRepository) CreateTransaction(ctx context.Context, tx *InventoryTransaction) error {
	return r.db.WithContext(ctx).Create(tx).Error
}

func (r *gormInventoryRepository) FindTransactionByID(ctx context.Context, id uuid.UUID) (*InventoryTransaction, error) {
	var tx InventoryTransaction
	if err := r.db.WithContext(ctx).First(&tx, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &tx, nil
}

func (r *gormInventoryRepository) FindTransactions(ctx context.Context, itemID *uuid.UUID, branchID *uuid.UUID, txType string, page, limit int) ([]InventoryTransaction, int64, error) {
	var txs []InventoryTransaction
	var total int64

	query := r.db.WithContext(ctx).Model(&InventoryTransaction{}).Preload("Item")
	if itemID != nil {
		query = query.Where("item_id = ?", *itemID)
	}
	if branchID != nil {
		query = query.Where("branch_id = ?", *branchID)
	}
	if txType == "in" || txType == "out" {
		query = query.Where("type = ?", txType)
	}
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * limit
	err := query.Order("created_at DESC").Offset(offset).Limit(limit).Find(&txs).Error
	return txs, total, err
}

func (r *gormInventoryRepository) DeleteTransaction(ctx context.Context, id uuid.UUID) error {
	res := r.db.WithContext(ctx).Delete(&InventoryTransaction{}, "id = ?", id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errors.New("الحركة غير موجودة")
	}
	return nil
}

func (r *gormInventoryRepository) DeleteAllTransactions(ctx context.Context) error {
	return r.db.WithContext(ctx).Where("1 = 1").Delete(&InventoryTransaction{}).Error
}
