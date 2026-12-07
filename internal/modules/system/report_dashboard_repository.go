package system

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/singleflight"
	"gorm.io/gorm"

	"delivery-backend/pkg/cache"
)

type cachedDashboardEntry struct {
	data      *DashboardStatsResponse
	expiresAt time.Time
}

var (
	dashboardCacheMu sync.RWMutex
	dashboardCache   = make(map[string]cachedDashboardEntry)
	dashboardSF      singleflight.Group
)

// getOperationalWindow returns the start and end of the operational business day shown on the dashboard.
// Each operational day D spans [D 04:30 AM -> (D+1) 04:30 AM) Asia/Riyadh.
// The dashboard keeps displaying yesterday's operational day until 06:00 AM Riyadh time,
// then switches to today's operational day (which already includes drivers who started >= 04:30 AM).
func getOperationalWindow(t time.Time) (time.Time, time.Time) {
	riyadh := time.FixedZone("Asia/Riyadh", 3*60*60)
	now := t.In(riyadh)

	targetDay := now
	if now.Hour() < 6 {
		targetDay = now.AddDate(0, 0, -1)
	}
	start := time.Date(targetDay.Year(), targetDay.Month(), targetDay.Day(), 4, 30, 0, 0, riyadh)
	end := start.AddDate(0, 0, 1)
	return start, end
}

func (r *gormSystemRepository) GetDashboardStats(ctx context.Context, branchID *uuid.UUID) (*DashboardStatsResponse, error) {
	startOfDay, _ := getOperationalWindow(time.Now())
	opDateStr := startOfDay.Format("2006-01-02")

	branchKey := "global"
	if branchID != nil {
		branchKey = branchID.String()
	}
	cacheKey := branchKey + ":" + opDateStr

	dashboardCacheMu.RLock()
	if entry, ok := dashboardCache[cacheKey]; ok && time.Now().Before(entry.expiresAt) && entry.data != nil {
		dashboardCacheMu.RUnlock()
		return entry.data, nil
	}
	dashboardCacheMu.RUnlock()

	l2Key := "aams:dashboard:stats:" + cacheKey
	if raw, ok := cache.Default().Get(ctx, l2Key); ok {
		var cached DashboardStatsResponse
		if err := json.Unmarshal(raw, &cached); err == nil {
			dashboardCacheMu.Lock()
			dashboardCache[cacheKey] = cachedDashboardEntry{
				data:      &cached,
				expiresAt: time.Now().Add(5 * time.Second),
			}
			dashboardCacheMu.Unlock()
			return &cached, nil
		}
	}

	val, err, _ := dashboardSF.Do(cacheKey, func() (interface{}, error) {
		dashboardCacheMu.RLock()
		if entry, ok := dashboardCache[cacheKey]; ok && time.Now().Before(entry.expiresAt) && entry.data != nil {
			dashboardCacheMu.RUnlock()
			return entry.data, nil
		}
		dashboardCacheMu.RUnlock()

		resp, computeErr := r.computeDashboardStats(ctx, branchID)
		if computeErr != nil {
			return nil, computeErr
		}

		dashboardCacheMu.Lock()
		dashboardCache[cacheKey] = cachedDashboardEntry{
			data:      resp,
			expiresAt: time.Now().Add(10 * time.Second),
		}
		dashboardCacheMu.Unlock()

		if encoded, mErr := json.Marshal(resp); mErr == nil {
			_ = cache.Default().Set(ctx, l2Key, encoded, 15*time.Second)
		}
		return resp, nil
	})
	if err != nil {
		return nil, err
	}
	return val.(*DashboardStatsResponse), nil
}

func (r *gormSystemRepository) computeDashboardStats(ctx context.Context, branchID *uuid.UUID) (*DashboardStatsResponse, error) {
	now := time.Now()
	startOfDay, endOfDay := getOperationalWindow(now)
	opDateStr := startOfDay.Format("2006-01-02")
	isPostgres := r.db != nil && r.db.Dialector != nil && r.db.Name() == "postgres"

	const driverRoleWhere = "(employees.job_role IS NULL OR employees.job_role = '' OR UPPER(employees.job_role) = 'DRIVER') AND (employees.role_name IS NULL OR employees.role_name = '' OR UPPER(employees.role_name) NOT IN ('SUPER_ADMIN', 'ADMIN', 'SUPERVISOR', 'MANAGER', 'EDARA')) AND COALESCE(employees.is_test_account, false) = false"
	const driverOnlyWhere = driverRoleWhere + " AND (employees.work_status IS NULL OR employees.work_status = '' OR UPPER(employees.work_status) = 'ACTIVE')"
	const driverForceWhere = driverRoleWhere + " AND (employees.work_status IS NULL OR employees.work_status = '' OR UPPER(employees.work_status) IN ('ACTIVE', 'SICK_LEAVE'))"

	resp := &DashboardStatsResponse{
		DistanceChart:    make([]ChartDataPoint, 0),
		OrdersChart:      make([]ChartDataPoint, 0),
		FuelCostChart:    make([]ChartDataPoint, 0),
		LatestActivities: make([]AuditLogResponse, 0),
	}

	// 1. Driver force counts (active + sick_leave so management sees full force & sick breakdown)
	empQuery := r.db.WithContext(ctx).Table("employees").
		Where("employees.deleted_at IS NULL").
		Where(driverForceWhere)
	if branchID != nil {
		empQuery = empQuery.Where("employees.branch_id = ?", *branchID)
	}
	empQuery.Count(&resp.TotalEmployees)
	empQuery.Where("employees.is_working = ?", true).Count(&resp.ActiveEmployees)

	// Excused / sick drivers: either work_status = 'SICK_LEAVE' OR marked excused / sick in today's attendance
	noteLike := "LIKE"
	if isPostgres {
		noteLike = "ILIKE"
	}
	sickQ := r.db.WithContext(ctx).Table("employees").
		Where("employees.deleted_at IS NULL").
		Where(driverForceWhere).
		Where(
			"(UPPER(employees.work_status) = 'SICK_LEAVE' OR EXISTS (SELECT 1 FROM attendances a WHERE a.employee_id = employees.id AND a.date = ? AND (LOWER(a.status) = 'excused' OR LOWER(a.status) LIKE 'sick%' OR (LOWER(a.status) <> 'present' AND (a.note "+noteLike+" '%مريض%' OR a.note "+noteLike+" '%مرض%')))))",
			opDateStr,
		)
	if branchID != nil {
		sickQ = sickQ.Where("employees.branch_id = ?", *branchID)
	}
	sickQ.Count(&resp.SickEmployees)

	// 2. Vehicle counts
	vehQuery := r.db.WithContext(ctx).Table("vehicles").Where("deleted_at IS NULL")
	if branchID != nil {
		vehQuery = vehQuery.Where("branch_id = ?", *branchID)
	}
	vehQuery.Count(&resp.TotalMotorcycles)
	vehQuery.Where("status = ?", "WORKING").Count(&resp.ActiveMotorcycles)

	// 3. Work sessions base query helper (always excludes test/demo accounts)
	baseQuery := func() *gorm.DB {
		q := r.db.WithContext(ctx).Table("work_sessions").
			Joins("JOIN employees ON employees.id = work_sessions.employee_id").
			Where("work_sessions.deleted_at IS NULL AND COALESCE(employees.is_test_account, false) = false")
		if branchID != nil {
			q = q.Where("employees.branch_id = ?", *branchID)
		}
		return q
	}

	workingQ := r.db.WithContext(ctx).Table("work_sessions").
		Joins("JOIN employees ON employees.id = work_sessions.employee_id").
		Where("work_sessions.deleted_at IS NULL AND work_sessions.status = ?", "ACTIVE").
		Where("work_sessions.start_time >= ? AND work_sessions.start_time < ?", startOfDay, endOfDay).
		Where("employees.deleted_at IS NULL AND employees.is_working = ?", true).
		Where(driverOnlyWhere).
		Where("NOT EXISTS (SELECT 1 FROM attendances a WHERE a.employee_id = work_sessions.employee_id AND a.date = ? AND a.status <> 'present')", opDateStr)
	if branchID != nil {
		workingQ = workingQ.Where("employees.branch_id = ?", *branchID)
	}
	workingQ.Distinct("work_sessions.employee_id").Count(&resp.WorkingEmployees)

	finishedQ := r.db.WithContext(ctx).Table("employees").
		Where("employees.deleted_at IS NULL").
		Where(driverOnlyWhere).
		Where("NOT EXISTS (SELECT 1 FROM attendances a WHERE a.employee_id = employees.id AND a.date = ? AND a.status <> 'present')", opDateStr).
		Where("NOT EXISTS (SELECT 1 FROM work_sessions ws2 WHERE ws2.employee_id = employees.id AND ws2.deleted_at IS NULL AND ws2.status = 'ACTIVE' AND ws2.start_time >= ? AND ws2.start_time < ? AND employees.is_working = true)", startOfDay, endOfDay).
		Where("(EXISTS (SELECT 1 FROM work_sessions ws WHERE ws.employee_id = employees.id AND ws.deleted_at IS NULL AND ws.status = 'COMPLETED' AND ws.start_time >= ? AND ws.start_time < ?) OR EXISTS (SELECT 1 FROM attendances a2 WHERE a2.employee_id = employees.id AND a2.date = ? AND a2.status = 'present'))", startOfDay, endOfDay, opDateStr)
	if branchID != nil {
		finishedQ = finishedQ.Where("employees.branch_id = ?", *branchID)
	}
	finishedQ.Count(&resp.FinishedEmployees)

	resp.TodayEmployees = resp.WorkingEmployees + resp.FinishedEmployees

	var daySums struct {
		Orders   int64   `gorm:"column:orders"`
		Distance float64 `gorm:"column:distance"`
		Fuel     float64 `gorm:"column:fuel"`
	}
	baseQuery().Select("COALESCE(SUM(work_sessions.orders_count), 0) as orders, COALESCE(SUM(work_sessions.distance), 0) as distance, COALESCE(SUM(work_sessions.fuel_cost), 0) as fuel").
		Where("work_sessions.start_time >= ? AND work_sessions.start_time < ? AND work_sessions.is_reviewed = ?", startOfDay, endOfDay, true).
		Scan(&daySums)
	resp.TodayOrders = daySums.Orders
	resp.TodayDistance = daySums.Distance
	resp.TodayFuelCost = daySums.Fuel

	// SQL-level average working duration instead of loading all completed rows into Go
	var avgRow struct {
		AvgHours float64 `gorm:"column:avg_hours"`
	}
	avgExpr := "COALESCE(AVG((julianday(work_sessions.end_time) - julianday(work_sessions.start_time)) * 24.0), 0) as avg_hours"
	if isPostgres {
		avgExpr = "COALESCE(AVG(EXTRACT(EPOCH FROM (work_sessions.end_time - work_sessions.start_time)) / 3600.0), 0) as avg_hours"
	}
	baseQuery().Select(avgExpr).
		Where("work_sessions.start_time >= ? AND work_sessions.start_time < ? AND work_sessions.status = ? AND work_sessions.end_time IS NOT NULL", startOfDay, endOfDay, "COMPLETED").
		Scan(&avgRow)
	resp.AvgWorkingHours = avgRow.AvgHours

	// 4. Chart Data (SQL GROUP BY instead of fetching all monthly sessions into Go)
	firstOfMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	lastOfMonth := firstOfMonth.AddDate(0, 1, -1)

	type dayAggRow struct {
		DayKey string  `gorm:"column:day_key"`
		Dist   float64 `gorm:"column:dist"`
		Ord    float64 `gorm:"column:ord"`
		Fuel   float64 `gorm:"column:fuel"`
	}
	var aggRows []dayAggRow
	dayExpr := "SUBSTR(CAST(work_sessions.start_time AS TEXT), 1, 10)"
	if isPostgres {
		dayExpr = "TO_CHAR(work_sessions.start_time AT TIME ZONE 'Asia/Riyadh', 'YYYY-MM-DD')"
	}
	chartQ := r.db.WithContext(ctx).Table("work_sessions").
		Select(dayExpr + " as day_key, COALESCE(SUM(work_sessions.distance), 0) as dist, COALESCE(SUM(work_sessions.orders_count), 0) as ord, COALESCE(SUM(work_sessions.fuel_cost), 0) as fuel").
		Joins("JOIN employees ON employees.id = work_sessions.employee_id").
		Where("work_sessions.deleted_at IS NULL AND COALESCE(employees.is_test_account, false) = false").
		Where("work_sessions.start_time >= ? AND work_sessions.is_reviewed = ?", firstOfMonth, true)
	if branchID != nil {
		chartQ = chartQ.Where("employees.branch_id = ?", *branchID)
	}
	chartQ.Group(dayExpr).Scan(&aggRows)

	dayMap := make(map[string]dayAggRow, len(aggRows))
	for _, row := range aggRows {
		dayMap[row.DayKey] = row
	}

	monthDays := lastOfMonth.Day()
	for i := 1; i <= monthDays; i++ {
		day := time.Date(now.Year(), now.Month(), i, 0, 0, 0, 0, now.Location())
		dayStr := day.Format("2006-01-02")
		totals := dayMap[dayStr]
		resp.OrdersChart = append(resp.OrdersChart, ChartDataPoint{Date: dayStr, Value: totals.Ord})
		resp.DistanceChart = append(resp.DistanceChart, ChartDataPoint{Date: dayStr, Value: totals.Dist})
		resp.FuelCostChart = append(resp.FuelCostChart, ChartDataPoint{Date: dayStr, Value: totals.Fuel})
	}

	// 5. Latest activities
	latestLogs, _ := r.GetLatestAuditLogs(ctx, 10, branchID)
	for _, l := range latestLogs {
		resp.LatestActivities = append(resp.LatestActivities, AuditLogResponse{
			ID:        l.ID,
			AdminName: l.AdminName,
			Action:    l.Action,
			Details:   l.Details,
			IPAddress: l.IPAddress,
			CreatedAt: l.CreatedAt,
		})
	}

	return resp, nil
}
