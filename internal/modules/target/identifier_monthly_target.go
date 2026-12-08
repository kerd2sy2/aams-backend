package target

import (
	"encoding/json"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type IdentifierDriverShareDTO struct {
	EmployeeID    string  `json:"employee_id"`
	Name          string  `json:"name"`
	Phone         string  `json:"phone,omitempty"`
	KeyNumber     string  `json:"key_number,omitempty"`
	ImageURL      string  `json:"image_url,omitempty"`
	Orders        int     `json:"orders"`
	Shifts        int     `json:"shifts"`
	ActiveDays    int     `json:"active_days"`
	AvgPerDay     float64 `json:"avg_per_day"`
	SharePct      float64 `json:"share_pct"`
	LastShiftDate string  `json:"last_shift_date,omitempty"`
}

type RecommendedPartnerDTO struct {
	EmployeeID            string  `json:"employee_id"`
	Name                  string  `json:"name"`
	Phone                 string  `json:"phone,omitempty"`
	KeyNumber             string  `json:"key_number,omitempty"`
	ImageURL              string  `json:"image_url,omitempty"`
	AvgPerDay             float64 `json:"avg_per_day"`
	MonthOrders           int     `json:"month_orders"`
	SourceReason          string  `json:"source_reason"` // ACHIEVED_ACCOUNT | FREE_DRIVER | AT_RISK_ACCOUNT
	SourceReasonLabel     string  `json:"source_reason_label"`
	CurrentIdentifierCode string  `json:"current_identifier_code,omitempty"`
	CombinedDailyAvg      float64 `json:"combined_daily_avg"`
	EstimatedDaysToTarget int     `json:"estimated_days_to_target"`
	CanReachTarget        bool    `json:"can_reach_target"`
	RecommendationText    string  `json:"recommendation_text"`
}

type IdentifierWeekProgressDTO struct {
	Week      int    `json:"week"`
	Label     string `json:"label"`
	DateRange string `json:"date_range"`
	Target    int    `json:"target"`
	Orders    int    `json:"orders"`
	Remaining int    `json:"remaining"`
	Achieved  bool   `json:"achieved"`
	IsCurrent bool   `json:"is_current"`
	IsFuture  bool   `json:"is_future"`
}

type IdentifierMonthlyTargetDTO struct {
	IdentifierID        string                      `json:"identifier_id"`
	Name                string                      `json:"name"`
	Code                string                      `json:"code"`
	AppName             string                      `json:"app_name"`
	Branch              string                      `json:"branch"`
	ImageURL            string                      `json:"image_url,omitempty"`
	IsBlocked           bool                        `json:"is_blocked"`
	MonthlyTarget       int                         `json:"monthly_target"`
	TotalOrders         int                         `json:"total_orders"`
	RemainingOrders     int                         `json:"remaining_orders"`
	ProgressPct         float64                     `json:"progress_pct"`
	TotalShifts         int                         `json:"total_shifts"`
	ActiveDays          int                         `json:"active_days"`
	DriversCount        int                         `json:"drivers_count"`
	HasMultipleDrivers  bool                        `json:"has_multiple_drivers"`
	CurrentDailyAvg     float64                     `json:"current_daily_avg"`
	RequiredDailyAvg    float64                     `json:"required_daily_avg"`
	ProjectedOrders     int                         `json:"projected_orders"`
	Status              string                      `json:"status"` // ACHIEVED | ON_TRACK | NEEDS_DOUBLE | AT_RISK
	StatusLabel         string                      `json:"status_label"`
	ActionAdvice        string                      `json:"action_advice"`
	PrimaryDriverName   string                      `json:"primary_driver_name,omitempty"`
	PrimaryDriverImage  string                      `json:"primary_driver_image,omitempty"`
	Weeks               []IdentifierWeekProgressDTO `json:"weeks,omitempty"`
	Drivers             []IdentifierDriverShareDTO  `json:"drivers"`
	RecommendedPartners []RecommendedPartnerDTO     `json:"recommended_partners,omitempty"`
}

type MonthlyTargetSummaryDTO struct {
	Month            string `json:"month"`
	Week             int    `json:"week"` // 0 = full month, 1..4 = specific week
	Target           int    `json:"target"`
	MonthlyTarget    int    `json:"monthly_target"`
	WeeklyTarget     int    `json:"weekly_target"`
	WorkingDays      int    `json:"working_days"`
	SingleCap        int    `json:"single_cap"`
	DoubleCap        int    `json:"double_cap"`
	DaysInMonth      int    `json:"days_in_month"`
	ElapsedDays      int    `json:"elapsed_days"`
	RemainingDays    int    `json:"remaining_days"`
	CurrentWeek      int    `json:"current_week"`
	TotalIdentifiers int    `json:"total_identifiers"`
	AchievedCount    int    `json:"achieved_count"`
	OnTrackCount     int    `json:"on_track_count"`
	NeedsDoubleCount int    `json:"needs_double_count"`
	AtRiskCount      int    `json:"at_risk_count"`
	MultiDriverCount int    `json:"multi_driver_count"`
	TotalOrders      int    `json:"total_orders"`
}

type MonthlyTargetResponseDTO struct {
	Summary     MonthlyTargetSummaryDTO      `json:"summary"`
	Identifiers []IdentifierMonthlyTargetDTO `json:"identifiers"`
}

type monthlySessionRow struct {
	EmployeeID    string    `gorm:"column:employee_id"`
	EmployeeName  string    `gorm:"column:employee_name"`
	EmployeePhone string    `gorm:"column:employee_phone"`
	EmployeeImage string    `gorm:"column:employee_image"`
	KeyNumber     string    `gorm:"column:key_number"`
	ApplicationID string    `gorm:"column:application_id"`
	AppType       string    `gorm:"column:application_type"`
	AppOrdersJSON string    `gorm:"column:app_orders_json"`
	OrdersCount   int       `gorm:"column:orders_count"`
	StartTime     time.Time `gorm:"column:start_time"`
}

type sessionAppOrderItem struct {
	AppType     string `json:"app_type"`
	AppID       string `json:"app_id"`
	OrdersCount int    `json:"orders_count"`
}

// expandSessionAppOrders splits multi-identifier/multi-app work_sessions using app_orders_json
// so every identifier gets its exact own orders instead of dumping the combined total onto the first identifier.
func expandSessionAppOrders(rows []monthlySessionRow) []monthlySessionRow {
	out := make([]monthlySessionRow, 0, len(rows))
	for _, r := range rows {
		raw := strings.TrimSpace(r.AppOrdersJSON)
		if strings.HasPrefix(raw, "[") {
			var entries []sessionAppOrderItem
			if err := json.Unmarshal([]byte(raw), &entries); err == nil && len(entries) > 0 {
				expandedAny := false
				for _, e := range entries {
					if e.OrdersCount <= 0 {
						continue
					}
					item := r
					if id := strings.TrimSpace(e.AppID); id != "" {
						item.ApplicationID = id
					}
					if at := strings.TrimSpace(e.AppType); at != "" {
						item.AppType = at
					}
					item.OrdersCount = e.OrdersCount
					item.AppOrdersJSON = ""
					out = append(out, item)
					expandedAny = true
				}
				if expandedAny {
					continue
				}
			}
		}
		out = append(out, r)
	}
	return out
}

type activeDriverRow struct {
	ID            string `gorm:"column:id"`
	Name          string `gorm:"column:name"`
	Phone         string `gorm:"column:phone"`
	PersonalImage string `gorm:"column:personal_image"`
	KeyNumber     string `gorm:"column:key_number"`
	ApplicationID string `gorm:"column:application_id"`
	AssignedApps  string `gorm:"column:assigned_apps"`
}

func roundWhole(v float64) float64 {
	return math.Round(v)
}

func ceilWhole(v float64) float64 {
	return math.Ceil(v)
}

func parseMonthWindowRiyadh(monthParam string, now time.Time, workingDays int) (string, time.Time, time.Time, int, int, int) {
	loc := time.FixedZone("Asia/Riyadh", 3*3600)
	nowRiyadh := now.In(loc)

	year, month := nowRiyadh.Year(), nowRiyadh.Month()
	if len(monthParam) == 7 {
		if parsed, err := time.Parse("2006-01", monthParam); err == nil {
			year, month = parsed.Year(), parsed.Month()
		}
	}

	monthStart := time.Date(year, month, 1, 0, 0, 0, 0, loc)
	nextMonthStart := monthStart.AddDate(0, 1, 0)
	calendarDays := int(nextMonthStart.Sub(monthStart).Hours() / 24)

	if workingDays <= 0 || workingDays > calendarDays {
		workingDays = 26
		if workingDays > calendarDays {
			workingDays = calendarDays
		}
	}

	var elapsedWorkDays, remainingWorkDays int
	if year == nowRiyadh.Year() && month == nowRiyadh.Month() {
		calRemaining := calendarDays - nowRiyadh.Day() + 1 // include today
		remainingWorkDays = int(math.Round(float64(calRemaining) * float64(workingDays) / float64(calendarDays)))
		if remainingWorkDays < 1 {
			remainingWorkDays = 1
		}
		if remainingWorkDays > workingDays {
			remainingWorkDays = workingDays
		}
		elapsedWorkDays = workingDays - remainingWorkDays + 1
		if elapsedWorkDays > workingDays {
			elapsedWorkDays = workingDays
		}
	} else if nextMonthStart.Before(nowRiyadh) || nextMonthStart.Equal(nowRiyadh) {
		elapsedWorkDays = workingDays
		remainingWorkDays = 0
	} else {
		elapsedWorkDays = 0
		remainingWorkDays = workingDays
	}
	if elapsedWorkDays < 1 {
		elapsedWorkDays = 1
	}

	return monthStart.Format("2006-01"), monthStart, nextMonthStart, workingDays, elapsedWorkDays, remainingWorkDays
}

func normalizePlatformKey(rawApp string) string {
	up := strings.ToUpper(strings.TrimSpace(rawApp))
	switch {
	case strings.Contains(up, "KEETA") || strings.Contains(up, "كيتا"):
		return "KEETA"
	case strings.Contains(up, "HUNGER") || strings.Contains(up, "هنجر") || strings.Contains(up, "هنقر"):
		return "HUNGER"
	case strings.Contains(up, "TOYOU") || strings.Contains(up, "TOYO") || strings.Contains(up, "تو يو"):
		return "TOYOU"
	default:
		return "NINJA"
	}
}

func classifyIdentifierStatus(totalOrders, target, daysInMonth, elapsedDays, remainingDays, singleCap, doubleCap int, currentAvg float64, projected int) (string, string, float64, string) {
	if totalOrders >= target {
		return "ACHIEVED", "حقق التارجت", 0, "الحساب وصل للتارجت — تقدر تحوّل المندوب التاني منه لحساب محتاج دعم"
	}
	remaining := target - totalOrders
	if remainingDays <= 0 {
		return "AT_RISK", "انتهى الوقت دون التارجت", float64(remaining), "انتهى الوقت قبل إقفال التارجت"
	}
	reqPerDay := ceilWhole(float64(remaining) / float64(remainingDays))

	// On track with 1 driver if required daily pace is within 1-driver cap AND current pace is strong enough
	if reqPerDay <= float64(singleCap) && (projected >= target || currentAvg >= float64(singleCap-1)) {
		return "ON_TRACK", "ماشي تمام بمندوب واحد", reqPerDay, "مندوب واحد كفاية على المعدل الحالي وهيحقّق التارجت"
	}

	// Expected orders so far to identify bottom ("dead/weak") accounts whose drivers should be reallocated
	expectedToDate := 0.0
	if daysInMonth > 0 && elapsedDays > 0 {
		expectedToDate = float64(target) * (float64(elapsedDays) / float64(daysInMonth))
	}
	isBottomWeak := reqPerDay > float64(doubleCap) || (expectedToDate >= 40 && float64(totalOrders) < expectedToDate*0.55)
	if isBottomWeak {
		return "AT_RISK", "ضعيف — انقل مندوبه", reqPerDay,
			"الحساب في أسفل القائمة (" + strconv.Itoa(totalOrders) + " طلب) — الأفضل نقل مندوبه لدعم حساب قريب من الـ " + strconv.Itoa(target)
	}

	perDriver := int(math.Ceil(reqPerDay / 2.0))
	return "NEEDS_DOUBLE", "محتاج دعم (نزّل 2 مناديب)", reqPerDay,
		"محتاج " + strconv.Itoa(int(reqPerDay)) + " طلب/يوم — لو نزل معاه مندوب من الحسابات الضعيفة (متوسط ~" + strconv.Itoa(perDriver) + " طلب/يوم لكل واحد) هيقفّل الـ " + strconv.Itoa(target)
}

func weekOfMonthFromDay(day int) int {
	if day <= 7 {
		return 1
	}
	if day <= 14 {
		return 2
	}
	if day <= 21 {
		return 3
	}
	return 4
}

func weekDayRange(week, calendarDays int) (int, int) {
	switch week {
	case 1:
		return 1, 7
	case 2:
		return 8, 14
	case 3:
		return 15, 21
	default:
		return 22, calendarDays
	}
}

func computeWeekTargets(monthlyTarget int) [4]int {
	base := monthlyTarget / 4
	rem := monthlyTarget % 4
	return [4]int{base, base, base, base + rem}
}

func computeCurrentWeekForMonth(monthStart, nextMonthStart, nowRiyadh time.Time) int {
	if nowRiyadh.Before(monthStart) {
		return 0 // future month
	}
	if !nowRiyadh.Before(nextMonthStart) {
		return 5 // past month (all 4 weeks finished)
	}
	return weekOfMonthFromDay(nowRiyadh.Day())
}

func (h *TargetHandler) GetIdentifiersMonthlyTarget(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		if db == nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "قاعدة البيانات غير متاحة"})
			return
		}

		scope, branchName, ok := h.resolveBranchFilter(c, c.Query("branch"))
		if !ok {
			return
		}

		targetVal, _ := strconv.Atoi(c.DefaultQuery("target", "460"))
		if targetVal <= 0 || targetVal > 5000 {
			targetVal = 460
		}
		workingDaysParam, _ := strconv.Atoi(c.DefaultQuery("working_days", "26"))
		if workingDaysParam <= 0 || workingDaysParam > 31 {
			workingDaysParam = 26
		}
		weekParam, _ := strconv.Atoi(c.DefaultQuery("week", "0"))
		if weekParam < 0 || weekParam > 4 {
			weekParam = 0
		}
		defaultSingleCap := int(math.Ceil(float64(targetVal) / float64(workingDaysParam)))
		if defaultSingleCap < 10 {
			defaultSingleCap = 10
		}
		singleCap, _ := strconv.Atoi(c.Query("single_cap"))
		if singleCap <= 0 || singleCap > 100 {
			singleCap = defaultSingleCap
		}
		doubleCap, _ := strconv.Atoi(c.Query("double_cap"))
		if doubleCap <= singleCap || doubleCap > 200 {
			doubleCap = singleCap * 2
		}

		loc := time.FixedZone("Asia/Riyadh", 3*3600)
		nowRiyadh := time.Now().In(loc)
		monthStr, startTime, endTime, workingDays, elapsedDays, remainingDays :=
			parseMonthWindowRiyadh(strings.TrimSpace(c.Query("month")), nowRiyadh, workingDaysParam)
		todayRiyadh := nowRiyadh.Format("2006-01-02")
		calendarDays := int(endTime.Sub(startTime).Hours() / 24)
		currentWeek := computeCurrentWeekForMonth(startTime, endTime, nowRiyadh)
		weekTargets := computeWeekTargets(targetVal)

		// 1. Load identifiers (include shared/unassigned branch="" so branch-scoped sessions always resolve Name & ImageURL)
		identQ := db.WithContext(c.Request.Context()).Model(&Identifier{}).Where("deleted_at IS NULL")
		if branchName != "" {
			identQ = identQ.Where("TRIM(COALESCE(branch, '')) = '' OR LOWER(TRIM(branch)) = LOWER(TRIM(?))", branchName)
		}
		var identifiers []Identifier
		if err := identQ.Order("name ASC").Find(&identifiers).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر جلب المعرّفات"})
			return
		}

		// 2. Load all work_sessions in the month (scoped by branch when non-global; fallback to employee.application_id when ws.application_id is blank)
		sessQ := db.WithContext(c.Request.Context()).
			Table("work_sessions ws").
			Select("TRIM(COALESCE(ws.employee_id, '')) AS employee_id, COALESCE(e.name, '') AS employee_name, COALESCE(e.phone, '') AS employee_phone, COALESCE(e.personal_image, '') AS employee_image, COALESCE(e.key_number, '') AS key_number, COALESCE(NULLIF(TRIM(COALESCE(ws.application_id, '')), ''), TRIM(COALESCE(e.application_id, ''))) AS application_id, COALESCE(NULLIF(TRIM(COALESCE(ws.application_type, '')), ''), TRIM(COALESCE(e.application_type, ''))) AS application_type, COALESCE(ws.app_orders_json, '') AS app_orders_json, ws.orders_count, ws.start_time").
			Joins("LEFT JOIN employees e ON e.id = ws.employee_id").
			Where("ws.deleted_at IS NULL AND ws.start_time >= ? AND ws.start_time < ?", startTime, endTime)
		if !scope.IsGlobal && scope.BranchID != nil && *scope.BranchID != uuid.Nil {
			sessQ = sessQ.Where("e.branch_id = ?", *scope.BranchID)
		} else if branchName != "" {
			sessQ = sessQ.Joins("LEFT JOIN branches b ON b.id = e.branch_id").
				Where("LOWER(TRIM(b.name)) = LOWER(TRIM(?))", branchName)
		}

		var rawSessions []monthlySessionRow
		if err := sessQ.Find(&rawSessions).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر تجميع طلبات الشهر"})
			return
		}
		sessions := expandSessionAppOrders(rawSessions)

		// 3. Load strictly ACTIVE drivers in scope (excluding ABSCONDED_RESIGNED, SICK_LEAVE, and anyone on active approved leave)
		drvQ := db.WithContext(c.Request.Context()).
			Table("employees e").
			Select("TRIM(e.id) AS id, e.name, COALESCE(e.phone, '') AS phone, COALESCE(e.personal_image, '') AS personal_image, COALESCE(e.key_number, '') AS key_number, TRIM(COALESCE(e.application_id, '')) AS application_id, COALESCE(e.assigned_apps, '') AS assigned_apps").
			Where("e.deleted_at IS NULL AND COALESCE(e.is_test_account, false) = false").
			Where("(e.job_role IS NULL OR e.job_role = '' OR UPPER(e.job_role) = 'DRIVER')").
			Where("UPPER(TRIM(COALESCE(e.work_status, 'ACTIVE'))) = 'ACTIVE'").
			Where("NOT EXISTS (SELECT 1 FROM leave_requests lr WHERE lr.employee_id = e.id AND lr.deleted_at IS NULL AND UPPER(COALESCE(lr.status, '')) = 'APPROVED' AND lr.start_date <= ? AND lr.end_date >= ?)", todayRiyadh, todayRiyadh)
		if !scope.IsGlobal && scope.BranchID != nil && *scope.BranchID != uuid.Nil {
			drvQ = drvQ.Where("e.branch_id = ?", *scope.BranchID)
		} else if branchName != "" {
			drvQ = drvQ.Joins("LEFT JOIN branches b ON b.id = e.branch_id").
				Where("LOWER(TRIM(b.name)) = LOWER(TRIM(?))", branchName)
		}
		var activeDrivers []activeDriverRow
		_ = drvQ.Find(&activeDrivers).Error

		// Pre-aggregate 4-week orders per identifier code/name across the entire month
		weekOrdersByCode := make(map[string][4]int)
		nameAlias := make(map[string]string, len(identifiers))
		for _, id := range identifiers {
			ck := strings.ToLower(strings.TrimSpace(id.Code))
			nk := strings.ToLower(strings.TrimSpace(id.Name))
			if ck == "" {
				ck = nk
			}
			if nk != "" && ck != "" && nk != ck {
				nameAlias[nk] = ck
			}
		}
		filteredSessions := sessions
		if weekParam >= 1 && weekParam <= 4 {
			filteredSessions = make([]monthlySessionRow, 0, len(sessions))
		}
		for _, s := range sessions {
			day := s.StartTime.In(loc).Day()
			w := weekOfMonthFromDay(day)
			ck := strings.ToLower(strings.TrimSpace(s.ApplicationID))
			if mapped, ok := nameAlias[ck]; ok {
				ck = mapped
			}
			if ck != "" {
				arr := weekOrdersByCode[ck]
				arr[w-1] += s.OrdersCount
				weekOrdersByCode[ck] = arr
			}
			if weekParam >= 1 && weekParam <= 4 && w == weekParam {
				filteredSessions = append(filteredSessions, s)
			}
		}

		effectiveTarget := targetVal
		effectiveDays := workingDays
		effectiveElapsed := elapsedDays
		effectiveRemaining := remainingDays
		if weekParam >= 1 && weekParam <= 4 {
			effectiveTarget = weekTargets[weekParam-1]
			startD, endD := weekDayRange(weekParam, calendarDays)
			wCalDays := endD - startD + 1
			effectiveDays = wCalDays
			if currentWeek == 5 || (currentWeek >= 1 && weekParam < currentWeek) {
				// Completed week within the month: evaluate performance over full week (wCalDays)
				// and keep planning horizon active (wCalDays) so NEEDS_DOUBLE & smart pairing recommendations still work!
				effectiveElapsed = wCalDays
				effectiveRemaining = wCalDays
			} else if currentWeek == 0 || (currentWeek >= 1 && weekParam > currentWeek) {
				effectiveElapsed = 1
				effectiveRemaining = wCalDays
			} else {
				effectiveElapsed = nowRiyadh.Day() - startD + 1
				if effectiveElapsed < 1 {
					effectiveElapsed = 1
				}
				effectiveRemaining = endD - nowRiyadh.Day() + 1
				if effectiveRemaining < 1 {
					effectiveRemaining = 1
				}
			}
		}

		resp := buildMonthlyTargetReport(
			monthStr, effectiveTarget, singleCap, doubleCap,
			effectiveDays, effectiveElapsed, effectiveRemaining,
			identifiers, filteredSessions, activeDrivers,
		)
		resp.Summary.Week = weekParam
		resp.Summary.MonthlyTarget = targetVal
		resp.Summary.WeeklyTarget = weekTargets[0]
		resp.Summary.WorkingDays = workingDays
		if currentWeek >= 1 && currentWeek <= 4 {
			resp.Summary.CurrentWeek = currentWeek
		}

		// Attach 4-week breakdown to every identifier (fallback to name when code is empty)
		for i := range resp.Identifiers {
			ck := strings.ToLower(strings.TrimSpace(resp.Identifiers[i].Code))
			if ck == "" {
				ck = strings.ToLower(strings.TrimSpace(resp.Identifiers[i].Name))
			}
			arr := weekOrdersByCode[ck]
			weeks := make([]IdentifierWeekProgressDTO, 4)
			for w := 1; w <= 4; w++ {
				sd, ed := weekDayRange(w, calendarDays)
				wt := weekTargets[w-1]
				wo := arr[w-1]
				wrem := wt - wo
				if wrem < 0 {
					wrem = 0
				}
				weeks[w-1] = IdentifierWeekProgressDTO{
					Week:      w,
					Label:     "الأسبوع " + strconv.Itoa(w),
					DateRange: strconv.Itoa(sd) + "–" + strconv.Itoa(ed),
					Target:    wt,
					Orders:    wo,
					Remaining: wrem,
					Achieved:  wo >= wt,
					IsCurrent: currentWeek == w,
					IsFuture:  currentWeek == 0 || (currentWeek >= 1 && currentWeek <= 4 && w > currentWeek),
				}
			}
			resp.Identifiers[i].Weeks = weeks
		}
		// When scoped to a specific branch, hide 0-order identifiers that have no linked driver in this branch
		if branchName != "" {
			filtered := make([]IdentifierMonthlyTargetDTO, 0, len(resp.Identifiers))
			var recalc MonthlyTargetSummaryDTO = resp.Summary
			recalc.TotalIdentifiers = 0
			recalc.AchievedCount = 0
			recalc.OnTrackCount = 0
			recalc.NeedsDoubleCount = 0
			recalc.AtRiskCount = 0
			recalc.MultiDriverCount = 0
			recalc.TotalOrders = 0
			for _, it := range resp.Identifiers {
				if it.TotalOrders == 0 && it.PrimaryDriverName == "" && !strings.EqualFold(strings.TrimSpace(it.Branch), strings.TrimSpace(branchName)) {
					continue
				}
				filtered = append(filtered, it)
				recalc.TotalIdentifiers++
				recalc.TotalOrders += it.TotalOrders
				if it.HasMultipleDrivers {
					recalc.MultiDriverCount++
				}
				switch it.Status {
				case "ACHIEVED":
					recalc.AchievedCount++
				case "ON_TRACK":
					recalc.OnTrackCount++
				case "NEEDS_DOUBLE":
					recalc.NeedsDoubleCount++
				default:
					recalc.AtRiskCount++
				}
			}
			resp.Identifiers = filtered
			resp.Summary = recalc
		}
		c.JSON(http.StatusOK, resp)
	}
}

func buildMonthlyTargetReport(
	monthStr string,
	targetVal, singleCap, doubleCap int,
	daysInMonth, elapsedDays, remainingDays int,
	identifiers []Identifier,
	sessions []monthlySessionRow,
	activeDrivers []activeDriverRow,
) MonthlyTargetResponseDTO {
	loc := time.FixedZone("Asia/Riyadh", 3*3600)

	type driverAgg struct {
		id        string
		name      string
		phone     string
		imageURL  string
		keyNumber string
		orders    int
		shifts    int
		days      map[string]bool
		lastDate  string
	}
	type identAgg struct {
		ident   *Identifier
		code    string
		appName string
		orders  int
		shifts  int
		days    map[string]bool
		drivers map[string]*driverAgg
	}

	byCode := make(map[string]*identAgg, len(identifiers))
	byNameAlias := make(map[string]string, len(identifiers))
	for i := range identifiers {
		id := &identifiers[i]
		codeKey := strings.ToLower(strings.TrimSpace(id.Code))
		if codeKey == "" {
			codeKey = "id:" + id.ID.String()
		}
		byCode[codeKey] = &identAgg{
			ident:   id,
			code:    strings.TrimSpace(id.Code),
			appName: id.AppName,
			days:    make(map[string]bool),
			drivers: make(map[string]*driverAgg),
		}
		if nameKey := strings.ToLower(strings.TrimSpace(id.Name)); nameKey != "" && nameKey != codeKey {
			byNameAlias[nameKey] = codeKey
		}
	}

	// Map ALL linked active drivers by identifier code/name (including assigned_apps JSON)
	linkedDriversByCode := make(map[string][]activeDriverRow, len(activeDrivers))
	addLinkedDriver := func(key string, ad activeDriverRow) {
		k := strings.ToLower(strings.TrimSpace(key))
		if k == "" {
			return
		}
		if mapped, ok := byNameAlias[k]; ok {
			k = mapped
		}
		for _, existing := range linkedDriversByCode[k] {
			if existing.ID == ad.ID {
				return
			}
		}
		linkedDriversByCode[k] = append(linkedDriversByCode[k], ad)
	}
	for _, ad := range activeDrivers {
		addLinkedDriver(ad.ApplicationID, ad)
		rawAssigned := strings.TrimSpace(ad.AssignedApps)
		if strings.HasPrefix(rawAssigned, "{") {
			var parsed map[string]string
			if err := json.Unmarshal([]byte(rawAssigned), &parsed); err == nil {
				for _, val := range parsed {
					addLinkedDriver(val, ad)
				}
			}
		}
	}

	// Track overall monthly performance per driver across all sessions (for smart pairing!)
	driverGlobal := make(map[string]*driverAgg)
	driverMainCode := make(map[string]string)
	driverMaxCodeOrders := make(map[string]int)

	for _, s := range sessions {
		dayKey := s.StartTime.In(loc).Format("2006-01-02")
		empKey := strings.TrimSpace(s.EmployeeID)
		if empKey == "" {
			empKey = "unknown:" + s.EmployeeName
		}

		// Global driver stats
		dg, ok := driverGlobal[empKey]
		if !ok {
			dg = &driverAgg{
				id:        s.EmployeeID,
				name:      s.EmployeeName,
				phone:     s.EmployeePhone,
				imageURL:  s.EmployeeImage,
				keyNumber: s.KeyNumber,
				days:      make(map[string]bool),
			}
			driverGlobal[empKey] = dg
		}
		if dg.imageURL == "" && s.EmployeeImage != "" {
			dg.imageURL = s.EmployeeImage
		}
		dg.orders += s.OrdersCount
		dg.shifts++
		dg.days[dayKey] = true
		if dayKey > dg.lastDate {
			dg.lastDate = dayKey
		}

		codeKey := strings.ToLower(strings.TrimSpace(s.ApplicationID))
		if codeKey == "" {
			continue
		}
		if mappedKey, ok := byNameAlias[codeKey]; ok {
			codeKey = mappedKey
		}
		agg, exists := byCode[codeKey]
		if !exists {
			// Session references an application_id not yet in identifiers table: still include it!
			agg = &identAgg{
				code:    strings.TrimSpace(s.ApplicationID),
				appName: s.AppType,
				days:    make(map[string]bool),
				drivers: make(map[string]*driverAgg),
			}
			byCode[codeKey] = agg
		}
		agg.orders += s.OrdersCount
		agg.shifts++
		agg.days[dayKey] = true

		d, ok := agg.drivers[empKey]
		if !ok {
			d = &driverAgg{
				id:        s.EmployeeID,
				name:      s.EmployeeName,
				phone:     s.EmployeePhone,
				imageURL:  s.EmployeeImage,
				keyNumber: s.KeyNumber,
				days:      make(map[string]bool),
			}
			agg.drivers[empKey] = d
		}
		if d.imageURL == "" && s.EmployeeImage != "" {
			d.imageURL = s.EmployeeImage
		}
		d.orders += s.OrdersCount
		d.shifts++
		d.days[dayKey] = true
		if dayKey > d.lastDate {
			d.lastDate = dayKey
		}

		if d.orders > driverMaxCodeOrders[empKey] {
			driverMaxCodeOrders[empKey] = d.orders
			driverMainCode[empKey] = codeKey
		}
	}

	// Build initial DTO list + map code -> status/orders/platform for smart pairing
	items := make([]IdentifierMonthlyTargetDTO, 0, len(byCode))
	statusByCode := make(map[string]string, len(byCode))
	ordersByCode := make(map[string]int, len(byCode))
	platformByCode := make(map[string]string, len(byCode))

	var summary MonthlyTargetSummaryDTO
	summary.Month = monthStr
	summary.Target = targetVal
	summary.WorkingDays = daysInMonth
	summary.SingleCap = singleCap
	summary.DoubleCap = doubleCap
	summary.DaysInMonth = daysInMonth
	summary.ElapsedDays = elapsedDays
	summary.RemainingDays = remainingDays

	for codeKey, agg := range byCode {
		if agg.ident != nil && !agg.ident.IsActive && agg.orders == 0 {
			continue
		}

		// Build driver breakdown sorted by orders DESC
		drvList := make([]IdentifierDriverShareDTO, 0, len(agg.drivers))
		for _, d := range agg.drivers {
			activeD := len(d.days)
			avg := 0.0
			if activeD > 0 {
				avg = roundWhole(float64(d.orders) / float64(activeD))
			}
			share := 0.0
			if agg.orders > 0 {
				share = roundWhole((float64(d.orders) / float64(agg.orders)) * 100.0)
			}
			drvList = append(drvList, IdentifierDriverShareDTO{
				EmployeeID:    d.id,
				Name:          d.name,
				Phone:         d.phone,
				KeyNumber:     d.keyNumber,
				ImageURL:      d.imageURL,
				Orders:        d.orders,
				Shifts:        d.shifts,
				ActiveDays:    activeD,
				AvgPerDay:     avg,
				SharePct:      share,
				LastShiftDate: d.lastDate,
			})
		}
		// Include any currently linked active drivers who haven't recorded a shift on this identifier yet
		seenEmpIDs := make(map[string]bool, len(drvList))
		for _, d := range drvList {
			if d.EmployeeID != "" {
				seenEmpIDs[d.EmployeeID] = true
			}
		}
		linkedForIdent := linkedDriversByCode[codeKey]
		if len(linkedForIdent) == 0 && agg.ident != nil {
			if nk := strings.ToLower(strings.TrimSpace(agg.ident.Name)); nk != "" {
				linkedForIdent = linkedDriversByCode[nk]
			}
		}
		for _, ld := range linkedForIdent {
			if seenEmpIDs[ld.ID] {
				continue
			}
			seenEmpIDs[ld.ID] = true
			drvList = append(drvList, IdentifierDriverShareDTO{
				EmployeeID: ld.ID,
				Name:       ld.Name,
				Phone:      ld.Phone,
				KeyNumber:  ld.KeyNumber,
				ImageURL:   ld.PersonalImage,
				Orders:     0,
				Shifts:     0,
				ActiveDays: 0,
				AvgPerDay:  0,
				SharePct:   0,
			})
		}

		sort.Slice(drvList, func(i, j int) bool {
			if drvList[i].Orders != drvList[j].Orders {
				return drvList[i].Orders > drvList[j].Orders
			}
			return drvList[i].Name < drvList[j].Name
		})

		remaining := targetVal - agg.orders
		if remaining < 0 {
			remaining = 0
		}
		pct := roundWhole(math.Min(100, (float64(agg.orders)/float64(targetVal))*100.0))
		curAvg := roundWhole(float64(agg.orders) / float64(elapsedDays))
		projected := int(math.Round((float64(agg.orders) / float64(elapsedDays)) * float64(daysInMonth)))

		status, statusLabel, reqPerDay, advice := classifyIdentifierStatus(
			agg.orders, targetVal, daysInMonth, elapsedDays, remainingDays, singleCap, doubleCap, curAvg, projected,
		)
		statusByCode[codeKey] = status
		ordersByCode[codeKey] = agg.orders
		platformByCode[codeKey] = normalizePlatformKey(agg.appName)

		dto := IdentifierMonthlyTargetDTO{
			Code:               agg.code,
			AppName:            agg.appName,
			MonthlyTarget:      targetVal,
			TotalOrders:        agg.orders,
			RemainingOrders:    remaining,
			ProgressPct:        pct,
			TotalShifts:        agg.shifts,
			ActiveDays:         len(agg.days),
			DriversCount:       len(drvList),
			HasMultipleDrivers: len(drvList) >= 2,
			CurrentDailyAvg:    curAvg,
			RequiredDailyAvg:   reqPerDay,
			ProjectedOrders:    projected,
			Status:             status,
			StatusLabel:        statusLabel,
			ActionAdvice:       advice,
			Drivers:            drvList,
		}
		if agg.ident != nil {
			dto.IdentifierID = agg.ident.ID.String()
			dto.Name = agg.ident.Name
			dto.Branch = agg.ident.Branch
			dto.ImageURL = agg.ident.ImageURL
			dto.IsBlocked = !agg.ident.IsActive
		} else {
			dto.IdentifierID = "code:" + agg.code
			dto.Name = agg.code
		}
		if len(drvList) > 0 {
			dto.PrimaryDriverName = drvList[0].Name
			dto.PrimaryDriverImage = drvList[0].ImageURL
		}
		if dto.ImageURL == "" && dto.PrimaryDriverImage != "" {
			dto.ImageURL = dto.PrimaryDriverImage
		}

		summary.TotalIdentifiers++
		summary.TotalOrders += dto.TotalOrders
		if dto.HasMultipleDrivers {
			summary.MultiDriverCount++
		}
		switch status {
		case "ACHIEVED":
			summary.AchievedCount++
		case "ON_TRACK":
			summary.OnTrackCount++
		case "NEEDS_DOUBLE":
			summary.NeedsDoubleCount++
		default:
			summary.AtRiskCount++
		}

		items = append(items, dto)
	}

	// Build smart donor pool for NEEDS_DOUBLE accounts:
	// Priority 1: Drivers on weak/bottom (AT_RISK) accounts who have real shifts (e.g. 6-10 orders/day) -> move them to save mid accounts!
	// Priority 2: Drivers whose own account already ACHIEVED target
	// Priority 3: Free active drivers
	type donorCandidate struct {
		id            string
		name          string
		phone         string
		imageURL      string
		keyNumber     string
		avgPerDay     float64
		monthOrders   int
		accountOrders int
		platform      string
		tier          int // 1=AT_RISK_ACCOUNT (bottom), 2=ACHIEVED_ACCOUNT, 3=FREE_DRIVER
		reason        string
		reasonLabel   string
		currentCode   string
	}

	donors := make([]donorCandidate, 0, len(activeDrivers))
	for _, ad := range activeDrivers {
		mainCode := driverMainCode[ad.ID]
		if mainCode == "" {
			mainCode = strings.ToLower(strings.TrimSpace(ad.ApplicationID))
		}
		acctStatus := statusByCode[mainCode]
		acctOrders := ordersByCode[mainCode]
		acctPlatform := platformByCode[mainCode]

		// Never pull a driver off an ON_TRACK or NEEDS_DOUBLE account!
		if acctStatus == "ON_TRACK" || acctStatus == "NEEDS_DOUBLE" {
			continue
		}

		avg := 0.0
		mOrders := 0
		if dg, ok := driverGlobal[ad.ID]; ok && len(dg.days) > 0 {
			avg = roundWhole(float64(dg.orders) / float64(len(dg.days)))
			mOrders = dg.orders
		}
		// Skip completely inactive 0-order drivers when we have real working drivers in the bottom tier
		tier := 3
		reason := "FREE_DRIVER"
		reasonLabel := "مندوب متاح بدون حساب نشط"
		if acctStatus == "AT_RISK" {
			tier = 1
			reason = "AT_RISK_ACCOUNT"
			reasonLabel = "من أسفل القائمة (حسابه " + strconv.Itoa(acctOrders) + " طلب فقط)"
		} else if acctStatus == "ACHIEVED" {
			tier = 2
			reason = "ACHIEVED_ACCOUNT"
			reasonLabel = "حسابه حقّق الـ " + strconv.Itoa(targetVal) + " بالفعل"
		}
		if avg <= 0 && tier == 3 {
			avg = 8
		}
		if avg <= 0 {
			continue
		}

		donors = append(donors, donorCandidate{
			id:            ad.ID,
			name:          ad.Name,
			phone:         ad.Phone,
			imageURL:      ad.PersonalImage,
			keyNumber:     ad.KeyNumber,
			avgPerDay:     avg,
			monthOrders:   mOrders,
			accountOrders: acctOrders,
			platform:      acctPlatform,
			tier:          tier,
			reason:        reason,
			reasonLabel:   reasonLabel,
			currentCode:   mainCode,
		})
	}

	// Attach up to 3 smartest partner recommendations to active NEEDS_DOUBLE identifiers
	for i := range items {
		if items[i].IsBlocked || items[i].Status != "NEEDS_DOUBLE" {
			continue
		}
		itemPlatform := normalizePlatformKey(items[i].AppName)
		existingDrivers := make(map[string]bool, len(items[i].Drivers))
		primaryAvg := 0.0
		for idx, d := range items[i].Drivers {
			existingDrivers[d.EmployeeID] = true
			if idx == 0 {
				primaryAvg = d.AvgPerDay
			}
		}
		if primaryAvg <= 0 {
			primaryAvg = items[i].CurrentDailyAvg
		}
		gapNeeded := items[i].RequiredDailyAvg - primaryAvg
		if gapNeeded < 1 {
			gapNeeded = 1
		}

		type scoredCandidate struct {
			dto           RecommendedPartnerDTO
			samePlatform  bool
			tier          int
			hasOrders     bool
			accountOrders int
			gapDiff       float64
		}
		scored := make([]scoredCandidate, 0, len(donors))
		for _, dn := range donors {
			if existingDrivers[dn.id] {
				continue
			}
			samePlat := dn.platform == "" || dn.platform == itemPlatform
			combined := roundWhole(primaryAvg + dn.avgPerDay)
			estDays := 0
			if combined > 0 {
				estDays = int(math.Ceil(float64(items[i].RemainingOrders) / combined))
			}
			canReach := remainingDays > 0 && estDays > 0 && estDays <= remainingDays

			recText := dn.reasonLabel + " • متوسطه " +
				strconv.Itoa(int(math.Round(dn.avgPerDay))) + " طلب/يوم"
			if items[i].PrimaryDriverName != "" {
				recText += " + " + items[i].PrimaryDriverName + " (" + strconv.Itoa(int(math.Round(primaryAvg))) + "/يوم) = " +
					strconv.Itoa(int(math.Round(combined))) + " طلب/يوم"
			}
			if canReach {
				recText += " ← يقفّلوا الـ " + strconv.Itoa(targetVal) + " في " + strconv.Itoa(estDays) + " أيام"
			}

			scored = append(scored, scoredCandidate{
				dto: RecommendedPartnerDTO{
					EmployeeID:            dn.id,
					Name:                  dn.name,
					Phone:                 dn.phone,
					KeyNumber:             dn.keyNumber,
					ImageURL:              dn.imageURL,
					AvgPerDay:             dn.avgPerDay,
					MonthOrders:           dn.monthOrders,
					SourceReason:          dn.reason,
					SourceReasonLabel:     dn.reasonLabel,
					CurrentIdentifierCode: dn.currentCode,
					CombinedDailyAvg:      combined,
					EstimatedDaysToTarget: estDays,
					CanReachTarget:        canReach,
					RecommendationText:    recText,
				},
				samePlatform:  samePlat,
				tier:          dn.tier,
				hasOrders:     dn.monthOrders > 0,
				accountOrders: dn.accountOrders,
				gapDiff:       math.Abs(dn.avgPerDay - gapNeeded),
			})
		}

		// Sort: same platform first -> working drivers with orders -> Tier 1 (bottom AT_RISK) first -> canReach target -> best complement to gap (e.g. 8/day for 10/day host) -> lowest account orders
		sort.Slice(scored, func(a, b int) bool {
			if scored[a].samePlatform != scored[b].samePlatform {
				return scored[a].samePlatform
			}
			if scored[a].hasOrders != scored[b].hasOrders {
				return scored[a].hasOrders
			}
			if scored[a].tier != scored[b].tier {
				return scored[a].tier < scored[b].tier
			}
			if scored[a].dto.CanReachTarget != scored[b].dto.CanReachTarget {
				return scored[a].dto.CanReachTarget
			}
			if scored[a].gapDiff != scored[b].gapDiff {
				return scored[a].gapDiff < scored[b].gapDiff
			}
			return scored[a].accountOrders < scored[b].accountOrders
		})

		limit := 3
		if len(scored) < limit {
			limit = len(scored)
		}
		candidates := make([]RecommendedPartnerDTO, 0, limit)
		for k := 0; k < limit; k++ {
			candidates = append(candidates, scored[k].dto)
		}
		items[i].RecommendedPartners = candidates
	}

	// Sort identifiers: active first, blocked always at the bottom; then descending by total orders
	sort.Slice(items, func(i, j int) bool {
		if items[i].IsBlocked != items[j].IsBlocked {
			return !items[i].IsBlocked
		}
		if items[i].TotalOrders != items[j].TotalOrders {
			return items[i].TotalOrders > items[j].TotalOrders
		}
		return items[i].Name < items[j].Name
	})

	return MonthlyTargetResponseDTO{
		Summary:     summary,
		Identifiers: items,
	}
}
