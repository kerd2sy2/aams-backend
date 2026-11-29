package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

func (h *Handler) buildAnalyticsTools() []ToolSpec {
	return []ToolSpec{
		{
			ActionType:          "read",
			RequiredPermissions: []string{"employees.view"},
			Definition: ToolDefinition{
				Name:        "get_employees_summary",
				Description: "إحصائيات شاملة للموظفين والمناديب: الإجمالي، النشطين حالياً في العمل وغير النشطين، التوزيع حسب الدور الوظيفي والجنسية والوردية ونوع المركبة والفرع، وعدد الرخص والإقامات المنتهية.",
				InputSchema: map[string]interface{}{
					"type":       "object",
					"properties": map[string]interface{}{},
				},
				Annotations: readOnlyAnnotations("إحصائيات الموظفين الشاملة"),
			},
			Handler: h.toolGetEmployeesSummary,
		},
		{
			ActionType:          "read",
			RequiredPermissions: []string{"employees.view"},
			Definition: ToolDefinition{
				Name:        "get_employee_full_profile",
				Description: "ملف تشغيلي كامل لموظف أو مندوب محدد (بالاسم أو رقم المفتاح أو الجوال): بياناته، تواريخ الإقامة والرخصة، دبابه وتغيير الزيت، طلباته ومسافاته آخر 30 يوماً، غياباته وسلفه ومخالفاته.",
				InputSchema: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"query": map[string]interface{}{
							"type":        "string",
							"description": "اسم الموظف أو رقم المفتاح أو الجوال أو رقم الدباب",
						},
					},
					"required": []string{"query"},
				},
				Annotations: readOnlyAnnotations("ملف الموظف التشغيلي الكامل"),
			},
			Handler: h.toolGetEmployeeFullProfile,
		},
		{
			ActionType:          "read",
			RequiredPermissions: []string{"work.view", "reports.view", "dashboard.view", "apps.eshraf", "apps.edara", "apps.dashboard"},
			Definition: ToolDefinition{
				Name:        "get_orders_analytics",
				Description: "تحليل الطلبات والورديات والمسافات لأي فترة زمنية، مع إمكانية التجميع حسب اليوم أو المندوب (أعلى أو أقل أداء) أو التطبيق.",
				InputSchema: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"date_from": map[string]interface{}{
							"type":        "string",
							"description": "تاريخ البداية YYYY-MM-DD (الافتراضي اليوم التشغيلي)",
						},
						"date_to": map[string]interface{}{
							"type":        "string",
							"description": "تاريخ النهاية YYYY-MM-DD (الافتراضي يساوي date_from)",
						},
						"employee_query": map[string]interface{}{
							"type":        "string",
							"description": "اختياري: اسم المندوب أو رقم المفتاح لتصفية التحليل لمندوب محدد",
						},
						"group_by": map[string]interface{}{
							"type":        "string",
							"enum":        []string{"summary", "day", "driver", "app"},
							"description": "طريقة التجميع: summary (إجمالي) أو day (يومياً) أو driver (حسب المندوب) أو app (حسب التطبيق)",
						},
						"sort": map[string]interface{}{
							"type":        "string",
							"enum":        []string{"top", "bottom"},
							"description": "الترتيب عند التجميع حسب المندوب: top (الأعلى) أو bottom (الأقل)",
						},
						"limit": map[string]interface{}{
							"type":        "integer",
							"description": "الحد الأقصى للنتائج (الافتراضي 20، الأقصى 50)",
						},
					},
				},
				Annotations: readOnlyAnnotations("تحليلات الطلبات والأداء"),
			},
			Handler: h.toolGetOrdersAnalytics,
		},
		{
			ActionType:          "read",
			RequiredPermissions: []string{"leaves.view", "hr.view", "employees.view", "work.view"},
			Definition: ToolDefinition{
				Name:        "get_leaves_report",
				Description: "تقرير طلبات الإجازات (المعلقة، المقبولة، المرفوضة، أو المجازين حالياً).",
				InputSchema: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"status": map[string]interface{}{
							"type":        "string",
							"enum":        []string{"all", "pending", "approved", "rejected", "active_today"},
							"description": "الحالة المطلوبة (active_today لمن هم في إجازة اليوم)",
						},
						"limit": map[string]interface{}{
							"type":        "integer",
							"description": "الحد الأقصى للنتائج (الافتراضي 25، الأقصى 50)",
						},
					},
				},
				Annotations: readOnlyAnnotations("تقرير الإجازات"),
			},
			Handler: h.toolGetLeavesReport,
		},
		{
			ActionType:          "read",
			RequiredPermissions: []string{"violations.view", "vehicles.view", "hr.view", "work.view"},
			Definition: ToolDefinition{
				Name:        "get_traffic_violations_report",
				Description: "تقرير المخالفات المرورية مع الإجماليات والمبالغ المدفوعة والمتبقية، ويمكن التصفية حسب الحالة أو اسم المندوب.",
				InputSchema: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"status": map[string]interface{}{
							"type":        "string",
							"description": "حالة المخالفة (all للكل، أو pending/paid/deducted)",
						},
						"employee_query": map[string]interface{}{
							"type":        "string",
							"description": "اختياري: اسم المندوب أو رقم اللوحة",
						},
						"limit": map[string]interface{}{
							"type":        "integer",
							"description": "الحد الأقصى للنتائج (الافتراضي 25، الأقصى 50)",
						},
					},
				},
				Annotations: readOnlyAnnotations("تقرير المخالفات المرورية"),
			},
			Handler: h.toolGetTrafficViolationsReport,
		},
		{
			ActionType:          "read",
			RequiredPermissions: []string{"maintenance.view", "vehicles.view"},
			Definition: ToolDefinition{
				Name:        "get_maintenance_requests_report",
				Description: "تقرير طلبات الصيانة للدبابات (المفتوحة أو المكتملة) مع الأولوية والورشة والتكلفة المتوقعة والفعلية.",
				InputSchema: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"status": map[string]interface{}{
							"type":        "string",
							"enum":        []string{"open", "all", "completed"},
							"description": "open للمفتوحة، completed للمكتملة، all للكل",
						},
						"limit": map[string]interface{}{
							"type":        "integer",
							"description": "الحد الأقصى للنتائج (الافتراضي 25، الأقصى 50)",
						},
					},
				},
				Annotations: readOnlyAnnotations("تقرير طلبات الصيانة"),
			},
			Handler: h.toolGetMaintenanceRequestsReport,
		},
		{
			ActionType:          "read",
			RequiredPermissions: []string{"work.view", "employees.view", "attendance.view", "reports.view"},
			Definition: ToolDefinition{
				Name:        "get_employee_daily_activity",
				Description: "السجل اليومي الدقيق لمندوب محدد خلال فترة زمنية (الافتراضي من أول الشهر حتى اليوم): يعرض كل يوم بالتاريخ وحالته (حضور / غياب فعلي بدون وردية / إجازة)، وقائمة أيام الغياب الدقيقة، وعدد الطلبات والمسافة لكل يوم على حدة.",
				InputSchema: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"employee_query": map[string]interface{}{
							"type":        "string",
							"description": "اسم المندوب أو رقم المفتاح أو الجوال",
						},
						"date_from": map[string]interface{}{
							"type":        "string",
							"description": "تاريخ البداية YYYY-MM-DD (الافتراضي أول الشهر الحالي)",
						},
						"date_to": map[string]interface{}{
							"type":        "string",
							"description": "تاريخ النهاية YYYY-MM-DD (الافتراضي اليوم الحالي)",
						},
					},
					"required": []string{"employee_query"},
				},
				Annotations: readOnlyAnnotations("السجل اليومي والغيابات والطلبات لمندوب"),
			},
			Handler: h.toolGetEmployeeDailyActivity,
		},
		{
			ActionType:          "read",
			RequiredPermissions: []string{"branches.view", "dashboard.view", "work.view", "apps.edara", "apps.dashboard"},
			Definition: ToolDefinition{
				Name:        "get_branches_summary",
				Description: "ملخص الفروع مع عدد الموظفين والدبابات وطلبات اليوم لكل فرع (مقيد بفرعك تلقائياً إذا كنت مشرف فرع).",
				InputSchema: map[string]interface{}{
					"type":       "object",
					"properties": map[string]interface{}{},
				},
				Annotations: readOnlyAnnotations("ملخص الفروع"),
			},
			Handler: h.toolGetBranchesSummary,
		},
	}
}

func (h *Handler) toolGetEmployeesSummary(ctx context.Context, auth *AuthContext, _ json.RawMessage) (interface{}, error) {
	baseQ := func() interface {
		Select(query interface{}, args ...interface{}) interface{}
	} {
		return nil
	}
	_ = baseQ

	applyBranch := func(tableAlias string) (string, []interface{}) {
		if auth.EffectiveBranch != nil {
			if tableAlias != "" {
				return tableAlias + ".branch_id = ?", []interface{}{*auth.EffectiveBranch}
			}
			return "branch_id = ?", []interface{}{*auth.EffectiveBranch}
		}
		return "1=1", nil
	}

	whereB, argsB := applyBranch("")
	var totals struct {
		Total          int64 `json:"total_employees"`
		WorkingNow     int64 `json:"currently_working"`
		NotWorkingNow  int64 `json:"not_working_now"`
		ExpiredLicense int64 `json:"expired_licenses"`
		ExpiredIqama   int64 `json:"expired_iqamas"`
		MissingLicense int64 `json:"missing_license_date"`
		MissingIqama   int64 `json:"missing_iqama_date"`
	}
	today := time.Now().Format("2006-01-02")
	if err := h.db.WithContext(ctx).Table("employees").
		Select(`COUNT(*) AS total,
			COUNT(*) FILTER (WHERE is_working = true) AS working_now,
			COUNT(*) FILTER (WHERE COALESCE(is_working, false) = false) AS not_working_now,
			COUNT(*) FILTER (WHERE NULLIF(TRIM(license_expiration_date),'') IS NOT NULL AND TRIM(license_expiration_date) < ?) AS expired_license,
			COUNT(*) FILTER (WHERE NULLIF(TRIM(iqama_expiration_date),'') IS NOT NULL AND TRIM(iqama_expiration_date) < ?) AS expired_iqama,
			COUNT(*) FILTER (WHERE NULLIF(TRIM(license_expiration_date),'') IS NULL) AS missing_license,
			COUNT(*) FILTER (WHERE NULLIF(TRIM(iqama_expiration_date),'') IS NULL) AS missing_iqama`, today, today).
		Where("deleted_at IS NULL AND "+whereB, argsB...).
		Scan(&totals).Error; err != nil {
		return nil, err
	}

	type kvCount struct {
		Label string `json:"label"`
		Count int64  `json:"count"`
	}
	var byRole, byNationality, byShift, byBranch []kvCount

	_ = h.db.WithContext(ctx).Table("employees").
		Select("COALESCE(NULLIF(TRIM(job_role),''), 'غير محدد') AS label, COUNT(*) AS count").
		Where("deleted_at IS NULL AND "+whereB, argsB...).
		Group("label").Order("count DESC").Scan(&byRole).Error

	_ = h.db.WithContext(ctx).Table("employees").
		Select("COALESCE(NULLIF(TRIM(nationality),''), 'غير محدد') AS label, COUNT(*) AS count").
		Where("deleted_at IS NULL AND "+whereB, argsB...).
		Group("label").Order("count DESC").Limit(15).Scan(&byNationality).Error

	_ = h.db.WithContext(ctx).Table("employees").
		Select("COALESCE(NULLIF(TRIM(shift),''), 'غير محدد') AS label, COUNT(*) AS count").
		Where("deleted_at IS NULL AND "+whereB, argsB...).
		Group("label").Order("count DESC").Scan(&byShift).Error

	whereBE, argsBE := applyBranch("e")
	_ = h.db.WithContext(ctx).Table("employees AS e").
		Select("COALESCE(NULLIF(TRIM(b.name),''), 'بدون فرع') AS label, COUNT(*) AS count").
		Joins("LEFT JOIN branches b ON b.id = e.branch_id").
		Where("e.deleted_at IS NULL AND "+whereBE, argsBE...).
		Group("label").Order("count DESC").Scan(&byBranch).Error

	return map[string]interface{}{
		"as_of_date":     today,
		"totals":         totals,
		"by_role":        byRole,
		"by_nationality": byNationality,
		"by_shift":       byShift,
		"by_branch":      byBranch,
	}, nil
}

func (h *Handler) toolGetEmployeeFullProfile(ctx context.Context, auth *AuthContext, rawArgs json.RawMessage) (interface{}, error) {
	var args struct {
		Query string `json:"query"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil || strings.TrimSpace(args.Query) == "" {
		return nil, fmt.Errorf("يرجى تحديد اسم الموظف أو رقم المفتاح أو الجوال (query)")
	}
	like := "%" + strings.TrimSpace(args.Query) + "%"

	type empProfile struct {
		ID                    string  `json:"id"`
		Name                  string  `json:"name"`
		KeyNumber             string  `json:"key_number"`
		Phone                 string  `json:"phone"`
		NationalID            string  `json:"national_id"`
		Nationality           string  `json:"nationality"`
		JobRole               string  `json:"job_role"`
		Shift                 string  `json:"shift"`
		MotorcycleNumber      string  `json:"motorcycle_number"`
		IsWorking             bool    `json:"is_working"`
		BranchName            string  `json:"branch_name"`
		LicenseExpirationDate *string `json:"license_expiration_date"`
		IqamaExpirationDate   *string `json:"iqama_expiration_date"`
		DateOfBirth           *string `json:"date_of_birth"`
	}

	q := h.db.WithContext(ctx).Table("employees AS e").
		Select(`e.id::text AS id, e.name, COALESCE(e.key_number,'') AS key_number, COALESCE(e.phone,'') AS phone,
			COALESCE(e.national_id,'') AS national_id, COALESCE(e.nationality,'') AS nationality,
			COALESCE(e.job_role,'') AS job_role, COALESCE(e.shift,'') AS shift,
			COALESCE(e.motorcycle_number,'') AS motorcycle_number, COALESCE(e.is_working,false) AS is_working,
			COALESCE(b.name,'') AS branch_name,
			NULLIF(TRIM(e.license_expiration_date),'') AS license_expiration_date,
			NULLIF(TRIM(e.iqama_expiration_date),'') AS iqama_expiration_date,
			NULLIF(TRIM(e.date_of_birth),'') AS date_of_birth`).
		Joins("LEFT JOIN branches b ON b.id = e.branch_id").
		Where("e.deleted_at IS NULL AND (e.name ILIKE ? OR e.key_number ILIKE ? OR e.phone ILIKE ? OR e.motorcycle_number ILIKE ?)", like, like, like, like)
	if auth.EffectiveBranch != nil {
		q = q.Where("e.branch_id = ?", *auth.EffectiveBranch)
	}

	var emp empProfile
	if err := q.Limit(1).Scan(&emp).Error; err != nil {
		return nil, err
	}
	if emp.ID == "" {
		return map[string]interface{}{"found": false, "query": args.Query}, nil
	}
	emp.NationalID = MaskNationalID(emp.NationalID)

	result := map[string]interface{}{
		"found":   true,
		"profile": emp,
	}

	// Today's operational day, this month, last 30 days, and all-time performance (if authorized)
	if HasAnyPermission(auth.Admin, "work.view", "reports.view", "dashboard.view") {
		opStart, opEnd, opDate := operationalDayBounds(time.Now())
		var todayPerf struct {
			Sessions int64   `json:"sessions_today"`
			Orders   int64   `json:"orders_today"`
			Distance float64 `json:"distance_km_today"`
		}
		_ = h.db.WithContext(ctx).Table("work_sessions").
			Select("COUNT(*) AS sessions, COALESCE(SUM(orders_count),0) AS orders, COALESCE(SUM(distance),0) AS distance").
			Where("deleted_at IS NULL AND employee_id = ? AND start_time >= ? AND start_time < ?", emp.ID, opStart, opEnd).
			Scan(&todayPerf).Error
		result["today_operational_date"] = opDate
		result["performance_today"] = todayPerf

		nowLocal := time.Now().In(time.Local)
		monthStart := time.Date(nowLocal.Year(), nowLocal.Month(), 1, 0, 0, 0, 0, time.Local)
		var monthPerf struct {
			Month    string  `json:"month"`
			Sessions int64   `json:"sessions_this_month"`
			Orders   int64   `json:"orders_this_month"`
			Distance float64 `json:"distance_km_this_month"`
		}
		monthPerf.Month = nowLocal.Format("2006-01")
		_ = h.db.WithContext(ctx).Table("work_sessions").
			Select("COUNT(*) AS sessions, COALESCE(SUM(orders_count),0) AS orders, COALESCE(SUM(distance),0) AS distance").
			Where("deleted_at IS NULL AND employee_id = ? AND start_time >= ?", emp.ID, monthStart).
			Scan(&monthPerf).Error
		result["performance_this_month"] = monthPerf

		since30 := time.Now().AddDate(0, 0, -30)
		var perf struct {
			Sessions int64   `json:"sessions_last_30d"`
			Orders   int64   `json:"orders_last_30d"`
			Distance float64 `json:"distance_km_last_30d"`
		}
		_ = h.db.WithContext(ctx).Table("work_sessions").
			Select("COUNT(*) AS sessions, COALESCE(SUM(orders_count),0) AS orders, COALESCE(SUM(distance),0) AS distance").
			Where("deleted_at IS NULL AND employee_id = ? AND start_time >= ?", emp.ID, since30).
			Scan(&perf).Error
		result["performance_last_30d"] = perf

		var latestShift struct {
			StartTime   string  `json:"start_time"`
			EndTime     string  `json:"end_time"`
			Status      string  `json:"status"`
			OrdersCount int64   `json:"orders_count"`
			Distance    float64 `json:"distance_km"`
		}
		_ = h.db.WithContext(ctx).Table("work_sessions").
			Select(`to_char(start_time AT TIME ZONE 'Asia/Riyadh', 'YYYY-MM-DD HH24:MI') AS start_time,
				COALESCE(to_char(end_time AT TIME ZONE 'Asia/Riyadh', 'YYYY-MM-DD HH24:MI'), '') AS end_time,
				status, COALESCE(orders_count,0) AS orders_count, COALESCE(distance,0) AS distance`).
			Where("deleted_at IS NULL AND employee_id = ?", emp.ID).
			Order("start_time DESC").Limit(1).Scan(&latestShift).Error
		if latestShift.StartTime != "" {
			result["latest_shift"] = latestShift
		}
	}

	// Absences this month (if authorized)
	if HasAnyPermission(auth.Admin, "attendance.view", "employees.view", "work.view") {
		monthPrefix := time.Now().Format("2006-01") + "%"
		var absCount int64
		_ = h.db.WithContext(ctx).Table("attendances").
			Where("employee_id = ? AND LOWER(status) = 'absent' AND date LIKE ?", emp.ID, monthPrefix).
			Count(&absCount).Error
		result["absences_this_month"] = absCount
	}

	// Advances this month (if authorized)
	if HasAnyPermission(auth.Admin, "advances.view", "investigations.view", "hr.view", "work.view") {
		monthKey := time.Now().Format("2006-01")
		var adv struct {
			Count int64   `json:"count"`
			Total float64 `json:"total_sar"`
		}
		_ = h.db.WithContext(ctx).Table("investigations").
			Select("COUNT(*) AS count, COALESCE(SUM(amount),0) AS total").
			Where("deleted_at IS NULL AND employee_id = ? AND type IN ('advance','internet_advance') AND LOWER(status) != 'rejected' AND (deduction_month = ? OR to_char(created_at AT TIME ZONE 'Asia/Riyadh','YYYY-MM') = ?)", emp.ID, monthKey, monthKey).
			Scan(&adv).Error
		result["advances_this_month"] = adv
	}

	// Vehicle oil status (if authorized)
	if emp.MotorcycleNumber != "" && HasAnyPermission(auth.Admin, "vehicles.view", "maintenance.view", "work.view") {
		var bike struct {
			PlateNumber     string  `json:"plate_number"`
			Status          string  `json:"status"`
			CurrentKM       float64 `json:"current_km"`
			LastOilChangeKM float64 `json:"last_oil_change_km"`
			KmSinceOil      float64 `json:"km_since_oil"`
		}
		_ = h.db.WithContext(ctx).Table("vehicles").
			Select("plate_number, COALESCE(status,'') AS status, COALESCE(current_km,0) AS current_km, COALESCE(last_oil_change_km,0) AS last_oil_change_km, (COALESCE(current_km,0) - COALESCE(last_oil_change_km,0)) AS km_since_oil").
			Where("deleted_at IS NULL AND plate_number = ?", emp.MotorcycleNumber).
			Limit(1).Scan(&bike).Error
		if bike.PlateNumber != "" {
			result["assigned_vehicle"] = bike
		}
	}

	return result, nil
}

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
