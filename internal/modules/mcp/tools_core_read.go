package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

func (h *Handler) toolGetMyPermissions(ctx context.Context, auth *AuthContext, _ json.RawMessage) (interface{}, error) {
	allowed := make([]string, 0, len(h.tools))
	for _, t := range h.tools {
		if HasAnyPermission(auth.Admin, t.RequiredPermissions...) {
			allowed = append(allowed, t.Definition.Name)
		}
	}
	branchScope := "all_branches"
	if auth.EffectiveBranch != nil {
		branchScope = auth.EffectiveBranch.String()
	}
	return map[string]interface{}{
		"name":          auth.Admin.Name,
		"role":          auth.Role,
		"is_executive":  auth.IsExecutive,
		"branch_scope":  branchScope,
		"access_mode":   "rbac_enforced",
		"allowed_tools": allowed,
	}, nil
}

func (h *Handler) toolGetDailyOperationsSummary(ctx context.Context, auth *AuthContext, _ json.RawMessage) (interface{}, error) {
	start, end, opDate := riyadhDayBounds(time.Now())

	var sessionsCount int64
	var totalOrders int64
	var totalDistance float64

	wsQ := h.db.WithContext(ctx).Table("work_sessions AS ws").
		Joins("JOIN employees e ON e.id = ws.employee_id").
		Where("ws.deleted_at IS NULL AND ws.start_time >= ? AND ws.start_time < ?", start, end)
	if auth.EffectiveBranch != nil {
		wsQ = wsQ.Where("e.branch_id = ?", *auth.EffectiveBranch)
	}
	var wsAgg struct {
		Count    int64
		Orders   int64
		Distance float64
	}
	if err := wsQ.Select("COUNT(*) AS count, COALESCE(SUM(ws.orders_count),0) AS orders, COALESCE(SUM(ws.distance),0) AS distance").Scan(&wsAgg).Error; err != nil {
		return nil, err
	}
	sessionsCount = wsAgg.Count
	totalOrders = wsAgg.Orders
	totalDistance = round2(wsAgg.Distance)

	// True live active shifts from work_sessions (status = 'ACTIVE')
	var activeShiftsNow int64
	actQ := h.db.WithContext(ctx).Table("work_sessions AS ws").
		Joins("JOIN employees e ON e.id = ws.employee_id").
		Where("ws.deleted_at IS NULL AND UPPER(ws.status) = 'ACTIVE'")
	if auth.EffectiveBranch != nil {
		actQ = actQ.Where("e.branch_id = ?", *auth.EffectiveBranch)
	}
	_ = actQ.Count(&activeShiftsNow).Error

	// Drivers without any work session today (and not on approved leave)
	var absentCount int64
	absQ := h.db.WithContext(ctx).Table("employees AS e").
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
			)`, start, end, opDate, opDate)
	if auth.EffectiveBranch != nil {
		absQ = absQ.Where("e.branch_id = ?", *auth.EffectiveBranch)
	}
	_ = absQ.Count(&absentCount).Error

	var advAgg struct {
		Count int64
		Total float64
	}
	advQ := h.db.WithContext(ctx).Table("investigations AS i").
		Joins("LEFT JOIN employees e ON e.id = i.employee_id").
		Where("i.deleted_at IS NULL AND i.type IN ('advance','internet_advance') AND LOWER(i.status) = 'pending'")
	if auth.EffectiveBranch != nil {
		advQ = advQ.Where("e.branch_id = ?", *auth.EffectiveBranch)
	}
	_ = advQ.Select("COUNT(*) AS count, COALESCE(SUM(i.amount),0) AS total").Scan(&advAgg).Error

	return map[string]interface{}{
		"date_riyadh":            opDate,
		"work_sessions_today":    sessionsCount,
		"total_orders_today":     totalOrders,
		"total_distance_km":      totalDistance,
		"active_shifts_now":      activeShiftsNow,
		"drivers_without_shift":  absentCount,
		"pending_advances_count": advAgg.Count,
		"pending_advances_sar":   round2(advAgg.Total),
	}, nil
}

func (h *Handler) toolGetExpiringDocuments(ctx context.Context, auth *AuthContext, rawArgs json.RawMessage) (interface{}, error) {
	var args struct {
		DocType   string `json:"doc_type"`
		DaysAhead int    `json:"days_ahead"`
		Limit     int    `json:"limit"`
	}
	_ = json.Unmarshal(rawArgs, &args)
	docType := strings.ToLower(strings.TrimSpace(args.DocType))
	if docType == "" {
		docType = "all"
	}
	days := clampLimit(args.DaysAhead, 30, 365)
	limit := clampLimit(args.Limit, 25, 50)
	cutoff := time.Now().AddDate(0, 0, days).Format("2006-01-02")

	type row struct {
		Name                  string  `json:"name"`
		KeyNumber             string  `json:"key_number"`
		Phone                 string  `json:"phone"`
		MotorcycleNumber      string  `json:"motorcycle_number"`
		LicenseExpirationDate *string `json:"license_expiration_date"`
		IqamaExpirationDate   *string `json:"iqama_expiration_date"`
	}

	q := h.db.WithContext(ctx).Table("employees").
		Select("name, key_number, phone, motorcycle_number, NULLIF(TRIM(license_expiration_date),'') AS license_expiration_date, NULLIF(TRIM(iqama_expiration_date),'') AS iqama_expiration_date").
		Where("deleted_at IS NULL")
	if auth.EffectiveBranch != nil {
		q = q.Where("branch_id = ?", *auth.EffectiveBranch)
	}

	switch docType {
	case "license":
		q = q.Where("NULLIF(TRIM(license_expiration_date),'') IS NOT NULL AND TRIM(license_expiration_date) <= ?", cutoff).Order("TRIM(license_expiration_date) ASC")
	case "iqama":
		q = q.Where("NULLIF(TRIM(iqama_expiration_date),'') IS NOT NULL AND TRIM(iqama_expiration_date) <= ?", cutoff).Order("TRIM(iqama_expiration_date) ASC")
	default:
		q = q.Where("(NULLIF(TRIM(license_expiration_date),'') IS NOT NULL AND TRIM(license_expiration_date) <= ?) OR (NULLIF(TRIM(iqama_expiration_date),'') IS NOT NULL AND TRIM(iqama_expiration_date) <= ?)", cutoff, cutoff).
			Order("LEAST(COALESCE(NULLIF(TRIM(license_expiration_date),''), '2999-12-31'), COALESCE(NULLIF(TRIM(iqama_expiration_date),''), '2999-12-31')) ASC")
	}

	var rows []row
	if err := q.Limit(limit).Scan(&rows).Error; err != nil {
		return nil, err
	}

	return map[string]interface{}{
		"doc_type":    docType,
		"days_ahead":  days,
		"cutoff_date": cutoff,
		"count":       len(rows),
		"employees":   rows,
	}, nil
}

func (h *Handler) toolSearchEmployees(ctx context.Context, auth *AuthContext, rawArgs json.RawMessage) (interface{}, error) {
	var args struct {
		Query string `json:"query"`
		Limit int    `json:"limit"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil || strings.TrimSpace(args.Query) == "" {
		return nil, fmt.Errorf("يرجى تحديد نص البحث (query)")
	}
	like := "%" + strings.TrimSpace(args.Query) + "%"
	limit := clampLimit(args.Limit, 15, 30)

	type empRow struct {
		Name                  string  `json:"name"`
		KeyNumber             string  `json:"key_number"`
		Phone                 string  `json:"phone"`
		NationalID            string  `json:"national_id"`
		Nationality           string  `json:"nationality"`
		MotorcycleNumber      string  `json:"motorcycle_number"`
		JobRole               string  `json:"job_role"`
		IsWorking             bool    `json:"is_working"`
		LicenseExpirationDate *string `json:"license_expiration_date"`
		IqamaExpirationDate   *string `json:"iqama_expiration_date"`
	}

	q := h.db.WithContext(ctx).Table("employees").
		Select("name, key_number, phone, national_id, nationality, motorcycle_number, job_role, is_working, NULLIF(TRIM(license_expiration_date),'') AS license_expiration_date, NULLIF(TRIM(iqama_expiration_date),'') AS iqama_expiration_date").
		Where("deleted_at IS NULL AND (name ILIKE ? OR key_number ILIKE ? OR motorcycle_number ILIKE ? OR phone ILIKE ?)", like, like, like, like)
	if auth.EffectiveBranch != nil {
		q = q.Where("branch_id = ?", *auth.EffectiveBranch)
	}

	var rows []empRow
	if err := q.Order("name ASC").Limit(limit).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].NationalID = MaskNationalID(rows[i].NationalID)
	}

	return map[string]interface{}{
		"query":     args.Query,
		"count":     len(rows),
		"employees": rows,
	}, nil
}

func (h *Handler) toolGetOilChangeDueBikes(ctx context.Context, auth *AuthContext, rawArgs json.RawMessage) (interface{}, error) {
	var args struct {
		ThresholdKM float64 `json:"threshold_km"`
		Limit       int     `json:"limit"`
	}
	_ = json.Unmarshal(rawArgs, &args)
	threshold := args.ThresholdKM
	if threshold <= 0 {
		threshold = 1000
	}
	limit := clampLimit(args.Limit, 30, 50)

	type bikeRow struct {
		PlateNumber     string  `json:"plate_number"`
		KeyNumber       string  `json:"key_number"`
		CurrentKM       float64 `json:"current_km"`
		LastOilChangeKM float64 `json:"last_oil_change_km"`
		KmSinceOil      float64 `json:"km_since_oil"`
		DriverName      string  `json:"driver_name"`
		DriverPhone     string  `json:"driver_phone"`
	}

	q := h.db.WithContext(ctx).Table("vehicles AS v").
		Select(`v.plate_number, v.key_number, COALESCE(v.current_km, 0) AS current_km, COALESCE(v.last_oil_change_km, 0) AS last_oil_change_km,
			(COALESCE(v.current_km, 0) - COALESCE(v.last_oil_change_km, 0)) AS km_since_oil,
			COALESCE(e.name, '') AS driver_name, COALESCE(e.phone, '') AS driver_phone`).
		Joins("LEFT JOIN employees e ON e.deleted_at IS NULL AND (v.branch_id IS NULL OR e.branch_id = v.branch_id) AND (e.motorcycle_number = v.plate_number OR (v.key_number != '' AND e.key_number = v.key_number))").
		Where("v.deleted_at IS NULL AND v.is_active = true AND (COALESCE(v.current_km, 0) - COALESCE(v.last_oil_change_km, 0)) >= ?", threshold)
	if auth.EffectiveBranch != nil {
		q = q.Where("v.branch_id = ?", *auth.EffectiveBranch)
	}

	var rows []bikeRow
	if err := q.Order("km_since_oil DESC").Limit(limit).Scan(&rows).Error; err != nil {
		return nil, err
	}

	return map[string]interface{}{
		"threshold_km": threshold,
		"due_count":    len(rows),
		"bikes":        rows,
	}, nil
}
