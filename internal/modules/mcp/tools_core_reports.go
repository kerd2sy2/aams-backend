package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

func (h *Handler) toolGetAdvancesReport(ctx context.Context, auth *AuthContext, rawArgs json.RawMessage) (interface{}, error) {
	var args struct {
		Status string `json:"status"`
		Month  string `json:"month"`
		Limit  int    `json:"limit"`
	}
	_ = json.Unmarshal(rawArgs, &args)
	status := strings.ToLower(strings.TrimSpace(args.Status))
	if status == "" {
		status = "pending"
	}
	limit := clampLimit(args.Limit, 25, 50)

	type advRow struct {
		EmployeeName   string  `json:"employee_name"`
		Type           string  `json:"type"`
		Amount         float64 `json:"amount"`
		Status         string  `json:"status"`
		DeductionMonth string  `json:"deduction_month"`
		Notes          string  `json:"notes"`
		CreatedAt      string  `json:"created_at"`
	}

	q := h.db.WithContext(ctx).Table("investigations AS i").
		Select(`COALESCE(NULLIF(i.employee_name,''), e.name, '') AS employee_name, i.type, COALESCE(i.amount, 0) AS amount,
			i.status, COALESCE(i.deduction_month, '') AS deduction_month, COALESCE(i.notes, '') AS notes,
			to_char(i.created_at AT TIME ZONE 'Asia/Riyadh', 'YYYY-MM-DD HH24:MI') AS created_at`).
		Joins("LEFT JOIN employees e ON e.id = i.employee_id").
		Where("i.deleted_at IS NULL AND i.type IN ('advance','internet_advance')")

	if auth.EffectiveBranch != nil {
		q = q.Where("e.branch_id = ?", *auth.EffectiveBranch)
	}
	if status != "all" {
		q = q.Where("LOWER(i.status) = ?", status)
	}
	if m := strings.TrimSpace(args.Month); m != "" {
		q = q.Where("(i.deduction_month = ? OR to_char(i.created_at AT TIME ZONE 'Asia/Riyadh', 'YYYY-MM') = ?)", m, m)
	}

	var rows []advRow
	if err := q.Order("i.created_at DESC").Limit(limit).Scan(&rows).Error; err != nil {
		return nil, err
	}
	var sum float64
	for _, r := range rows {
		sum += r.Amount
	}

	return map[string]interface{}{
		"status_filter": status,
		"month_filter":  args.Month,
		"count":         len(rows),
		"total_sar":     sum,
		"advances":      rows,
	}, nil
}

func (h *Handler) toolGetAbsencesReport(ctx context.Context, auth *AuthContext, rawArgs json.RawMessage) (interface{}, error) {
	var args struct {
		DateFrom string `json:"date_from"`
		DateTo   string `json:"date_to"`
		Limit    int    `json:"limit"`
	}
	_ = json.Unmarshal(rawArgs, &args)
	_, _, today := riyadhDayBounds(time.Now())
	from := strings.TrimSpace(args.DateFrom)
	if from == "" {
		from = today
	}
	to := strings.TrimSpace(args.DateTo)
	if to == "" {
		to = from
	}
	limit := clampLimit(args.Limit, 50, 100)

	startDay, err1 := time.ParseInLocation("2006-01-02", from, time.Local)
	endDay, err2 := time.ParseInLocation("2006-01-02", to, time.Local)
	if err1 != nil || err2 != nil || endDay.Before(startDay) {
		return nil, fmt.Errorf("صيغة التاريخ يجب أن تكون YYYY-MM-DD")
	}

	type absRow struct {
		Date         string `json:"date"`
		EmployeeName string `json:"employee_name"`
		KeyNumber    string `json:"key_number"`
		Phone        string `json:"phone"`
		Source       string `json:"source"` // "no_work_session" | "manual_attendance"
		Note         string `json:"note,omitempty"`
	}

	// Single-day or short range: detect drivers with NO work_session and NO approved leave on date_from
	winStart := startDay
	winEnd := endDay.AddDate(0, 0, 1)
	q := h.db.WithContext(ctx).Table("employees AS e").
		Select(`? AS date, e.name AS employee_name, COALESCE(e.key_number,'') AS key_number,
			COALESCE(e.phone,'') AS phone, 'no_work_session' AS source, '' AS note`, from).
		Where(`e.deleted_at IS NULL
			AND UPPER(COALESCE(e.job_role,'DRIVER')) NOT IN ('SUPERVISOR','ADMIN','SUPER_ADMIN','OWNER','ACCOUNTANT','HR')
			AND NOT EXISTS (
				SELECT 1 FROM work_sessions ws
				WHERE ws.deleted_at IS NULL AND ws.employee_id = e.id
				  AND ws.start_time >= ? AND ws.start_time < ?
			)
			AND NOT EXISTS (
				SELECT 1 FROM leave_requests lr
				WHERE lr.deleted_at IS NULL AND lr.employee_id = e.id
				  AND LOWER(lr.status) = 'approved' AND lr.start_date <= ? AND lr.end_date >= ?
			)`, winStart, winEnd, to, from)
	if auth.EffectiveBranch != nil {
		q = q.Where("e.branch_id = ?", *auth.EffectiveBranch)
	}

	var rows []absRow
	if err := q.Order("e.name ASC").Limit(limit).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []absRow{}
	}

	return map[string]interface{}{
		"date_from": from,
		"date_to":   to,
		"count":     len(rows),
		"absences":  rows,
	}, nil
}

func (h *Handler) toolGetCustodySummary(ctx context.Context, auth *AuthContext, rawArgs json.RawMessage) (interface{}, error) {
	var args struct {
		Days int `json:"days"`
	}
	_ = json.Unmarshal(rawArgs, &args)
	days := clampLimit(args.Days, 7, 30)

	type dayRow struct {
		Date           string  `json:"date"`
		OpeningBalance float64 `json:"opening_balance"`
		AddedAmount    float64 `json:"added_amount"`
		ClosingBalance float64 `json:"closing_balance"`
		TotalExpenses  float64 `json:"total_expenses"`
		ExpensesCount  int64   `json:"expenses_count"`
	}

	q := h.db.WithContext(ctx).Table("custody_days AS cd").
		Select(`cd.date, COALESCE(cd.opening_balance,0) AS opening_balance, COALESCE(cd.added_amount,0) AS added_amount,
			COALESCE(cd.closing_balance,0) AS closing_balance,
			COALESCE(SUM(CASE WHEN ce.is_excluded = false THEN ce.amount ELSE 0 END), 0) AS total_expenses,
			COUNT(ce.id) AS expenses_count`).
		Joins("LEFT JOIN custody_expenses ce ON ce.custody_day_id = cd.id").
		Group("cd.id, cd.date, cd.opening_balance, cd.added_amount, cd.closing_balance")
	if auth.EffectiveBranch != nil {
		q = q.Where("cd.branch_id = ?", *auth.EffectiveBranch)
	}

	var rows []dayRow
	if err := q.Order("cd.date DESC").Limit(days).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].OpeningBalance = round2(rows[i].OpeningBalance)
		rows[i].AddedAmount = round2(rows[i].AddedAmount)
		rows[i].ClosingBalance = round2(rows[i].ClosingBalance)
		rows[i].TotalExpenses = round2(rows[i].TotalExpenses)
	}

	return map[string]interface{}{
		"mode":         "read_only",
		"days_count":   len(rows),
		"custody_days": rows,
	}, nil
}

func (h *Handler) toolGetFleetOverview(ctx context.Context, auth *AuthContext, _ json.RawMessage) (interface{}, error) {
	type statusCount struct {
		Status string `json:"status"`
		Count  int64  `json:"count"`
	}

	vq := h.db.WithContext(ctx).Table("vehicles").Where("deleted_at IS NULL")
	if auth.EffectiveBranch != nil {
		vq = vq.Where("branch_id = ?", *auth.EffectiveBranch)
	}
	var byStatus []statusCount
	if err := vq.Select("COALESCE(NULLIF(status,''), 'unknown') AS status, COUNT(*) AS count").Group("status").Scan(&byStatus).Error; err != nil {
		return nil, err
	}

	var openMaint int64
	mq := h.db.WithContext(ctx).Table("maintenance_requests").Where("deleted_at IS NULL AND LOWER(status) NOT IN ('completed','closed','cancelled')")
	if auth.EffectiveBranch != nil {
		mq = mq.Where("branch_id = ?", *auth.EffectiveBranch)
	}
	_ = mq.Count(&openMaint).Error

	return map[string]interface{}{
		"vehicles_by_status":        byStatus,
		"open_maintenance_requests": openMaint,
	}, nil
}

