package inventory

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	legacyService "delivery-backend/internal/service"
)

var defaultInventoryBranchID = uuid.MustParse("0b52c83c-4a37-4950-8040-fcb00fa718b3")

func resolveWriteBranchID(reqBranch, ctxBranch *uuid.UUID) *uuid.UUID {
	if reqBranch != nil && *reqBranch != uuid.Nil {
		return reqBranch
	}
	if ctxBranch != nil && *ctxBranch != uuid.Nil {
		return ctxBranch
	}
	b := defaultInventoryBranchID
	return &b
}

type InventoryItemWithStock struct {
	*InventoryItem
	Quantity       int `json:"quantity"`
	BranchQuantity int `json:"branch_quantity"`
}

type InventoryService interface {
	CreateItem(ctx context.Context, req CreateItemRequest, branchID *uuid.UUID) (*InventoryItem, error)
	UpdateItem(ctx context.Context, id uuid.UUID, req UpdateItemRequest) (*InventoryItem, error)
	DeleteItem(ctx context.Context, id uuid.UUID) error
	GetAllItems(ctx context.Context, itemType string, branchID *uuid.UUID) ([]InventoryItemWithStock, error)
	GetItemByID(ctx context.Context, id uuid.UUID) (*InventoryItem, error)
	FindByBarcode(ctx context.Context, barcode string) (*InventoryItem, error)
	AddStock(ctx context.Context, req AddStockRequest, branchID *uuid.UUID) (*InventoryTransaction, error)
	RemoveStock(ctx context.Context, req RemoveStockRequest, branchID *uuid.UUID) (*InventoryTransaction, error)
	GetTransactions(ctx context.Context, itemID *uuid.UUID, branchID *uuid.UUID, txType string, page, limit int) ([]InventoryTransaction, int64, error)
	DeleteTransaction(ctx context.Context, id uuid.UUID) error
	DeleteAllTransactions(ctx context.Context) error

	CreatePurchaseInvoice(ctx context.Context, req CreatePurchaseInvoiceRequest, branchID *uuid.UUID, adminName string) (*PurchaseInvoice, error)
	GetPurchaseInvoices(ctx context.Context, branchID *uuid.UUID, search string, page, limit int) ([]PurchaseInvoice, int64, error)
	GetPurchaseInvoiceByID(ctx context.Context, id uuid.UUID) (*PurchaseInvoice, error)
	DeletePurchaseInvoice(ctx context.Context, id uuid.UUID) error
	DispenseOil(ctx context.Context, req DispenseOilRequest, adminName string, branchID *uuid.UUID) ([]*InventoryTransaction, error)

	// Contract implementations
	CheckStockAvailability(ctx context.Context, itemID uuid.UUID, requiredQty int) (bool, error)
	DeductStock(ctx context.Context, itemID uuid.UUID, qty int, employeeID *uuid.UUID, branchID *uuid.UUID, notes string) error
	GetItemByBarcode(ctx context.Context, barcode string) (*StockItemSummaryDTO, error)
	DispenseOilForVehicle(ctx context.Context, plateNumber string, currentKM float64, branchID *uuid.UUID, adminName string) error
}

type inventoryService struct {
	repo InventoryRepository
}

func NewInventoryService(repo InventoryRepository) InventoryService {
	return &inventoryService{repo: repo}
}

func (s *inventoryService) CreateItem(ctx context.Context, req CreateItemRequest, branchID *uuid.UUID) (*InventoryItem, error) {
	if strings.TrimSpace(req.Name) == "" {
		return nil, ErrItemNameRequired
	}
	if req.Type != "oil" && req.Type != "spare_part" {
		return nil, ErrInvalidItemType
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
			effectiveBranch := resolveWriteBranchID(req.BranchID, branchID)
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

func (s *inventoryService) AddStock(ctx context.Context, req AddStockRequest, branchID *uuid.UUID) (*InventoryTransaction, error) {
	item, err := s.repo.FindItemByID(ctx, req.ItemID)
	if err != nil {
		return nil, ErrItemNotFound
	}

	effectiveBranch := resolveWriteBranchID(req.BranchID, branchID)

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

func (s *inventoryService) RemoveStock(ctx context.Context, req RemoveStockRequest, branchID *uuid.UUID) (*InventoryTransaction, error) {
	item, err := s.repo.FindItemByID(ctx, req.ItemID)
	if err != nil {
		return nil, ErrItemNotFound
	}

	effectiveBranch := resolveWriteBranchID(req.BranchID, branchID)

	currentStock, err := s.repo.GetItemStock(ctx, req.ItemID, effectiveBranch)
	if err != nil {
		return nil, fmt.Errorf("فشل في التحقق من المخزون: %w", err)
	}
	if currentStock < req.Quantity {
		return nil, fmt.Errorf("الكمية غير كافية في الفرع. المتاح: %d %s", currentStock, item.Unit)
	}

	tx := &InventoryTransaction{
		ItemID:     req.ItemID,
		Type:       "out",
		Quantity:   req.Quantity,
		EmployeeID: req.EmployeeID,
		BranchID:   effectiveBranch,
		Notes:      req.Notes,
	}

	if err := s.repo.CreateTransaction(ctx, tx); err != nil {
		return nil, fmt.Errorf("فشل في تسجيل الحركة: %w", err)
	}

	tx.Item = item
	return tx, nil
}

func (s *inventoryService) GetTransactions(ctx context.Context, itemID *uuid.UUID, branchID *uuid.UUID, txType string, page, limit int) ([]InventoryTransaction, int64, error) {
	if page < 1 {
		page = 1
	}
	if limit <= 0 {
		limit = 50
	}
	return s.repo.FindTransactions(ctx, itemID, branchID, txType, page, limit)
}

func (s *inventoryService) DeleteTransaction(ctx context.Context, id uuid.UUID) error {
	return s.repo.DeleteTransaction(ctx, id)
}

func (s *inventoryService) DeleteAllTransactions(ctx context.Context) error {
	return s.repo.DeleteAllTransactions(ctx)
}

func (s *inventoryService) CreatePurchaseInvoice(ctx context.Context, req CreatePurchaseInvoiceRequest, branchID *uuid.UUID, adminName string) (*PurchaseInvoice, error) {
	var subtotal float64
	invoiceItems := make([]PurchaseInvoiceItem, len(req.Items))
	stockTxs := make([]*InventoryTransaction, len(req.Items))

	effectiveBranch := resolveWriteBranchID(req.BranchID, branchID)

	invoiceID := uuid.New()
	for i, itemReq := range req.Items {
		totalPrice := float64(itemReq.Quantity) * itemReq.UnitPrice
		subtotal += totalPrice

		invoiceItems[i] = PurchaseInvoiceItem{
			ID:         uuid.New(),
			InvoiceID:  invoiceID,
			ItemID:     itemReq.ItemID,
			Quantity:   itemReq.Quantity,
			UnitPrice:  itemReq.UnitPrice,
			TotalPrice: totalPrice,
			Notes:      itemReq.Notes,
		}

		invIDCopy := invoiceID
		stockTxs[i] = &InventoryTransaction{
			ID:        uuid.New(),
			ItemID:    itemReq.ItemID,
			Type:      "in",
			Quantity:  itemReq.Quantity,
			BranchID:  effectiveBranch,
			InvoiceID: &invIDCopy,
			Notes:     fmt.Sprintf("وارد فاتورة مشتريات رقم %s", strings.TrimSpace(req.InvoiceNumber)),
			CreatedAt: req.InvoiceDate,
		}
	}

	taxAmount := (subtotal - req.Discount) * (req.TaxRate / 100.0)
	if taxAmount < 0 {
		taxAmount = 0
	}
	totalAmount := subtotal - req.Discount + taxAmount

	invoice := &PurchaseInvoice{
		ID:            invoiceID,
		InvoiceNumber: strings.TrimSpace(req.InvoiceNumber),
		SupplierName:  strings.TrimSpace(req.SupplierName),
		InvoiceDate:   req.InvoiceDate,
		Subtotal:      subtotal,
		Discount:      req.Discount,
		TaxRate:       req.TaxRate,
		TaxAmount:     taxAmount,
		TotalAmount:   totalAmount,
		BranchID:      effectiveBranch,
		CreatedByName: adminName,
		Notes:         req.Notes,
		Items:         invoiceItems,
	}

	if err := s.repo.CreatePurchaseInvoice(ctx, invoice, stockTxs); err != nil {
		return nil, fmt.Errorf("فشل في حفظ فاتورة المشتريات: %w", err)
	}

	return invoice, nil
}

func (s *inventoryService) GetPurchaseInvoices(ctx context.Context, branchID *uuid.UUID, search string, page, limit int) ([]PurchaseInvoice, int64, error) {
	if page < 1 {
		page = 1
	}
	if limit <= 0 {
		limit = 50
	}
	return s.repo.FindPurchaseInvoices(ctx, branchID, search, page, limit)
}

func (s *inventoryService) GetPurchaseInvoiceByID(ctx context.Context, id uuid.UUID) (*PurchaseInvoice, error) {
	return s.repo.FindPurchaseInvoiceByID(ctx, id)
}

func (s *inventoryService) DeletePurchaseInvoice(ctx context.Context, id uuid.UUID) error {
	return s.repo.DeletePurchaseInvoice(ctx, id)
}

func (s *inventoryService) DispenseOil(ctx context.Context, req DispenseOilRequest, adminName string, branchID *uuid.UUID) ([]*InventoryTransaction, error) {
	effectiveBranch := branchID
	if req.BranchID != nil && *req.BranchID != uuid.Nil {
		effectiveBranch = req.BranchID
	}

	// Try to resolve vehicle info if vehicle_id or plate_number is provided
	if (req.VehicleID != nil && *req.VehicleID != uuid.Nil) || req.PlateNumber != "" {
		veh, err := s.repo.FindVehicleByPlateOrID(ctx, req.VehicleID, req.PlateNumber)
		if err == nil && veh != nil {
			if req.PlateNumber == "" {
				req.PlateNumber = veh.PlateNumber
			}
			if req.CurrentKM <= 0 || req.CurrentKM < veh.CurrentKM {
				req.CurrentKM = veh.CurrentKM
			}
			if effectiveBranch == nil && veh.BranchID != nil {
				effectiveBranch = veh.BranchID
			}
		}
	}
	effectiveBranch = resolveWriteBranchID(effectiveBranch, nil)

	// Guard against accidental rapid double/triple taps for the same bike within 60 seconds
	if strings.TrimSpace(req.PlateNumber) != "" {
		if recent, err := s.repo.HasRecentOilDispense(ctx, req.PlateNumber, 60*time.Second); err == nil && recent {
			return nil, errors.New("تم صرف زيت لهذا الدباب للتو (خلال آخر دقيقة) — يرجى مراجعة سجل الحركات لتجنب التكرار")
		}
	}

	note := strings.TrimSpace(req.Notes)
	if req.PlateNumber != "" {
		plateInfo := fmt.Sprintf("صرف زيت للدباب (%s)", req.PlateNumber)
		if req.CurrentKM > 0 {
			plateInfo += fmt.Sprintf(" - عداد: %.0f كم", req.CurrentKM)
		}
		if note == "" {
			note = plateInfo
		} else if !strings.Contains(note, req.PlateNumber) {
			note = plateInfo + " - " + note
		}
	} else if note == "" {
		note = fmt.Sprintf("صرف زيت بواسطة المشرف %s", adminName)
	}

	var txs []*InventoryTransaction
	err := s.repo.WithTransaction(ctx, func(txRepo InventoryRepository) error {
		var oilItems []InventoryItem
		if req.ItemID != nil && *req.ItemID != uuid.Nil {
			specificItem, err := txRepo.FindItemByID(ctx, *req.ItemID)
			if err == nil && specificItem != nil {
				oilItems = []InventoryItem{*specificItem}
			}
		}
		if len(oilItems) == 0 {
			var err error
			oilItems, err = txRepo.FindOilItemsWithStock(ctx, effectiveBranch)
			if err != nil || len(oilItems) == 0 {
				return errors.New("لا يوجد رصيد زيت متاح في هذا الفرع. يرجى توريد زيت أولاً")
			}
		}

		// Strictly verify and deduct from the SAME branch to avoid negative/ghost balances
		totalOil := 0
		itemStocks := make(map[uuid.UUID]int, len(oilItems))
		for _, item := range oilItems {
			stock, _ := txRepo.GetItemStock(ctx, item.ID, effectiveBranch)
			if stock > 0 {
				itemStocks[item.ID] = stock
				totalOil += stock
			}
		}
		if totalOil < req.Quantity {
			return fmt.Errorf("الكمية غير كافية في هذا الفرع. المتاح: %d عبوة زيت", totalOil)
		}

		remaining := req.Quantity
		for _, item := range oilItems {
			if remaining <= 0 {
				break
			}
			stock := itemStocks[item.ID]
			if stock <= 0 {
				continue
			}
			deduct := stock
			if deduct > remaining {
				deduct = remaining
			}

			tx := &InventoryTransaction{
				ItemID:     item.ID,
				Type:       "out",
				Quantity:   deduct,
				EmployeeID: req.EmployeeID,
				BranchID:   effectiveBranch,
				Notes:      note,
			}
			if txErr := txRepo.CreateTransaction(ctx, tx); txErr != nil {
				return fmt.Errorf("فشل في تسجيل حركة صرف الزيت: %w", txErr)
			}
			txs = append(txs, tx)
			remaining -= deduct
		}

		if req.PlateNumber != "" {
			_ = txRepo.UpdateVehicleOilKM(ctx, req.PlateNumber, req.CurrentKM)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	s.notifyDriversOnOilDispense(ctx, req, adminName)

	return txs, nil
}

func (s *inventoryService) notifyDriversOnOilDispense(ctx context.Context, req DispenseOilRequest, adminName string) {
	drivers, err := s.repo.FindDriversForOilNotify(ctx, req.EmployeeID, req.PlateNumber)
	if err != nil || len(drivers) == 0 {
		return
	}

	supName := strings.TrimSpace(adminName)
	if supName == "" {
		supName = "المشرف"
	}
	plate := strings.TrimSpace(req.PlateNumber)

	for _, drv := range drivers {
		lang := strings.ToLower(strings.TrimSpace(drv.PreferredLang))
		var title, body string

		switch lang {
		case "en":
			title = "Oil Dispensed for Your Bike 🛢️"
			if plate != "" && req.CurrentKM > 0 {
				body = fmt.Sprintf("Oil was dispensed for bike (%s) by %s at %.0f km.", plate, supName, req.CurrentKM)
			} else if plate != "" {
				body = fmt.Sprintf("Oil was dispensed for your bike (%s) by %s.", plate, supName)
			} else {
				body = fmt.Sprintf("Oil was dispensed for your bike by %s.", supName)
			}
		case "ur":
			title = "آپ کی بائیک کے لیے آئل جاری کر دیا گیا 🛢️"
			if plate != "" && req.CurrentKM > 0 {
				body = fmt.Sprintf("سپروائزر %s نے آپ کی بائیک (%s) کے لیے %.0f کلومیٹر پر آئل جاری کر دیا۔", supName, plate, req.CurrentKM)
			} else if plate != "" {
				body = fmt.Sprintf("سپروائزر %s نے آپ کی بائیک (%s) کے لیے آئل جاری کر دیا۔", supName, plate)
			} else {
				body = fmt.Sprintf("سپروائزر %s نے آپ کی بائیک کے لیے آئل جاری کر دیا۔", supName)
			}
		case "bn":
			title = "আপনার বাইকের জন্য তেল দেওয়া হয়েছে 🛢️"
			if plate != "" && req.CurrentKM > 0 {
				body = fmt.Sprintf("সুপারভাইজার %s আপনার বাইক (%s)-এর জন্য %.0f কিমি-তে তেল প্রদান করেছেন।", supName, plate, req.CurrentKM)
			} else if plate != "" {
				body = fmt.Sprintf("সুপারভাইজার %s আপনার বাইক (%s)-এর জন্য তেল প্রদান করেছেন।", supName, plate)
			} else {
				body = fmt.Sprintf("সুপারভাইজার %s আপনার বাইকের জন্য তেল প্রদান করেছেন।", supName)
			}
		default: // "ar"
			title = "تم صرف زيت للدباب 🛢️"
			if plate != "" && req.CurrentKM > 0 {
				body = fmt.Sprintf("تم صرف زيت لدبابك (%s) بواسطة %s عند عداد %.0f كم.", plate, supName, req.CurrentKM)
			} else if plate != "" {
				body = fmt.Sprintf("تم صرف زيت لدبابك (%s) بواسطة %s.", plate, supName)
			} else {
				body = fmt.Sprintf("تم صرف زيت لدبابك بواسطة %s.", supName)
			}
		}

		_ = s.repo.SaveOilNotification(ctx, drv.ID, drv.BranchID, title, body)

		if token := strings.TrimSpace(drv.PushToken); token != "" {
			go legacyService.SendFCMBroadcast(
				[]string{token},
				title,
				body,
				map[string]string{
					"type":  "OIL_DISPENSED",
					"plate": plate,
				},
			)
		}
	}
}

func (s *inventoryService) DispenseOilForVehicle(ctx context.Context, plateNumber string, currentKM float64, branchID *uuid.UUID, adminName string) error {
	req := DispenseOilRequest{
		PlateNumber: plateNumber,
		CurrentKM:   currentKM,
		Quantity:    1,
		Notes:       fmt.Sprintf("تغيير زيت للدباب (%s) بواسطة %s", plateNumber, adminName),
		BranchID:    branchID,
	}
	_, err := s.DispenseOil(ctx, req, adminName, branchID)
	return err
}

// ---------------------------------------------------------
// Contract Implementation for other modules
// ---------------------------------------------------------

func (s *inventoryService) CheckStockAvailability(ctx context.Context, itemID uuid.UUID, requiredQty int) (bool, error) {
	qty, err := s.repo.GetItemStock(ctx, itemID, nil)
	if err != nil {
		return false, err
	}
	return qty >= requiredQty, nil
}

func (s *inventoryService) DeductStock(ctx context.Context, itemID uuid.UUID, qty int, employeeID *uuid.UUID, branchID *uuid.UUID, notes string) error {
	currentStock, err := s.repo.GetItemStock(ctx, itemID, branchID)
	if err != nil {
		return err
	}
	if currentStock < qty {
		return ErrInsufficientStock
	}

	tx := &InventoryTransaction{
		ItemID:     itemID,
		Type:       "out",
		Quantity:   qty,
		EmployeeID: employeeID,
		BranchID:   branchID,
		Notes:      notes,
	}
	return s.repo.CreateTransaction(ctx, tx)
}

func (s *inventoryService) GetItemByBarcode(ctx context.Context, barcode string) (*StockItemSummaryDTO, error) {
	item, err := s.repo.FindByBarcode(ctx, strings.TrimSpace(barcode))
	if err != nil {
		return nil, err
	}
	stock, _ := s.repo.GetItemStock(ctx, item.ID, nil)
	return &StockItemSummaryDTO{
		ID:       item.ID,
		Name:     item.Name,
		Type:     item.Type,
		Barcode:  item.Barcode,
		Quantity: stock,
	}, nil
}
