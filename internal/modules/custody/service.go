package custody

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
)

// StorageProvider abstracts base64 image persistence to disk/object storage.
type StorageProvider interface {
	SaveBase64Image(base64Str string, category string) (string, error)
}

type CustodyService interface {
	List(ctx context.Context, branchID *uuid.UUID) ([]CustodyDayResponse, error)
	Create(ctx context.Context, req CreateCustodyDayRequest, adminID *uuid.UUID, adminName, adminUsername string) (*CustodyDayResponse, error)
	AddAmount(ctx context.Context, req AddCustodyAmountRequest, adminID *uuid.UUID, adminName, adminUsername string) (*CustodyDayResponse, error)
	AddExpense(ctx context.Context, dayID uuid.UUID, branchID *uuid.UUID, req CreateCustodyExpenseRequest, adminID *uuid.UUID, adminName, adminUsername string) (*CustodyDayResponse, error)
	UpdateExpense(ctx context.Context, expenseID uuid.UUID, branchID *uuid.UUID, req UpdateCustodyExpenseRequest, adminID *uuid.UUID, adminName, adminUsername string) (*CustodyDayResponse, error)
	DeleteExpense(ctx context.Context, expenseID uuid.UUID, branchID *uuid.UUID, adminID *uuid.UUID, adminName, adminUsername string) (*CustodyDayResponse, error)
	GetLogs(ctx context.Context, filter CustodyLogFilter) ([]CustodyLog, int64, error)
	DeleteLog(ctx context.Context, id uuid.UUID, branchID *uuid.UUID, adminID *uuid.UUID, adminName, adminUsername string) error
	SetLedgerImage(ctx context.Context, branchID *uuid.UUID, req SetLedgerImageRequest, adminID *uuid.UUID, adminName, adminUsername string) (*CustodyDayResponse, error)
}

type custodyService struct {
	repo    CustodyRepository
	storage StorageProvider
}

func NewCustodyService(repo CustodyRepository) CustodyService {
	return &custodyService{repo: repo}
}

func NewCustodyServiceWithStorage(repo CustodyRepository, storage StorageProvider) CustodyService {
	return &custodyService{repo: repo, storage: storage}
}

// List returns custody days in descending date order as a pure read-only O(N) in-memory pass.
func (s *custodyService) List(ctx context.Context, branchID *uuid.UUID) ([]CustodyDayResponse, error) {
	days, err := s.repo.FindAll(ctx, branchID)
	if err != nil {
		return nil, err
	}
	if len(days) == 0 {
		return []CustodyDayResponse{}, nil
	}

	sort.Slice(days, func(i, j int) bool {
		return days[i].Date < days[j].Date
	})

	branchLastClosing := make(map[string]float64)
	branchHasPrev := make(map[string]bool)

	for i := range days {
		day := &days[i]
		bKey := "default"
		if day.BranchID != nil {
			bKey = day.BranchID.String()
		}
		if branchHasPrev[bKey] {
			day.OpeningBalance = branchLastClosing[bKey]
		}
		s.recomputeClosing(day)
		branchLastClosing[bKey] = day.ClosingBalance
		branchHasPrev[bKey] = true
	}

	sort.Slice(days, func(i, j int) bool {
		return days[i].Date > days[j].Date
	})

	result := make([]CustodyDayResponse, 0, len(days))
	for i := range days {
		result = append(result, *s.toResponse(&days[i]))
	}
	return result, nil
}

func (s *custodyService) Create(ctx context.Context, req CreateCustodyDayRequest, adminID *uuid.UUID, adminName, adminUsername string) (*CustodyDayResponse, error) {
	cleanDate, err := validateCustodyDate(req.Date)
	if err != nil {
		return nil, err
	}
	req.Date = cleanDate
	if err := validateCustodyAmount(req.AddedAmount, true); err != nil {
		return nil, err
	}
	cleanImg, err := s.sanitizeImageURL(req.ImageURL)
	if err != nil {
		return nil, err
	}
	if req.BranchID == nil {
		primaryID := uuid.MustParse("0b52c83c-4a37-4950-8040-fcb00fa718b3")
		req.BranchID = &primaryID
	}

	var resultDay *CustodyDay
	err = s.repo.WithTransaction(ctx, func(txRepo CustodyRepository) error {
		if err := txRepo.LockBranchDays(ctx, req.BranchID); err != nil {
			return err
		}
		existing, err := txRepo.FindDayByDate(ctx, req.BranchID, req.Date)
		if err == nil && existing != nil {
			return errors.New("يوجد سجل عهدة مسجل بالفعل لهذا اليوم")
		}

		var openingBalance float64
		prevDay, err := txRepo.FindPreviousDay(ctx, req.BranchID, req.Date)
		if err == nil && prevDay != nil {
			s.recomputeClosing(prevDay)
			openingBalance = prevDay.ClosingBalance
		}

		day := &CustodyDay{
			ID:             uuid.New(),
			BranchID:       req.BranchID,
			Date:           req.Date,
			OpeningBalance: openingBalance,
			AddedAmount:    req.AddedAmount,
			ClosingBalance: openingBalance + req.AddedAmount,
			CreatedAt:      time.Now(),
			UpdatedAt:      time.Now(),
		}

		if err := txRepo.CreateDay(ctx, day); err != nil {
			return err
		}

		if req.AddedAmount > 0 {
			methodLabel := formatCustodyMethodSuffix(req.PaymentMethod)
			logEntry := &CustodyLog{
				BranchID:      day.BranchID,
				CustodyDayID:  day.ID,
				Date:          day.Date,
				ActionType:    "ADD_CUSTODY",
				Category:      "custody",
				Amount:        req.AddedAmount,
				Description:   fmt.Sprintf("إضافة عهدة افتتاحية%s بقيمة %.2f", methodLabel, req.AddedAmount),
				ImageURL:      cleanImg,
				AdminID:       adminID,
				AdminName:     adminName,
				AdminUsername: adminUsername,
				CreatedAt:     time.Now(),
			}
			if err := txRepo.CreateLog(ctx, logEntry); err != nil {
				return err
			}
		}

		if updatedDay, err := s.cascadeRecalculateChainWithRepo(ctx, txRepo, req.BranchID, req.Date); err != nil {
			return err
		} else if updatedDay != nil && updatedDay.ID == day.ID {
			day = updatedDay
		}
		resultDay = day
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.toResponse(resultDay), nil
}

func (s *custodyService) AddAmount(ctx context.Context, req AddCustodyAmountRequest, adminID *uuid.UUID, adminName, adminUsername string) (*CustodyDayResponse, error) {
	if err := validateCustodyAmount(req.AddedAmount, false); err != nil {
		return nil, err
	}
	cleanImg, err := s.sanitizeImageURL(req.ImageURL)
	if err != nil {
		return nil, err
	}

	var resultDay *CustodyDay
	err = s.repo.WithTransaction(ctx, func(txRepo CustodyRepository) error {
		day, err := txRepo.FindDayByID(ctx, req.CustodyDayID)
		if err != nil {
			return errors.New("سجل العهدة غير موجود")
		}
		if err := enforceCustodyBranchMatch(req.BranchID, day.BranchID); err != nil {
			return err
		}
		if err := txRepo.LockBranchDays(ctx, day.BranchID); err != nil {
			return err
		}
		day, err = txRepo.FindDayByID(ctx, req.CustodyDayID)
		if err != nil {
			return errors.New("سجل العهدة غير موجود")
		}

		day.AddedAmount += req.AddedAmount
		s.recomputeClosing(day)

		if err := txRepo.UpdateDay(ctx, day); err != nil {
			return err
		}

		methodLabel := formatCustodyMethodSuffix(req.PaymentMethod)
		logEntry := &CustodyLog{
			BranchID:      day.BranchID,
			CustodyDayID:  day.ID,
			Date:          day.Date,
			ActionType:    "ADD_CUSTODY",
			Category:      "custody",
			Amount:        req.AddedAmount,
			Description:   fmt.Sprintf("إضافة عهدة%s بقيمة %.2f", methodLabel, req.AddedAmount),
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
		}
		resultDay = day
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.toResponse(resultDay), nil
}

func (s *custodyService) SetLedgerImage(ctx context.Context, branchID *uuid.UUID, req SetLedgerImageRequest, adminID *uuid.UUID, adminName, adminUsername string) (*CustodyDayResponse, error) {
	cleanDate, err := validateCustodyDate(req.Date)
	if err != nil {
		return nil, err
	}
	if branchID == nil || *branchID == uuid.Nil {
		return nil, errors.New("يرجى تحديد الفرع لرفع صورة الدفتر")
	}
	cleanImg, err := s.sanitizeImageURL(req.ImageURL)
	if err != nil {
		return nil, err
	}

	var resultDay *CustodyDay
	err = s.repo.WithTransaction(ctx, func(txRepo CustodyRepository) error {
		if err := txRepo.LockBranchDays(ctx, branchID); err != nil {
			return err
		}
		day, err := txRepo.FindDayByDate(ctx, branchID, cleanDate)
		if err != nil {
			day = &CustodyDay{
				BranchID: branchID,
				Date:     cleanDate,
			}
			if prev, errPrev := txRepo.FindPreviousDay(ctx, branchID, cleanDate); errPrev == nil && prev != nil {
				s.recomputeClosing(prev)
				day.OpeningBalance = prev.ClosingBalance
			}
			day.ClosingBalance = day.OpeningBalance
			day.LedgerImageURL = cleanImg
			if errCreate := txRepo.CreateDay(ctx, day); errCreate != nil {
				return errCreate
			}
		} else {
			day.LedgerImageURL = cleanImg
			if errUpdate := txRepo.UpdateDay(ctx, day); errUpdate != nil {
				return errUpdate
			}
		}
		s.recomputeClosing(day)
		resultDay = day
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.toResponse(resultDay), nil
}
