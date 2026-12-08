package system

import (
	"bytes"
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
)

type stubDailyReportRepo struct {
	SystemRepository
	resp *DailyReportResponse
}

func (s *stubDailyReportRepo) GetDailyReport(_ context.Context, _ string, _ *uuid.UUID) (*DailyReportResponse, error) {
	return s.resp, nil
}

func TestExportDailyReport_SortsByKeyNumberSplitsIdentifiersAndFormatsNotes(t *testing.T) {
	repo := &stubDailyReportRepo{
		resp: &DailyReportResponse{
			Date:        "2026-12-06",
			TotalOrders: 82,
			TotalFuel:   40,
			Employees: []DailyEmployeeRow{
				{EmployeeID: "e20", EmployeeName: "أشيك خان", BranchName: "الفرع الثاني", KeyNumber: "20", AppName: "كيتا", IdentifierName: "أشيك", OrdersCount: 30, ReviewNotes: "معتمد عبر الإدخال اليدوي"},
				{EmployeeID: "e4", EmployeeName: "محمد إبراهيم", BranchName: "الفرع الثاني", KeyNumber: "4", AppName: "كيتا", IdentifierName: "مستر هانى - فرى لانسر", OrdersCount: 6, FuelCost: 20, ReviewNotes: "معتمد عبر الإدخال اليدوي"},
				{EmployeeID: "e4", EmployeeName: "محمد إبراهيم", BranchName: "الفرع الثاني", KeyNumber: "4", AppName: "كيتا", IdentifierName: "محمد إبراهيم", OrdersCount: 31, FuelCost: 0, ReviewNotes: "معتمد عبر الإدخال اليدوي"},
				{EmployeeID: "e17", EmployeeName: "أيمن رجب", BranchName: "الفرع الثاني", KeyNumber: "17", AppName: "كيتا", IdentifierName: "أيمن", OrdersCount: 15, FuelCost: 20},
			},
			AbsentEmployees: []DailyAbsentRow{
				{EmployeeID: "e18", EmployeeName: "حسن راجا", BranchName: "الفرع الثاني", KeyNumber: "18", Status: "absent", Reason: "غياب لعدم اسقاط سندلامر"},
			},
		},
	}

	svc := NewReportService(repo)
	xlsxBytes, err := svc.ExportDailyReport(context.Background(), "2026-12-06", nil)
	if err != nil {
		t.Fatalf("ExportDailyReport failed: %v", err)
	}

	f, err := excelize.OpenReader(bytes.NewReader(xlsxBytes))
	if err != nil {
		t.Fatalf("OpenReader failed: %v", err)
	}
	defer func() { _ = f.Close() }()

	rows, err := f.GetRows("التقرير اليومي")
	if err != nil {
		t.Fatalf("GetRows failed: %v", err)
	}

	// Row 0: title, Row 1: header (9 cols), Rows 2..6: keys 4, 4, 17, 18 (absent), 20, Row 7: totals
	if len(rows) != 8 {
		t.Fatalf("expected 8 rows, got %d: %#v", len(rows), rows)
	}

	wantHeaders := []string{"رقم المفتاح", "المندوب", "الفرع", "التطبيق", "اسم المعرف", "الدباب", "الطلبات", "الوقود (ر.س)", "ملاحظات"}
	for i, wh := range wantHeaders {
		if i >= len(rows[1]) || rows[1][i] != wh {
			t.Fatalf("header[%d] = %q, want %q (all=%#v)", i, rows[1][i], wh, rows[1])
		}
	}

	gotKeys := []string{rows[2][0], rows[3][0], rows[4][0], rows[5][0], rows[6][0]}
	wantKeys := []string{"4", "4", "17", "18", "20"}
	for i := range wantKeys {
		if gotKeys[i] != wantKeys[i] {
			t.Fatalf("row %d key = %q, want %q (all keys=%v)", i, gotKeys[i], wantKeys[i], gotKeys)
		}
	}

	// Multi-identifier driver has 2 distinct identifier rows and empty notes (no manual-entry text)
	if rows[2][4] != "مستر هانى - فرى لانسر" || rows[3][4] != "محمد إبراهيم" {
		t.Fatalf("unexpected split identifiers: %q, %q", rows[2][4], rows[3][4])
	}
	if len(rows[2]) > 8 && rows[2][8] != "" {
		t.Fatalf("working driver notes should be empty, got %q", rows[2][8])
	}

	// Absent row (key 18) has absence reason in notes column (index 8)
	absentRow := rows[5]
	if absentRow[1] != "حسن راجا" || absentRow[4] != "لا يوجد" || absentRow[8] != "غياب لعدم اسقاط سندلامر" {
		t.Fatalf("unexpected absent row: %#v", absentRow)
	}

	// Distinct present drivers = 3 (e4 counted once despite 2 rows), absent = 1
	if rows[7][0] != "الإجمالي (3 حاضر • 1 غياب)" {
		t.Fatalf("unexpected totals label: %q", rows[7][0])
	}
}

func TestClassifyAbsenceCategory(t *testing.T) {
	if got := classifyAbsenceCategory("sick_leave", "إجازة مرضية"); got != "sick" {
		t.Fatalf("sick_leave -> %q, want sick", got)
	}
	if got := classifyAbsenceCategory("excused", "مريض"); got != "sick" {
		t.Fatalf("excused+مريض -> %q, want sick", got)
	}
	if got := classifyAbsenceCategory("absent", "إجازة رسمية / طارئة"); got != "leave" {
		t.Fatalf("absent+إجازة -> %q, want leave", got)
	}
	if got := classifyAbsenceCategory("absent", "غياب بدون إذن"); got != "absent" {
		t.Fatalf("absent+بدون إذن -> %q, want absent", got)
	}
}
