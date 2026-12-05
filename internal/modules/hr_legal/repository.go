package hr_legal

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

type HRLegalRepository interface {
	WithTransaction(ctx context.Context, fn func(txRepo HRLegalRepository) error) error

	// Investigation
	CreateInvestigation(ctx context.Context, inv *Investigation) error
	UpdateInvestigation(ctx context.Context, inv *Investigation) error
	DeleteInvestigation(ctx context.Context, id uuid.UUID) error
	FindInvestigations(ctx context.Context, branchID *uuid.UUID) ([]Investigation, error)
	FindInvestigationByID(ctx context.Context, id uuid.UUID) (*Investigation, error)
	FindInvestigationByIDForUpdate(ctx context.Context, id uuid.UUID) (*Investigation, error)
	FindEmployeeAdvances(ctx context.Context, empID uuid.UUID) ([]Investigation, error)
	FindDefaultAdminForBranch(ctx context.Context, branchID *uuid.UUID) (uuid.UUID, error)
	FindEmployeePushInfo(ctx context.Context, empID uuid.UUID) (name string, branchID *uuid.UUID, fcmToken string, lang string)
	FindBranchSupervisorPushTokens(ctx context.Context, branchID *uuid.UUID) (supervisorEmpIDs []uuid.UUID, tokens []string)
	CountPendingInvestigations(ctx context.Context, branchID *uuid.UUID) (int64, error)

	// Document
	CreateDocument(ctx context.Context, doc *EmployeeDocument) error
	UpdateDocument(ctx context.Context, doc *EmployeeDocument) error
	DeleteDocument(ctx context.Context, id uuid.UUID) error
	FindDocumentByID(ctx context.Context, id uuid.UUID) (*EmployeeDocument, error)
	FindDocuments(ctx context.Context, filter EmployeeDocumentFilter) ([]EmployeeDocument, int64, error)
	FindExpiringDocuments(ctx context.Context, days int, branchID *uuid.UUID) ([]EmployeeDocument, error)

	// Bank Account
	CreateBankAccount(ctx context.Context, acc *EmployeeBankAccount) error
	UpdateBankAccount(ctx context.Context, acc *EmployeeBankAccount) error
	DeleteBankAccount(ctx context.Context, id uuid.UUID) error
	FindBankAccountByID(ctx context.Context, id uuid.UUID) (*EmployeeBankAccount, error)
	FindBankAccounts(ctx context.Context, filter EmployeeBankAccountFilter) ([]EmployeeBankAccount, int64, error)
	ClearDefaultBankAccount(ctx context.Context, employeeID uuid.UUID) error

	// Leave Request
	CreateLeaveRequest(ctx context.Context, req *LeaveRequest) error
	UpdateLeaveRequest(ctx context.Context, req *LeaveRequest) error
	DeleteLeaveRequest(ctx context.Context, id uuid.UUID) error
	FindLeaveRequestByID(ctx context.Context, id uuid.UUID) (*LeaveRequest, error)
	FindLeaveRequests(ctx context.Context, filter LeaveRequestFilter) ([]LeaveRequest, int64, error)
	CountPendingLeaveRequests(ctx context.Context, branchID *uuid.UUID) (int64, error)

	// Traffic Violation
	CreateViolation(ctx context.Context, v *TrafficViolation) error
	UpdateViolation(ctx context.Context, v *TrafficViolation) error
	DeleteViolation(ctx context.Context, id uuid.UUID) error
	FindViolationByID(ctx context.Context, id uuid.UUID) (*TrafficViolation, error)
	FindViolationByIDForUpdate(ctx context.Context, id uuid.UUID) (*TrafficViolation, error)
	FindViolations(ctx context.Context, filter TrafficViolationFilter) ([]TrafficViolation, int64, float64, float64, error)
	GetEmployeeInfo(ctx context.Context, empID uuid.UUID) (*EmployeeInfo, error)
	SaveNotification(ctx context.Context, empID uuid.UUID, branchID *uuid.UUID, title, body, notifType string) error

	// Fuel Log
	CreateFuelLog(ctx context.Context, log *FuelLog) error
	UpdateFuelLog(ctx context.Context, log *FuelLog) error
	DeleteFuelLog(ctx context.Context, id uuid.UUID) error
	FindFuelLogByID(ctx context.Context, id uuid.UUID) (*FuelLog, error)
	FindFuelLogs(ctx context.Context, filter FuelLogFilter) ([]FuelLog, int64, error)
}

type gormHRLegalRepository struct {
	db *gorm.DB
}

func NewHRLegalRepository(db *gorm.DB) HRLegalRepository {
	return &gormHRLegalRepository{db: db}
}

func (r *gormHRLegalRepository) WithTransaction(ctx context.Context, fn func(txRepo HRLegalRepository) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(&gormHRLegalRepository{db: tx})
	})
}

func (r *gormHRLegalRepository) likeOp() string {
	if r.db.Name() == "postgres" {
		return "ILIKE"
	}
	return "LIKE"
}

// 1. Investigation
func (r *gormHRLegalRepository) CreateInvestigation(ctx context.Context, inv *Investigation) error {
	return r.db.WithContext(ctx).Create(inv).Error
}

func (r *gormHRLegalRepository) UpdateInvestigation(ctx context.Context, inv *Investigation) error {
	return r.db.WithContext(ctx).Save(inv).Error
}

func (r *gormHRLegalRepository) DeleteInvestigation(ctx context.Context, id uuid.UUID) error {
	return r.db.WithContext(ctx).Where("id = ?", id).Delete(&Investigation{}).Error
}

func (r *gormHRLegalRepository) FindInvestigations(ctx context.Context, branchID *uuid.UUID) ([]Investigation, error) {
	var list []Investigation
	selectCols := `investigations.*,
		COALESCE(NULLIF(investigations.employee_name, ''), emp.name, '') AS employee_name,
		COALESCE(NULLIF(investigations.national_id, ''), emp.national_id, '') AS national_id,
		COALESCE(NULLIF(investigations.supervisor_name, ''), adm.name, sup_emp.name, '') AS supervisor_name`

	query := r.db.WithContext(ctx).
		Table("investigations").
		Select(selectCols).
		Joins("LEFT JOIN employees emp ON emp.id = investigations.employee_id").
		Joins("LEFT JOIN admins adm ON adm.id = investigations.supervisor_id").
		Joins("LEFT JOIN employees sup_emp ON sup_emp.id = investigations.supervisor_id").
		Where("investigations.deleted_at IS NULL").
		Order("investigations.created_at DESC")

	if branchID != nil {
		query = query.Where("(emp.branch_id = ? OR investigations.supervisor_id IN (SELECT id FROM admins WHERE branch_id = ?) OR investigations.supervisor_id IN (SELECT id FROM employees WHERE branch_id = ?))", *branchID, *branchID, *branchID)
	}

	err := query.Find(&list).Error
	return list, err
}

func (r *gormHRLegalRepository) FindInvestigationByID(ctx context.Context, id uuid.UUID) (*Investigation, error) {
	var inv Investigation
	selectCols := `investigations.*,
		COALESCE(NULLIF(investigations.employee_name, ''), emp.name, '') AS employee_name,
		COALESCE(NULLIF(investigations.national_id, ''), emp.national_id, '') AS national_id,
		COALESCE(NULLIF(investigations.supervisor_name, ''), adm.name, sup_emp.name, '') AS supervisor_name`

	err := r.db.WithContext(ctx).
		Table("investigations").
		Select(selectCols).
		Joins("LEFT JOIN employees emp ON emp.id = investigations.employee_id").
		Joins("LEFT JOIN admins adm ON adm.id = investigations.supervisor_id").
		Joins("LEFT JOIN employees sup_emp ON sup_emp.id = investigations.supervisor_id").
		Where("investigations.id = ? AND investigations.deleted_at IS NULL", id).
		First(&inv).Error

	if err != nil {
		return nil, err
	}
	return &inv, nil
}

func (r *gormHRLegalRepository) FindInvestigationByIDForUpdate(ctx context.Context, id uuid.UUID) (*Investigation, error) {
	var inv Investigation
	q := r.db.WithContext(ctx).Where("id = ? AND deleted_at IS NULL", id)
	if r.db.Name() == "postgres" {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := q.First(&inv).Error; err != nil {
		return nil, err
	}
	return &inv, nil
}

func (r *gormHRLegalRepository) FindDefaultAdminForBranch(ctx context.Context, branchID *uuid.UUID) (uuid.UUID, error) {
	var row struct {
		ID uuid.UUID `gorm:"column:id"`
	}
	if branchID != nil && *branchID != uuid.Nil {
		if err := r.db.WithContext(ctx).
			Table("admins").
			Select("id").
			Where("deleted_at IS NULL AND branch_id = ?", *branchID).
			Order("created_at ASC").
			First(&row).Error; err == nil && row.ID != uuid.Nil {
			return row.ID, nil
		}
	}
	if err := r.db.WithContext(ctx).
		Table("admins").
		Select("id").
		Where("deleted_at IS NULL").
		Order("CASE WHEN UPPER(role) = 'SUPER_ADMIN' THEN 0 WHEN UPPER(role) = 'ADMIN' THEN 1 ELSE 2 END, created_at ASC").
		First(&row).Error; err == nil && row.ID != uuid.Nil {
		return row.ID, nil
	}
	return uuid.Nil, errors.New("لا يوجد حساب إداري متاح لاستلام الطلب")
}

func (r *gormHRLegalRepository) FindEmployeeAdvances(ctx context.Context, empID uuid.UUID) ([]Investigation, error) {
	var list []Investigation
	err := r.db.WithContext(ctx).
		Table("investigations").
		Where("deleted_at IS NULL AND employee_id = ? AND type IN ?", empID, []string{"advance", "internet_advance"}).
		Order("created_at DESC").
		Find(&list).Error
	return list, err
}

func (r *gormHRLegalRepository) CountPendingInvestigations(ctx context.Context, branchID *uuid.UUID) (int64, error) {
	var count int64
	q := r.db.WithContext(ctx).Table("investigations").
		Where("investigations.status = ? AND investigations.deleted_at IS NULL", "pending")
	if branchID != nil && *branchID != uuid.Nil {
		q = q.Joins("LEFT JOIN employees emp ON emp.id = investigations.employee_id").
			Where("emp.branch_id = ?", *branchID)
	}
	err := q.Count(&count).Error
	return count, err
}
