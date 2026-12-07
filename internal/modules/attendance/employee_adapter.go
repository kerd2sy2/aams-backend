package attendance

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type nullableScanTime struct {
	Time  time.Time
	Valid bool
}

func (nt *nullableScanTime) Scan(value any) error {
	if value == nil {
		nt.Time, nt.Valid = time.Time{}, false
		return nil
	}
	switch v := value.(type) {
	case time.Time:
		nt.Time, nt.Valid = v, !v.IsZero()
		return nil
	case []byte:
		return nt.parseString(string(v))
	case string:
		return nt.parseString(v)
	default:
		return fmt.Errorf("unsupported time scan type %T", value)
	}
}

func (nt *nullableScanTime) parseString(raw string) error {
	s := strings.TrimSpace(raw)
	if s == "" {
		nt.Time, nt.Valid = time.Time{}, false
		return nil
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05-07:00",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
	}
	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, s); err == nil {
			nt.Time, nt.Valid = parsed, true
			return nil
		}
	}
	return fmt.Errorf("cannot parse time string %q", s)
}

type gormEmployeeFinder struct {
	db *gorm.DB
}

func (f *gormEmployeeFinder) FindAllEmployees(ctx context.Context, branchID *uuid.UUID) ([]EmployeeInfo, error) {
	var rows []struct {
		ID              uuid.UUID  `gorm:"column:id"`
		Name            string     `gorm:"column:name"`
		KeyNumber       string     `gorm:"column:key_number"`
		NationalID      string     `gorm:"column:national_id"`
		BranchID        *uuid.UUID `gorm:"column:branch_id"`
		VehicleType     string     `gorm:"column:vehicle_type"`
		Shift           string     `gorm:"column:shift"`
		ApplicationType string     `gorm:"column:application_type"`
		AssignedApps    string     `gorm:"column:assigned_apps"`
		WorkStatus      string     `gorm:"column:work_status"`
		BranchName      string     `gorm:"column:branch_name"`
	}

	q := f.db.WithContext(ctx).Table("employees").
		Select("employees.id, employees.name, employees.key_number, employees.national_id, employees.branch_id, employees.vehicle_type, employees.shift, employees.application_type, employees.assigned_apps, employees.work_status, branches.name as branch_name").
		Joins("LEFT JOIN branches ON branches.id = employees.branch_id").
		Where("employees.deleted_at IS NULL").
		Where("(employees.job_role IS NULL OR employees.job_role = '' OR UPPER(employees.job_role) = 'DRIVER')").
		Where("(employees.role_name IS NULL OR employees.role_name = '' OR UPPER(employees.role_name) NOT IN ('SUPER_ADMIN', 'ADMIN', 'SUPERVISOR', 'MANAGER', 'EDARA'))").
		Where("(employees.work_status IS NULL OR employees.work_status = '' OR UPPER(employees.work_status) IN ('ACTIVE', 'SICK_LEAVE'))").
		Where("COALESCE(employees.is_test_account, false) = false")

	if branchID != nil && *branchID != uuid.Nil {
		q = q.Where("employees.branch_id = ?", *branchID)
	}

	if err := q.Order("employees.name ASC").Limit(500).Scan(&rows).Error; err != nil {
		return nil, err
	}

	result := make([]EmployeeInfo, len(rows))
	for i, r := range rows {
		result[i] = EmployeeInfo{
			ID:              r.ID,
			Name:            r.Name,
			KeyNumber:       r.KeyNumber,
			NationalID:      r.NationalID,
			BranchID:        r.BranchID,
			BranchName:      r.BranchName,
			VehicleType:     r.VehicleType,
			Shift:           r.Shift,
			ApplicationType: r.ApplicationType,
			AssignedApps:    r.AssignedApps,
			WorkStatus:      r.WorkStatus,
		}
	}
	return result, nil
}

func (f *gormEmployeeFinder) FindDailyWorkActivity(ctx context.Context, date string, branchID *uuid.UUID) (map[uuid.UUID]*DailyWorkActivity, error) {
	riyadh := time.FixedZone("Asia/Riyadh", 3*60*60)
	parsedDay, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(date), riyadh)
	if err != nil {
		return nil, err
	}
	// Operational day cutoff: 04:30 AM Asia/Riyadh [date 04:30 -> next day 04:30)
	startOfDay := time.Date(parsedDay.Year(), parsedDay.Month(), parsedDay.Day(), 4, 30, 0, 0, riyadh)
	endOfDay := startOfDay.AddDate(0, 0, 1)

	var rows []struct {
		ID          uuid.UUID  `gorm:"column:id"`
		EmployeeID  *uuid.UUID `gorm:"column:employee_id"`
		IsWorking   bool       `gorm:"column:is_working"`
		StartTime   time.Time  `gorm:"column:start_time"`
		EndTime     *time.Time `gorm:"column:end_time"`
		OrdersCount int        `gorm:"column:orders_count"`
		Status      string     `gorm:"column:status"`
		Notes       string     `gorm:"column:notes"`
		ReviewNotes string     `gorm:"column:review_notes"`
	}

	q := f.db.WithContext(ctx).Table("work_sessions").
		Select("work_sessions.id, work_sessions.employee_id, COALESCE(employees.is_working, false) AS is_working, work_sessions.start_time, work_sessions.end_time, work_sessions.orders_count, work_sessions.status, work_sessions.notes, work_sessions.review_notes").
		Joins("JOIN employees ON employees.id = work_sessions.employee_id").
		Where("work_sessions.deleted_at IS NULL").
		Where("work_sessions.employee_id IS NOT NULL").
		Where("work_sessions.start_time >= ? AND work_sessions.start_time < ?", startOfDay, endOfDay)

	if branchID != nil && *branchID != uuid.Nil {
		q = q.Where("employees.branch_id = ?", *branchID)
	}

	if err := q.Order("work_sessions.start_time ASC").Scan(&rows).Error; err != nil {
		return nil, err
	}

	activity := make(map[uuid.UUID]*DailyWorkActivity, len(rows))
	for _, r := range rows {
		if r.EmployeeID == nil || *r.EmployeeID == uuid.Nil {
			continue
		}
		empID := *r.EmployeeID
		isManual := strings.Contains(r.ReviewNotes, "الإدخال اليدوي") ||
			strings.Contains(r.Notes, "إدخال يدوي")
		isRowCompleted := strings.EqualFold(r.Status, "COMPLETED")
		isRowLiveActive := strings.EqualFold(r.Status, "ACTIVE") && r.IsWorking

		if existing, ok := activity[empID]; ok {
			existing.OrdersCount += r.OrdersCount
			if r.EndTime != nil {
				existing.EndTime = r.EndTime
			}
			// COMPLETED always takes precedence over any orphaned/stale ACTIVE session on the same day
			if isRowCompleted {
				existing.SessionID = r.ID
				existing.SessionStatus = "COMPLETED"
				existing.IsManualEntry = isManual
			} else if isRowLiveActive && !strings.EqualFold(existing.SessionStatus, "COMPLETED") {
				existing.SessionID = r.ID
				existing.SessionStatus = "ACTIVE"
			}
		} else {
			status := r.Status
			if strings.EqualFold(status, "ACTIVE") && !r.IsWorking {
				status = "COMPLETED"
			}
			activity[empID] = &DailyWorkActivity{
				EmployeeID:    empID,
				SessionID:     r.ID,
				StartTime:     r.StartTime,
				EndTime:       r.EndTime,
				OrdersCount:   r.OrdersCount,
				SessionStatus: status,
				IsManualEntry: isManual,
			}
		}
	}

	return activity, nil
}

func (f *gormEmployeeFinder) FindEmployeeByID(ctx context.Context, id uuid.UUID) (*EmployeeInfo, error) {
	var r struct {
		ID              uuid.UUID  `gorm:"column:id"`
		Name            string     `gorm:"column:name"`
		KeyNumber       string     `gorm:"column:key_number"`
		NationalID      string     `gorm:"column:national_id"`
		BranchID        *uuid.UUID `gorm:"column:branch_id"`
		VehicleType     string     `gorm:"column:vehicle_type"`
		Shift           string     `gorm:"column:shift"`
		ApplicationType string     `gorm:"column:application_type"`
		AssignedApps    string     `gorm:"column:assigned_apps"`
		BranchName      string     `gorm:"column:branch_name"`
	}

	err := f.db.WithContext(ctx).Table("employees").
		Select("employees.id, employees.name, employees.key_number, employees.national_id, employees.branch_id, employees.vehicle_type, employees.shift, employees.application_type, employees.assigned_apps, branches.name as branch_name").
		Joins("LEFT JOIN branches ON branches.id = employees.branch_id").
		Where("employees.id = ?", id).
		First(&r).Error
	if err != nil {
		return nil, err
	}

	return &EmployeeInfo{
		ID:              r.ID,
		Name:            r.Name,
		KeyNumber:       r.KeyNumber,
		NationalID:      r.NationalID,
		BranchID:        r.BranchID,
		BranchName:      r.BranchName,
		VehicleType:     r.VehicleType,
		Shift:           r.Shift,
		ApplicationType: r.ApplicationType,
		AssignedApps:    r.AssignedApps,
	}, nil
}

func (f *gormEmployeeFinder) FindLastShiftStartsBefore(ctx context.Context, employeeIDs []uuid.UUID, before time.Time) (map[uuid.UUID]time.Time, error) {
	result := make(map[uuid.UUID]time.Time)
	if len(employeeIDs) == 0 {
		return result, nil
	}

	var rows []struct {
		EmployeeID    uuid.UUID        `gorm:"column:employee_id"`
		LastStartTime nullableScanTime `gorm:"column:last_start_time"`
	}

	err := f.db.WithContext(ctx).Table("work_sessions").
		Select("employee_id, MAX(start_time) AS last_start_time").
		Where("deleted_at IS NULL").
		Where("employee_id IN ?", employeeIDs).
		Where("start_time < ?", before).
		Where("COALESCE(review_notes, '') NOT LIKE ?", "%الإدخال اليدوي%").
		Where("COALESCE(notes, '') NOT LIKE ?", "%إدخال يدوي%").
		Group("employee_id").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}

	for _, r := range rows {
		if r.EmployeeID != uuid.Nil && r.LastStartTime.Valid {
			result[r.EmployeeID] = r.LastStartTime.Time
		}
	}
	return result, nil
}
