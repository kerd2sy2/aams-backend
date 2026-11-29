package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"gorm.io/gorm"
)

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func riyadhDayBounds(now time.Time) (time.Time, time.Time, string) {
	loc := time.Local
	t := now.In(loc)
	start := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
	end := start.AddDate(0, 0, 1)
	return start, end, start.Format("2006-01-02")
}

func operationalDayBounds(now time.Time) (time.Time, time.Time, string) {
	loc := time.Local
	t := now.In(loc)
	start := time.Date(t.Year(), t.Month(), t.Day(), 6, 0, 0, 0, loc)
	if t.Hour() < 6 {
		start = start.AddDate(0, 0, -1)
	}
	end := start.Add(24 * time.Hour)
	return start, end, start.Format("2006-01-02")
}

func clampLimit(v, def, max int) int {
	if v <= 0 {
		return def
	}
	if v > max {
		return max
	}
	return v
}

func readOnlyAnnotations(title string) *ToolAnnotations {
	return &ToolAnnotations{
		Title:           title,
		ReadOnlyHint:    true,
		DestructiveHint: false,
		IdempotentHint:  true,
		OpenWorldHint:   false,
	}
}

func (h *Handler) buildTools() []ToolSpec {
	return []ToolSpec{
		{
			ActionType:          "read",
			RequiredPermissions: nil, // Any authenticated management/supervisor account
			Definition: ToolDefinition{
				Name:        "get_my_permissions",
				Description: "عرض بيانات المستخدم المتصل حالياً ودوره وفرعه وقائمة أدوات AAMS المصرح له باستخدامها فقط.",
				InputSchema: map[string]interface{}{
					"type":       "object",
					"properties": map[string]interface{}{},
				},
				Annotations: readOnlyAnnotations("صلاحيات حسابي في AAMS"),
			},
			Handler: h.toolGetMyPermissions,
		},
		{
			ActionType:          "read",
			RequiredPermissions: []string{"work.view", "dashboard.view", "reports.view", "apps.eshraf", "apps.edara", "apps.dashboard"},
			Definition: ToolDefinition{
				Name:        "get_daily_operations_summary",
				Description: "ملخص التشغيل اليومي (يبدأ اليوم التشغيلي الساعة 06:00 صباحاً بتوقيت الرياض): عدد الورديات، إجمالي الطلبات، الغيابات اليوم، وعدد وإجمالي السلف المعلقة.",
				InputSchema: map[string]interface{}{
					"type":       "object",
					"properties": map[string]interface{}{},
				},
				Annotations: readOnlyAnnotations("ملخص التشغيل اليومي"),
			},
			Handler: h.toolGetDailyOperationsSummary,
		},
		{
			ActionType:          "read",
			RequiredPermissions: []string{"employees.view", "documents.view"},
			Definition: ToolDefinition{
				Name:        "get_expiring_documents",
				Description: "جلب الموظفين الذين انتهت رخصة قيادتهم أو إقامتهم أو ستنتهي خلال عدد أيام محدد (الافتراضي 30 يوماً).",
				InputSchema: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"doc_type": map[string]interface{}{
							"type":        "string",
							"enum":        []string{"all", "license", "iqama"},
							"description": "نوع الوثيقة: license (رخصة القيادة) أو iqama (الإقامة) أو all (الكل)",
						},
						"days_ahead": map[string]interface{}{
							"type":        "integer",
							"description": "عدد الأيام القادمة للفحص (الافتراضي 30، الحد الأقصى 365)",
						},
						"limit": map[string]interface{}{
							"type":        "integer",
							"description": "الحد الأقصى للنتائج (الافتراضي 25، الأقصى 50)",
						},
					},
				},
				Annotations: readOnlyAnnotations("الوثائق والرخص القريبة من الانتهاء"),
			},
			Handler: h.toolGetExpiringDocuments,
		},
		{
			ActionType:          "read",
			RequiredPermissions: []string{"employees.view"},
			Definition: ToolDefinition{
				Name:        "search_employees",
				Description: "البحث عن موظف أو مندوب بالاسم أو رقم المفتاح أو رقم الدباب أو الجوال وعرض بياناته التشغيلية الأساسية وتواريخ وثائقه.",
				InputSchema: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"query": map[string]interface{}{
							"type":        "string",
							"description": "نص البحث (اسم، رقم مفتاح، رقم دباب، أو رقم جوال)",
						},
						"limit": map[string]interface{}{
							"type":        "integer",
							"description": "الحد الأقصى للنتائج (الافتراضي 15، الأقصى 30)",
						},
					},
					"required": []string{"query"},
				},
				Annotations: readOnlyAnnotations("البحث في الموظفين"),
			},
			Handler: h.toolSearchEmployees,
		},
		{
			ActionType:          "read",
			RequiredPermissions: []string{"vehicles.view", "maintenance.view", "work.view"},
			Definition: ToolDefinition{
				Name:        "get_oil_change_due_bikes",
				Description: "جلب الدبابات المستحقة لتغيير الزيت مع المسافة المقطوعة منذ آخر تغيير زيت واسم ورقم جوال المندوب المخصص لها.",
				InputSchema: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"threshold_km": map[string]interface{}{
							"type":        "number",
							"description": "حد الكيلومترات لاستحقاق تغيير الزيت (الافتراضي 1000 كم)",
						},
						"limit": map[string]interface{}{
							"type":        "integer",
							"description": "الحد الأقصى للنتائج (الافتراضي 30، الأقصى 50)",
						},
					},
				},
				Annotations: readOnlyAnnotations("الدبابات المستحقة لتغيير الزيت"),
			},
			Handler: h.toolGetOilChangeDueBikes,
		},
		{
			ActionType:          "read",
			RequiredPermissions: []string{"advances.view", "investigations.view", "hr.view", "work.view"},
			Definition: ToolDefinition{
				Name:        "get_advances_report",
				Description: "تقرير السلف (سلف عادية وسلف إنترنت) مع إمكانية التصفية حسب الحالة والشهر.",
				InputSchema: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"status": map[string]interface{}{
							"type":        "string",
							"enum":        []string{"all", "pending", "approved", "disbursed", "rejected"},
							"description": "حالة السلفة (الافتراضي pending)",
						},
						"month": map[string]interface{}{
							"type":        "string",
							"description": "الشهر بصيغة YYYY-MM (اختياري)",
						},
						"limit": map[string]interface{}{
							"type":        "integer",
							"description": "الحد الأقصى للنتائج (الافتراضي 25، الأقصى 50)",
						},
					},
				},
				Annotations: readOnlyAnnotations("تقرير السلف"),
			},
			Handler: h.toolGetAdvancesReport,
		},
		{
			ActionType:          "read",
			RequiredPermissions: []string{"attendance.view", "employees.view", "work.view"},
			Definition: ToolDefinition{
				Name:        "get_absences_report",
				Description: "تقرير الغيابات المسجلة ليوم محدد أو لفترة زمنية (الافتراضي اليوم الحالي).",
				InputSchema: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"date_from": map[string]interface{}{
							"type":        "string",
							"description": "تاريخ البداية YYYY-MM-DD (الافتراضي اليوم)",
						},
						"date_to": map[string]interface{}{
							"type":        "string",
							"description": "تاريخ النهاية YYYY-MM-DD (اختياري، يساوي date_from افتراضياً)",
						},
						"limit": map[string]interface{}{
							"type":        "integer",
							"description": "الحد الأقصى للنتائج (الافتراضي 30، الأقصى 50)",
						},
					},
				},
				Annotations: readOnlyAnnotations("تقرير الغيابات"),
			},
			Handler: h.toolGetAbsencesReport,
		},
		{
			ActionType:          "read",
			RequiredPermissions: []string{"custody.view", "custody.manage", "custody.add", "custody.create", "apps.ohda"},
			Definition: ToolDefinition{
				Name:        "get_custody_summary",
				Description: "عرض ملخص العهدة والمصروفات لآخر الأيام (قراءة فقط — متاح فقط لمن يملك صلاحية العهدة، ولا يسمح بالإضافة أو الصرف).",
				InputSchema: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"days": map[string]interface{}{
							"type":        "integer",
							"description": "عدد الأيام الأخيرة للعرض (الافتراضي 7، الأقصى 30)",
						},
					},
				},
				Annotations: readOnlyAnnotations("ملخص العهدة (قراءة فقط)"),
			},
			Handler: h.toolGetCustodySummary,
		},
		{
			ActionType:          "read",
			RequiredPermissions: []string{"vehicles.view", "maintenance.view"},
			Definition: ToolDefinition{
				Name:        "get_fleet_overview",
				Description: "نظرة عامة على حالة الأسطول والدبابات وطلبات الصيانة المفتوحة.",
				InputSchema: map[string]interface{}{
					"type":       "object",
					"properties": map[string]interface{}{},
				},
				Annotations: readOnlyAnnotations("نظرة عامة على الأسطول"),
			},
			Handler: h.toolGetFleetOverview,
		},
	}
}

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
		Joins("LEFT JOIN employees e ON e.deleted_at IS NULL AND (e.motorcycle_number = v.plate_number OR (v.key_number != '' AND e.key_number = v.key_number))").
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

// unused guard to keep gorm imported if needed
var _ = (*gorm.DB)(nil)
