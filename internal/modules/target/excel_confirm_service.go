package target

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

func (s *excelImportService) ConfirmImport(ctx context.Context, req ConfirmImportRequest, adminID uuid.UUID, adminName string) (*ConfirmImportResponse, error) {
	if len(req.Rows) == 0 {
		return nil, fmt.Errorf("لا توجد بيانات للاستيراد")
	}

	if req.DeduplicationAction == "CANCEL" {
		return nil, fmt.Errorf("تم إلغاء عملية الاستيراد من قِبل المستخدم")
	}

	batch := ImportBatch{
		FileName:       req.FileName,
		OrderDate:      req.OrderDate,
		UploadedBy:     adminID,
		UploadedByName: adminName,
		TotalRows:      len(req.Rows),
		Status:         "COMPLETED",
	}
	if err := s.targetRepo.CreateImportBatch(ctx, &batch); err != nil {
		return nil, fmt.Errorf("فشل في إنشاء سجل رفعة الإكسل: %w", err)
	}

	importedCount := 0
	skippedCount := 0
	replacedCount := 0
	totalOrders := 0

	identCache := make(map[string]*Identifier)
	driverCache := make(map[string]*Driver)

	var ordersToInsert []DailyOrder
	activeIdentifiersForAlerts := make(map[uuid.UUID]*Identifier)

	for _, row := range req.Rows {
		if row.IsDuplicate {
			if req.DeduplicationAction == "IGNORE_DUPLICATES" {
				skippedCount++
				continue
			}
		}

		var identID *uuid.UUID
		var ident *Identifier

		identName := strings.TrimSpace(row.Identifier)
		if identName != "" {
			identCacheKey := fmt.Sprintf("%s___%s", identName, row.App)
			var ok bool
			ident, ok = identCache[identCacheKey]
			if !ok {
				var err error
				ident, err = s.targetRepo.FindOrCreateIdentifier(ctx, identName, row.App)
				if err != nil {
					return nil, fmt.Errorf("فشل في تسجيل المعرف %s (%s): %w", identName, row.App, err)
				}
				identCache[identCacheKey] = ident
			}
			if ident.AccountStatus == "SUSPENDED_PERM" {
				identID = nil
			} else {
				identID = &ident.ID
				if ident.AccountStatus != "SUSPENDED_TEMP" {
					activeIdentifiersForAlerts[ident.ID] = ident
				}
				if row.Branch != "" && ident.Branch != row.Branch {
					ident.Branch = row.Branch
					_ = s.targetRepo.UpdateIdentifier(ctx, ident)
				}
			}
		}

		driver, ok := driverCache[row.DriverName]
		if !ok {
			var err error
			driver, err = s.targetRepo.FindOrCreateDriver(ctx, row.DriverName)
			if err != nil {
				return nil, fmt.Errorf("فشل في تسجيل المندوب %s: %w", row.DriverName, err)
			}
			driverCache[row.DriverName] = driver
		}

		if identID != nil {
			_ = s.targetRepo.LinkDriverToIdentifier(ctx, *identID, driver.ID, req.OrderDate)
		}

		if row.IsDuplicate && req.DeduplicationAction == "REPLACE_DUPLICATES" {
			_ = s.targetRepo.DeleteOrdersByDateAndApp(ctx, req.OrderDate, row.App, identID, driver.ID)
			replacedCount++
		}

		dailyOrder := DailyOrder{
			ImportBatchID: batch.ID,
			OrderDate:     req.OrderDate,
			IdentifierID:  identID,
			DriverID:      driver.ID,
			AppName:       row.App,
			Branch:        row.Branch,
			OrdersCount:   row.TotalOrders,
			PlateNumber:   row.PlateNumber,
			Notes:         row.Notes,
		}
		ordersToInsert = append(ordersToInsert, dailyOrder)
		importedCount++
		totalOrders += row.TotalOrders
	}

	if err := s.targetRepo.CreateDailyOrdersBatch(ctx, ordersToInsert); err != nil {
		return nil, fmt.Errorf("فشل في حفظ سجلات الطلبات في قاعدة البيانات: %w", err)
	}

	batch.TotalOrders = totalOrders
	batch.IdentifiersCount = len(identCache)
	batch.DriversCount = len(driverCache)
	_ = s.targetRepo.UpdateImportBatch(ctx, &batch)

	defaultDaily := 18
	if dVal, err := s.targetRepo.GetTargetSetting(ctx, "DEFAULT_DAILY_TARGET"); err == nil && dVal != "" {
		if v, err := strconv.Atoi(dVal); err == nil && v > 0 {
			defaultDaily = v
		}
	}

	for identID, ident := range activeIdentifiersForAlerts {
		dayOrders, err := s.targetRepo.GetDailyOrders(ctx, req.OrderDate, &identID)
		if err == nil {
			dayTotal := 0
			for _, ord := range dayOrders {
				dayTotal += ord.OrdersCount
			}
			targetReq := ident.DailyTarget
			if targetReq <= 0 || targetReq == 15 {
				targetReq = defaultDaily
			}
			if dayTotal < targetReq {
				alert := TargetAlert{
					IdentifierID: identID,
					AlertDate:    req.OrderDate,
					TargetOrders: targetReq,
					ActualOrders: dayTotal,
					Deficit:      targetReq - dayTotal,
					IsResolved:   false,
				}
				_ = s.targetRepo.CreateTargetAlert(ctx, &alert)
			}
		}
	}

	return &ConfirmImportResponse{
		BatchID:             batch.ID,
		ImportedOrdersCount: importedCount,
		SkippedCount:        skippedCount,
		ReplacedCount:       replacedCount,
		TotalOrders:         totalOrders,
		Message:             fmt.Sprintf("تم استيراد %d سجل بنجاح بإجمالي %d طلب بتاريخ %s", importedCount, totalOrders, req.OrderDate),
	}, nil
}
