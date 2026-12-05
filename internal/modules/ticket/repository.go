package ticket

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type SupportTicketRepository interface {
	Create(ctx context.Context, ticket *SupportTicket) error
	Update(ctx context.Context, ticket *SupportTicket) error
	Delete(ctx context.Context, id uuid.UUID) error
	FindByID(ctx context.Context, id uuid.UUID) (*SupportTicket, error)
	FindAll(ctx context.Context, filter SupportTicketFilter) ([]SupportTicket, int64, error)
	FindLatestGeneralComplaintByEmployee(ctx context.Context, employeeID uuid.UUID) (*SupportTicket, error)
	AppendViolationHistoryStep(ctx context.Context, violationID uuid.UUID, stepType, title, details string) error
	VerifyViolationAccess(ctx context.Context, violationID uuid.UUID, employeeID *uuid.UUID, branchID *uuid.UUID) error
	GetEmployeeBranchID(ctx context.Context, empID uuid.UUID) (*uuid.UUID, error)
}

type gormSupportTicketRepository struct {
	db *gorm.DB
}

func NewSupportTicketRepository(db *gorm.DB) SupportTicketRepository {
	return &gormSupportTicketRepository{db: db}
}

func (r *gormSupportTicketRepository) Create(ctx context.Context, ticket *SupportTicket) error {
	return r.db.WithContext(ctx).Create(ticket).Error
}

func (r *gormSupportTicketRepository) Update(ctx context.Context, ticket *SupportTicket) error {
	return r.db.WithContext(ctx).Save(ticket).Error
}

func (r *gormSupportTicketRepository) Delete(ctx context.Context, id uuid.UUID) error {
	return r.db.WithContext(ctx).Delete(&SupportTicket{}, "id = ?", id).Error
}

func (r *gormSupportTicketRepository) hydrateEmployees(ctx context.Context, tickets []SupportTicket) {
	idSet := make(map[uuid.UUID]struct{})
	ids := make([]uuid.UUID, 0, len(tickets))
	for i := range tickets {
		if tickets[i].EmployeeID != nil && *tickets[i].EmployeeID != uuid.Nil {
			if _, ok := idSet[*tickets[i].EmployeeID]; !ok {
				idSet[*tickets[i].EmployeeID] = struct{}{}
				ids = append(ids, *tickets[i].EmployeeID)
			}
		}
	}
	if len(ids) == 0 {
		return
	}

	var rows []struct {
		ID               uuid.UUID `gorm:"column:id"`
		Name             string    `gorm:"column:name"`
		KeyNumber        string    `gorm:"column:key_number"`
		Phone            string    `gorm:"column:phone"`
		PersonalImage    string    `gorm:"column:personal_image"`
		MotorcycleNumber string    `gorm:"column:motorcycle_number"`
		BranchName       string    `gorm:"column:branch_name"`
	}
	if err := r.db.WithContext(ctx).Table("employees").
		Select("employees.id, employees.name, employees.key_number, employees.phone, employees.personal_image, employees.motorcycle_number, COALESCE(branches.name, '') AS branch_name").
		Joins("LEFT JOIN branches ON branches.id = employees.branch_id").
		Where("employees.id IN ?", ids).
		Scan(&rows).Error; err != nil {
		return
	}

	empMap := make(map[uuid.UUID]*TicketEmployeeDTO, len(rows))
	for _, row := range rows {
		empMap[row.ID] = &TicketEmployeeDTO{
			ID:               row.ID,
			Name:             row.Name,
			KeyNumber:        row.KeyNumber,
			Phone:            row.Phone,
			PersonalImage:    row.PersonalImage,
			MotorcycleNumber: row.MotorcycleNumber,
			BranchName:       row.BranchName,
		}
	}

	for i := range tickets {
		if tickets[i].EmployeeID != nil {
			if emp, ok := empMap[*tickets[i].EmployeeID]; ok {
				tickets[i].Employee = emp
			}
		}
	}
}

func (r *gormSupportTicketRepository) FindByID(ctx context.Context, id uuid.UUID) (*SupportTicket, error) {
	var ticket SupportTicket
	err := r.db.WithContext(ctx).First(&ticket, "id = ?", id).Error
	if err != nil {
		return nil, err
	}
	slice := []SupportTicket{ticket}
	r.hydrateEmployees(ctx, slice)
	return &slice[0], nil
}

func (r *gormSupportTicketRepository) FindAll(ctx context.Context, filter SupportTicketFilter) ([]SupportTicket, int64, error) {
	var list []SupportTicket
	var total int64

	q := r.db.WithContext(ctx).Model(&SupportTicket{})

	if filter.BranchID != nil {
		q = q.Where("branch_id = ?", filter.BranchID)
	}
	if filter.EmployeeID != nil {
		q = q.Where("employee_id = ?", filter.EmployeeID)
	}
	if filter.Category != "" {
		q = q.Where("category = ?", filter.Category)
	}
	if filter.Priority != "" {
		q = q.Where("priority = ?", filter.Priority)
	}
	if filter.Status != "" {
		q = q.Where("status = ?", filter.Status)
	}
	if filter.Search != "" {
		s := "%" + strings.TrimSpace(filter.Search) + "%"
		q = q.Where(
			"ticket_number ILIKE ? OR subject ILIKE ? OR description ILIKE ? OR employee_id IN (SELECT id FROM employees WHERE name ILIKE ? OR key_number ILIKE ?)",
			s, s, s, s, s,
		)
	}

	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	page := filter.Page
	if page < 1 {
		page = 1
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = filter.PageSize
	}
	if limit < 1 || limit > 500 {
		limit = 50
	}
	offset := (page - 1) * limit

	err := q.Order("created_at DESC").Offset(offset).Limit(limit).Find(&list).Error
	if err == nil && len(list) > 0 {
		r.hydrateEmployees(ctx, list)
	}
	return list, total, err
}

func (r *gormSupportTicketRepository) FindLatestGeneralComplaintByEmployee(ctx context.Context, employeeID uuid.UUID) (*SupportTicket, error) {
	var ticket SupportTicket
	err := r.db.WithContext(ctx).
		Where("employee_id = ? AND violation_id IS NULL", employeeID).
		Order("created_at DESC").
		First(&ticket).Error
	if err != nil {
		return nil, err
	}
	return &ticket, nil
}

type linkedViolationStep struct {
	Type    string  `json:"type"`
	Title   string  `json:"title"`
	Details string  `json:"details,omitempty"`
	Amount  float64 `json:"amount,omitempty"`
	At      string  `json:"at"`
}

func (r *gormSupportTicketRepository) AppendViolationHistoryStep(ctx context.Context, violationID uuid.UUID, stepType, title, details string) error {
	var row struct {
		HistoryLog string
		Amount     float64
	}
	if err := r.db.WithContext(ctx).
		Table("traffic_violations").
		Select("history_log, amount").
		Where("id = ? AND deleted_at IS NULL", violationID).
		First(&row).Error; err != nil {
		return err
	}

	var steps []linkedViolationStep
	if strings.TrimSpace(row.HistoryLog) != "" {
		_ = json.Unmarshal([]byte(row.HistoryLog), &steps)
	}
	if len(steps) == 0 {
		steps = append(steps, linkedViolationStep{
			Type:    "RECORDED",
			Title:   "تم تسجيل الخصم",
			Amount:  row.Amount,
			At:      time.Now().UTC().Format(time.RFC3339),
		})
	}
	steps = append(steps, linkedViolationStep{
		Type:    stepType,
		Title:   title,
		Details: details,
		At:      time.Now().UTC().Format(time.RFC3339),
	})

	encoded, err := json.Marshal(steps)
	if err != nil {
		return err
	}
	return r.db.WithContext(ctx).
		Table("traffic_violations").
		Where("id = ?", violationID).
		Update("history_log", string(encoded)).Error
}

func (r *gormSupportTicketRepository) VerifyViolationAccess(ctx context.Context, violationID uuid.UUID, employeeID *uuid.UUID, branchID *uuid.UUID) error {
	var row struct {
		EmployeeID *uuid.UUID `gorm:"column:employee_id"`
		BranchID   *uuid.UUID `gorm:"column:branch_id"`
	}
	if err := r.db.WithContext(ctx).
		Table("traffic_violations").
		Select("employee_id, branch_id").
		Where("id = ? AND deleted_at IS NULL", violationID).
		First(&row).Error; err != nil {
		return errors.New("المخالفة غير موجودة")
	}
	if employeeID != nil && *employeeID != uuid.Nil {
		if row.EmployeeID == nil || *row.EmployeeID != *employeeID {
			return errors.New("غير مصرح: المخالفة لا تخص هذا الموظف")
		}
	}
	if branchID != nil && *branchID != uuid.Nil {
		if row.BranchID == nil || *row.BranchID != *branchID {
			return errors.New("غير مصرح: المخالفة تابعة لفرع آخر")
		}
	}
	return nil
}

func (r *gormSupportTicketRepository) GetEmployeeBranchID(ctx context.Context, empID uuid.UUID) (*uuid.UUID, error) {
	var row struct {
		BranchID *uuid.UUID `gorm:"column:branch_id"`
	}
	if err := r.db.WithContext(ctx).
		Table("employees").
		Select("branch_id").
		Where("id = ? AND deleted_at IS NULL", empID).
		First(&row).Error; err != nil {
		return nil, err
	}
	return row.BranchID, nil
}
