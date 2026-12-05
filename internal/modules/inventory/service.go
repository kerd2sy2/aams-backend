package inventory

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/google/uuid"
)

var defaultInventoryBranchID = uuid.MustParse("0b52c83c-4a37-4950-8040-fcb00fa718b3")

func resolveWriteBranchID(reqBranch, ctxBranch *uuid.UUID, isGlobal bool) (*uuid.UUID, error) {
	if !isGlobal {
		if ctxBranch == nil || *ctxBranch == uuid.Nil {
			return nil, errors.New("غير مصرح: حساب المستخدم غير مرتبط بفرع")
		}
		if reqBranch != nil && *reqBranch != uuid.Nil && *reqBranch != *ctxBranch {
			return nil, errors.New("غير مصرح: لا يمكنك تعديل مخزون فرع آخر")
		}
		return ctxBranch, nil
	}
	if reqBranch != nil && *reqBranch != uuid.Nil {
		return reqBranch, nil
	}
	if ctxBranch != nil && *ctxBranch != uuid.Nil {
		return ctxBranch, nil
	}
	b := defaultInventoryBranchID
	return &b, nil
}

func validateFiniteNonNegative(val float64, label string) error {
	if math.IsNaN(val) || math.IsInf(val, 0) || val < 0 {
		return fmt.Errorf("%s غير صالح", label)
	}
	return nil
}

type InventoryItemWithStock struct {
	*InventoryItem
	Quantity       int `json:"quantity"`
	BranchQuantity int `json:"branch_quantity"`
}

type InventoryService interface {
	CreateItem(ctx context.Context, req CreateItemRequest, branchID *uuid.UUID, isGlobal bool) (*InventoryItem, error)
	UpdateItem(ctx context.Context, id uuid.UUID, req UpdateItemRequest) (*InventoryItem, error)
	DeleteItem(ctx context.Context, id uuid.UUID) error
	GetAllItems(ctx context.Context, itemType string, branchID *uuid.UUID) ([]InventoryItemWithStock, error)
	GetItemByID(ctx context.Context, id uuid.UUID) (*InventoryItem, error)
	FindByBarcode(ctx context.Context, barcode string) (*InventoryItem, error)
	AddStock(ctx context.Context, req AddStockRequest, branchID *uuid.UUID, isGlobal bool) (*InventoryTransaction, error)
	RemoveStock(ctx context.Context, req RemoveStockRequest, branchID *uuid.UUID, isGlobal bool) (*InventoryTransaction, error)
	GetTransactions(ctx context.Context, itemID *uuid.UUID, branchID *uuid.UUID, txType string, page, limit int) ([]InventoryTransaction, int64, error)
	DeleteTransaction(ctx context.Context, id uuid.UUID, callerBranchID *uuid.UUID, isGlobal bool) error
	DeleteAllTransactions(ctx context.Context) error

	CreatePurchaseInvoice(ctx context.Context, req CreatePurchaseInvoiceRequest, branchID *uuid.UUID, isGlobal bool, adminName string) (*PurchaseInvoice, error)
	GetPurchaseInvoices(ctx context.Context, branchID *uuid.UUID, search string, page, limit int) ([]PurchaseInvoice, int64, error)
	GetPurchaseInvoiceByID(ctx context.Context, id uuid.UUID, callerBranchID *uuid.UUID, isGlobal bool) (*PurchaseInvoice, error)
	DeletePurchaseInvoice(ctx context.Context, id uuid.UUID, callerBranchID *uuid.UUID, isGlobal bool) error
	DispenseOil(ctx context.Context, req DispenseOilRequest, adminName string, branchID *uuid.UUID, isGlobal bool) ([]*InventoryTransaction, error)

	// Contract implementation (used by fleet via IInventoryStockContract)
	DispenseOilForVehicle(ctx context.Context, plateNumber string, currentKM float64, branchID *uuid.UUID, adminName string) error
}

type inventoryService struct {
	repo InventoryRepository
}

func NewInventoryService(repo InventoryRepository) InventoryService {
	return &inventoryService{repo: repo}
}

func (s *inventoryService) CreateItem(ctx context.Context, req CreateItemRequest, branchID *uuid.UUID, isGlobal bool) (*InventoryItem, error) {
	if strings.TrimSpace(req.Name) == "" {
		return nil, ErrItemNameRequired
	}
	if req.Type != "oil" && req.Type != "spare_part" {
		return nil, ErrInvalidItemType
	}
	if req.Quantity < 0 {
		return nil, errors.New("الكمية الافتتاحية لا يمكن أن تكون سالبة")
	}
	if req.MinAlert < 0 {
		return nil, errors.New("حد التنبيه لا يمكن أن يكون سالباً")
	}

	var effectiveBranch *uuid.UUID
	if req.Quantity > 0 {
		var err error
		effectiveBranch, err = resolveWriteBranchID(req.BranchID, branchID, isGlobal)
		if err != nil {
			return nil, err
		}
	}

	item := &InventoryItem{
		Name:     strings.TrimSpace(req.Name),
		Type:     req.Type,
		Unit:     strings.TrimSpace(req.Unit),
		Barcode:  strings.TrimSpace(req.Barcode),
		MinAlert: req.MinAlert,
		Notes:    strings.TrimSpace(req.Notes),
	}
	if item.MinAlert <= 0 {
		item.MinAlert = 5
	}

	err := s.repo.WithTransaction(ctx, func(txRepo InventoryRepository) error {
		if err := txRepo.CreateItem(ctx, item); err != nil {
			return fmt.Errorf("فشل في إضافة الصنف: %w", err)
		}
		if req.Quantity > 0 {
			openingTx := &InventoryTransaction{
				ItemID:   item.ID,
				Type:     "in",
				Quantity: req.Quantity,
				BranchID: effectiveBranch,
				Notes:    "رصيد افتتاحي عند إضافة الصنف",
			}
			if err := txRepo.CreateTransaction(ctx, openingTx); err != nil {
				return fmt.Errorf("فشل في تسجيل الرصيد الافتتاحي: %w", err)
			}
			item.Quantity = req.Quantity
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return item, nil
}

func (s *inventoryService) UpdateItem(ctx context.Context, id uuid.UUID, req UpdateItemRequest) (*InventoryItem, error) {
	item, err := s.repo.FindItemByID(ctx, id)
	if err != nil {
		return nil, ErrItemNotFound
	}

	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		item.Name = strings.TrimSpace(*req.Name)
	}
	if req.Type != nil && *req.Type != "" {
		if *req.Type != "oil" && *req.Type != "spare_part" {
			return nil, ErrInvalidItemType
		}
		item.Type = *req.Type
	}
	if req.Unit != nil {
		item.Unit = *req.Unit
	}
	if req.Barcode != nil {
		item.Barcode = strings.TrimSpace(*req.Barcode)
	}
	if req.MinAlert != nil && *req.MinAlert > 0 {
		item.MinAlert = *req.MinAlert
	}
	if req.Notes != nil {
		item.Notes = *req.Notes
	}

	if err := s.repo.UpdateItem(ctx, item); err != nil {
		return nil, fmt.Errorf("فشل في تحديث الصنف: %w", err)
	}
	return item, nil
}

func (s *inventoryService) DeleteItem(ctx context.Context, id uuid.UUID) error {
	_, err := s.repo.FindItemByID(ctx, id)
	if err != nil {
		return ErrItemNotFound
	}
	return s.repo.DeleteItem(ctx, id)
}

func (s *inventoryService) GetAllItems(ctx context.Context, itemType string, branchID *uuid.UUID) ([]InventoryItemWithStock, error) {
	items, err := s.repo.FindAllItems(ctx, itemType)
	if err != nil {
		return nil, err
	}

	stock, err := s.repo.GetStockByBranch(ctx, branchID)
	if err != nil {
		return nil, err
	}

	result := make([]InventoryItemWithStock, len(items))
	for i := range items {
		qty := stock[items[i].ID]
		result[i] = InventoryItemWithStock{
			InventoryItem:  &items[i],
			Quantity:       qty,
			BranchQuantity: qty,
		}
	}
	return result, nil
}

func (s *inventoryService) GetItemByID(ctx context.Context, id uuid.UUID) (*InventoryItem, error) {
	return s.repo.FindItemByID(ctx, id)
}

func (s *inventoryService) FindByBarcode(ctx context.Context, barcode string) (*InventoryItem, error) {
	return s.repo.FindByBarcode(ctx, strings.TrimSpace(barcode))
}

func (s *inventoryService) AddStock(ctx context.Context, req AddStockRequest, branchID *uuid.UUID, isGlobal bool) (*InventoryTransaction, error) {
	if req.Quantity <= 0 {
		return nil, ErrQuantityPositive
	}
	item, err := s.repo.FindItemByID(ctx, req.ItemID)
	if err != nil {
		return nil, ErrItemNotFound
	}

	effectiveBranch, err := resolveWriteBranchID(req.BranchID, branchID, isGlobal)
	if err != nil {
		return nil, err
	}

	tx := &InventoryTransaction{
		ItemID:   req.ItemID,
		Type:     "in",
		Quantity: req.Quantity,
		BranchID: effectiveBranch,
		Notes:    req.Notes,
	}

	if err := s.repo.CreateTransaction(ctx, tx); err != nil {
		return nil, fmt.Errorf("فشل في تسجيل الحركة: %w", err)
	}

	tx.Item = item
	return tx, nil
}

func (s *inventoryService) RemoveStock(ctx context.Context, req RemoveStockRequest, branchID *uuid.UUID, isGlobal bool) (*InventoryTransaction, error) {
	if req.Quantity <= 0 {
		return nil, ErrQuantityPositive
	}
	effectiveBranch, err := resolveWriteBranchID(req.BranchID, branchID, isGlobal)
	if err != nil {
		return nil, err
	}

	var resultTx *InventoryTransaction
	err = s.repo.WithTransaction(ctx, func(txRepo InventoryRepository) error {
		if err := txRepo.LockItemForUpdate(ctx, req.ItemID); err != nil {
			return ErrItemNotFound
		}
		item, err := txRepo.FindItemByID(ctx, req.ItemID)
		if err != nil {
			return ErrItemNotFound
		}
		currentStock, err := txRepo.GetItemStock(ctx, req.ItemID, effectiveBranch)
		if err != nil {
			return fmt.Errorf("فشل في التحقق من المخزون: %w", err)
		}
		if currentStock < req.Quantity {
			return fmt.Errorf("الكمية غير كافية في الفرع. المتاح: %d %s", currentStock, item.Unit)
		}

		tx := &InventoryTransaction{
			ItemID:     req.ItemID,
			Type:       "out",
			Quantity:   req.Quantity,
			EmployeeID: req.EmployeeID,
			BranchID:   effectiveBranch,
			Notes:      req.Notes,
		}
		if err := txRepo.CreateTransaction(ctx, tx); err != nil {
			return fmt.Errorf("فشل في تسجيل الحركة: %w", err)
		}
		tx.Item = item
		resultTx = tx
		return nil
	})
	if err != nil {
		return nil, err
	}
	return resultTx, nil
}

func (s *inventoryService) GetTransactions(ctx context.Context, itemID *uuid.UUID, branchID *uuid.UUID, txType string, page, limit int) ([]InventoryTransaction, int64, error) {
	if page < 1 {
		page = 1
	}
	if limit <= 0 {
		limit = 50
	} else if limit > 200 {
		limit = 200
	}
	return s.repo.FindTransactions(ctx, itemID, branchID, txType, page, limit)
}

func (s *inventoryService) DeleteTransaction(ctx context.Context, id uuid.UUID, callerBranchID *uuid.UUID, isGlobal bool) error {
	txRec, err := s.repo.FindTransactionByID(ctx, id)
	if err != nil {
		return errors.New("الحركة غير موجودة")
	}
	if !isGlobal {
		if callerBranchID == nil || txRec.BranchID == nil || *txRec.BranchID != *callerBranchID {
			return errors.New("غير مصرح: لا يمكنك حذف حركة مخزون لفرع آخر")
		}
	}
	return s.repo.DeleteTransaction(ctx, id)
}

func (s *inventoryService) DeleteAllTransactions(ctx context.Context) error {
	return s.repo.DeleteAllTransactions(ctx)
}
