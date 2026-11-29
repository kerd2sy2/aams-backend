package attendance

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type AttendanceStatusDTO struct {
	EmployeeID uuid.UUID `json:"employee_id"`
	Date       string    `json:"date"`
	Status     string    `json:"status"`
	Note       string    `json:"note"`
}

type IAttendanceContract interface {
	GetEmployeeAttendanceStatus(ctx context.Context, empID uuid.UUID, date string) (*AttendanceStatusDTO, error)
	MarkPresent(ctx context.Context, empID uuid.UUID, date string, note string) error
}

type EmployeeInfo struct {
	ID          uuid.UUID
	Name        string
	NationalID  string
	BranchID    *uuid.UUID
	BranchName  string
	VehicleType string
}

type EmployeeFinder interface {
	FindAllEmployees(ctx context.Context, branchID *uuid.UUID) ([]EmployeeInfo, error)
	FindEmployeeByID(ctx context.Context, id uuid.UUID) (*EmployeeInfo, error)
}

type AttendanceService interface {
	IAttendanceContract
	GetAttendance(ctx context.Context, date string, branchID *uuid.UUID) ([]AttendanceInfo, error)
	GetEmployeeMonthAttendance(ctx context.Context, employeeID uuid.UUID, month string) ([]AttendanceStatusDTO, error)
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

func (s *attendanceService) GetEmployeeMonthAttendance(ctx context.Context, employeeID uuid.UUID, month string) ([]AttendanceStatusDTO, error) {
	if len(month) < 7 {
		month = time.Now().Format("2006-01")
	}
	records, err := s.repo.FindByEmployeeAndMonth(ctx, employeeID, month[:7])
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
	if date == "" {
		date = time.Now().Format("2006-01-02")
	}

	emps, err := s.employeeFinder.FindAllEmployees(ctx, branchID)
	if err != nil {
		return nil, err
	}

	existingRecords, err := s.repo.FindByDate(ctx, date)
	if err != nil {
		return nil, err
	}

	recordMap := make(map[uuid.UUID]*Attendance)
	for i := range existingRecords {
		recordMap[existingRecords[i].EmployeeID] = &existingRecords[i]
	}

	result := make([]AttendanceInfo, 0, len(emps))
	for _, emp := range emps {
		info := AttendanceInfo{
			EmployeeID:   emp.ID,
			EmployeeName: emp.Name,
			NationalID:   emp.NationalID,
			BranchName:   emp.BranchName,
			VehicleType:  emp.VehicleType,
			Status:       "absent",
		}

		if rec, ok := recordMap[emp.ID]; ok {
			info.Status = rec.Status
			info.Note = rec.Note
		}

		result = append(result, info)
	}

	return result, nil
}

func (s *attendanceService) ToggleAttendance(ctx context.Context, adminID uuid.UUID, employeeID uuid.UUID, date string, status string, note string) (*AttendanceInfo, error) {
	if date == "" {
		date = time.Now().Format("2006-01-02")
	}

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
		EmployeeID:   emp.ID,
		EmployeeName: emp.Name,
		NationalID:   emp.NationalID,
		BranchName:   emp.BranchName,
		VehicleType:  emp.VehicleType,
		Status:       status,
		Note:         note,
	}, nil
}

func (s *attendanceService) GetEmployeeAttendanceStatus(ctx context.Context, empID uuid.UUID, date string) (*AttendanceStatusDTO, error) {
	rec, err := s.repo.FindByEmployeeAndDate(ctx, empID, date)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return &AttendanceStatusDTO{
				EmployeeID: empID,
				Date:       date,
				Status:     "absent",
			}, nil
		}
		return nil, err
	}

	return &AttendanceStatusDTO{
		EmployeeID: rec.EmployeeID,
		Date:       rec.Date,
		Status:     rec.Status,
		Note:       rec.Note,
	}, nil
}

func (s *attendanceService) MarkPresent(ctx context.Context, empID uuid.UUID, date string, note string) error {
	attendance := &Attendance{
		EmployeeID: empID,
		Date:       date,
		Status:     "present",
		Note:       note,
	}
	return s.repo.Upsert(ctx, attendance)
}
