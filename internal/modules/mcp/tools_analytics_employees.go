package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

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
		vq := h.db.WithContext(ctx).Table("vehicles").
			Select("plate_number, COALESCE(status,'') AS status, COALESCE(current_km,0) AS current_km, COALESCE(last_oil_change_km,0) AS last_oil_change_km, (COALESCE(current_km,0) - COALESCE(last_oil_change_km,0)) AS km_since_oil").
			Where("deleted_at IS NULL AND plate_number = ?", emp.MotorcycleNumber)
		if auth.EffectiveBranch != nil {
			vq = vq.Where("branch_id = ?", *auth.EffectiveBranch)
		}
		_ = vq.Limit(1).Scan(&bike).Error
		if bike.PlateNumber != "" {
			result["assigned_vehicle"] = bike
		}
	}

	return result, nil
}
