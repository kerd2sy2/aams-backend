package custody

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

func (s *custodyService) AddExpense(ctx context.Context, dayID uuid.UUID, branchID *uuid.UUID, req CreateCustodyExpenseRequest, adminID *uuid.UUID, adminName, adminUsername string) (*CustodyDayResponse, error) {
	if err := validateCustodyAmount(req.Amount, false); err != nil {
		return nil, err
	}
	cleanImg, err := s.sanitizeImageURL(req.ImageURL)
	if err != nil {
		return nil, err
	}

	var resultDay *CustodyDay
	err = s.repo.WithTransaction(ctx, func(txRepo CustodyRepository) error {
		day, err := txRepo.FindDayByID(ctx, dayID)
		if err != nil {
			return errors.New("سجل العهدة غير موجود")
		}
		if err := enforceCustodyBranchMatch(branchID, day.BranchID); err != nil {
			return err
		}
		if err := txRepo.LockBranchDays(ctx, day.BranchID); err != nil {
			return err
		}
		day, err = txRepo.FindDayByID(ctx, dayID)
		if err != nil {
			return errors.New("سجل العهدة غير موجود")
		}

		expense := &CustodyExpense{
			ID:                uuid.New(),
			CustodyDayID:      dayID,
			Category:          req.Category,
			Amount:            req.Amount,
			RecipientName:     req.RecipientName,
			ExportNumber:      req.ExportNumber,
			ImageURL:          cleanImg,
			CreatedByID:       adminID,
			CreatedByName:     adminName,
			CreatedByUsername: adminUsername,
			CreatedAt:         time.Now(),
		}

		if err := txRepo.CreateExpense(ctx, expense); err != nil {
			return err
		}

		logEntry := &CustodyLog{
			BranchID:      day.BranchID,
			CustodyDayID:  day.ID,
			Date:          day.Date,
			ActionType:    "ADD_EXPENSE",
			Category:      req.Category,
			Amount:        req.Amount,
			Description:   fmt.Sprintf("إضافة مصروف: %s - %.2f", req.Category, req.Amount),
			RecipientName: req.RecipientName,
			ExportNumber:  req.ExportNumber,
			ImageURL:      cleanImg,
			AdminID:       adminID,
			AdminName:     adminName,
			AdminUsername: adminUsername,
			CreatedAt:     time.Now(),
		}
		if err := txRepo.CreateLog(ctx, logEntry); err != nil {
			return err
		}

		if updatedDay, err := s.cascadeRecalculateChainWithRepo(ctx, txRepo, day.BranchID, day.Date); err != nil {
			return err
		} else if updatedDay != nil && updatedDay.ID == day.ID {
			day = updatedDay
		} else {
			day.Expenses = append(day.Expenses, *expense)
			s.recomputeClosing(day)
			if err := txRepo.UpdateDay(ctx, day); err != nil {
				return err
			}
		}
		resultDay = day
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.toResponse(resultDay), nil
}

func (s *custodyService) UpdateExpense(ctx context.Context, expenseID uuid.UUID, branchID *uuid.UUID, req UpdateCustodyExpenseRequest, adminID *uuid.UUID, adminName, adminUsername string) (*CustodyDayResponse, error) {
	if req.Amount != nil {
		if err := validateCustodyAmount(*req.Amount, false); err != nil {
			return nil, err
		}
	}
	var sanitizedImg *string
	if req.ImageURL != nil {
		cleanImg, err := s.sanitizeImageURL(*req.ImageURL)
		if err != nil {
			return nil, err
		}
		sanitizedImg = &cleanImg
	}
	var cleanNewDate string
	if req.Date != nil && *req.Date != "" {
		d, err := validateCustodyDate(*req.Date)
		if err != nil {
			return nil, err
		}
		cleanNewDate = d
	}

	var resultDay *CustodyDay
	err := s.repo.WithTransaction(ctx, func(txRepo CustodyRepository) error {
		expense, err := txRepo.FindExpenseByID(ctx, expenseID)
		if err != nil {
			return errors.New("المصروف غير موجود")
		}

		day, err := txRepo.FindDayByID(ctx, expense.CustodyDayID)
		if err != nil {
			return errors.New("سجل العهدة غير موجود")
		}
		if err := enforceCustodyBranchMatch(branchID, day.BranchID); err != nil {
			return err
		}
		if err := txRepo.LockBranchDays(ctx, day.BranchID); err != nil {
			return err
		}

		expense, err = txRepo.FindExpenseByID(ctx, expenseID)
		if err != nil {
			return errors.New("المصروف غير موجود")
		}

		oldAmount := expense.Amount
		oldRecipient := expense.RecipientName
		oldDate := day.Date

		if req.Category != nil && *req.Category != "" {
			expense.Category = *req.Category
		}
		if req.Amount != nil {
			expense.Amount = *req.Amount
		}
		if req.RecipientName != nil {
			expense.RecipientName = *req.RecipientName
		}
		if sanitizedImg != nil {
			expense.ImageURL = *sanitizedImg
		}
		if req.ExportNumber != nil {
			expense.ExportNumber = *req.ExportNumber
		}
		if req.IsExcluded != nil {
			expense.IsExcluded = *req.IsExcluded
		}

		dateChanged := cleanNewDate != "" && cleanNewDate != day.Date
		var targetDay *CustodyDay

		if dateChanged {
			targetDay, err = txRepo.FindDayByDate(ctx, day.BranchID, cleanNewDate)
			if err != nil || targetDay == nil {
				var openingBalance float64
				prevDay, errPrev := txRepo.FindPreviousDay(ctx, day.BranchID, cleanNewDate)
				if errPrev == nil && prevDay != nil {
					s.recomputeClosing(prevDay)
					openingBalance = prevDay.ClosingBalance
				}
				targetDay = &CustodyDay{
					ID:             uuid.New(),
					BranchID:       day.BranchID,
					Date:           cleanNewDate,
					OpeningBalance: openingBalance,
					ClosingBalance: openingBalance,
					CreatedAt:      time.Now(),
					UpdatedAt:      time.Now(),
				}
				if err := txRepo.CreateDay(ctx, targetDay); err != nil {
					return err
				}
			}
			expense.CustodyDayID = targetDay.ID
		}

		if err := txRepo.UpdateExpense(ctx, expense); err != nil {
			return err
		}

		desc := fmt.Sprintf("تعديل مصروف (%s): من %.2f إلى %.2f (مستلم: %s -> %s)", expense.Category, oldAmount, expense.Amount, oldRecipient, expense.RecipientName)
		if dateChanged {
			desc += fmt.Sprintf(" - نقل التاريخ من %s إلى %s", oldDate, cleanNewDate)
		}

		logEntry := &CustodyLog{
			BranchID:      day.BranchID,
			CustodyDayID:  expense.CustodyDayID,
			Date:          day.Date,
			ActionType:    "UPDATE_EXPENSE",
			Category:      expense.Category,
			Amount:        expense.Amount,
			Description:   desc,
			RecipientName: expense.RecipientName,
			ExportNumber:  expense.ExportNumber,
			ImageURL:      expense.ImageURL,
			AdminID:       adminID,
			AdminName:     adminName,
			AdminUsername: adminUsername,
			CreatedAt:     time.Now(),
		}
		if dateChanged {
			logEntry.Date = cleanNewDate
		}
		if err := txRepo.CreateLog(ctx, logEntry); err != nil {
			return err
		}

		refreshedOldDay, err := txRepo.FindDayByID(ctx, day.ID)
		if err == nil && refreshedOldDay != nil {
			s.recomputeClosing(refreshedOldDay)
			if err := txRepo.UpdateDay(ctx, refreshedOldDay); err != nil {
				return err
			}
		}

		earliestDate := day.Date
		if dateChanged && targetDay != nil {
			refreshedTargetDay, err := txRepo.FindDayByID(ctx, targetDay.ID)
			if err == nil && refreshedTargetDay != nil {
				s.recomputeClosing(refreshedTargetDay)
				if err := txRepo.UpdateDay(ctx, refreshedTargetDay); err != nil {
					return err
				}
			}
			if cleanNewDate < earliestDate {
				earliestDate = cleanNewDate
			}
		}

		if _, err := s.cascadeRecalculateChainWithRepo(ctx, txRepo, day.BranchID, earliestDate); err != nil {
			return err
		}

		updatedReturnDay, err := txRepo.FindDayByID(ctx, expense.CustodyDayID)
		if err == nil && updatedReturnDay != nil {
			resultDay = updatedReturnDay
			return nil
		}
		resultDay = day
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.toResponse(resultDay), nil
}

func (s *custodyService) DeleteExpense(ctx context.Context, expenseID uuid.UUID, branchID *uuid.UUID, adminID *uuid.UUID, adminName, adminUsername string) (*CustodyDayResponse, error) {
	var resultDay *CustodyDay
	err := s.repo.WithTransaction(ctx, func(txRepo CustodyRepository) error {
		expense, err := txRepo.FindExpenseByID(ctx, expenseID)
		if err != nil {
			return errors.New("المصروف غير موجود")
		}

		day, err := txRepo.FindDayByID(ctx, expense.CustodyDayID)
		if err != nil {
			return errors.New("سجل العهدة غير موجود")
		}
		if err := enforceCustodyBranchMatch(branchID, day.BranchID); err != nil {
			return err
		}
		if err := txRepo.LockBranchDays(ctx, day.BranchID); err != nil {
			return err
		}

		if err := txRepo.DeleteExpense(ctx, expenseID); err != nil {
			return err
		}

		logEntry := &CustodyLog{
			BranchID:      day.BranchID,
			CustodyDayID:  day.ID,
			Date:          day.Date,
			ActionType:    "DELETE_EXPENSE",
			Category:      expense.Category,
			Amount:        expense.Amount,
			Description:   fmt.Sprintf("حذف مصروف: %s - %.2f", expense.Category, expense.Amount),
			RecipientName: expense.RecipientName,
			AdminID:       adminID,
			AdminName:     adminName,
			AdminUsername: adminUsername,
			CreatedAt:     time.Now(),
		}
		if err := txRepo.CreateLog(ctx, logEntry); err != nil {
			return err
		}

		if updatedDay, err := s.cascadeRecalculateChainWithRepo(ctx, txRepo, day.BranchID, day.Date); err != nil {
			return err
		} else if updatedDay != nil && updatedDay.ID == day.ID {
			resultDay = updatedDay
			return nil
		}

		refreshedDay, err := txRepo.FindDayByID(ctx, expense.CustodyDayID)
		if err != nil {
			return err
		}
		s.recomputeClosing(refreshedDay)
		if err := txRepo.UpdateDay(ctx, refreshedDay); err != nil {
			return err
		}
		resultDay = refreshedDay
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.toResponse(resultDay), nil
}

func (s *custodyService) GetLogs(ctx context.Context, filter CustodyLogFilter) ([]CustodyLog, int64, error) {
	return s.repo.FindLogs(ctx, filter)
}

func (s *custodyService) DeleteLog(ctx context.Context, id uuid.UUID, branchID *uuid.UUID, adminID *uuid.UUID, adminName, adminUsername string) error {
	return s.repo.WithTransaction(ctx, func(txRepo CustodyRepository) error {
		logEntry, err := txRepo.FindLogByID(ctx, id)
		if err != nil {
			return errors.New("سجل التدقيق غير موجود")
		}
		if err := enforceCustodyBranchMatch(branchID, logEntry.BranchID); err != nil {
			return err
		}
		if err := txRepo.LockBranchDays(ctx, logEntry.BranchID); err != nil {
			return err
		}
		// Delete first inside transaction (checks RowsAffected) so concurrent deletes cannot double-subtract.
		if err := txRepo.DeleteLog(ctx, id); err != nil {
			return errors.New("سجل التدقيق غير موجود")
		}

		day, err := txRepo.FindDayByID(ctx, logEntry.CustodyDayID)
		if err == nil && day != nil {
			switch logEntry.ActionType {
			case "ADD_CUSTODY":
				day.AddedAmount -= logEntry.Amount
				if day.AddedAmount < 0 {
					day.AddedAmount = 0
				}
			}
			s.recomputeClosing(day)
			if err := txRepo.UpdateDay(ctx, day); err != nil {
				return err
			}
			if _, err := s.cascadeRecalculateChainWithRepo(ctx, txRepo, day.BranchID, day.Date); err != nil {
				return err
			}
		}
		return nil
	})
}
