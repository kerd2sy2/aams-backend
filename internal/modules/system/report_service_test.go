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

func TestExportDailyReport_SortsByKeyNumberAndIncludesAbsentDrivers(t *testing.T) {
	repo := &stubDailyReportRepo{
		resp: &DailyReportResponse{
			Date:        "2026-12-06",
			TotalOrders: 65,
			TotalKM:     120,
			TotalFuel:   40,
			Employees: []DailyEmployeeRow{
				{EmployeeID: "e20", EmployeeName: "أشيك خان", BranchName: "الفرع الثاني", KeyNumber: "20", AppName: "كيتا", OrdersCount: 30, Status: "COMPLETED"},
				{EmployeeID: "e2", EmployeeName: "مصطفى ياسر", BranchName: "الفرع الثاني", KeyNumber: "2", AppName: "نينجا", OrdersCount: 15, Status: "COMPLETED"},
				{EmployeeID: "e17", EmployeeName: "أيمن رجب", BranchName: "الفرع الثاني", KeyNumber: "17", AppName: "كيتا", OrdersCount: 20, Status: "COMPLETED"},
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

	// Row 0: title, Row 1: header, Rows 2..5: keys 2, 17, 18 (absent), 20, Row 6: totals
	if len(rows) != 7 {
		t.Fatalf("expected 7 rows, got %d: %#v", len(rows), rows)
	}

	gotKeys := []string{rows[2][0], rows[3][0], rows[4][0], rows[5][0]}
	wantKeys := []string{"2", "17", "18", "20"}
	for i := range wantKeys {
		if gotKeys[i] != wantKeys[i] {
			t.Fatalf("row %d key = %q, want %q (all keys=%v)", i, gotKeys[i], wantKeys[i], gotKeys)
		}
	}

	absentRow := rows[4]
	if absentRow[1] != "حسن راجا" || absentRow[9] != "غياب" || absentRow[10] != "غياب لعدم اسقاط سندلامر" {
		t.Fatalf("unexpected absent row: %#v", absentRow)
	}

	if rows[6][0] != "الإجمالي (3 حاضر • 1 غياب)" {
		t.Fatalf("unexpected totals label: %q", rows[6][0])
	}
}
