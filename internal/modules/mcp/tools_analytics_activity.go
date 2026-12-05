package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

func (h *Handler) toolGetEmployeeDailyActivity(ctx context.Context, auth *AuthContext, rawArgs json.RawMessage) (interface{}, error) {
	var args struct {
		EmployeeQuery string `json:"employee_query"`
		DateFrom      string `json:"date_from"`
		DateTo        string `json:"date_to"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil || strings.TrimSpace(args.EmployeeQuery) == "" {
		return nil, fmt.Errorf("يرجى تحديد اسم المندوب أو رقم المفتاح أو الجوال (employee_query)")
	}
	qStr := strings.TrimSpace(args.EmployeeQuery)
	like := "%" + qStr + "%"

	_, _, todayStr := operationalDayBounds(time.Now())
	nowLocal := time.Now().In(time.Local)
	fromStr := strings.TrimSpace(args.DateFrom)
	if fromStr == "" {
		fromStr = time.Date(nowLocal.Year(), nowLocal.Month(), 1, 0, 0, 0, 0, time.Local).Format("2006-01-02")
	}
	toStr := strings.TrimSpace(args.DateTo)
	if toStr == "" {
		toStr = todayStr
	}

	startDay, err1 := time.ParseInLocation("2006-01-02", fromStr, time.Local)
	endDay, err2 := time.ParseInLocation("2006-01-02", toStr, time.Local)
	if err1 != nil || err2 != nil || endDay.Before(startDay) {
		return nil, fmt.Errorf("تواريخ غير صالحة (يجب أن تكون YYYY-MM-DD وتاريخ النهاية >= البداية)")
	}
	if endDay.Sub(startDay).Hours()/24 > 62 {
		return nil, fmt.Errorf("الحد الأقصى للاستعلام اليومي هو 62 يوماً في المرة الواحدة")
	}

	type empRow struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		KeyNumber string `json:"key_number"`
	}
	eq := h.db.WithContext(ctx).Table("employees").
		Select("id::text AS id, name, COALESCE(key_number,'') AS key_number").
		Where("deleted_at IS NULL AND (name ILIKE ? OR key_number = ? OR phone = ?)", like, qStr, qStr)
	if auth.EffectiveBranch != nil {
		eq = eq.Where("branch_id = ?", *auth.EffectiveBranch)
	}
	var matches []empRow
	if err := eq.Order("name ASC").Limit(5).Scan(&matches).Error; err != nil {
		return nil, err
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("لم يتم العثور على مندوب مطابق لـ '%s'", qStr)
	}
	if len(matches) > 1 {
		return map[string]interface{}{
			"found":      false,
			"message":    "يوجد أكثر من مندوب مطابق، يرجى تحديد الاسم الكامل أو رقم المفتاح",
			"candidates": matches,
		}, nil
	}
	emp := matches[0]

	// 1. Fetch work_sessions grouped by Riyadh calendar date (00:00-23:59) matching Dashboard & Manual Entry
	winStart := startDay
	winEnd := endDay.AddDate(0, 0, 1)
	type wsDay struct {
		OpDate   string
		Sessions int64
		Orders   int64
		Distance float64
	}
	var wsRows []wsDay
	_ = h.db.WithContext(ctx).Table("work_sessions").
		Select(`to_char(start_time AT TIME ZONE 'Asia/Riyadh', 'YYYY-MM-DD') AS op_date,
			COUNT(*) AS sessions, COALESCE(SUM(orders_count),0) AS orders, COALESCE(SUM(distance),0) AS distance`).
		Where("deleted_at IS NULL AND employee_id = ? AND start_time >= ? AND start_time < ?", emp.ID, winStart, winEnd).
		Group("op_date").Scan(&wsRows).Error
	wsMap := make(map[string]wsDay, len(wsRows))
	for _, r := range wsRows {
		wsMap[r.OpDate] = r
	}

	// 2. Fetch manual attendance marks (if any)
	type attRow struct {
		Date   string
		Status string
		Note   string
	}
	var attRows []attRow
	_ = h.db.WithContext(ctx).Table("attendances").
		Select("date, LOWER(COALESCE(status,'')) AS status, COALESCE(note,'') AS note").
		Where("employee_id = ? AND date >= ? AND date <= ?", emp.ID, fromStr, toStr).
		Scan(&attRows).Error
	attMap := make(map[string]attRow, len(attRows))
	for _, a := range attRows {
		attMap[a.Date] = a
	}

	// 3. Fetch approved leaves overlapping the window
	type lvRow struct {
		StartDate string
		EndDate   string
	}
	var lvRows []lvRow
	_ = h.db.WithContext(ctx).Table("leave_requests").
		Select("COALESCE(start_date,'') AS start_date, COALESCE(end_date,'') AS end_date").
		Where("deleted_at IS NULL AND employee_id = ? AND LOWER(status) = 'approved' AND start_date <= ? AND end_date >= ?", emp.ID, toStr, fromStr).
		Scan(&lvRows).Error
	isOnLeave := func(d string) bool {
		for _, lv := range lvRows {
			if lv.StartDate != "" && lv.EndDate != "" && d >= lv.StartDate && d <= lv.EndDate {
				return true
			}
		}
		return false
	}

	type dayDetail struct {
		Date        string  `json:"date"`
		Status      string  `json:"status"` // "present" | "absent" | "leave"
		Sessions    int64   `json:"sessions"`
		OrdersCount int64   `json:"orders_count"`
		DistanceKM  float64 `json:"distance_km"`
		Note        string  `json:"note,omitempty"`
	}

	var breakdown []dayDetail
	var absentDates []string
	var leaveDates []string
	var workedDays, totalOrders int64
	var totalDistance float64

	for cur := startDay; !cur.After(endDay); cur = cur.AddDate(0, 0, 1) {
		ds := cur.Format("2006-01-02")
		ws, hasWS := wsMap[ds]
		att, hasAtt := attMap[ds]

		item := dayDetail{Date: ds}
		if hasWS && ws.Sessions > 0 {
			item.Status = "present"
			item.Sessions = ws.Sessions
			item.OrdersCount = ws.Orders
			item.DistanceKM = ws.Distance
			workedDays++
			totalOrders += ws.Orders
			totalDistance += ws.Distance
		} else if isOnLeave(ds) || (hasAtt && att.Status == "leave") {
			item.Status = "leave"
			leaveDates = append(leaveDates, ds)
		} else {
			item.Status = "absent"
			absentDates = append(absentDates, ds)
		}
		if hasAtt && att.Note != "" {
			item.Note = att.Note
		}
		breakdown = append(breakdown, item)
	}

	return map[string]interface{}{
		"employee_name":     emp.Name,
		"key_number":        emp.KeyNumber,
		"date_from":         fromStr,
		"date_to":           toStr,
		"worked_days_count": workedDays,
		"absent_days_count": len(absentDates),
		"leave_days_count":  len(leaveDates),
		"absent_dates":      absentDates,
		"leave_dates":       leaveDates,
		"total_orders":      totalOrders,
		"total_distance_km": totalDistance,
		"daily_breakdown":   breakdown,
	}, nil
}
