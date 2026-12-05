package attendance

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
)

type AttendanceStatusDTO struct {
	EmployeeID uuid.UUID `json:"employee_id"`
	Date       string    `json:"date"`
	Status     string    `json:"status"`
	Note       string    `json:"note"`
}

type EmployeeInfo struct {
	ID          uuid.UUID
	Name        string
	KeyNumber   string
	NationalID  string
	BranchID    *uuid.UUID
	BranchName  string
	VehicleType string
}

type DailyWorkActivity struct {
	EmployeeID    uuid.UUID
	SessionID     uuid.UUID
	StartTime     time.Time
	EndTime       *time.Time
	OrdersCount   int
	SessionStatus string
	IsManualEntry bool
}

type EmployeeFinder interface {
	FindAllEmployees(ctx context.Context, branchID *uuid.UUID) ([]EmployeeInfo, error)
	FindEmployeeByID(ctx context.Context, id uuid.UUID) (*EmployeeInfo, error)
	FindDailyWorkActivity(ctx context.Context, date string, branchID *uuid.UUID) (map[uuid.UUID]*DailyWorkActivity, error)
}

type AttendanceService interface {
	GetAttendance(ctx context.Context, date string, branchID *uuid.UUID) ([]AttendanceInfo, error)
	GetMonthAttendance(ctx context.Context, month string, branchID *uuid.UUID) ([]AttendanceStatusDTO, error)
	GetEmployeeMonthAttendance(ctx context.Context, employeeID uuid.UUID, month string) ([]AttendanceStatusDTO, error)
	GetEmployeeBranchID(ctx context.Context, employeeID uuid.UUID) (*uuid.UUID, error)
	ToggleAttendance(ctx context.Context, adminID uuid.UUID, employeeID uuid.UUID, date string, status string, note string) (*AttendanceInfo, error)
}

type attendanceService struct {
	repo           AttendanceRepository
	employeeFinder EmployeeFinder
}

func NewAttendanceService(repo AttendanceRepository, employeeFinder EmployeeFinder) AttendanceService {
	return &attendanceService{
		repo:           repo,
		employeeFinder: employeeFinder,
	}
}

func (s *attendanceService) GetEmployeeBranchID(ctx context.Context, employeeID uuid.UUID) (*uuid.UUID, error) {
	emp, err := s.employeeFinder.FindEmployeeByID(ctx, employeeID)
	if err != nil || emp == nil {
		return nil, ErrEmployeeNotFound
	}
	return emp.BranchID, nil
}

func normalizeMonthYM(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		riyadh := time.FixedZone("Asia/Riyadh", 3*60*60)
		return time.Now().In(riyadh).Format("2006-01"), nil
	}
	if len(trimmed) < 7 {
		return "", ErrInvalidDate
	}
	ym := trimmed[:7]
	if _, err := time.Parse("2006-01", ym); err != nil {
		return "", ErrInvalidDate
	}
	return ym, nil
}

func normalizeDateYMD(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		riyadh := time.FixedZone("Asia/Riyadh", 3*60*60)
		nowRiyadh := time.Now().In(riyadh)
		if nowRiyadh.Hour() < 10 {
			nowRiyadh = nowRiyadh.AddDate(0, 0, -1)
		}
		return nowRiyadh.Format("2006-01-02"), nil
	}
	if len(trimmed) != 10 {
		return "", ErrInvalidDate
	}
	if _, err := time.Parse("2006-01-02", trimmed); err != nil {
		return "", ErrInvalidDate
	}
	return trimmed, nil
}

func (s *attendanceService) GetMonthAttendance(ctx context.Context, month string, branchID *uuid.UUID) ([]AttendanceStatusDTO, error) {
	ym, err := normalizeMonthYM(month)
	if err != nil {
		return nil, err
	}
	records, err := s.repo.FindByMonth(ctx, ym, branchID)
	if err != nil {
		return nil, err
	}

	out := make([]AttendanceStatusDTO, 0, len(records))
	for _, r := range records {
		out = append(out, AttendanceStatusDTO{
			EmployeeID: r.EmployeeID,
			Date:       r.Date,
			Status:     r.Status,
			Note:       r.Note,
		})
	}
	return out, nil
}

func (s *attendanceService) GetEmployeeMonthAttendance(ctx context.Context, employeeID uuid.UUID, month string) ([]AttendanceStatusDTO, error) {
	ym, err := normalizeMonthYM(month)
	if err != nil {
		return nil, err
	}
	records, err := s.repo.FindByEmployeeAndMonth(ctx, employeeID, ym)
	if err != nil {
		return nil, err
	}
	out := make([]AttendanceStatusDTO, 0, len(records))
	for _, r := range records {
		out = append(out, AttendanceStatusDTO{
			EmployeeID: r.EmployeeID,
			Date:       r.Date,
			Status:     r.Status,
			Note:       r.Note,
		})
	}
	return out, nil
}

func (s *attendanceService) GetAttendance(ctx context.Context, date string, branchID *uuid.UUID) ([]AttendanceInfo, error) {
	cleanDate, err := normalizeDateYMD(date)
	if err != nil {
		return nil, err
	}
	date = cleanDate

	emps, err := s.employeeFinder.FindAllEmployees(ctx, branchID)
	if err != nil {
		return nil, err
	}

	existingRecords, err := s.repo.FindByDate(ctx, date, branchID)
	if err != nil {
		return nil, err
	}

	activityMap, err := s.employeeFinder.FindDailyWorkActivity(ctx, date, branchID)
	if err != nil {
		activityMap = make(map[uuid.UUID]*DailyWorkActivity)
	}

	recordMap := make(map[uuid.UUID]*Attendance)
	for i := range existingRecords {
		recordMap[existingRecords[i].EmployeeID] = &existingRecords[i]
	}

	seenEmp := make(map[uuid.UUID]bool, len(emps))
	result := make([]AttendanceInfo, 0, len(emps))
	for _, emp := range emps {
		seenEmp[emp.ID] = true
		info := AttendanceInfo{
			EmployeeID:   emp.ID,
			EmployeeName: emp.Name,
			KeyNumber:    emp.KeyNumber,
			NationalID:   emp.NationalID,
			BranchName:   emp.BranchName,
			VehicleType:  emp.VehicleType,
			Status:       "absent",
		}

		act, hasActivity := activityMap[emp.ID]
		if hasActivity && act != nil {
			sid := act.SessionID
			st := act.StartTime
			info.HasWorkSession = true
			info.IsManualEntry = act.IsManualEntry
			info.OrdersCount = act.OrdersCount
			info.SessionID = &sid
			info.StartTime = &st
			info.EndTime = act.EndTime
			info.SessionStatus = act.SessionStatus
		}

		if rec, ok := recordMap[emp.ID]; ok {
			// Explicit manual attendance record (including manual absence) always takes precedence
			info.Status = rec.Status
			info.Note = rec.Note
			info.IsManualStatus = true
		} else if hasActivity {
			// Automatically mark present if the driver went out on a shift or had manual orders added
			info.Status = "present"
		}

		result = append(result, info)
	}

	// Also preserve archived/soft-deleted drivers who had a work session on this date
	for empID, act := range activityMap {
		if seenEmp[empID] || act == nil {
			continue
		}
		emp, empErr := s.employeeFinder.FindEmployeeByID(ctx, empID)
		if empErr != nil || emp == nil {
			continue
		}
		if branchID != nil && *branchID != uuid.Nil && (emp.BranchID == nil || *emp.BranchID != *branchID) {
			continue
		}
		sid := act.SessionID
		st := act.StartTime
		info := AttendanceInfo{
			EmployeeID:     emp.ID,
			EmployeeName:   emp.Name,
			KeyNumber:      emp.KeyNumber,
			NationalID:     emp.NationalID,
			BranchName:     emp.BranchName,
			VehicleType:    emp.VehicleType,
			Status:         "present",
			HasWorkSession: true,
			IsManualEntry:  act.IsManualEntry,
			OrdersCount:    act.OrdersCount,
			SessionID:      &sid,
			StartTime:      &st,
			EndTime:        act.EndTime,
			SessionStatus:  act.SessionStatus,
		}
		if rec, ok := recordMap[empID]; ok {
			info.Status = rec.Status
			info.Note = rec.Note
			info.IsManualStatus = true
		}
		result = append(result, info)
	}

	return result, nil
}

func (s *attendanceService) ToggleAttendance(ctx context.Context, adminID uuid.UUID, employeeID uuid.UUID, date string, status string, note string) (*AttendanceInfo, error) {
	cleanDate, err := normalizeDateYMD(date)
	if err != nil {
		return nil, err
	}
	date = cleanDate

	attendance := &Attendance{
		EmployeeID: employeeID,
		Date:       date,
		Status:     status,
		Note:       note,
	}

	if err := s.repo.Upsert(ctx, attendance); err != nil {
		return nil, err
	}

	emp, err := s.employeeFinder.FindEmployeeByID(ctx, employeeID)
	if err != nil {
		return nil, err
	}

	return &AttendanceInfo{
		EmployeeID:     emp.ID,
		EmployeeName:   emp.Name,
		KeyNumber:      emp.KeyNumber,
		NationalID:     emp.NationalID,
		BranchName:     emp.BranchName,
		VehicleType:    emp.VehicleType,
		Status:         status,
		Note:           note,
		IsManualStatus: true,
	}, nil
}
