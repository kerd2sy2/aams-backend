package attendance

import (
	"context"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type AttendanceRepository interface {
	Upsert(ctx context.Context, attendance *Attendance) error
	FindByDate(ctx context.Context, date string, branchID *uuid.UUID) ([]Attendance, error)
	FindByMonth(ctx context.Context, monthPrefix string, branchID *uuid.UUID) ([]Attendance, error)
	FindByEmployeeAndDate(ctx context.Context, employeeID uuid.UUID, date string) (*Attendance, error)
	FindByEmployeeAndMonth(ctx context.Context, employeeID uuid.UUID, monthPrefix string) ([]Attendance, error)
}

type gormAttendanceRepository struct {
	db *gorm.DB
}

func NewAttendanceRepository(db *gorm.DB) AttendanceRepository {
	return &gormAttendanceRepository{db: db}
}

func (r *gormAttendanceRepository) Upsert(ctx context.Context, attendance *Attendance) error {
	if attendance.ID == uuid.Nil {
		attendance.ID = uuid.New()
	}
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "employee_id"}, {Name: "date"}},
		DoUpdates: clause.AssignmentColumns([]string{"status", "note", "updated_at"}),
	}).Create(attendance).Error
}

func (r *gormAttendanceRepository) FindByDate(ctx context.Context, date string, branchID *uuid.UUID) ([]Attendance, error) {
	var records []Attendance
	q := r.db.WithContext(ctx).Model(&Attendance{}).Where("attendances.date = ?", date)
	if branchID != nil && *branchID != uuid.Nil {
		q = q.Joins("JOIN employees ON employees.id = attendances.employee_id").
			Where("employees.branch_id = ?", *branchID)
	}
	err := q.Find(&records).Error
	return records, err
}

func (r *gormAttendanceRepository) FindByMonth(ctx context.Context, monthPrefix string, branchID *uuid.UUID) ([]Attendance, error) {
	var records []Attendance
	q := r.db.WithContext(ctx).Model(&Attendance{}).Where("attendances.date LIKE ?", monthPrefix+"%")
	if branchID != nil && *branchID != uuid.Nil {
		q = q.Joins("JOIN employees ON employees.id = attendances.employee_id").
			Where("employees.branch_id = ?", *branchID)
	}
	err := q.Find(&records).Error
	return records, err
}

func (r *gormAttendanceRepository) FindByEmployeeAndDate(ctx context.Context, employeeID uuid.UUID, date string) (*Attendance, error) {
	var record Attendance
	err := r.db.WithContext(ctx).Where("employee_id = ? AND date = ?", employeeID, date).First(&record).Error
	if err != nil {
		return nil, err
	}
	return &record, nil
}

func (r *gormAttendanceRepository) FindByEmployeeAndMonth(ctx context.Context, employeeID uuid.UUID, monthPrefix string) ([]Attendance, error) {
	var records []Attendance
	err := r.db.WithContext(ctx).Where("employee_id = ? AND date LIKE ?", employeeID, monthPrefix+"%").Find(&records).Error
	return records, err
}
