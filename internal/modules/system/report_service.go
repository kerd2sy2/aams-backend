package system

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
)

func parseKeyNumberSortValue(raw string) (int, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	var digits strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		} else if r >= '٠' && r <= '٩' {
			digits.WriteRune('0' + (r - '٠'))
		}
	}
	if digits.Len() == 0 {
		return 0, false
	}
	n, err := strconv.Atoi(digits.String())
	if err != nil {
		return 0, false
	}
	return n, true
}

func compareDailyKeyOrder(branchA, keyA, nameA, branchB, keyB, nameB string) bool {
	if branchA != branchB {
		return branchA < branchB
	}
	numA, okA := parseKeyNumberSortValue(keyA)
	numB, okB := parseKeyNumberSortValue(keyB)
	if okA && okB && numA != numB {
		return numA < numB
	}
	if okA != okB {
		return okA
	}
	if keyA != keyB {
		return keyA < keyB
	}
	return nameA < nameB
}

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

func classifyAbsenceCategory(status, reason string) string {
	st := strings.ToLower(strings.TrimSpace(status))
	rs := strings.TrimSpace(reason)

	// 1. Sick (Light Yellow)
	if st == "sick" || st == "sick_leave" || st == "sick_without_report" ||
		strings.Contains(rs, "مريض") || strings.Contains(rs, "مرض") || strings.Contains(rs, "مستشفى") {
		return "sick"
	}

	// 2. Leave / Excused (Light Green)
	if st == "leave" || st == "off" || st == "excused" || st == "annual" || st == "annual_leave" || st == "emergency" ||
		strings.Contains(rs, "إجازة") || strings.Contains(rs, "اجازة") {
		return "leave"
	}

	// 3. Unexcused absence (Light Red)
	return "absent"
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
	sickCellStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Color: "#854D0E"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#FEFCE8"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true},
		Border: []excelize.Border{
			{Type: "left", Color: "#FDE68A", Style: 1},
			{Type: "right", Color: "#FDE68A", Style: 1},
			{Type: "top", Color: "#FDE68A", Style: 1},
			{Type: "bottom", Color: "#FDE68A", Style: 1},
		},
	})
	leaveCellStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Color: "#065F46"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#ECFDF5"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true},
		Border: []excelize.Border{
			{Type: "left", Color: "#A7F3D0", Style: 1},
			{Type: "right", Color: "#A7F3D0", Style: 1},
			{Type: "top", Color: "#A7F3D0", Style: 1},
			{Type: "bottom", Color: "#A7F3D0", Style: 1},
		},
	})

	// Title row
	_ = f.MergeCell(sheet, "A1", "I1")
	_ = f.SetCellValue(sheet, "A1", fmt.Sprintf("التقرير اليومي للعمليات — %s", rep.Date))
	_ = f.SetCellStyle(sheet, "A1", "I1", titleStyle)
	_ = f.SetRowHeight(sheet, 1, 30)

	// Header row
	headers := []string{"رقم المفتاح", "المندوب", "الفرع", "التطبيق", "اسم المعرف", "الدباب", "الطلبات", "الوقود (ر.س)", "ملاحظات"}
	for i, h := range headers {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetCellValue(sheet, fmt.Sprintf("%s2", col), h)
	}
	_ = f.SetCellStyle(sheet, "A2", "I2", headerStyle)
	_ = f.SetRowHeight(sheet, 2, 24)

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

	type unifiedExportRow struct {
		IsAbsent         bool
		AbsenceCategory  string // "absent" | "sick" | "leave"
		KeyNumber        string
		EmployeeName     string
		BranchName       string
		AppName          string
		IdentifierName   string
		MotorcycleNumber string
		OrdersCount      int
		FuelCost         float64
		Notes            string
	}

	absentEmpIDs := make(map[string]bool, len(rep.AbsentEmployees))
	for _, a := range rep.AbsentEmployees {
		if a.EmployeeID != "" {
			absentEmpIDs[a.EmployeeID] = true
		}
	}

	combined := make([]unifiedExportRow, 0, len(rep.Employees)+len(rep.AbsentEmployees))
	presentEmpIDs := make(map[string]bool, len(rep.Employees))
	workingFallbackCount := 0
	for _, e := range rep.Employees {
		// If the driver is marked absent and has a zero-activity placeholder session, show only the absent row.
		if absentEmpIDs[e.EmployeeID] && e.OrdersCount == 0 && e.Distance == 0 && e.FuelCost == 0 {
			continue
		}
		identName := strings.TrimSpace(e.IdentifierName)
		if identName == "" {
			identName = strings.TrimSpace(e.IdentifierCode)
		}
		if identName == "" {
			identName = "—"
		}
		combined = append(combined, unifiedExportRow{
			IsAbsent:         false,
			KeyNumber:        strings.TrimSpace(e.KeyNumber),
			EmployeeName:     e.EmployeeName,
			BranchName:       e.BranchName,
			AppName:          e.AppName,
			IdentifierName:   identName,
			MotorcycleNumber: e.MotorcycleNumber,
			OrdersCount:      e.OrdersCount,
			FuelCost:         e.FuelCost,
			Notes:            "",
		})
		if e.EmployeeID != "" {
			presentEmpIDs[e.EmployeeID] = true
		} else {
			workingFallbackCount++
		}
	}
	workingCount := len(presentEmpIDs) + workingFallbackCount

	for _, a := range rep.AbsentEmployees {
		st := absentStatusAr[strings.ToLower(strings.TrimSpace(a.Status))]
		if st == "" {
			st = "غياب"
		}
		reason := strings.TrimSpace(a.Reason)
		noteText := st
		if reason != "" {
			if strings.Contains(reason, "غياب") || strings.Contains(reason, "إجازة") || strings.Contains(reason, "اجازة") {
				noteText = reason
			} else {
				noteText = fmt.Sprintf("%s — %s", st, reason)
			}
		}
		moto := strings.TrimSpace(a.MotorcycleNumber)
		if moto == "" {
			moto = "—"
		}
		combined = append(combined, unifiedExportRow{
			IsAbsent:         true,
			AbsenceCategory:  classifyAbsenceCategory(a.Status, reason),
			KeyNumber:        strings.TrimSpace(a.KeyNumber),
			EmployeeName:     a.EmployeeName,
			BranchName:       a.BranchName,
			AppName:          "لا يوجد",
			IdentifierName:   "لا يوجد",
			MotorcycleNumber: moto,
			OrdersCount:      0,
			FuelCost:         0,
			Notes:            noteText,
		})
	}

	// Sort unified rows by branch + key_number ascending (numeric)
	sort.SliceStable(combined, func(i, j int) bool {
		return compareDailyKeyOrder(
			combined[i].BranchName, combined[i].KeyNumber, combined[i].EmployeeName,
			combined[j].BranchName, combined[j].KeyNumber, combined[j].EmployeeName,
		)
	})

	rowIdx := 3
	for _, r := range combined {
		keyCell := r.KeyNumber
		if keyCell == "" {
			keyCell = "—"
		}
		_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", rowIdx), sanitizeSpreadsheetCell(keyCell))
		_ = f.SetCellValue(sheet, fmt.Sprintf("B%d", rowIdx), sanitizeSpreadsheetCell(r.EmployeeName))
		_ = f.SetCellValue(sheet, fmt.Sprintf("C%d", rowIdx), sanitizeSpreadsheetCell(r.BranchName))
		_ = f.SetCellValue(sheet, fmt.Sprintf("D%d", rowIdx), sanitizeSpreadsheetCell(r.AppName))
		_ = f.SetCellValue(sheet, fmt.Sprintf("E%d", rowIdx), sanitizeSpreadsheetCell(r.IdentifierName))
		_ = f.SetCellValue(sheet, fmt.Sprintf("F%d", rowIdx), sanitizeSpreadsheetCell(r.MotorcycleNumber))
		_ = f.SetCellValue(sheet, fmt.Sprintf("G%d", rowIdx), r.OrdersCount)
		_ = f.SetCellValue(sheet, fmt.Sprintf("H%d", rowIdx), r.FuelCost)
		_ = f.SetCellValue(sheet, fmt.Sprintf("I%d", rowIdx), sanitizeSpreadsheetCell(r.Notes))
		if r.IsAbsent {
			rowStyle := absentCellStyle
			switch r.AbsenceCategory {
			case "sick":
				rowStyle = sickCellStyle
			case "leave":
				rowStyle = leaveCellStyle
			}
			_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", rowIdx), fmt.Sprintf("I%d", rowIdx), rowStyle)
			_ = f.SetRowHeight(sheet, rowIdx, 22)
		} else {
			_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", rowIdx), fmt.Sprintf("I%d", rowIdx), cellStyle)
			_ = f.SetRowHeight(sheet, rowIdx, 20)
		}
		rowIdx++
	}

	// Totals row
	_ = f.MergeCell(sheet, fmt.Sprintf("A%d", rowIdx), fmt.Sprintf("F%d", rowIdx))
	totalLabel := fmt.Sprintf("الإجمالي (%d مندوب)", workingCount)
	if len(rep.AbsentEmployees) > 0 {
		totalLabel = fmt.Sprintf("الإجمالي (%d حاضر • %d غياب)", workingCount, len(rep.AbsentEmployees))
	}
	_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", rowIdx), totalLabel)
	_ = f.SetCellValue(sheet, fmt.Sprintf("G%d", rowIdx), rep.TotalOrders)
	_ = f.SetCellValue(sheet, fmt.Sprintf("H%d", rowIdx), rep.TotalFuel)
	_ = f.SetCellValue(sheet, fmt.Sprintf("I%d", rowIdx), "")
	_ = f.SetCellStyle(sheet, fmt.Sprintf("A%d", rowIdx), fmt.Sprintf("I%d", rowIdx), totalStyle)
	_ = f.SetRowHeight(sheet, rowIdx, 24)
	_ = absentHeaderStyle

	colWidths := map[string]float64{
		"A": 12, "B": 28, "C": 16, "D": 14, "E": 26,
		"F": 14, "G": 12, "H": 15, "I": 34,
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
