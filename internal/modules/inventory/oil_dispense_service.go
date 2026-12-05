package inventory

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	legacyService "delivery-backend/internal/service"

	"github.com/google/uuid"
)

func (s *inventoryService) DispenseOil(ctx context.Context, req DispenseOilRequest, adminName string, branchID *uuid.UUID, isGlobal bool) ([]*InventoryTransaction, error) {
	if req.Quantity <= 0 {
		return nil, ErrQuantityPositive
	}
	if err := validateFiniteNonNegative(req.CurrentKM, "قراءة العداد"); err != nil {
		return nil, err
	}
	effectiveBranch, err := resolveWriteBranchID(req.BranchID, branchID, isGlobal)
	if err != nil {
		return nil, err
	}

	// Scope vehicle lookup by effectiveBranch for non-global callers
	var lookupBranch *uuid.UUID
	if !isGlobal {
		lookupBranch = effectiveBranch
	}
	if (req.VehicleID != nil && *req.VehicleID != uuid.Nil) || req.PlateNumber != "" {
		veh, err := s.repo.FindVehicleByPlateOrID(ctx, req.VehicleID, req.PlateNumber, lookupBranch)
		if err == nil && veh != nil {
			if req.PlateNumber == "" {
				req.PlateNumber = veh.PlateNumber
			}
			if req.CurrentKM <= 0 || req.CurrentKM < veh.CurrentKM {
				req.CurrentKM = veh.CurrentKM
			}
			if isGlobal && req.BranchID == nil && branchID == nil && veh.BranchID != nil {
				effectiveBranch = veh.BranchID
			}
		}
	}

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
	err = s.repo.WithTransaction(ctx, func(txRepo InventoryRepository) error {
		if err := txRepo.LockOilItemsForUpdate(ctx); err != nil {
			return err
		}
		var oilItems []InventoryItem
		if req.ItemID != nil && *req.ItemID != uuid.Nil {
			_ = txRepo.LockItemForUpdate(ctx, *req.ItemID)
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
			if err := txRepo.UpdateVehicleOilKM(ctx, req.PlateNumber, req.CurrentKM, lookupBranch); err != nil {
				return err
			}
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
	isGlobal := branchID == nil || *branchID == uuid.Nil
	_, err := s.DispenseOil(ctx, req, adminName, branchID, isGlobal)
	return err
}
