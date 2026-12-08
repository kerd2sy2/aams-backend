package system

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
)

func sanitizeSpreadsheetCell(raw string) string {
	trimmed := strings.TrimLeft(raw, " ")
	if trimmed != "" {
		switch trimmed[0] {
		case '=', '+', '-', '@', '\t', '\r':
			return "'" + raw
		}
	}
	return raw
}

type ReportService interface {
	GetReports(ctx context.Context, filter ReportFilter) ([]map[string]interface{}, int64, error)
	ExportReports(ctx context.Context, filter ReportFilter) ([]byte, error)
	GetDailyReport(ctx context.Context, dateStr string, branchID *uuid.UUID) (*DailyReportResponse, error)
	ExportDailyReport(ctx context.Context, dateStr string, branchID *uuid.UUID) ([]byte, error)
}

type reportService struct {
	repo SystemRepository
}

func NewReportService(repo SystemRepository) ReportService {
	return &reportService{repo: repo}
}

func (s *reportService) GetReports(ctx context.Context, filter ReportFilter) ([]map[string]interface{}, int64, error) {
	return s.repo.GetReports(ctx, filter)
}

func (s *reportService) ExportReports(ctx context.Context, filter ReportFilter) ([]byte, error) {
	filter.Limit = 10000
	rows, _, err := s.repo.GetReports(ctx, filter)
	if err != nil {
		return nil, err
	}

	buf := new(bytes.Buffer)
	buf.WriteString("\xEF\xBB\xBF") // UTF-8 BOM for Excel
	w := csv.NewWriter(buf)

	_ = w.Write([]string{"المعرف", "المندوب", "الهوية", "الفرع", "التاريخ", "الطلبات", "المسافة (كم)", "تكلفة الوقود", "مدة العمل", "الحالة"})
	for _, r := range rows {
		_ = w.Write([]string{
			sanitizeSpreadsheetCell(fmt.Sprintf("%v", r["id"])),
			sanitizeSpreadsheetCell(fmt.Sprintf("%v", r["employee_name"])),
			sanitizeSpreadsheetCell(fmt.Sprintf("%v", r["national_id"])),
			sanitizeSpreadsheetCell(fmt.Sprintf("%v", r["branch_name"])),
			sanitizeSpreadsheetCell(fmt.Sprintf("%v", r["start_time"])),
			sanitizeSpreadsheetCell(fmt.Sprintf("%v", r["orders_count"])),
			sanitizeSpreadsheetCell(fmt.Sprintf("%v", r["distance"])),
			sanitizeSpreadsheetCell(fmt.Sprintf("%v", r["fuel_cost"])),
			sanitizeSpreadsheetCell(fmt.Sprintf("%v", r["working_duration"])),
			sanitizeSpreadsheetCell(fmt.Sprintf("%v", r["status"])),
		})
	}
	w.Flush()
	return buf.Bytes(), nil
}

func (s *reportService) GetDailyReport(ctx context.Context, dateStr string, branchID *uuid.UUID) (*DailyReportResponse, error) {
	if dateStr == "" {
		dateStr = time.Now().Format("2006-01-02")
	}
	return s.repo.GetDailyReport(ctx, dateStr, branchID)
}

func (s *reportService) ExportDailyReport(ctx context.Context, dateStr string, branchID *uuid.UUID) ([]byte, error) {
	rep, err := s.GetDailyReport(ctx, dateStr, branchID)
	if err != nil {
		return nil, err
	}

	f := excelize.NewFile()
	defer func() { _ = f.Close() }()

	const sheet = "التقرير اليومي"
	defaultSheet := f.GetSheetName(0)
	_ = f.SetSheetName(defaultSheet, sheet)

	rtl := true
	_ = f.SetSheetView(sheet, 0, &excelize.ViewOptions{RightToLeft: &rtl})

	titleStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 14, Color: "#FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#212121"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
	})
	headerStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 11, Color: "#FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#E15200"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#D1D5DB", Style: 1},
			{Type: "right", Color: "#D1D5DB", Style: 1},
			{Type: "top", Color: "#D1D5DB", Style: 1},
			{Type: "bottom", Color: "#D1D5DB", Style: 1},
		},
	})
	cellStyle, _ := f.NewStyle(&excelize.Style{
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#E5E7EB", Style: 1},
			{Type: "right", Color: "#E5E7EB", Style: 1},
			{Type: "top", Color: "#E5E7EB", Style: 1},
			{Type: "bottom", Color: "#E5E7EB", Style: 1},
		},
	})
	totalStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 11, Color: "#111827"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#FEF3C7"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "top", Color: "#9CA3AF", Style: 2},
			{Type: "bottom", Color: "#9CA3AF", Style: 2},
			{Type: "left", Color: "#D1D5DB", Style: 1},
			{Type: "right", Color: "#D1D5DB", Style: 1},
		},
	})

	absentHeaderStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 11, Color: "#FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#DC2626"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#FCA5A5", Style: 1},
			{Type: "right", Color: "#FCA5A5", Style: 1},
			{Type: "top", Color: "#FCA5A5", Style: 1},
			{Type: "bottom", Color: "#FCA5A5", Style: 1},
		},
	})
	absentCellStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Color: "#991B1B"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#FEF2F2"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true},
		Border: []excelize.Border{
			{Type: "left", Color: "#FECACA", Style: 1},
			{Type: "right", Color: "#FECACA", Style: 1},
			{Type: "top", Color: "#FECACA", Style: 1},
			{Type: "bottom", Color: "#FECACA", Style: 1},
		},
	})

	// Title row
	_ = f.MergeCell(sheet, "A1", "K1")
	_ = f.SetCellValue(sheet, "A1", fmt.Sprintf("التقرير اليومي للعمليات — %s", rep.Date))
	_ = f.SetCellStyle(sheet, "A1", "K1", titleStyle)
	_ = f.SetRowHeight(sheet, 1, 30)

	// Header row
	headers := []string{"#", "المندوب", "الفرع", "التطبيق", "الدباب", "الطلبات", "المسافة (كم)", "الوقود (ر.س)", "مدة العمل", "الحالة", "سبب الغياب / ملاحظات"}
	for i, h := range headers {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetCellValue(sheet, fmt.Sprintf("%s2", col), h)
	}
	_ = f.SetCellStyle(sheet, "A2", "K2", headerStyle)
	_ = f.SetRowHeight(sheet, 2, 24)

	// Sort by orders descending (same as UI)
	employees := make([]DailyEmployeeRow, len(rep.Employees))
	copy(employees, rep.Employees)
	sort.SliceStable(employees, func(i, j int) bool {
		return employees[i].OrdersCount > employees[j].OrdersCount
	})

	statusAr := map[string]string{
		"ACTIVE":    "نشط",
		"COMPLETED": "مكتمل",
		"CANCELLED": "ملغي",
	}

	rowIdx := 3
	for idx, e := range employees {
		st := statusAr[e.Status]
		if st == "" {
			st = e.Status
		}
		_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", rowIdx), idx+1)
		_ = f.SetCellValue(sheet, fmt.Sprintf("B%d", rowIdx), sanitizeSpreadsheetCell(e.EmployeeName))
		_ = f.SetCellValue(sheet, fmt.Sprintf("C%d", rowIdx), sanitizeSpreadsheetCell(e.BranchName))
		_ = f.SetCellValue(sheet, fmt.Sprintf("D%d", rowIdx), sanitizeSpreadsheetCell(e.AppName))
		_ = f.SetCellValue(sheet, fmt.Sprintf("E%d", rowIdx), sanitizeSpreadsheetCell(e.MotorcycleNumber))
		_ = f.SetCellValue(sheet, fmt.Sprintf("F%d", rowIdx), e.OrdersCount)
		_ = f.SetCellValue(sheet, fmt.Sprintf("G%d", rowIdx), e.Distance)
		_ = f.SetCellValue(sheet, fmt.Sprintf("H%d", rowIdx), e.FuelCost)
		_ = f.SetCellValue(sheet, fmt.Sprintf("I%d", rowIdx), sanitizeSpreadsheetCell(e.WorkingDuration))
		_ = f.SetCellValue(sheet, fmt.Sprintf("J%d", rowIdx), sanitizeSpreadsheetCell(st))
		_ = f.SetCellValue(sheet, fmt.Sprintf("K%d", rowIdx), sanitizeSpreadsheetCell(e.ReviewNotes))
		_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", rowIdx), fmt.Sprintf("K%d", rowIdx), cellStyle)
		_ = f.SetRowHeight(sheet, rowIdx, 20)
		rowIdx++
	}

	// Totals row
	_ = f.MergeCell(sheet, fmt.Sprintf("A%d", rowIdx), fmt.Sprintf("E%d", rowIdx))
	_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", rowIdx), fmt.Sprintf("الإجمالي (%d مندوب)", len(employees)))
	_ = f.SetCellValue(sheet, fmt.Sprintf("F%d", rowIdx), rep.TotalOrders)
	_ = f.SetCellValue(sheet, fmt.Sprintf("G%d", rowIdx), rep.TotalKM)
	_ = f.SetCellValue(sheet, fmt.Sprintf("H%d", rowIdx), rep.TotalFuel)
	_ = f.SetCellValue(sheet, fmt.Sprintf("I%d", rowIdx), "")
	_ = f.SetCellValue(sheet, fmt.Sprintf("J%d", rowIdx), "")
	_ = f.SetCellValue(sheet, fmt.Sprintf("K%d", rowIdx), "")
	_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", rowIdx), fmt.Sprintf("K%d", rowIdx), totalStyle)
	_ = f.SetRowHeight(sheet, rowIdx, 24)
	rowIdx++

	// Absent employees section (if any)
	if len(rep.AbsentEmployees) > 0 {
		rowIdx++ // blank spacer row
		_ = f.MergeCell(sheet, fmt.Sprintf("A%d", rowIdx), fmt.Sprintf("K%d", rowIdx))
		_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", rowIdx), fmt.Sprintf("المناديب الغياب (%d مندوب)", len(rep.AbsentEmployees)))
		_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", rowIdx), fmt.Sprintf("K%d", rowIdx), absentHeaderStyle)
		_ = f.SetRowHeight(sheet, rowIdx, 24)
		rowIdx++

		absentStatusAr := map[string]string{
			"absent":              "غياب",
			"excused":             "غياب بعذر",
			"sick_without_report": "غياب مرضي (بدون تقرير)",
			"sick":                "إجازة مرضية",
			"sick_leave":          "إجازة مرضية",
			"no_shift":            "بدون شفت",
			"leave":               "إجازة",
			"off":                 "إجازة",
		}

		for idx, a := range rep.AbsentEmployees {
			st := absentStatusAr[strings.ToLower(strings.TrimSpace(a.Status))]
			if st == "" {
				st = "غياب"
			}
			reason := strings.TrimSpace(a.Reason)
			if reason == "" {
				reason = "—"
			}
			moto := strings.TrimSpace(a.MotorcycleNumber)
			if moto == "" {
				moto = "—"
			}
			_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", rowIdx), idx+1)
			_ = f.SetCellValue(sheet, fmt.Sprintf("B%d", rowIdx), sanitizeSpreadsheetCell(a.EmployeeName))
			_ = f.SetCellValue(sheet, fmt.Sprintf("C%d", rowIdx), sanitizeSpreadsheetCell(a.BranchName))
			_ = f.SetCellValue(sheet, fmt.Sprintf("D%d", rowIdx), "لا يوجد")
			_ = f.SetCellValue(sheet, fmt.Sprintf("E%d", rowIdx), sanitizeSpreadsheetCell(moto))
			_ = f.SetCellValue(sheet, fmt.Sprintf("F%d", rowIdx), 0)
			_ = f.SetCellValue(sheet, fmt.Sprintf("G%d", rowIdx), 0)
			_ = f.SetCellValue(sheet, fmt.Sprintf("H%d", rowIdx), 0)
			_ = f.SetCellValue(sheet, fmt.Sprintf("I%d", rowIdx), "—")
			_ = f.SetCellValue(sheet, fmt.Sprintf("J%d", rowIdx), sanitizeSpreadsheetCell(st))
			_ = f.SetCellValue(sheet, fmt.Sprintf("K%d", rowIdx), sanitizeSpreadsheetCell(reason))
			_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", rowIdx), fmt.Sprintf("K%d", rowIdx), absentCellStyle)
			_ = f.SetRowHeight(sheet, rowIdx, 22)
			rowIdx++
		}
	}

	colWidths := map[string]float64{
		"A": 6, "B": 28, "C": 16, "D": 15, "E": 14,
		"F": 12, "G": 15, "H": 15, "I": 14, "J": 18, "K": 34,
	}
	for col, w := range colWidths {
		_ = f.SetColWidth(sheet, col, col, w)
	}

	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
