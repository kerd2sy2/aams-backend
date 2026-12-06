package inventory

import (
	"context"
	"errors"
	"strings"
	"time"

	"delivery-backend/pkg/database"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func (r *gormInventoryRepository) CreatePurchaseInvoice(ctx context.Context, invoice *PurchaseInvoice, stockTxs []*InventoryTransaction) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(invoice).Error; err != nil {
			return err
		}
		for _, stx := range stockTxs {
			if err := tx.Create(stx).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *gormInventoryRepository) FindPurchaseInvoices(ctx context.Context, branchID *uuid.UUID, search string, page, limit int) ([]PurchaseInvoice, int64, error) {
	var invoices []PurchaseInvoice
	var total int64

	query := r.db.WithContext(ctx).Model(&PurchaseInvoice{}).Preload("Items.Item")

	if branchID != nil {
		query = query.Where("branch_id = ?", *branchID)
	}
	if search != "" {
		s := "%" + database.EscapeLike(search) + "%"
		like := r.likeOp()
		query = query.Where("invoice_number "+like+" ? OR supplier_name "+like+" ? OR notes "+like+" ?", s, s, s)
	}

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * limit
	err := query.Order("invoice_date DESC, created_at DESC").Offset(offset).Limit(limit).Find(&invoices).Error
	return invoices, total, err
}

func (r *gormInventoryRepository) FindPurchaseInvoiceByID(ctx context.Context, id uuid.UUID) (*PurchaseInvoice, error) {
	var invoice PurchaseInvoice
	if err := r.db.WithContext(ctx).Preload("Items.Item").First(&invoice, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &invoice, nil
}

func (r *gormInventoryRepository) DeletePurchaseInvoice(ctx context.Context, id uuid.UUID) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var invoice PurchaseInvoice
		if err := tx.First(&invoice, "id = ?", id).Error; err != nil {
			return errors.New("الفاتورة غير موجودة")
		}

		// Reverse stock-in transactions linked by invoice_id
		delByID := tx.Where("invoice_id = ?", id).Delete(&InventoryTransaction{})
		if delByID.Error != nil {
			return delByID.Error
		}

		// Legacy fallback: for invoices created before invoice_id column existed
		if delByID.RowsAffected == 0 && strings.TrimSpace(invoice.InvoiceNumber) != "" {
			legacyNote := "وارد فاتورة مشتريات رقم " + strings.TrimSpace(invoice.InvoiceNumber)
			if err := tx.Where("type = ? AND notes = ?", "in", legacyNote).Delete(&InventoryTransaction{}).Error; err != nil {
				return err
			}
		}

		return tx.Delete(&PurchaseInvoice{}, "id = ?", id).Error
	})
}

func extractDigitsFromPlate(plate string) string {
	var b strings.Builder
	for _, r := range plate {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else if r >= '٠' && r <= '٩' {
			b.WriteRune('0' + (r - '٠'))
		}
	}
	return b.String()
}

func (r *gormInventoryRepository) UpdateVehicleOilKM(ctx context.Context, plateNumber string, currentKM float64, branchID *uuid.UUID) error {
	clean := strings.TrimSpace(plateNumber)
	if clean == "" {
		return nil
	}
	now := time.Now()
	updates := map[string]interface{}{
		"last_oil_change_km":   currentKM,
		"last_oil_change_date": &now,
		"updated_at":           now,
	}
	if currentKM > 0 {
		updates["current_km"] = gorm.Expr("GREATEST(COALESCE(current_km, 0), ?)", currentKM)
	}
	like := r.likeOp()
	cond1 := "deleted_at IS NULL AND (TRIM(plate_number) = ? OR plate_number " + like + " ? OR plate_number " + like + " ?)"
	esc := database.EscapeLike(clean)
	q1 := r.db.WithContext(ctx).Table("vehicles").Where(cond1, clean, esc+"%", "%"+esc+"%")
	if branchID != nil && *branchID != uuid.Nil {
		q1 = q1.Where("branch_id = ?", *branchID)
	}
	tx := q1.Updates(updates)
	if tx.Error == nil && tx.RowsAffected == 0 {
		digits := extractDigitsFromPlate(clean)
		if len(digits) >= 3 {
			cond2 := "deleted_at IS NULL AND (TRIM(plate_number) = ? OR plate_number " + like + " ? OR plate_number " + like + " ?)"
			q2 := r.db.WithContext(ctx).Table("vehicles").Where(cond2, digits, digits+" %", digits+"%")
			if branchID != nil && *branchID != uuid.Nil {
				q2 = q2.Where("branch_id = ?", *branchID)
			}
			return q2.Updates(updates).Error
		}
	}
	return tx.Error
}

func (r *gormInventoryRepository) FindVehicleByPlateOrID(ctx context.Context, id *uuid.UUID, plateNumber string, branchID *uuid.UUID) (*VehicleInfo, error) {
	like := r.likeOp()
	query := r.db.WithContext(ctx).Table("vehicles").Where("deleted_at IS NULL")
	if branchID != nil && *branchID != uuid.Nil {
		query = query.Where("branch_id = ?", *branchID)
	}
	clean := strings.TrimSpace(plateNumber)
	if id != nil && *id != uuid.Nil {
		query = query.Where("id = ?", *id)
	} else if clean != "" {
		esc := database.EscapeLike(clean)
		cond := "TRIM(plate_number) = ? OR plate_number " + like + " ? OR plate_number " + like + " ?"
		query = query.Where(cond, clean, esc+"%", "%"+esc+"%")
	} else {
		return nil, errors.New("لا توجد بيانات للبحث عن الدباب")
	}

	var v VehicleInfo
	if err := query.First(&v).Error; err != nil {
		if id == nil || *id == uuid.Nil {
			digits := extractDigitsFromPlate(clean)
			if len(digits) >= 3 {
				cond2 := "deleted_at IS NULL AND (TRIM(plate_number) = ? OR plate_number " + like + " ? OR plate_number " + like + " ?)"
				q2 := r.db.WithContext(ctx).Table("vehicles").Where(cond2, digits, digits+" %", digits+"%")
				if branchID != nil && *branchID != uuid.Nil {
					q2 = q2.Where("branch_id = ?", *branchID)
				}
				if err2 := q2.First(&v).Error; err2 == nil {
					return &v, nil
				}
			}
		}
		return nil, err
	}
	return &v, nil
}

func (r *gormInventoryRepository) FindDriversForOilNotify(ctx context.Context, employeeID *uuid.UUID, plateNumber string) ([]BikeDriverNotifyInfo, error) {
	seen := make(map[uuid.UUID]bool)
	var result []BikeDriverNotifyInfo

	if employeeID != nil && *employeeID != uuid.Nil {
		var emp BikeDriverNotifyInfo
		err := r.db.WithContext(ctx).Table("employees").
			Select("id, name, push_token, language, branch_id").
			Where("id = ? AND deleted_at IS NULL", *employeeID).
			First(&emp).Error
		if err == nil && emp.ID != uuid.Nil {
			seen[emp.ID] = true
			result = append(result, emp)
		}
	}

	clean := strings.TrimSpace(plateNumber)
	if clean != "" {
		like := r.likeOp()
		var matched []BikeDriverNotifyInfo
		cond1 := "deleted_at IS NULL AND (TRIM(motorcycle_number) = ? OR motorcycle_number " + like + " ? OR motorcycle_number " + like + " ?)"
		_ = r.db.WithContext(ctx).Table("employees").
			Select("id, name, push_token, language, branch_id").
			Where(cond1, clean, clean+"%", "%"+clean+"%").
			Find(&matched).Error

		if len(matched) == 0 {
			digits := extractDigitsFromPlate(clean)
			if len(digits) >= 3 {
				cond2 := "deleted_at IS NULL AND (TRIM(motorcycle_number) = ? OR motorcycle_number " + like + " ? OR motorcycle_number " + like + " ?)"
				_ = r.db.WithContext(ctx).Table("employees").
					Select("id, name, push_token, language, branch_id").
					Where(cond2, digits, digits+"%", "%"+digits+"%").
					Find(&matched).Error
			}
		}

		for _, emp := range matched {
			if emp.ID != uuid.Nil && !seen[emp.ID] {
				seen[emp.ID] = true
				result = append(result, emp)
			}
		}
	}

	return result, nil
}

func (r *gormInventoryRepository) SaveOilNotification(ctx context.Context, empID uuid.UUID, branchID *uuid.UUID, title, body string) error {
	now := time.Now()
	notif := map[string]interface{}{
		"id":          uuid.New(),
		"employee_id": empID,
		"branch_id":   branchID,
		"title":       title,
		"body":        body,
		"type":        "OIL_DISPENSED",
		"status":      "unread",
		"created_at":  now,
		"updated_at":  now,
	}
	return r.db.WithContext(ctx).Table("notifications").Create(notif).Error
}
