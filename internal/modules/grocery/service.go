package grocery

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
)

const maxGroceryAmount = 10_000_000.0

type StorageProvider interface {
	SaveBase64Image(base64Str string, category string) (string, error)
}

type CallerInfo struct {
	ID   *uuid.UUID
	Name string
	Role string
}

type GroceryService interface {
	List(ctx context.Context, branchID *uuid.UUID, ownerID uuid.UUID, txType string, limit int) (*GroceryListResponse, error)
	Create(ctx context.Context, branchID *uuid.UUID, req CreateGroceryTransactionRequest, caller CallerInfo) (*GroceryTransaction, error)
	Update(ctx context.Context, id uuid.UUID, branchID *uuid.UUID, ownerID uuid.UUID, req UpdateGroceryTransactionRequest) (*GroceryTransaction, error)
	Delete(ctx context.Context, id uuid.UUID, branchID *uuid.UUID, ownerID uuid.UUID) error
}

type groceryService struct {
	repo    GroceryRepository
	storage StorageProvider
}

func NewGroceryService(repo GroceryRepository, storage StorageProvider) GroceryService {
	return &groceryService{repo: repo, storage: storage}
}

func validateGroceryAmount(amount float64) error {
	if math.IsNaN(amount) || math.IsInf(amount, 0) || amount <= 0 || amount > maxGroceryAmount {
		return errors.New("المبلغ غير صالح — يجب أن يكون أكبر من صفر")
	}
	return nil
}

func normalizeGroceryType(t string) (string, error) {
	u := strings.ToUpper(strings.TrimSpace(t))
	if u != "PURCHASE" && u != "PAYMENT" {
		return "", errors.New("نوع العملية غير صالح (يجب أن يكون PURCHASE أو PAYMENT)")
	}
	return u, nil
}

func normalizePaymentMethod(txType, method string) string {
	if txType != "PAYMENT" {
		return ""
	}
	m := strings.ToLower(strings.TrimSpace(method))
	if m == "transfer" || m == "bank" {
		return "transfer"
	}
	return "cash"
}

func defaultRiyadhDate(input string) string {
	trimmed := strings.TrimSpace(input)
	if len(trimmed) == 10 {
		if _, err := time.Parse("2006-01-02", trimmed); err == nil {
			return trimmed
		}
	}
	loc := time.FixedZone("Asia/Riyadh", 3*3600)
	return time.Now().In(loc).Format("2006-01-02")
}

func (s *groceryService) resolveImageURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if strings.HasPrefix(trimmed, "data:image/") && s.storage != nil {
		return s.storage.SaveBase64Image(trimmed, "grocery")
	}
	if strings.HasPrefix(trimmed, "/uploads/") || strings.HasPrefix(trimmed, "uploads/") || strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://") {
		return trimmed, nil
	}
	return "", errors.New("رابط الصورة غير صالح")
}

func enforceBranchMatch(callerBranchID, targetBranchID *uuid.UUID) error {
	if callerBranchID == nil || *callerBranchID == uuid.Nil {
		return nil
	}
	if targetBranchID == nil || *targetBranchID != *callerBranchID {
		return errors.New("غير مصرح بالوصول إلى سجل فرع آخر")
	}
	return nil
}

func enforceOwnerMatch(callerID uuid.UUID, targetOwnerID *uuid.UUID) error {
	if callerID == uuid.Nil {
		return errors.New("غير مصرح بالوصول بدون تحديد هوية المستخدم")
	}
	if targetOwnerID == nil || *targetOwnerID == uuid.Nil || *targetOwnerID != callerID {
		return errors.New("غير مصرح بالوصول إلى حساب بقالة مستخدم آخر")
	}
	return nil
}

func (s *groceryService) List(ctx context.Context, branchID *uuid.UUID, ownerID uuid.UUID, txType string, limit int) (*GroceryListResponse, error) {
	if ownerID == uuid.Nil {
		return nil, errors.New("غير مصرح بالوصول بدون تحديد هوية المستخدم")
	}
	summary, err := s.repo.Summary(ctx, branchID, ownerID)
	if err != nil {
		return nil, err
	}
	txs, err := s.repo.List(ctx, branchID, ownerID, txType, limit)
	if err != nil {
		return nil, err
	}
	if txs == nil {
		txs = []GroceryTransaction{}
	}
	return &GroceryListResponse{
		Summary:      summary,
		Transactions: txs,
	}, nil
}

func (s *groceryService) Create(ctx context.Context, branchID *uuid.UUID, req CreateGroceryTransactionRequest, caller CallerInfo) (*GroceryTransaction, error) {
	if caller.ID == nil || *caller.ID == uuid.Nil {
		return nil, errors.New("غير مصرح بالوصول بدون تحديد هوية المستخدم")
	}
	txType, err := normalizeGroceryType(req.Type)
	if err != nil {
		return nil, err
	}
	if err := validateGroceryAmount(req.Amount); err != nil {
		return nil, err
	}
	imgURL, err := s.resolveImageURL(req.ImageURL)
	if err != nil {
		return nil, err
	}

	ownerID := *caller.ID
	now := time.Now()
	item := &GroceryTransaction{
		ID:            uuid.New(),
		BranchID:      branchID,
		Type:          txType,
		Amount:        math.Round(req.Amount*100) / 100,
		PaymentMethod: normalizePaymentMethod(txType, req.PaymentMethod),
		Description:   strings.TrimSpace(req.Description),
		ImageURL:      imgURL,
		Date:          defaultRiyadhDate(req.Date),
		CreatedByID:   &ownerID,
		CreatedByName: strings.TrimSpace(caller.Name),
		CreatedByRole: strings.TrimSpace(caller.Role),
		CreatedAt:     now,
		UpdatedAt:     now,
	}

	if err := s.repo.WithTransaction(ctx, func(txRepo GroceryRepository) error {
		return txRepo.Create(ctx, item)
	}); err != nil {
		return nil, err
	}
	return item, nil
}

func (s *groceryService) Update(ctx context.Context, id uuid.UUID, branchID *uuid.UUID, ownerID uuid.UUID, req UpdateGroceryTransactionRequest) (*GroceryTransaction, error) {
	if ownerID == uuid.Nil {
		return nil, errors.New("غير مصرح بالوصول بدون تحديد هوية المستخدم")
	}
	var updated *GroceryTransaction
	err := s.repo.WithTransaction(ctx, func(txRepo GroceryRepository) error {
		existing, err := txRepo.FindByID(ctx, id)
		if err != nil {
			return errors.New("سجل البقالة غير موجود")
		}
		if err := enforceBranchMatch(branchID, existing.BranchID); err != nil {
			return err
		}
		if err := enforceOwnerMatch(ownerID, existing.CreatedByID); err != nil {
			return err
		}
		if req.Type != nil {
			txType, err := normalizeGroceryType(*req.Type)
			if err != nil {
				return err
			}
			if txType != strings.ToUpper(strings.TrimSpace(existing.Type)) {
				return errors.New("لا يمكن تغيير نوع العملية بين سحب بضاعة ودفع للبقال")
			}
			existing.Type = txType
		}
		if req.Amount != nil {
			if err := validateGroceryAmount(*req.Amount); err != nil {
				return err
			}
			existing.Amount = math.Round(*req.Amount*100) / 100
		}
		if req.PaymentMethod != nil || req.Type != nil {
			method := existing.PaymentMethod
			if req.PaymentMethod != nil {
				method = *req.PaymentMethod
			}
			existing.PaymentMethod = normalizePaymentMethod(existing.Type, method)
		}
		if req.Description != nil {
			existing.Description = strings.TrimSpace(*req.Description)
		}
		if req.ImageURL != nil {
			imgURL, err := s.resolveImageURL(*req.ImageURL)
			if err != nil {
				return err
			}
			existing.ImageURL = imgURL
		}
		if req.Date != nil && strings.TrimSpace(*req.Date) != "" {
			existing.Date = defaultRiyadhDate(*req.Date)
		}
		existing.UpdatedAt = time.Now()
		if err := txRepo.Update(ctx, existing); err != nil {
			return err
		}
		updated = existing
		return nil
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func (s *groceryService) Delete(ctx context.Context, id uuid.UUID, branchID *uuid.UUID, ownerID uuid.UUID) error {
	if ownerID == uuid.Nil {
		return errors.New("غير مصرح بالوصول بدون تحديد هوية المستخدم")
	}
	return s.repo.WithTransaction(ctx, func(txRepo GroceryRepository) error {
		existing, err := txRepo.FindByID(ctx, id)
		if err != nil {
			return errors.New("سجل البقالة غير موجود")
		}
		if err := enforceBranchMatch(branchID, existing.BranchID); err != nil {
			return err
		}
		if err := enforceOwnerMatch(ownerID, existing.CreatedByID); err != nil {
			return err
		}
		return txRepo.Delete(ctx, id, ownerID)
	})
}
