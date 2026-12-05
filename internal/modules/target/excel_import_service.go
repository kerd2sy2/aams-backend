package target

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
)

type ExcelImportService interface {
	ParseAndPreviewExcel(ctx context.Context, fileBytes []byte, filename string, customDate string) (*ExcelImportPreviewResponse, error)
	ConfirmImport(ctx context.Context, req ConfirmImportRequest, adminID uuid.UUID, adminName string) (*ConfirmImportResponse, error)
}

type excelImportService struct {
	targetRepo TargetRepository
}

func NewExcelImportService(targetRepo TargetRepository) ExcelImportService {
	return &excelImportService{targetRepo: targetRepo}
}

// ParseAndPreviewExcel inspects the uploaded file, parses rows 4+, filters out footers, and checks duplicates
func (s *excelImportService) ParseAndPreviewExcel(ctx context.Context, fileBytes []byte, filename string, customDate string) (*ExcelImportPreviewResponse, error) {
	f, err := excelize.OpenReader(bytes.NewReader(fileBytes))
	if err != nil {
		return nil, fmt.Errorf("فشل في فتح ملف الإكسل: %w", err)
	}
	defer func() { _ = f.Close() }()

	sheetList := f.GetSheetList()
	if len(sheetList) == 0 {
		return nil, fmt.Errorf("الملف لا يحتوي على أي صفحات (Sheets)")
	}
	sheetName := sheetList[0]

	rows, err := f.GetRows(sheetName)
	if err != nil {
		return nil, fmt.Errorf("فشل في قراءة بيانات الصفحة %s: %w", sheetName, err)
	}

	if len(rows) < 4 {
		return nil, fmt.Errorf("ملف الإكسل لا يحتوي على صفوف بيانات كافية (الحد الأدنى 4 صفوف)")
	}

	// 1. Determine Date
	orderDate := extractDateFromFilename(filename)
	if customDate != "" {
		if matched, _ := regexp.MatchString(`^\d{4}-\d{2}-\d{2}$`, customDate); matched {
			orderDate = customDate
		}
	}
	if orderDate == "" {
		orderDate = extractDateFromRows(rows)
	}
	if orderDate == "" {
		orderDate = time.Now().Format("2006-01-02")
	}

	// 2. Identify header columns
	headerRowIndex := 2

	colSerial := 0
	colIdent := 1
	colApp := 2
	colBranch := -1
	colDriver := -1
	colNinja := -1
	colKeeta := -1
	colToyo := -1
	colHunger := -1
	colPlate := -1
	colNotes := -1

	for rIdx := 0; rIdx < len(rows) && rIdx < 5; rIdx++ {
		r := rows[rIdx]
		hasIdent := false
		for cIdx, cell := range r {
			trimCell := strings.TrimSpace(cell)
			if strings.Contains(trimCell, "المعرف") {
				hasIdent = true
				colIdent = cIdx
			}
			if strings.Contains(trimCell, "التطبيق") {
				colApp = cIdx
			}
			if strings.Contains(trimCell, "الفرع") {
				colBranch = cIdx
			}
			if strings.Contains(trimCell, "الاسم") || strings.Contains(trimCell, "المندوب") {
				colDriver = cIdx
			}
			if strings.Contains(trimCell, "نينجا") {
				colNinja = cIdx
			}
			if strings.Contains(trimCell, "كيتا") || strings.Contains(trimCell, "كينتا") {
				colKeeta = cIdx
			}
			if strings.Contains(trimCell, "تويو") {
				colToyo = cIdx
			}
			if strings.Contains(trimCell, "هنجر") || strings.Contains(trimCell, "هنقر") || strings.Contains(strings.ToLower(trimCell), "hunger") {
				colHunger = cIdx
			}
			if strings.Contains(trimCell, "اللوحة") {
				colPlate = cIdx
			}
			if strings.Contains(trimCell, "ملاحظ") {
				colNotes = cIdx
			}
		}
		if hasIdent {
			headerRowIndex = rIdx
			break
		}
	}

	if colDriver < 0 {
		if colBranch >= 0 && colBranch == 3 {
			colDriver = 4
		} else {
			colDriver = 3
		}
	}
	if colNinja < 0 && colKeeta < 0 && colToyo < 0 && colHunger < 0 {
		colNinja = 5
		colKeeta = 6
	}

	// 3. Process Data Rows
	var parsedRows []ParsedExcelRow
	identMap := make(map[string]bool)
	driverMap := make(map[string]bool)
	totalOrders := 0
	duplicatesCount := 0
	emptyIdentCount := 0

	for i := headerRowIndex + 1; i < len(rows); i++ {
		r := rows[i]
		if isFooterOrEmptyRow(r) {
			continue
		}

		identName := getCell(r, colIdent)
		driverName := getCell(r, colDriver)
		appName := getCell(r, colApp)

		if identName == "" && driverName == "" {
			continue
		}

		if identName == "" {
			emptyIdentCount++
		}
		if driverName == "" {
			driverName = identName
		}

		if appName == "كينتا" {
			appName = "كيتا"
		}

		ninjaCount := 0
		if colNinja >= 0 {
			ninjaCount = parseInt(getCell(r, colNinja))
		}
		keetaCount := 0
		if colKeeta >= 0 {
			keetaCount = parseInt(getCell(r, colKeeta))
		}
		toyoCount := 0
		if colToyo >= 0 {
			toyoCount = parseInt(getCell(r, colToyo))
		}
		hungerCount := 0
		if colHunger >= 0 {
			hungerCount = parseInt(getCell(r, colHunger))
		}
		rowTotal := ninjaCount + keetaCount + toyoCount + hungerCount

		if rowTotal == 0 {
			if n := parseInt(appName); n > 0 {
				rowTotal = n
				appName = "عام"
			}
		}

		plate := getCell(r, colPlate)
		notes := getCell(r, colNotes)
		serial := getCell(r, colSerial)
		if serial == "" {
			serial = strconv.Itoa(len(parsedRows) + 1)
		}

		if appName == "" {
			if ninjaCount > 0 && keetaCount == 0 && toyoCount == 0 && hungerCount == 0 {
				appName = "نينجا"
			} else if keetaCount > 0 && ninjaCount == 0 && toyoCount == 0 && hungerCount == 0 {
				appName = "كيتا"
			} else if toyoCount > 0 && ninjaCount == 0 && keetaCount == 0 && hungerCount == 0 {
				appName = "تويو"
			} else if hungerCount > 0 && ninjaCount == 0 && keetaCount == 0 && toyoCount == 0 {
				appName = "هنجر"
			} else {
				appName = "كيتا"
			}
		}

		isDup := false
		existingCount := 0
		var identID *uuid.UUID
		if identName != "" {
			if identObj, _ := s.targetRepo.FindIdentifierByNameAndApp(ctx, identName, appName); identObj != nil {
				identID = &identObj.ID
			}
		}
		driverObj, _ := s.targetRepo.FindDriverByName(ctx, driverName)
		if driverObj != nil {
			dup, _ := s.targetRepo.CheckDuplicates(ctx, orderDate, identID, driverObj.ID, appName)
			if dup {
				isDup = true
				duplicatesCount++
				existingCount = 1
			}
		}

		branchVal := ""
		if colBranch >= 0 {
			branchVal = getCell(r, colBranch)
		}

		parsedRow := ParsedExcelRow{
			Serial:        serial,
			Identifier:    identName,
			App:           appName,
			Branch:        branchVal,
			DriverName:    driverName,
			NinjaOrders:   ninjaCount,
			KeetaOrders:   keetaCount,
			ToyoOrders:    toyoCount,
			HungerOrders:  hungerCount,
			TotalOrders:   rowTotal,
			PlateNumber:   plate,
			Notes:         notes,
			IsDuplicate:   isDup,
			ExistingCount: existingCount,
		}

		parsedRows = append(parsedRows, parsedRow)
		if identName != "" {
			identKey := identName
			if appName != "" {
				identKey = fmt.Sprintf("%s (%s)", identName, appName)
			}
			identMap[identKey] = true
		}
		if driverName != "" {
			driverMap[driverName] = true
		}
		totalOrders += rowTotal
	}

	var identifiersList []string
	for k := range identMap {
		identifiersList = append(identifiersList, k)
	}
	var driversList []string
	for k := range driverMap {
		driversList = append(driversList, k)
	}

	var warnings []string
	if emptyIdentCount > 0 {
		warnings = append(warnings, fmt.Sprintf("⚠️ يوجد %d صف بدون معرف (المعرف فارغ)", emptyIdentCount))
	}

	return &ExcelImportPreviewResponse{
		FileName:              filename,
		OrderDate:             orderDate,
		TotalRows:             len(parsedRows),
		TotalOrders:           totalOrders,
		IdentifiersCount:      len(identifiersList),
		Identifiers:           identifiersList,
		DriversCount:          len(driversList),
		Drivers:               driversList,
		DuplicatesCount:       duplicatesCount,
		HasDuplicates:         duplicatesCount > 0,
		EmptyIdentifiersCount: emptyIdentCount,
		Warnings:              warnings,
		Rows:                  parsedRows,
	}, nil
}

