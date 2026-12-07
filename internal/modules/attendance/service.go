package attendance

import (
	"context"
	"encoding/json"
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
	ID              uuid.UUID
	Name            string
	KeyNumber       string
	NationalID      string
	BranchID        *uuid.UUID
	BranchName      string
	VehicleType     string
	Shift           string
	ApplicationType string
	AssignedApps    string
	WorkStatus      string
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
	FindLastShiftStartsBefore(ctx context.Context, employeeIDs []uuid.UUID, before time.Time) (map[uuid.UUID]time.Time, error)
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
	nowFunc        func() time.Time
}

func NewAttendanceService(repo AttendanceRepository, employeeFinder EmployeeFinder) AttendanceService {
	return &attendanceService{
		repo:           repo,
		employeeFinder: employeeFinder,
		nowFunc:        time.Now,
	}
}

func (s *attendanceService) now() time.Time {
	if s.nowFunc != nil {
		return s.nowFunc()
	}
	return time.Now()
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
	return normalizeDateYMDWithNow(raw, time.Now())
}

func normalizeDateYMDWithNow(raw string, now time.Time) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		riyadh := time.FixedZone("Asia/Riyadh", 3*60*60)
		nowRiyadh := now.In(riyadh)
		// Operational day switches at 06:00 AM Asia/Riyadh
		if nowRiyadh.Hour() < 6 {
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

func normalizeAssignedAppKey(rawKey string) string {
	k := strings.ToLower(strings.TrimSpace(rawKey))
	if k == "" {
		return ""
	}
	switch {
	case strings.Contains(k, "keeta") || strings.Contains(k, "كيتا") || strings.Contains(k, "كينتا"):
		return "KEETA"
	case strings.Contains(k, "ninja") || strings.Contains(k, "نينجا"):
		return "NINJA"
	case strings.Contains(k, "hunger") || strings.Contains(k, "هنجر") || strings.Contains(k, "هنقر"):
		return "HUNGER"
	default:
		return strings.ToUpper(k)
	}
}

func isFlexibleOrKeeta(emp EmployeeInfo) bool {
	if strings.EqualFold(strings.TrimSpace(emp.Shift), "flexible") {
		return true
	}

	rawAssigned := strings.TrimSpace(emp.AssignedApps)
	if rawAssigned != "" {
		var assigned map[string]string
		if err := json.Unmarshal([]byte(rawAssigned), &assigned); err == nil {
			hasKeeta := false
			hasOtherApp := false
			for k, v := range assigned {
				if strings.TrimSpace(v) == "" {
					continue
				}
				nk := normalizeAssignedAppKey(k)
				if nk == "" {
					continue
				}
				if nk == "KEETA" {
					hasKeeta = true
				} else {
					hasOtherApp = true
				}
			}
			if hasKeeta || hasOtherApp {
				return hasKeeta && !hasOtherApp
			}
		}
	}

	appType := strings.ToLower(strings.TrimSpace(emp.ApplicationType))
	return strings.Contains(appType, "keeta") || strings.Contains(appType, "كيتا") || strings.Contains(appType, "كينتا")
}

func normalizeShiftValue(rawShift string, isFlexible bool) string {
	if isFlexible {
		return "flexible"
	}
	s := strings.ToLower(strings.TrimSpace(rawShift))
	if s == "evening" || s == "night" {
		return "evening"
	}
	return "morning"
}

func computeShiftCutoff(opDate time.Time, shift string, isFlexible bool, lastStart *time.Time) *time.Time {
	riyadh := time.FixedZone("Asia/Riyadh", 3*60*60)
	d := opDate.In(riyadh)

	if isFlexible || strings.EqualFold(strings.TrimSpace(shift), "flexible") {
		if lastStart == nil || lastStart.IsZero() {
			return nil
		}
		ls := lastStart.In(riyadh)
		h, m, sec := ls.Hour(), ls.Minute(), ls.Second()
		expectedStart := time.Date(d.Year(), d.Month(), d.Day(), h, m, sec, 0, riyadh)
		if h < 4 || (h == 4 && m < 30) {
			expectedStart = expectedStart.AddDate(0, 0, 1)
		}
		cutoff := expectedStart.Add(8 * time.Hour)
		return &cutoff
	}

	s := strings.ToLower(strings.TrimSpace(shift))
	if s == "evening" || s == "night" {
		// Evening shift (12:00 PM + 8h grace = 20:00 Riyadh)
		cutoff := time.Date(d.Year(), d.Month(), d.Day(), 20, 0, 0, 0, riyadh)
		return &cutoff
	}

	// Morning shift (06:00 AM + 8h grace = 14:00 Riyadh)
	cutoff := time.Date(d.Year(), d.Month(), d.Day(), 14, 0, 0, 0, riyadh)
	return &cutoff
}

func (s *attendanceService) GetAttendance(ctx context.Context, date string, branchID *uuid.UUID) ([]AttendanceInfo, error) {
	now := s.now()
	cleanDate, err := normalizeDateYMDWithNow(date, now)
	if err != nil {
		return nil, err
	}
	date = cleanDate

	riyadh := time.FixedZone("Asia/Riyadh", 3*60*60)
	nowRiyadh := now.In(riyadh)
	todayOpDate, _ := normalizeDateYMDWithNow("", now)
	isTodayOpDate := date == todayOpDate
	isFutureOpDate := date > todayOpDate

	opDate, err := time.ParseInLocation("2006-01-02", date, riyadh)
	if err != nil {
		return nil, ErrInvalidDate
	}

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

	flexibleMap := make(map[uuid.UUID]bool, len(emps))
	flexibleIDs := make([]uuid.UUID, 0)
	for _, emp := range emps {
		if isFlexibleOrKeeta(emp) {
			flexibleMap[emp.ID] = true
			flexibleIDs = append(flexibleIDs, emp.ID)
		}
	}

	var lastStartMap map[uuid.UUID]time.Time
	if isTodayOpDate && len(flexibleIDs) > 0 {
		opDayStart := time.Date(opDate.Year(), opDate.Month(), opDate.Day(), 4, 30, 0, 0, riyadh)
		if fetched, fetchErr := s.employeeFinder.FindLastShiftStartsBefore(ctx, flexibleIDs, opDayStart); fetchErr == nil {
			lastStartMap = fetched
		}
	}

	recordMap := make(map[uuid.UUID]*Attendance)
	for i := range existingRecords {
		recordMap[existingRecords[i].EmployeeID] = &existingRecords[i]
	}

	seenEmp := make(map[uuid.UUID]bool, len(emps))
	result := make([]AttendanceInfo, 0, len(emps))
	for _, emp := range emps {
		seenEmp[emp.ID] = true
		isFlex := flexibleMap[emp.ID]
		shiftVal := normalizeShiftValue(emp.Shift, isFlex)

		var lastStart *time.Time
		if isFlex && lastStartMap != nil {
			if ls, ok := lastStartMap[emp.ID]; ok && !ls.IsZero() {
				lsCopy := ls
				lastStart = &lsCopy
			}
		}

		cutoffAt := computeShiftCutoff(opDate, shiftVal, isFlex, lastStart)

		defaultStatus := "absent"
		if isFutureOpDate {
			defaultStatus = "pending_shift"
		} else if isTodayOpDate {
			if cutoffAt == nil || nowRiyadh.Before(*cutoffAt) {
				defaultStatus = "pending_shift"
			}
		}

		info := AttendanceInfo{
			EmployeeID:       emp.ID,
			EmployeeName:     emp.Name,
			KeyNumber:        emp.KeyNumber,
			NationalID:       emp.NationalID,
			BranchName:       emp.BranchName,
			VehicleType:      emp.VehicleType,
			Shift:            shiftVal,
			ApplicationType:  emp.ApplicationType,
			IsFlexible:       isFlex,
			LastShiftStartAt: lastStart,
			CutoffAt:         cutoffAt,
			Status:           defaultStatus,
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
		} else if strings.EqualFold(strings.TrimSpace(emp.WorkStatus), "SICK_LEAVE") {
			info.Status = "sick_with_report"
			info.Note = "إجازة مرضية"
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
		isFlex := isFlexibleOrKeeta(*emp)
		shiftVal := normalizeShiftValue(emp.Shift, isFlex)
		cutoffAt := computeShiftCutoff(opDate, shiftVal, isFlex, nil)
		sid := act.SessionID
		st := act.StartTime
		info := AttendanceInfo{
			EmployeeID:      emp.ID,
			EmployeeName:    emp.Name,
			KeyNumber:       emp.KeyNumber,
			NationalID:      emp.NationalID,
			BranchName:      emp.BranchName,
			VehicleType:     emp.VehicleType,
			Shift:           shiftVal,
			ApplicationType: emp.ApplicationType,
			IsFlexible:      isFlex,
			CutoffAt:        cutoffAt,
			Status:          "present",
			HasWorkSession:  true,
			IsManualEntry:   act.IsManualEntry,
			OrdersCount:     act.OrdersCount,
			SessionID:       &sid,
			StartTime:       &st,
			EndTime:         act.EndTime,
			SessionStatus:   act.SessionStatus,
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
	cleanDate, err := normalizeDateYMDWithNow(date, s.now())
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

	isFlex := isFlexibleOrKeeta(*emp)
	shiftVal := normalizeShiftValue(emp.Shift, isFlex)

	return &AttendanceInfo{
		EmployeeID:      emp.ID,
		EmployeeName:    emp.Name,
		KeyNumber:       emp.KeyNumber,
		NationalID:      emp.NationalID,
		BranchName:      emp.BranchName,
		VehicleType:     emp.VehicleType,
		Shift:           shiftVal,
		ApplicationType: emp.ApplicationType,
		IsFlexible:      isFlex,
		Status:          status,
		Note:            note,
		IsManualStatus:  true,
	}, nil
}
