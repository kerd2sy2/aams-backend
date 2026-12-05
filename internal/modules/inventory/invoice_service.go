package inventory

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

func (s *inventoryService) CreatePurchaseInvoice(ctx context.Context, req CreatePurchaseInvoiceRequest, branchID *uuid.UUID, isGlobal bool, adminName string) (*PurchaseInvoice, error) {
	effectiveBranch, err := resolveWriteBranchID(req.BranchID, branchID, isGlobal)
	if err != nil {
		return nil, err
	}
	if err := validateFiniteNonNegative(req.Discount, "الخصم"); err != nil {
		return nil, err
	}
	if err := validateFiniteNonNegative(req.TaxRate, "نسبة الضريبة"); err != nil || req.TaxRate > 100 {
		return nil, errors.New("نسبة الضريبة يجب أن تكون بين 0 و 100")
	}

	var subtotal float64
	invoiceItems := make([]PurchaseInvoiceItem, len(req.Items))
	stockTxs := make([]*InventoryTransaction, len(req.Items))

	invoiceID := uuid.New()
	for i, itemReq := range req.Items {
		if itemReq.Quantity <= 0 {
			return nil, ErrQuantityPositive
		}
		if err := validateFiniteNonNegative(itemReq.UnitPrice, "سعر الوحدة"); err != nil {
			return nil, err
		}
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

	if req.Discount > subtotal {
		return nil, errors.New("قيمة الخصم لا يمكن أن تتجاوز إجمالي الفاتورة")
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
	} else if limit > 200 {
		limit = 200
	}
	return s.repo.FindPurchaseInvoices(ctx, branchID, search, page, limit)
}

func (s *inventoryService) GetPurchaseInvoiceByID(ctx context.Context, id uuid.UUID, callerBranchID *uuid.UUID, isGlobal bool) (*PurchaseInvoice, error) {
	inv, err := s.repo.FindPurchaseInvoiceByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !isGlobal {
		if callerBranchID == nil || inv.BranchID == nil || *inv.BranchID != *callerBranchID {
			return nil, errors.New("غير مصرح بالوصول إلى فاتورة فرع آخر")
		}
	}
	return inv, nil
}

func (s *inventoryService) DeletePurchaseInvoice(ctx context.Context, id uuid.UUID, callerBranchID *uuid.UUID, isGlobal bool) error {
	inv, err := s.repo.FindPurchaseInvoiceByID(ctx, id)
	if err != nil {
		return errors.New("الفاتورة غير موجودة")
	}
	if !isGlobal {
		if callerBranchID == nil || inv.BranchID == nil || *inv.BranchID != *callerBranchID {
			return errors.New("غير مصرح بحذف فاتورة فرع آخر")
		}
	}
	return s.repo.DeletePurchaseInvoice(ctx, id)
}
