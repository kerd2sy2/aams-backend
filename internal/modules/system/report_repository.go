package system

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// normalizeDailyApp resolves the canonical app key and Arabic display label from
// work_session.application_type -> work_session.app_orders_json -> employee.application_type.
// Never falls back to a numeric identifier code (like "12").
func normalizeDailyApp(wsAppType, wsAppOrdersJSON, empAppType string) (string, string) {
	candidates := []string{strings.TrimSpace(wsAppType)}

	if trimmed := strings.TrimSpace(wsAppOrdersJSON); trimmed != "" {
		var entries []struct {
			AppType string `json:"app_type"`
			AppName string `json:"app_name"`
		}
		if err := json.Unmarshal([]byte(trimmed), &entries); err == nil {
			for _, e := range entries {
				if v := strings.TrimSpace(e.AppType); v != "" {
					candidates = append(candidates, v)
				}
				if v := strings.TrimSpace(e.AppName); v != "" {
					candidates = append(candidates, v)
				}
			}
		}
	}

	if v := strings.TrimSpace(empAppType); v != "" {
		candidates = append(candidates, v)
	}

	for _, raw := range candidates {
		if raw == "" {
			continue
		}
		low := strings.ToLower(raw)
		switch {
		case strings.Contains(low, "keeta") || strings.Contains(raw, "كيتا"):
			return "keeta", "كيتا"
		case strings.Contains(low, "ninja") || strings.Contains(raw, "نينجا"):
			return "ninja", "نينجا"
		case strings.Contains(low, "hunger") || strings.Contains(raw, "هنجر") || strings.Contains(raw, "هنقر"):
			return "hunger", "هنقرستيشن"
		case strings.Contains(low, "toyou") || strings.Contains(low, "toyo") || strings.Contains(raw, "تو يو"):
			return "toyou", "تو يو"
		}
	}

	return "other", "عام"
}

func (r *gormSystemRepository) GetDailyReport(ctx context.Context, dateStr string, branchID *uuid.UUID) (*DailyReportResponse, error) {
	resp := &DailyReportResponse{
		Date:            dateStr,
		AppSummaries:    make([]DailyAppSummary, 0),
		Employees:       make([]DailyEmployeeRow, 0),
		Rows:            make([]DailyEmployeeRow, 0),
		AbsentEmployees: make([]DailyAbsentRow, 0),
	}

	query := r.db.WithContext(ctx).Table("work_sessions").
		Select("work_sessions.employee_id, work_sessions.application_id, work_sessions.application_type, work_sessions.app_orders_json, work_sessions.motorcycle_number, work_sessions.orders_count, work_sessions.distance, work_sessions.fuel_cost, work_sessions.start_time, work_sessions.end_time, work_sessions.status, work_sessions.review_notes, work_sessions.is_reviewed, employees.name as employee_name, employees.key_number, employees.application_id as emp_application_id, employees.application_type as emp_application_type, branches.name as branch_name").
		Joins("LEFT JOIN employees ON employees.id = work_sessions.employee_id").
		Joins("LEFT JOIN branches ON branches.id = employees.branch_id").
		Where("work_sessions.deleted_at IS NULL AND COALESCE(employees.is_test_account, false) = false")

	riyadh := time.FixedZone("Asia/Riyadh", 3*60*60)
	if t, err := time.ParseInLocation("2006-01-02", dateStr, riyadh); err == nil {
		startOfDay := time.Date(t.Year(), t.Month(), t.Day(), 4, 30, 0, 0, riyadh)
		endOfDay := startOfDay.Add(24 * time.Hour)
		query = query.Where("work_sessions.start_time >= ? AND work_sessions.start_time < ?", startOfDay, endOfDay)
	} else {
		query = query.Where("DATE(work_sessions.start_time) = ?", dateStr)
	}

	if branchID != nil {
		query = query.Where("employees.branch_id = ?", *branchID)
	}

	var rows []struct {
		EmployeeID         string     `gorm:"column:employee_id"`
		EmployeeName       string     `gorm:"column:employee_name"`
		BranchName         string     `gorm:"column:branch_name"`
		KeyNumber          string     `gorm:"column:key_number"`
		ApplicationID      string     `gorm:"column:application_id"`
		ApplicationType    string     `gorm:"column:application_type"`
		AppOrdersJSON      string     `gorm:"column:app_orders_json"`
		EmpApplicationID   string     `gorm:"column:emp_application_id"`
		EmpApplicationType string     `gorm:"column:emp_application_type"`
		MotorcycleNumber   string     `gorm:"column:motorcycle_number"`
		OrdersCount        int        `gorm:"column:orders_count"`
		Distance           float64    `gorm:"column:distance"`
		FuelCost           float64    `gorm:"column:fuel_cost"`
		StartTime          time.Time  `gorm:"column:start_time"`
		EndTime            *time.Time `gorm:"column:end_time"`
		Status             string     `gorm:"column:status"`
		ReviewNotes        string     `gorm:"column:review_notes"`
		IsReviewed         bool       `gorm:"column:is_reviewed"`
	}

	if err := query.Scan(&rows).Error; err != nil {
		return nil, err
	}

	// Build identifier (app|code) and code/name -> display name lookup
	identNameByAppKey := make(map[string]string)
	identNameByKey := make(map[string]string)
	var identRows []struct {
		Code    string `gorm:"column:code"`
		Name    string `gorm:"column:name"`
		AppName string `gorm:"column:app_name"`
	}
	if err := r.db.WithContext(ctx).Table("identifiers").
		Select("code, name, app_name").
		Where("deleted_at IS NULL").
		Scan(&identRows).Error; err == nil {
		for _, idr := range identRows {
			display := strings.TrimSpace(idr.Name)
			if display == "" {
				display = strings.TrimSpace(idr.Code)
			}
			if display == "" {
				continue
			}
			idAppType, _ := normalizeDailyApp(idr.AppName, "", "")
			for _, k := range []string{idr.Code, idr.Name} {
				kNorm := strings.ToLower(strings.TrimSpace(k))
				if kNorm == "" {
					continue
				}
				if idAppType != "" && idAppType != "other" {
					appKey := idAppType + "|" + kNorm
					if _, exists := identNameByAppKey[appKey]; !exists {
						identNameByAppKey[appKey] = display
					}
				}
				if _, exists := identNameByKey[kNorm]; !exists {
					identNameByKey[kNorm] = display
				}
			}
		}
	}
	resolveIdentifierName := func(appType, rawID string) string {
		trimmed := strings.TrimSpace(rawID)
		if trimmed == "" {
			return ""
		}
		kNorm := strings.ToLower(trimmed)
		if appType != "" && appType != "other" {
			if name, ok := identNameByAppKey[appType+"|"+kNorm]; ok && name != "" {
				return name
			}
		}
		if name, ok := identNameByKey[kNorm]; ok && name != "" {
			return name
		}
		return trimmed
	}

	type dailyAppOrderEntry struct {
		AppType     string `json:"app_type"`
		AppName     string `json:"app_name"`
		AppID       string `json:"app_id"`
		OrdersCount int    `json:"orders_count"`
	}

	appSummaryMap := make(map[string]*DailyAppSummary)
	appDriversMap := make(map[string]map[string]bool)

	workedEmpIDs := make(map[string]bool, len(rows))
	for _, row := range rows {
		if row.EmployeeID != "" && (row.OrdersCount > 0 || row.Distance > 0 || row.FuelCost > 0) {
			workedEmpIDs[row.EmployeeID] = true
		}
		resp.TotalOrders += row.OrdersCount
		resp.TotalKM += row.Distance
		resp.TotalFuel += row.FuelCost
		resp.TotalSessions++

		dur := "0 ساعة"
		if row.EndTime != nil {
			d := row.EndTime.Sub(row.StartTime)
			dur = fmt.Sprintf("%.1f ساعة", d.Hours())
		}

		// Expand multi-identifier shifts from app_orders_json into separate rows
		var splitEntries []dailyAppOrderEntry
		if trimmed := strings.TrimSpace(row.AppOrdersJSON); trimmed != "" {
			var parsed []dailyAppOrderEntry
			if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil {
				for _, e := range parsed {
					if strings.TrimSpace(e.AppID) != "" || strings.TrimSpace(e.AppType) != "" || e.OrdersCount > 0 {
						splitEntries = append(splitEntries, e)
					}
				}
			}
		}

		if len(splitEntries) > 1 {
			for idx, entry := range splitEntries {
				appCandidate := strings.TrimSpace(entry.AppType)
				if appCandidate == "" {
					appCandidate = strings.TrimSpace(entry.AppName)
				}
				appType, appName := normalizeDailyApp(appCandidate, "", row.EmpApplicationType)
				identCode := strings.TrimSpace(entry.AppID)
				if identCode == "" {
					identCode = strings.TrimSpace(row.ApplicationID)
				}
				if identCode == "" {
					identCode = strings.TrimSpace(row.EmpApplicationID)
				}
				rowDist := 0.0
				rowFuel := 0.0
				rowSess := 0
				if idx == 0 {
					rowDist = row.Distance
					rowFuel = row.FuelCost
					rowSess = 1
				}
				empRow := DailyEmployeeRow{
					EmployeeID:       row.EmployeeID,
					EmployeeName:     row.EmployeeName,
					BranchName:       row.BranchName,
					KeyNumber:        row.KeyNumber,
					AppType:          appType,
					AppName:          appName,
					IdentifierCode:   identCode,
					IdentifierName:   resolveIdentifierName(appType, identCode),
					MotorcycleNumber: row.MotorcycleNumber,
					SessionsCount:    rowSess,
					OrdersCount:      entry.OrdersCount,
					TotalOrders:      entry.OrdersCount,
					Distance:         rowDist,
					TotalKM:          rowDist,
					FuelCost:         rowFuel,
					TotalFuel:        rowFuel,
					WorkingDuration:  dur,
					Status:           row.Status,
					ReviewNotes:      row.ReviewNotes,
					IsReviewed:       row.IsReviewed,
				}
				resp.Employees = append(resp.Employees, empRow)

				if _, ok := appSummaryMap[appType]; !ok {
					appSummaryMap[appType] = &DailyAppSummary{
						AppType: appType,
						AppName: appName,
					}
					appDriversMap[appType] = make(map[string]bool)
				}
				s := appSummaryMap[appType]
				s.TotalOrders += entry.OrdersCount
				s.TotalKM += rowDist
				s.TotalFuel += rowFuel
				if row.EmployeeID != "" && !appDriversMap[appType][row.EmployeeID] {
					appDriversMap[appType][row.EmployeeID] = true
					s.Count++
				}
			}
			continue
		}

		appType, appName := normalizeDailyApp(row.ApplicationType, row.AppOrdersJSON, row.EmpApplicationType)
		identCode := strings.TrimSpace(row.ApplicationID)
		if len(splitEntries) == 1 && strings.TrimSpace(splitEntries[0].AppID) != "" {
			identCode = strings.TrimSpace(splitEntries[0].AppID)
		}
		if identCode == "" {
			identCode = strings.TrimSpace(row.EmpApplicationID)
		}

		empRow := DailyEmployeeRow{
			EmployeeID:       row.EmployeeID,
			EmployeeName:     row.EmployeeName,
			BranchName:       row.BranchName,
			KeyNumber:        row.KeyNumber,
			AppType:          appType,
			AppName:          appName,
			IdentifierCode:   identCode,
			IdentifierName:   resolveIdentifierName(appType, identCode),
			MotorcycleNumber: row.MotorcycleNumber,
			SessionsCount:    1,
			OrdersCount:      row.OrdersCount,
			TotalOrders:      row.OrdersCount,
			Distance:         row.Distance,
			TotalKM:          row.Distance,
			FuelCost:         row.FuelCost,
			TotalFuel:        row.FuelCost,
			WorkingDuration:  dur,
			Status:           row.Status,
			ReviewNotes:      row.ReviewNotes,
			IsReviewed:       row.IsReviewed,
		}
		resp.Employees = append(resp.Employees, empRow)

		if _, ok := appSummaryMap[appType]; !ok {
			appSummaryMap[appType] = &DailyAppSummary{
				AppType: appType,
				AppName: appName,
			}
			appDriversMap[appType] = make(map[string]bool)
		}
		s := appSummaryMap[appType]
		s.TotalOrders += row.OrdersCount
		s.TotalKM += row.Distance
		s.TotalFuel += row.FuelCost
		if row.EmployeeID != "" && !appDriversMap[appType][row.EmployeeID] {
			appDriversMap[appType][row.EmployeeID] = true
			s.Count++
		}
	}

	for _, s := range appSummaryMap {
		resp.AppSummaries = append(resp.AppSummaries, *s)
	}
	resp.Rows = resp.Employees

	// Fetch absent / excused / sick employees recorded in attendances for this date
	absQ := r.db.WithContext(ctx).Table("attendances").
		Select("attendances.employee_id, attendances.status, attendances.note, employees.name as employee_name, employees.key_number, employees.motorcycle_number, branches.name as branch_name").
		Joins("JOIN employees ON employees.id = attendances.employee_id").
		Joins("LEFT JOIN branches ON branches.id = employees.branch_id").
		Where("attendances.date = ? AND LOWER(COALESCE(attendances.status, '')) != 'present' AND employees.deleted_at IS NULL AND COALESCE(employees.is_test_account, false) = false", dateStr)
	if branchID != nil {
		absQ = absQ.Where("employees.branch_id = ?", *branchID)
	}
	var absentRows []struct {
		EmployeeID       string `gorm:"column:employee_id"`
		EmployeeName     string `gorm:"column:employee_name"`
		BranchName       string `gorm:"column:branch_name"`
		KeyNumber        string `gorm:"column:key_number"`
		MotorcycleNumber string `gorm:"column:motorcycle_number"`
		Status           string `gorm:"column:status"`
		Note             string `gorm:"column:note"`
	}
	absentSeenIDs := make(map[string]bool)
	if err := absQ.Order("branches.name ASC, employees.name ASC").Scan(&absentRows).Error; err == nil {
		for _, a := range absentRows {
			if workedEmpIDs[a.EmployeeID] || absentSeenIDs[a.EmployeeID] {
				continue
			}
			absentSeenIDs[a.EmployeeID] = true
			resp.AbsentEmployees = append(resp.AbsentEmployees, DailyAbsentRow{
				EmployeeID:       a.EmployeeID,
				EmployeeName:     a.EmployeeName,
				BranchName:       a.BranchName,
				KeyNumber:        a.KeyNumber,
				MotorcycleNumber: a.MotorcycleNumber,
				Status:           strings.TrimSpace(a.Status),
				Reason:           strings.TrimSpace(a.Note),
			})
		}
	}

	// Include employees with approved leave_requests covering this date
	leaveQ := r.db.WithContext(ctx).Table("leave_requests").
		Select("leave_requests.employee_id, leave_requests.leave_type, leave_requests.reason, employees.name as employee_name, employees.key_number, employees.motorcycle_number, branches.name as branch_name").
		Joins("JOIN employees ON employees.id = leave_requests.employee_id").
		Joins("LEFT JOIN branches ON branches.id = employees.branch_id").
		Where("leave_requests.deleted_at IS NULL AND UPPER(COALESCE(leave_requests.status, '')) = 'APPROVED' AND leave_requests.start_date <= ? AND leave_requests.end_date >= ? AND employees.deleted_at IS NULL AND COALESCE(employees.is_test_account, false) = false", dateStr, dateStr)
	if branchID != nil {
		leaveQ = leaveQ.Where("employees.branch_id = ?", *branchID)
	}
	var leaveRows []struct {
		EmployeeID       string `gorm:"column:employee_id"`
		EmployeeName     string `gorm:"column:employee_name"`
		BranchName       string `gorm:"column:branch_name"`
		KeyNumber        string `gorm:"column:key_number"`
		MotorcycleNumber string `gorm:"column:motorcycle_number"`
		LeaveType        string `gorm:"column:leave_type"`
		Reason           string `gorm:"column:reason"`
	}
	if err := leaveQ.Order("branches.name ASC, employees.name ASC").Scan(&leaveRows).Error; err == nil {
		for _, lr := range leaveRows {
			if workedEmpIDs[lr.EmployeeID] || absentSeenIDs[lr.EmployeeID] {
				continue
			}
			absentSeenIDs[lr.EmployeeID] = true
			st := "leave"
			ltLow := strings.ToLower(strings.TrimSpace(lr.LeaveType))
			if strings.Contains(ltLow, "sick") || strings.Contains(lr.LeaveType, "مرض") {
				st = "sick_leave"
			}
			reason := strings.TrimSpace(lr.Reason)
			if reason == "" {
				if st == "sick_leave" {
					reason = "إجازة مرضية"
				} else {
					reason = "إجازة"
				}
			}
			resp.AbsentEmployees = append(resp.AbsentEmployees, DailyAbsentRow{
				EmployeeID:       lr.EmployeeID,
				EmployeeName:     lr.EmployeeName,
				BranchName:       lr.BranchName,
				KeyNumber:        lr.KeyNumber,
				MotorcycleNumber: lr.MotorcycleNumber,
				Status:           st,
				Reason:           reason,
			})
		}
	}

	// Include employees whose current work_status is SICK_LEAVE
	sickQ := r.db.WithContext(ctx).Table("employees").
		Select("employees.id as employee_id, employees.name as employee_name, employees.key_number, employees.motorcycle_number, branches.name as branch_name").
		Joins("LEFT JOIN branches ON branches.id = employees.branch_id").
		Where("employees.deleted_at IS NULL AND COALESCE(employees.is_test_account, false) = false AND UPPER(COALESCE(employees.work_status, '')) = 'SICK_LEAVE'")
	if branchID != nil {
		sickQ = sickQ.Where("employees.branch_id = ?", *branchID)
	}
	var sickRows []struct {
		EmployeeID       string `gorm:"column:employee_id"`
		EmployeeName     string `gorm:"column:employee_name"`
		BranchName       string `gorm:"column:branch_name"`
		KeyNumber        string `gorm:"column:key_number"`
		MotorcycleNumber string `gorm:"column:motorcycle_number"`
	}
	if err := sickQ.Order("branches.name ASC, employees.name ASC").Scan(&sickRows).Error; err == nil {
		for _, sr := range sickRows {
			if workedEmpIDs[sr.EmployeeID] || absentSeenIDs[sr.EmployeeID] {
				continue
			}
			absentSeenIDs[sr.EmployeeID] = true
			resp.AbsentEmployees = append(resp.AbsentEmployees, DailyAbsentRow{
				EmployeeID:       sr.EmployeeID,
				EmployeeName:     sr.EmployeeName,
				BranchName:       sr.BranchName,
				KeyNumber:        sr.KeyNumber,
				MotorcycleNumber: sr.MotorcycleNumber,
				Status:           "sick_leave",
				Reason:           "إجازة مرضية",
			})
		}
	}

	return resp, nil
}

func (r *gormSystemRepository) GetReports(ctx context.Context, filter ReportFilter) ([]map[string]interface{}, int64, error) {
	var total int64
	query := r.db.WithContext(ctx).Table("work_sessions").
		Select("work_sessions.*, employees.name as employee_name, employees.national_id, employees.key_number, employees.phone as employee_phone, employees.personal_image as employee_image, (employees.deleted_at IS NOT NULL) as employee_archived, branches.name as branch_name").
		Joins("LEFT JOIN employees ON employees.id = work_sessions.employee_id").
		Joins("LEFT JOIN branches ON branches.id = employees.branch_id").
		Where("work_sessions.deleted_at IS NULL")

	if filter.BranchID != nil {
		query = query.Where("employees.branch_id = ?", *filter.BranchID)
	}
	riyadh := time.FixedZone("Asia/Riyadh", 3*60*60)
	if filter.StartDate != "" {
		if t, err := time.ParseInLocation("2006-01-02", filter.StartDate, riyadh); err == nil {
			query = query.Where("work_sessions.start_time >= ?", time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, riyadh))
		} else {
			query = query.Where("work_sessions.start_time >= ?", filter.StartDate)
		}
	}
	if filter.EndDate != "" {
		if t, err := time.ParseInLocation("2006-01-02", filter.EndDate, riyadh); err == nil {
			endExclusive := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, riyadh).Add(24 * time.Hour)
			query = query.Where("work_sessions.start_time < ?", endExclusive)
		} else {
			query = query.Where("work_sessions.start_time <= ?", filter.EndDate+" 23:59:59")
		}
	}
	if filter.EmployeeID != "" {
		query = query.Where("work_sessions.employee_id = ?", filter.EmployeeID)
	}
	if filter.IsReviewed != nil {
		query = query.Where("work_sessions.is_reviewed = ?", *filter.IsReviewed)
	}
	if filter.Status != "" {
		query = query.Where("work_sessions.status = ?", filter.Status)
	}

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	} else if limit > 10000 {
		limit = 10000
	}
	page := filter.Page
	if page <= 0 {
		page = 1
	}
	offset := (page - 1) * limit

	var results []map[string]interface{}
	err := query.Order("work_sessions.start_time DESC").Offset(offset).Limit(limit).Find(&results).Error
	if err != nil {
		return nil, 0, err
	}

	for i := range results {
		for _, imgCol := range []string{"start_km_image", "start_plate_image", "end_km_image"} {
			if s, ok := results[i][imgCol].(string); ok && strings.HasPrefix(s, "data:") && len(s) > 4096 {
				results[i][imgCol] = ""
			}
		}
		results[i]["working_duration"] = "—"
		startTime := parseReportTimestamp(results[i]["start_time"])
		if !startTime.IsZero() {
			endTime := parseReportTimestamp(results[i]["end_time"])
			if !endTime.IsZero() {
				d := endTime.Sub(startTime)
				hours := int(d.Hours())
				minutes := int(d.Minutes()) % 60
				if hours > 0 && minutes > 0 {
					results[i]["working_duration"] = fmt.Sprintf("%d س و %d د", hours, minutes)
				} else if hours > 0 {
					results[i]["working_duration"] = fmt.Sprintf("%d س", hours)
				} else {
					results[i]["working_duration"] = fmt.Sprintf("%d د", minutes)
				}
			} else {
				results[i]["working_duration"] = "قائم الآن"
			}
		}
	}

	return results, total, nil
}

func parseReportTimestamp(v interface{}) time.Time {
	switch t := v.(type) {
	case time.Time:
		return t
	case *time.Time:
		if t != nil {
			return *t
		}
	case string:
		for _, layout := range []string{time.RFC3339, time.RFC3339Nano, "2006-01-02 15:04:05.999999999-07:00", "2006-01-02 15:04:05"} {
			if parsed, err := time.Parse(layout, t); err == nil {
				return parsed
			}
		}
	}
	return time.Time{}
}
