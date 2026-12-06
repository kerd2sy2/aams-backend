package hr_legal

import (
	"context"
	"fmt"
	"time"

	"delivery-backend/pkg/database"

	"github.com/google/uuid"
)

// 2. Document
func (r *gormHRLegalRepository) CreateDocument(ctx context.Context, doc *EmployeeDocument) error {
	return r.db.WithContext(ctx).Create(doc).Error
}

func (r *gormHRLegalRepository) UpdateDocument(ctx context.Context, doc *EmployeeDocument) error {
	return r.db.WithContext(ctx).Save(doc).Error
}

func (r *gormHRLegalRepository) DeleteDocument(ctx context.Context, id uuid.UUID) error {
	return r.db.WithContext(ctx).Delete(&EmployeeDocument{}, "id = ?", id).Error
}

func (r *gormHRLegalRepository) FindDocumentByID(ctx context.Context, id uuid.UUID) (*EmployeeDocument, error) {
	var doc EmployeeDocument
	if err := r.db.WithContext(ctx).First(&doc, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &doc, nil
}

func (r *gormHRLegalRepository) FindDocuments(ctx context.Context, filter EmployeeDocumentFilter) ([]EmployeeDocument, int64, error) {
	var list []EmployeeDocument
	var total int64
	db := r.db.WithContext(ctx).Model(&EmployeeDocument{})

	if filter.BranchID != nil && *filter.BranchID != uuid.Nil {
		db = db.Joins("JOIN employees emp ON emp.id = employee_documents.employee_id").
			Where("emp.branch_id = ?", *filter.BranchID)
	}
	if filter.EmployeeID != nil {
		db = db.Where("employee_documents.employee_id = ?", *filter.EmployeeID)
	}
	if filter.DocType != "" {
		db = db.Where("employee_documents.doc_type = ?", filter.DocType)
	}
	if filter.Status != "" {
		db = db.Where("employee_documents.status = ?", filter.Status)
	}
	if filter.Search != "" {
		s := "%" + database.EscapeLike(filter.Search) + "%"
		like := r.likeOp()
		db = db.Where(fmt.Sprintf("(employee_documents.title %s ? OR employee_documents.doc_number %s ?)", like, like), s, s)
	}

	if err := db.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	limit := filter.GetEffectiveLimit()
	page := filter.GetEffectivePage()
	offset := (page - 1) * limit

	err := db.Order("employee_documents.created_at DESC").Offset(offset).Limit(limit).Find(&list).Error
	return list, total, err
}

func (r *gormHRLegalRepository) FindExpiringDocuments(ctx context.Context, days int, branchID *uuid.UUID) ([]EmployeeDocument, error) {
	var list []EmployeeDocument
	futureDate := time.Now().AddDate(0, 0, days)
	db := r.db.WithContext(ctx).Model(&EmployeeDocument{}).
		Where("employee_documents.expiry_date IS NOT NULL AND employee_documents.expiry_date <= ? AND employee_documents.status != 'EXPIRED'", futureDate)
	if branchID != nil && *branchID != uuid.Nil {
		db = db.Joins("JOIN employees emp ON emp.id = employee_documents.employee_id").
			Where("emp.branch_id = ?", *branchID)
	}
	err := db.Order("employee_documents.expiry_date ASC").Find(&list).Error
	return list, err
}

// 3. Bank Account
func (r *gormHRLegalRepository) CreateBankAccount(ctx context.Context, acc *EmployeeBankAccount) error {
	return r.db.WithContext(ctx).Create(acc).Error
}

func (r *gormHRLegalRepository) UpdateBankAccount(ctx context.Context, acc *EmployeeBankAccount) error {
	return r.db.WithContext(ctx).Save(acc).Error
}

func (r *gormHRLegalRepository) DeleteBankAccount(ctx context.Context, id uuid.UUID) error {
	return r.db.WithContext(ctx).Delete(&EmployeeBankAccount{}, "id = ?", id).Error
}

func (r *gormHRLegalRepository) FindBankAccountByID(ctx context.Context, id uuid.UUID) (*EmployeeBankAccount, error) {
	var acc EmployeeBankAccount
	if err := r.db.WithContext(ctx).First(&acc, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &acc, nil
}

func (r *gormHRLegalRepository) FindBankAccounts(ctx context.Context, filter EmployeeBankAccountFilter) ([]EmployeeBankAccount, int64, error) {
	var list []EmployeeBankAccount
	var total int64
	db := r.db.WithContext(ctx).Model(&EmployeeBankAccount{})

	if filter.BranchID != nil && *filter.BranchID != uuid.Nil {
		db = db.Joins("JOIN employees emp ON emp.id = employee_bank_accounts.employee_id").
			Where("emp.branch_id = ?", *filter.BranchID)
	}
	if filter.EmployeeID != nil {
		db = db.Where("employee_bank_accounts.employee_id = ?", *filter.EmployeeID)
	}
	if filter.Search != "" {
		s := "%" + database.EscapeLike(filter.Search) + "%"
		like := r.likeOp()
		db = db.Where(fmt.Sprintf("(employee_bank_accounts.bank_name %s ? OR employee_bank_accounts.iban %s ? OR employee_bank_accounts.account_owner_name %s ?)", like, like, like), s, s, s)
	}

	if err := db.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	limit := filter.GetEffectiveLimit()
	page := filter.GetEffectivePage()
	offset := (page - 1) * limit

	err := db.Order("employee_bank_accounts.is_default DESC, employee_bank_accounts.created_at DESC").Offset(offset).Limit(limit).Find(&list).Error
	return list, total, err
}

func (r *gormHRLegalRepository) ClearDefaultBankAccount(ctx context.Context, employeeID uuid.UUID) error {
	return r.db.WithContext(ctx).Model(&EmployeeBankAccount{}).
		Where("employee_id = ?", employeeID).
		Update("is_default", false).Error
}
