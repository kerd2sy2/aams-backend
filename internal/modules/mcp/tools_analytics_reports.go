package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

func (h *Handler) toolGetOrdersAnalytics(ctx context.Context, auth *AuthContext, rawArgs json.RawMessage) (interface{}, error) {
	var args struct {
		DateFrom      string `json:"date_from"`
		DateTo        string `json:"date_to"`
		EmployeeQuery string `json:"employee_query"`
		GroupBy       string `json:"group_by"`
		Sort          string `json:"sort"`
		Limit         int    `json:"limit"`
	}
	_ = json.Unmarshal(rawArgs, &args)

	_, _, today := operationalDayBounds(time.Now())
	fromStr := strings.TrimSpace(args.DateFrom)
	if fromStr == "" {
		fromStr = today
	}
	toStr := strings.TrimSpace(args.DateTo)
	if toStr == "" {
		toStr = fromStr
	}
	groupBy := strings.ToLower(strings.TrimSpace(args.GroupBy))
	if groupBy == "" {
		groupBy = "summary"
	}
	limit := clampLimit(args.Limit, 20, 50)
	empQ := strings.TrimSpace(args.EmployeeQuery)
	empLike := "%" + empQ + "%"

	// Riyadh calendar day window: [fromStr 00:00, toStr+1day 00:00) — matches AAMS Dashboard & Manual Entry 100%
	startT, err1 := time.ParseInLocation("2006-01-02", fromStr, time.Local)
	endT, err2 := time.ParseInLocation("2006-01-02", toStr, time.Local)
	if err1 != nil || err2 != nil {
		return nil, fmt.Errorf("صيغة التاريخ يجب أن تكون YYYY-MM-DD")
	}
	winStart := startT
	winEnd := endT.AddDate(0, 0, 1)

	switch groupBy {
	case "day":
		type dayAgg struct {
			OpDate   string  `json:"date"`
			Sessions int64   `json:"sessions"`
			Orders   int64   `json:"orders"`
			Distance float64 `json:"distance_km"`
		}
		q := h.db.WithContext(ctx).Table("work_sessions AS ws").
			Joins("JOIN employees e ON e.id = ws.employee_id").
			Select(`to_char(ws.start_time AT TIME ZONE 'Asia/Riyadh', 'YYYY-MM-DD') AS op_date,
				COUNT(*) AS sessions, COALESCE(SUM(ws.orders_count),0) AS orders, COALESCE(SUM(ws.distance),0) AS distance`).
			Where("ws.deleted_at IS NULL AND ws.start_time >= ? AND ws.start_time < ?", winStart, winEnd)
		if auth.EffectiveBranch != nil {
			q = q.Where("e.branch_id = ?", *auth.EffectiveBranch)
		}
		if empQ != "" {
			q = q.Where("(e.name ILIKE ? OR e.key_number = ? OR e.phone = ?)", empLike, empQ, empQ)
		}
		var rows []dayAgg
		if err := q.Group("op_date").Order("op_date DESC").Limit(limit).Scan(&rows).Error; err != nil {
			return nil, err
		}
		return map[string]interface{}{"date_from": fromStr, "date_to": toStr, "employee_query": empQ, "group_by": "day", "rows": rows}, nil

	case "driver":
		type drvAgg struct {
			EmployeeName string  `json:"employee_name"`
			KeyNumber    string  `json:"key_number"`
			Sessions     int64   `json:"sessions"`
			Orders       int64   `json:"orders"`
			Distance     float64 `json:"distance_km"`
		}
		orderClause := "orders DESC, distance DESC"
		if strings.ToLower(strings.TrimSpace(args.Sort)) == "bottom" {
			orderClause = "orders ASC, distance ASC"
		}
		q := h.db.WithContext(ctx).Table("work_sessions AS ws").
			Joins("JOIN employees e ON e.id = ws.employee_id").
			Select(`e.name AS employee_name, COALESCE(e.key_number,'') AS key_number,
				COUNT(*) AS sessions, COALESCE(SUM(ws.orders_count),0) AS orders, COALESCE(SUM(ws.distance),0) AS distance`).
			Where("ws.deleted_at IS NULL AND ws.start_time >= ? AND ws.start_time < ?", winStart, winEnd)
		if auth.EffectiveBranch != nil {
			q = q.Where("e.branch_id = ?", *auth.EffectiveBranch)
		}
		if empQ != "" {
			q = q.Where("(e.name ILIKE ? OR e.key_number = ? OR e.phone = ?)", empLike, empQ, empQ)
		}
		var rows []drvAgg
		if err := q.Group("e.id, e.name, e.key_number").Order(orderClause).Limit(limit).Scan(&rows).Error; err != nil {
			return nil, err
		}
		return map[string]interface{}{"date_from": fromStr, "date_to": toStr, "employee_query": empQ, "group_by": "driver", "sort": args.Sort, "rows": rows}, nil

	case "app":
		type appAgg struct {
			AppName string `json:"app_name"`
			Orders  int64  `json:"orders"`
		}
		q := h.db.WithContext(ctx).Table("work_sessions AS ws").
			Joins("JOIN employees e ON e.id = ws.employee_id").
			Select("COALESCE(NULLIF(TRIM(ws.application_type),''), 'غير محدد') AS app_name, COALESCE(SUM(ws.orders_count),0) AS orders").
			Where("ws.deleted_at IS NULL AND ws.start_time >= ? AND ws.start_time < ?", winStart, winEnd)
		if auth.EffectiveBranch != nil {
			q = q.Where("e.branch_id = ?", *auth.EffectiveBranch)
		}
		if empQ != "" {
			q = q.Where("(e.name ILIKE ? OR e.key_number = ? OR e.phone = ?)", empLike, empQ, empQ)
		}
		var rows []appAgg
		if err := q.Group("app_name").Order("orders DESC").Limit(limit).Scan(&rows).Error; err != nil {
			return nil, err
		}
		return map[string]interface{}{"date_from": fromStr, "date_to": toStr, "employee_query": empQ, "group_by": "app", "rows": rows}, nil

	default:
		var agg struct {
			Sessions      int64   `json:"sessions"`
			UniqueDrivers int64   `json:"unique_drivers"`
			Orders        int64   `json:"total_orders"`
			Distance      float64 `json:"total_distance_km"`
			FuelCost      float64 `json:"total_fuel_cost"`
		}
		q := h.db.WithContext(ctx).Table("work_sessions AS ws").
			Joins("JOIN employees e ON e.id = ws.employee_id").
			Select(`COUNT(*) AS sessions, COUNT(DISTINCT ws.employee_id) AS unique_drivers,
				COALESCE(SUM(ws.orders_count),0) AS orders, COALESCE(SUM(ws.distance),0) AS distance,
				COALESCE(SUM(ws.fuel_cost),0) AS fuel_cost`).
			Where("ws.deleted_at IS NULL AND ws.start_time >= ? AND ws.start_time < ?", winStart, winEnd)
		if auth.EffectiveBranch != nil {
			q = q.Where("e.branch_id = ?", *auth.EffectiveBranch)
		}
		if empQ != "" {
			q = q.Where("(e.name ILIKE ? OR e.key_number = ? OR e.phone = ?)", empLike, empQ, empQ)
		}
		if err := q.Scan(&agg).Error; err != nil {
			return nil, err
		}
		return map[string]interface{}{
			"date_from":      fromStr,
			"date_to":        toStr,
			"employee_query": empQ,
			"summary":        agg,
		}, nil
	}
}

func (h *Handler) toolGetLeavesReport(ctx context.Context, auth *AuthContext, rawArgs json.RawMessage) (interface{}, error) {
	var args struct {
		Status string `json:"status"`
		Limit  int    `json:"limit"`
	}
	_ = json.Unmarshal(rawArgs, &args)
	status := strings.ToLower(strings.TrimSpace(args.Status))
	if status == "" {
		status = "all"
	}
	limit := clampLimit(args.Limit, 25, 50)
	today := time.Now().Format("2006-01-02")

	type leaveRow struct {
		EmployeeName string `json:"employee_name"`
		LeaveType    string `json:"leave_type"`
		StartDate    string `json:"start_date"`
		EndDate      string `json:"end_date"`
		DaysCount    int    `json:"days_count"`
		Status       string `json:"status"`
		Reason       string `json:"reason"`
	}

	q := h.db.WithContext(ctx).Table("leave_requests AS lr").
		Select(`COALESCE(e.name,'') AS employee_name, COALESCE(lr.leave_type,'') AS leave_type,
			COALESCE(lr.start_date,'') AS start_date, COALESCE(lr.end_date,'') AS end_date,
			COALESCE(lr.days_count,0) AS days_count, COALESCE(lr.status,'') AS status, COALESCE(lr.reason,'') AS reason`).
		Joins("JOIN employees e ON e.id = lr.employee_id").
		Where("lr.deleted_at IS NULL")
	if auth.EffectiveBranch != nil {
		q = q.Where("e.branch_id = ?", *auth.EffectiveBranch)
	}
	switch status {
	case "active_today":
		q = q.Where("LOWER(lr.status) = 'approved' AND lr.start_date <= ? AND lr.end_date >= ?", today, today)
	case "all":
	default:
		q = q.Where("LOWER(lr.status) = ?", status)
	}

	var rows []leaveRow
	if err := q.Order("lr.created_at DESC").Limit(limit).Scan(&rows).Error; err != nil {
		return nil, err
	}
	return map[string]interface{}{"status_filter": status, "count": len(rows), "leaves": rows}, nil
}

func (h *Handler) toolGetTrafficViolationsReport(ctx context.Context, auth *AuthContext, rawArgs json.RawMessage) (interface{}, error) {
	var args struct {
		Status        string `json:"status"`
		EmployeeQuery string `json:"employee_query"`
		Limit         int    `json:"limit"`
	}
	_ = json.Unmarshal(rawArgs, &args)
	status := strings.ToLower(strings.TrimSpace(args.Status))
	limit := clampLimit(args.Limit, 25, 50)

	type violRow struct {
		ViolationNumber string  `json:"violation_number"`
		EmployeeName    string  `json:"employee_name"`
		VehiclePlate    string  `json:"vehicle_plate"`
		Amount          float64 `json:"amount"`
		PaidAmount      float64 `json:"paid_amount"`
		Status          string  `json:"status"`
		ViolationDate   string  `json:"violation_date"`
		Reason          string  `json:"reason"`
	}

	q := h.db.WithContext(ctx).Table("traffic_violations AS tv").
		Select(`COALESCE(tv.violation_number,'') AS violation_number, COALESCE(e.name,'') AS employee_name,
			COALESCE(tv.vehicle_plate,'') AS vehicle_plate, COALESCE(tv.amount,0) AS amount,
			COALESCE(tv.paid_amount,0) AS paid_amount, COALESCE(tv.status,'') AS status,
			COALESCE(to_char(tv.violation_date, 'YYYY-MM-DD'), '') AS violation_date, COALESCE(tv.reason,'') AS reason`).
		Joins("LEFT JOIN employees e ON e.id = tv.employee_id").
		Where("tv.deleted_at IS NULL")
	if auth.EffectiveBranch != nil {
		q = q.Where("(tv.branch_id = ? OR e.branch_id = ?)", *auth.EffectiveBranch, *auth.EffectiveBranch)
	}
	if status != "" && status != "all" {
		q = q.Where("LOWER(tv.status) = ?", status)
	}
	if eq := strings.TrimSpace(args.EmployeeQuery); eq != "" {
		like := "%" + eq + "%"
		q = q.Where("(e.name ILIKE ? OR tv.vehicle_plate ILIKE ?)", like, like)
	}

	var rows []violRow
	if err := q.Order("tv.created_at DESC").Limit(limit).Scan(&rows).Error; err != nil {
		return nil, err
	}
	var totalAmt, totalPaid float64
	for _, r := range rows {
		totalAmt += r.Amount
		totalPaid += r.PaidAmount
	}
	return map[string]interface{}{
		"count":          len(rows),
		"total_sar":      totalAmt,
		"total_paid_sar": totalPaid,
		"remaining_sar":  totalAmt - totalPaid,
		"violations":     rows,
	}, nil
}

func (h *Handler) toolGetMaintenanceRequestsReport(ctx context.Context, auth *AuthContext, rawArgs json.RawMessage) (interface{}, error) {
	var args struct {
		Status string `json:"status"`
		Limit  int    `json:"limit"`
	}
	_ = json.Unmarshal(rawArgs, &args)
	status := strings.ToLower(strings.TrimSpace(args.Status))
	if status == "" {
		status = "open"
	}
	limit := clampLimit(args.Limit, 25, 50)

	type mRow struct {
		VehiclePlate     string  `json:"vehicle_plate"`
		EmployeeName     string  `json:"employee_name"`
		IssueDescription string  `json:"issue_description"`
		Priority         string  `json:"priority"`
		Status           string  `json:"status"`
		WorkshopName     string  `json:"workshop_name"`
		EstimatedCost    float64 `json:"estimated_cost"`
		ActualCost       float64 `json:"actual_cost"`
		CreatedAt        string  `json:"created_at"`
	}

	q := h.db.WithContext(ctx).Table("maintenance_requests AS mr").
		Select(`COALESCE(mr.vehicle_plate,'') AS vehicle_plate, COALESCE(e.name,'') AS employee_name,
			COALESCE(mr.issue_description,'') AS issue_description, COALESCE(mr.priority,'') AS priority,
			COALESCE(mr.status,'') AS status, COALESCE(mr.workshop_name,'') AS workshop_name,
			COALESCE(mr.estimated_cost,0) AS estimated_cost, COALESCE(mr.actual_cost,0) AS actual_cost,
			to_char(mr.created_at AT TIME ZONE 'Asia/Riyadh', 'YYYY-MM-DD HH24:MI') AS created_at`).
		Joins("LEFT JOIN employees e ON e.id = mr.employee_id").
		Where("mr.deleted_at IS NULL")
	if auth.EffectiveBranch != nil {
		q = q.Where("mr.branch_id = ?", *auth.EffectiveBranch)
	}
	switch status {
	case "open":
		q = q.Where("LOWER(mr.status) NOT IN ('completed','closed','cancelled')")
	case "completed":
		q = q.Where("LOWER(mr.status) IN ('completed','closed')")
	}

	var rows []mRow
	if err := q.Order("mr.created_at DESC").Limit(limit).Scan(&rows).Error; err != nil {
		return nil, err
	}
	return map[string]interface{}{"status_filter": status, "count": len(rows), "requests": rows}, nil
}

func (h *Handler) toolGetBranchesSummary(ctx context.Context, auth *AuthContext, _ json.RawMessage) (interface{}, error) {
	start, end, opDate := operationalDayBounds(time.Now())

	type branchRow struct {
		BranchName     string `json:"branch_name"`
		EmployeesCount int64  `json:"employees_count"`
		WorkingNow     int64  `json:"working_now"`
		VehiclesCount  int64  `json:"vehicles_count"`
		OrdersToday    int64  `json:"orders_today"`
	}

	q := h.db.WithContext(ctx).Table("branches AS b").
		Select(`b.name AS branch_name,
			(SELECT COUNT(*) FROM employees e WHERE e.deleted_at IS NULL AND e.branch_id = b.id) AS employees_count,
			(SELECT COUNT(*) FROM employees e WHERE e.deleted_at IS NULL AND e.is_working = true AND e.branch_id = b.id) AS working_now,
			(SELECT COUNT(*) FROM vehicles v WHERE v.deleted_at IS NULL AND v.is_active = true AND v.branch_id = b.id) AS vehicles_count,
			(SELECT COALESCE(SUM(ws.orders_count),0) FROM work_sessions ws JOIN employees e ON e.id = ws.employee_id WHERE ws.deleted_at IS NULL AND e.branch_id = b.id AND ws.start_time >= ? AND ws.start_time < ?) AS orders_today`, start, end)
	if auth.EffectiveBranch != nil {
		q = q.Where("b.id = ?", *auth.EffectiveBranch)
	}

	var rows []branchRow
	if err := q.Order("b.name ASC").Scan(&rows).Error; err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"operational_date": opDate,
		"branches_count":   len(rows),
		"branches":         rows,
	}, nil
}
