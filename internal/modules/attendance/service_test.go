package attendance

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

type mockAttendanceRepo struct {
	byDate []Attendance
}

func (m *mockAttendanceRepo) Upsert(_ context.Context, _ *Attendance) error {
	return nil
}

func (m *mockAttendanceRepo) FindByDate(_ context.Context, _ string, _ *uuid.UUID) ([]Attendance, error) {
	return m.byDate, nil
}

func (m *mockAttendanceRepo) FindByMonth(_ context.Context, _ string, _ *uuid.UUID) ([]Attendance, error) {
	return nil, nil
}

func (m *mockAttendanceRepo) FindByEmployeeAndDate(_ context.Context, _ uuid.UUID, _ string) (*Attendance, error) {
	return nil, nil
}

func (m *mockAttendanceRepo) FindByEmployeeAndMonth(_ context.Context, _ uuid.UUID, _ string) ([]Attendance, error) {
	return nil, nil
}

type mockEmployeeFinder struct {
	employees  []EmployeeInfo
	activity   map[uuid.UUID]*DailyWorkActivity
	lastStarts map[uuid.UUID]time.Time
	lastBefore time.Time
	lastIDs    []uuid.UUID
}

func (m *mockEmployeeFinder) FindAllEmployees(_ context.Context, _ *uuid.UUID) ([]EmployeeInfo, error) {
	return m.employees, nil
}

func (m *mockEmployeeFinder) FindEmployeeByID(_ context.Context, id uuid.UUID) (*EmployeeInfo, error) {
	for i := range m.employees {
		if m.employees[i].ID == id {
			e := m.employees[i]
			return &e, nil
		}
	}
	return nil, ErrEmployeeNotFound
}

func (m *mockEmployeeFinder) FindDailyWorkActivity(_ context.Context, _ string, _ *uuid.UUID) (map[uuid.UUID]*DailyWorkActivity, error) {
	if m.activity == nil {
		return map[uuid.UUID]*DailyWorkActivity{}, nil
	}
	return m.activity, nil
}

func (m *mockEmployeeFinder) FindLastShiftStartsBefore(_ context.Context, employeeIDs []uuid.UUID, before time.Time) (map[uuid.UUID]time.Time, error) {
	m.lastIDs = append([]uuid.UUID(nil), employeeIDs...)
	m.lastBefore = before
	out := make(map[uuid.UUID]time.Time)
	for _, id := range employeeIDs {
		if ts, ok := m.lastStarts[id]; ok {
			out[id] = ts
		}
	}
	return out, nil
}

func riyadhTime(year int, month time.Month, day, hour, min, sec int) time.Time {
	riyadh := time.FixedZone("Asia/Riyadh", 3*60*60)
	return time.Date(year, month, day, hour, min, sec, 0, riyadh)
}

func TestIsFlexibleOrKeeta(t *testing.T) {
	cases := []struct {
		name string
		emp  EmployeeInfo
		want bool
	}{
		{
			name: "explicit flexible shift",
			emp:  EmployeeInfo{Shift: "Flexible", ApplicationType: "NINJA"},
			want: true,
		},
		{
			name: "assigned apps keeta only arabic",
			emp:  EmployeeInfo{Shift: "morning", AssignedApps: `{"كيتا":"12345","نينجا":""}`},
			want: true,
		},
		{
			name: "assigned apps keeta plus ninja non-empty",
			emp:  EmployeeInfo{Shift: "morning", AssignedApps: `{"keeta":"12345","ninja":"67890"}`},
			want: false,
		},
		{
			name: "assigned apps empty fallback to application_type keeta",
			emp:  EmployeeInfo{Shift: "evening", AssignedApps: `{}`, ApplicationType: "Keeta"},
			want: true,
		},
		{
			name: "assigned apps invalid json fallback to arabic application_type",
			emp:  EmployeeInfo{Shift: "morning", AssignedApps: `not-json`, ApplicationType: "كيتا"},
			want: true,
		},
		{
			name: "non-keeta morning driver",
			emp:  EmployeeInfo{Shift: "morning", AssignedApps: `{"hunger":"999"}`, ApplicationType: "HUNGER"},
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isFlexibleOrKeeta(tc.emp); got != tc.want {
				t.Fatalf("isFlexibleOrKeeta(%+v) = %v, want %v", tc.emp, got, tc.want)
			}
		})
	}
}

func TestComputeShiftCutoff(t *testing.T) {
	opDate := riyadhTime(2026, 12, 6, 0, 0, 0)

	morningCutoff := computeShiftCutoff(opDate, "morning", false, nil)
	if morningCutoff == nil || !morningCutoff.Equal(riyadhTime(2026, 12, 6, 14, 0, 0)) {
		t.Fatalf("morning cutoff = %v, want 2026-12-06 14:00+03:00", morningCutoff)
	}

	eveningCutoff := computeShiftCutoff(opDate, "evening", false, nil)
	if eveningCutoff == nil || !eveningCutoff.Equal(riyadhTime(2026, 12, 6, 20, 0, 0)) {
		t.Fatalf("evening cutoff = %v, want 2026-12-06 20:00+03:00", eveningCutoff)
	}

	nightCutoff := computeShiftCutoff(opDate, "night", false, nil)
	if nightCutoff == nil || !nightCutoff.Equal(riyadhTime(2026, 12, 6, 20, 0, 0)) {
		t.Fatalf("night cutoff = %v, want 2026-12-06 20:00+03:00", nightCutoff)
	}

	// Flexible with no prior session -> nil
	if nilCutoff := computeShiftCutoff(opDate, "flexible", true, nil); nilCutoff != nil {
		t.Fatalf("flexible with nil lastStart = %v, want nil", nilCutoff)
	}

	// Flexible with lastStart 10:30 -> 18:30 same day
	lsMorning := riyadhTime(2026, 12, 5, 10, 30, 0)
	flexMorning := computeShiftCutoff(opDate, "flexible", true, &lsMorning)
	if flexMorning == nil || !flexMorning.Equal(riyadhTime(2026, 12, 6, 18, 30, 0)) {
		t.Fatalf("flexible 10:30 cutoff = %v, want 2026-12-06 18:30+03:00", flexMorning)
	}

	// Flexible with late-night lastStart 22:00 -> next day 06:00
	lsLate := riyadhTime(2026, 12, 5, 22, 0, 0)
	flexLate := computeShiftCutoff(opDate, "flexible", true, &lsLate)
	if flexLate == nil || !flexLate.Equal(riyadhTime(2026, 12, 7, 6, 0, 0)) {
		t.Fatalf("flexible 22:00 cutoff = %v, want 2026-12-07 06:00+03:00", flexLate)
	}

	// Flexible with post-midnight (<04:30) lastStart 01:00 -> expectedStart = (opDate+1) 01:00 -> cutoff (opDate+1) 09:00
	lsAfterMidnight := riyadhTime(2026, 12, 5, 1, 0, 0)
	flexAfterMidnight := computeShiftCutoff(opDate, "flexible", true, &lsAfterMidnight)
	if flexAfterMidnight == nil || !flexAfterMidnight.Equal(riyadhTime(2026, 12, 7, 9, 0, 0)) {
		t.Fatalf("flexible 01:00 cutoff = %v, want 2026-12-07 09:00+03:00", flexAfterMidnight)
	}
}

func TestGetAttendance_SmartShiftAndKeetaRules(t *testing.T) {
	morningID := uuid.New()
	eveningID := uuid.New()
	keetaWithPrevID := uuid.New()
	keetaNewID := uuid.New()
	keetaLateID := uuid.New()
	manualOverrideID := uuid.New()
	activeSessionID := uuid.New()
	sickID := uuid.New()

	emps := []EmployeeInfo{
		{ID: morningID, Name: "Morning", Shift: "morning", ApplicationType: "HUNGER"},
		{ID: eveningID, Name: "Evening", Shift: "evening", ApplicationType: "NINJA"},
		{ID: keetaWithPrevID, Name: "KeetaPrev", Shift: "morning", AssignedApps: `{"keeta":"K-1"}`},
		{ID: keetaNewID, Name: "KeetaNew", Shift: "flexible", ApplicationType: "KEETA"},
		{ID: keetaLateID, Name: "KeetaLate", Shift: "morning", ApplicationType: "كيتا"},
		{ID: manualOverrideID, Name: "Manual", Shift: "morning", ApplicationType: "HUNGER"},
		{ID: activeSessionID, Name: "Active", Shift: "morning", ApplicationType: "HUNGER"},
		{ID: sickID, Name: "Sick", Shift: "morning", WorkStatus: "SICK_LEAVE"},
	}

	lastStarts := map[uuid.UUID]time.Time{
		keetaWithPrevID: riyadhTime(2026, 12, 5, 10, 0, 0), // cutoff 2026-12-06 18:00
		keetaLateID:     riyadhTime(2026, 12, 5, 22, 0, 0), // cutoff 2026-12-07 06:00
	}

	sessionStart := riyadhTime(2026, 12, 6, 8, 0, 0)
	finder := &mockEmployeeFinder{
		employees:  emps,
		lastStarts: lastStarts,
		activity: map[uuid.UUID]*DailyWorkActivity{
			activeSessionID: {
				EmployeeID:    activeSessionID,
				SessionID:     uuid.New(),
				StartTime:     sessionStart,
				OrdersCount:   5,
				SessionStatus: "ACTIVE",
			},
			manualOverrideID: {
				EmployeeID:    manualOverrideID,
				SessionID:     uuid.New(),
				StartTime:     sessionStart,
				OrdersCount:   2,
				SessionStatus: "ACTIVE",
			},
		},
	}

	repo := &mockAttendanceRepo{
		byDate: []Attendance{
			{EmployeeID: manualOverrideID, Date: "2026-12-06", Status: "excused", Note: "Approved excuse"},
		},
	}

	byID := func(rows []AttendanceInfo) map[uuid.UUID]AttendanceInfo {
		m := make(map[uuid.UUID]AttendanceInfo, len(rows))
		for _, r := range rows {
			m[r.EmployeeID] = r
		}
		return m
	}

	// 1. At 13:59 Riyadh (before morning 14:00, before evening 20:00, before keetaPrev 18:00)
	svc := &attendanceService{
		repo:           repo,
		employeeFinder: finder,
		nowFunc:        func() time.Time { return riyadhTime(2026, 12, 6, 13, 59, 0) },
	}
	rows, err := svc.GetAttendance(context.Background(), "2026-12-06", nil)
	if err != nil {
		t.Fatalf("GetAttendance(13:59) error: %v", err)
	}
	got := byID(rows)

	if got[morningID].Status != "pending_shift" {
		t.Fatalf("morning at 13:59 = %q, want pending_shift", got[morningID].Status)
	}
	if got[eveningID].Status != "pending_shift" {
		t.Fatalf("evening at 13:59 = %q, want pending_shift", got[eveningID].Status)
	}
	if got[keetaWithPrevID].Status != "pending_shift" || !got[keetaWithPrevID].IsFlexible || got[keetaWithPrevID].Shift != "flexible" {
		t.Fatalf("keetaWithPrev at 13:59 = %+v, want pending_shift & flexible", got[keetaWithPrevID])
	}
	if got[keetaNewID].Status != "pending_shift" || got[keetaNewID].CutoffAt != nil {
		t.Fatalf("keetaNew at 13:59 = %+v, want pending_shift & nil CutoffAt", got[keetaNewID])
	}
	if got[manualOverrideID].Status != "excused" || !got[manualOverrideID].IsManualStatus {
		t.Fatalf("manualOverride = %+v, want excused (manual precedence over activity)", got[manualOverrideID])
	}
	if got[activeSessionID].Status != "present" {
		t.Fatalf("activeSession = %q, want present", got[activeSessionID].Status)
	}
	if got[sickID].Status != "sick_with_report" {
		t.Fatalf("sick = %q, want sick_with_report", got[sickID].Status)
	}
	expectedBefore := riyadhTime(2026, 12, 6, 4, 30, 0)
	if !finder.lastBefore.Equal(expectedBefore) {
		t.Fatalf("FindLastShiftStartsBefore before = %v, want %v", finder.lastBefore, expectedBefore)
	}

	// 2. At 14:00 Riyadh (morning absent, evening & keetaPrev still pending_shift)
	svc.nowFunc = func() time.Time { return riyadhTime(2026, 12, 6, 14, 0, 0) }
	rows, err = svc.GetAttendance(context.Background(), "2026-12-06", nil)
	if err != nil {
		t.Fatalf("GetAttendance(14:00) error: %v", err)
	}
	got = byID(rows)
	if got[morningID].Status != "absent" {
		t.Fatalf("morning at 14:00 = %q, want absent", got[morningID].Status)
	}
	if got[eveningID].Status != "pending_shift" {
		t.Fatalf("evening at 14:00 = %q, want pending_shift", got[eveningID].Status)
	}
	if got[keetaWithPrevID].Status != "pending_shift" {
		t.Fatalf("keetaWithPrev at 14:00 = %q, want pending_shift", got[keetaWithPrevID].Status)
	}

	// 3. At 18:01 Riyadh (keetaPrev 10:00+8h=18:00 -> absent; evening 20:00 -> pending_shift; keetaNew & keetaLate -> pending_shift)
	svc.nowFunc = func() time.Time { return riyadhTime(2026, 12, 6, 18, 1, 0) }
	rows, err = svc.GetAttendance(context.Background(), "2026-12-06", nil)
	if err != nil {
		t.Fatalf("GetAttendance(18:01) error: %v", err)
	}
	got = byID(rows)
	if got[keetaWithPrevID].Status != "absent" {
		t.Fatalf("keetaWithPrev at 18:01 = %q, want absent", got[keetaWithPrevID].Status)
	}
	if got[eveningID].Status != "pending_shift" {
		t.Fatalf("evening at 18:01 = %q, want pending_shift", got[eveningID].Status)
	}
	if got[keetaNewID].Status != "pending_shift" {
		t.Fatalf("keetaNew at 18:01 = %q, want pending_shift", got[keetaNewID].Status)
	}
	if got[keetaLateID].Status != "pending_shift" {
		t.Fatalf("keetaLate at 18:01 = %q, want pending_shift", got[keetaLateID].Status)
	}

	// 4. At 20:00 Riyadh (evening -> absent; keetaNew & keetaLate -> still pending_shift)
	svc.nowFunc = func() time.Time { return riyadhTime(2026, 12, 6, 20, 0, 0) }
	rows, err = svc.GetAttendance(context.Background(), "2026-12-06", nil)
	if err != nil {
		t.Fatalf("GetAttendance(20:00) error: %v", err)
	}
	got = byID(rows)
	if got[eveningID].Status != "absent" {
		t.Fatalf("evening at 20:00 = %q, want absent", got[eveningID].Status)
	}
	if got[keetaNewID].Status != "pending_shift" {
		t.Fatalf("keetaNew at 20:00 = %q, want pending_shift", got[keetaNewID].Status)
	}
	if got[keetaLateID].Status != "pending_shift" {
		t.Fatalf("keetaLate at 20:00 = %q, want pending_shift", got[keetaLateID].Status)
	}

	// 5. At 05:30 next day (still operational day 2026-12-06; keetaLate cutoff 06:00 -> still pending_shift)
	svc.nowFunc = func() time.Time { return riyadhTime(2026, 12, 7, 5, 30, 0) }
	rows, err = svc.GetAttendance(context.Background(), "", nil)
	if err != nil {
		t.Fatalf("GetAttendance(05:30 next day) error: %v", err)
	}
	got = byID(rows)
	if got[keetaLateID].Status != "pending_shift" {
		t.Fatalf("keetaLate at 05:30 next day = %q, want pending_shift", got[keetaLateID].Status)
	}

	// 6. Historical date (2026-12-05 when today is 2026-12-06) -> all non-active/non-manual/non-sick are absent
	svc.nowFunc = func() time.Time { return riyadhTime(2026, 12, 6, 10, 0, 0) }
	finder.activity = map[uuid.UUID]*DailyWorkActivity{}
	repo.byDate = nil
	rows, err = svc.GetAttendance(context.Background(), "2026-12-05", nil)
	if err != nil {
		t.Fatalf("GetAttendance(historical) error: %v", err)
	}
	got = byID(rows)
	for _, id := range []uuid.UUID{morningID, eveningID, keetaWithPrevID, keetaNewID, keetaLateID} {
		if got[id].Status != "absent" {
			t.Fatalf("historical date status for %s = %q, want absent", got[id].EmployeeName, got[id].Status)
		}
	}

	// 7. Future date (2026-12-07 when today is 2026-12-06) -> all non-active/non-manual/non-sick are pending_shift
	rows, err = svc.GetAttendance(context.Background(), "2026-12-07", nil)
	if err != nil {
		t.Fatalf("GetAttendance(future) error: %v", err)
	}
	got = byID(rows)
	for _, id := range []uuid.UUID{morningID, eveningID, keetaWithPrevID, keetaNewID, keetaLateID} {
		if got[id].Status != "pending_shift" {
			t.Fatalf("future date status for %s = %q, want pending_shift", got[id].EmployeeName, got[id].Status)
		}
	}
}
