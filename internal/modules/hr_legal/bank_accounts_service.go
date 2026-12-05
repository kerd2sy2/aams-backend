package hr_legal

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

func (s *hrLegalService) CreateBankAccount(ctx context.Context, req CreateEmployeeBankAccountRequest) (*EmployeeBankAccount, error) {
	acc := &EmployeeBankAccount{
		ID:               uuid.New(),
		EmployeeID:       req.EmployeeID,
		BankName:         req.BankName,
		IBAN:             req.IBAN,
		AccountOwnerName: req.AccountOwnerName,
		IsDefault:        req.IsDefault,
	}

	err := s.repo.WithTransaction(ctx, func(txRepo HRLegalRepository) error {
		if req.IsDefault {
			if err := txRepo.ClearDefaultBankAccount(ctx, req.EmployeeID); err != nil {
				return err
			}
		}
		return txRepo.CreateBankAccount(ctx, acc)
	})
	if err != nil {
		return nil, err
	}
	return s.repo.FindBankAccountByID(ctx, acc.ID)
}

func (s *hrLegalService) UpdateBankAccount(ctx context.Context, id uuid.UUID, req UpdateEmployeeBankAccountRequest) (*EmployeeBankAccount, error) {
	err := s.repo.WithTransaction(ctx, func(txRepo HRLegalRepository) error {
		acc, err := txRepo.FindBankAccountByID(ctx, id)
		if err != nil {
			return errors.New("الحساب البنكي غير موجود")
		}

		if req.BankName != nil {
			acc.BankName = *req.BankName
		}
		if req.IBAN != nil {
			acc.IBAN = *req.IBAN
		}
		if req.AccountOwnerName != nil {
			acc.AccountOwnerName = *req.AccountOwnerName
		}
		if req.IsDefault != nil && *req.IsDefault {
			if err := txRepo.ClearDefaultBankAccount(ctx, acc.EmployeeID); err != nil {
				return err
			}
			acc.IsDefault = true
		} else if req.IsDefault != nil {
			acc.IsDefault = *req.IsDefault
		}

		return txRepo.UpdateBankAccount(ctx, acc)
	})
	if err != nil {
		return nil, err
	}
	return s.repo.FindBankAccountByID(ctx, id)
}

func (s *hrLegalService) DeleteBankAccount(ctx context.Context, id uuid.UUID) error {
	return s.repo.DeleteBankAccount(ctx, id)
}

func (s *hrLegalService) GetBankAccountByID(ctx context.Context, id uuid.UUID) (*EmployeeBankAccount, error) {
	return s.repo.FindBankAccountByID(ctx, id)
}

func (s *hrLegalService) GetAllBankAccounts(ctx context.Context, filter EmployeeBankAccountFilter) ([]EmployeeBankAccount, int64, error) {
	return s.repo.FindBankAccounts(ctx, filter)
}
