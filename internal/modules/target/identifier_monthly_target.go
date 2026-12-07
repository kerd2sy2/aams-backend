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

type IdentifierMonthlyTargetDTO struct {
	IdentifierID        string                     `json:"identifier_id"`
	Name                string                     `json:"name"`
	Code                string                     `json:"code"`
	AppName             string                     `json:"app_name"`
	Branch              string                     `json:"branch"`
	ImageURL            string                     `json:"image_url,omitempty"`
	IsBlocked           bool                       `json:"is_blocked"`
	MonthlyTarget       int                        `json:"monthly_target"`
	TotalOrders         int                        `json:"total_orders"`
	RemainingOrders     int                        `json:"remaining_orders"`
	ProgressPct         float64                    `json:"progress_pct"`
	TotalShifts         int                        `json:"total_shifts"`
	ActiveDays          int                        `json:"active_days"`
	DriversCount        int                        `json:"drivers_count"`
	HasMultipleDrivers  bool                       `json:"has_multiple_drivers"`
	CurrentDailyAvg     float64                    `json:"current_daily_avg"`
	RequiredDailyAvg    float64                    `json:"required_daily_avg"`
	ProjectedOrders     int                        `json:"projected_orders"`
	Status              string                     `json:"status"` // ACHIEVED | ON_TRACK | NEEDS_DOUBLE | AT_RISK
	StatusLabel         string                     `json:"status_label"`
	ActionAdvice        string                     `json:"action_advice"`
	PrimaryDriverName   string                     `json:"primary_driver_name,omitempty"`
	PrimaryDriverImage  string                     `json:"primary_driver_image,omitempty"`
	Drivers             []IdentifierDriverShareDTO `json:"drivers"`
	RecommendedPartners []RecommendedPartnerDTO    `json:"recommended_partners,omitempty"`
}

type MonthlyTargetSummaryDTO struct {
	Month            string `json:"month"`
	Target           int    `json:"target"`
	WorkingDays      int    `json:"working_days"`
	SingleCap        int    `json:"single_cap"`
	DoubleCap        int    `json:"double_cap"`
	DaysInMonth      int    `json:"days_in_month"`
	ElapsedDays      int    `json:"elapsed_days"`
	RemainingDays    int    `json:"remaining_days"`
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
	OrdersCount   int       `gorm:"column:orders_count"`
	StartTime     time.Time `gorm:"column:start_time"`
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

func round1(v float64) float64 {
	return math.Round(v*10) / 10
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

func classifyIdentifierStatus(totalOrders, target, remainingDays, singleCap, doubleCap int, projected int) (string, string, float64, string) {
	if totalOrders >= target {
		return "ACHIEVED", "حقق التارجت", 0, "الحساب وصل للتارجت — تقدر تحوّل المندوب التاني منه لحساب محتاج دعم"
	}
	remaining := target - totalOrders
	if remainingDays <= 0 {
		return "AT_RISK", "انتهى الشهر دون التارجت", float64(remaining), "انتهى الشهر قبل إقفال التارجت"
	}
	reqPerDay := float64(remaining) / float64(remainingDays)
	if reqPerDay <= float64(singleCap) || projected >= target {
		return "ON_TRACK", "ماشي تمام بمندوب واحد", reqPerDay, "مندوب واحد كفاية على المعدل الحالي وهيحقّق التارجت"
	}
	if reqPerDay <= float64(doubleCap) {
		perDriver := round1(reqPerDay / 2.0)
		return "NEEDS_DOUBLE", "نزّل 2 مناديب دلوقتي", reqPerDay,
			"محتاج " + strconv.FormatFloat(round1(reqPerDay), 'f', 1, 64) + " طلب/يوم — لو نزل 2 مناديب كل واحد يعمل ~" + strconv.FormatFloat(perDriver, 'f', 1, 64) + " طلب هيقفّل الـ " + strconv.Itoa(target)
	}
	return "AT_RISK", "صعب يلحق التارجت", reqPerDay,
		"محتاج " + strconv.FormatFloat(round1(reqPerDay), 'f', 1, 64) + " طلب/يوم — ركّز المناديب على الحسابات البرتقالي الأقرب للـ " + strconv.Itoa(target)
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

		monthStr, startTime, endTime, workingDays, elapsedDays, remainingDays :=
			parseMonthWindowRiyadh(strings.TrimSpace(c.Query("month")), time.Now(), workingDaysParam)
		todayRiyadh := time.Now().In(time.FixedZone("Asia/Riyadh", 3*3600)).Format("2006-01-02")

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

		// 2. Load all work_sessions in the month (scoped by branch when non-global)
		sessQ := db.WithContext(c.Request.Context()).
			Table("work_sessions ws").
			Select("TRIM(COALESCE(ws.employee_id, '')) AS employee_id, COALESCE(e.name, '') AS employee_name, COALESCE(e.phone, '') AS employee_phone, COALESCE(e.personal_image, '') AS employee_image, COALESCE(e.key_number, '') AS key_number, TRIM(COALESCE(ws.application_id, '')) AS application_id, COALESCE(ws.application_type, '') AS application_type, ws.orders_count, ws.start_time").
			Joins("LEFT JOIN employees e ON e.id = ws.employee_id").
			Where("ws.deleted_at IS NULL AND ws.start_time >= ? AND ws.start_time < ?", startTime, endTime)
		if !scope.IsGlobal && scope.BranchID != nil && *scope.BranchID != uuid.Nil {
			sessQ = sessQ.Where("e.branch_id = ?", *scope.BranchID)
		} else if branchName != "" {
			sessQ = sessQ.Joins("LEFT JOIN branches b ON b.id = e.branch_id").
				Where("LOWER(TRIM(b.name)) = LOWER(TRIM(?))", branchName)
		}

		var sessions []monthlySessionRow
		if err := sessQ.Find(&sessions).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر تجميع طلبات الشهر"})
			return
		}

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

		resp := buildMonthlyTargetReport(
			monthStr, targetVal, singleCap, doubleCap,
			workingDays, elapsedDays, remainingDays,
			identifiers, sessions, activeDrivers,
		)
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

	// Map linked active drivers by identifier code/name (including assigned_apps JSON)
	linkedDriverByCode := make(map[string]activeDriverRow, len(activeDrivers))
	for _, ad := range activeDrivers {
		if k := strings.ToLower(strings.TrimSpace(ad.ApplicationID)); k != "" {
			linkedDriverByCode[k] = ad
		}
		rawAssigned := strings.TrimSpace(ad.AssignedApps)
		if strings.HasPrefix(rawAssigned, "{") {
			var parsed map[string]string
			if err := json.Unmarshal([]byte(rawAssigned), &parsed); err == nil {
				for _, val := range parsed {
					if ck := strings.ToLower(strings.TrimSpace(val)); ck != "" {
						linkedDriverByCode[ck] = ad
					}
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

	// Build initial DTO list + map code -> status for smart pairing
	items := make([]IdentifierMonthlyTargetDTO, 0, len(byCode))
	statusByCode := make(map[string]string, len(byCode))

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
				avg = round1(float64(d.orders) / float64(activeD))
			}
			share := 0.0
			if agg.orders > 0 {
				share = round1((float64(d.orders) / float64(agg.orders)) * 100.0)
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
		pct := round1(math.Min(100, (float64(agg.orders)/float64(targetVal))*100.0))
		curAvg := round1(float64(agg.orders) / float64(elapsedDays))
		projected := int(math.Round((float64(agg.orders) / float64(elapsedDays)) * float64(daysInMonth)))

		status, statusLabel, reqPerDay, advice := classifyIdentifierStatus(
			agg.orders, targetVal, remainingDays, singleCap, doubleCap, projected,
		)
		statusByCode[codeKey] = status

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
			RequiredDailyAvg:   round1(reqPerDay),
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
		} else {
			// Fallback to currently linked driver (even if 0 sessions recorded yet)
			if ld, ok := linkedDriverByCode[codeKey]; ok {
				dto.PrimaryDriverName = ld.Name
				dto.PrimaryDriverImage = ld.PersonalImage
			} else if agg.ident != nil {
				if nk := strings.ToLower(strings.TrimSpace(agg.ident.Name)); nk != "" {
					if ld, ok := linkedDriverByCode[nk]; ok {
						dto.PrimaryDriverName = ld.Name
						dto.PrimaryDriverImage = ld.PersonalImage
					}
				}
			}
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

	// Build smart donor pool for NEEDS_DOUBLE accounts
	type donorCandidate struct {
		id          string
		name        string
		phone       string
		imageURL    string
		keyNumber   string
		avgPerDay   float64
		monthOrders int
		tier        int // 1=ACHIEVED_ACCOUNT, 2=FREE_DRIVER, 3=AT_RISK_ACCOUNT
		reason      string
		reasonLabel string
		currentCode string
	}

	donors := make([]donorCandidate, 0, len(activeDrivers))
	for _, ad := range activeDrivers {
		mainCode := driverMainCode[ad.ID]
		if mainCode == "" {
			mainCode = strings.ToLower(strings.TrimSpace(ad.ApplicationID))
		}
		acctStatus := statusByCode[mainCode]

		// Never pull a driver off an ON_TRACK or NEEDS_DOUBLE account!
		if acctStatus == "ON_TRACK" || acctStatus == "NEEDS_DOUBLE" {
			continue
		}

		tier := 2
		reason := "FREE_DRIVER"
		reasonLabel := "مندوب متاح (غير مرتبط بحساب قريب من التارجت)"
		if acctStatus == "ACHIEVED" {
			tier = 1
			reason = "ACHIEVED_ACCOUNT"
			reasonLabel = "حسابه حقّق الـ " + strconv.Itoa(targetVal) + " بالفعل"
		} else if acctStatus == "AT_RISK" {
			tier = 3
			reason = "AT_RISK_ACCOUNT"
			reasonLabel = "حسابه الحالي صعب يلحق التارجت"
		}

		avg := 10.0 // baseline estimate for a free active driver with no shifts yet
		mOrders := 0
		if dg, ok := driverGlobal[ad.ID]; ok && len(dg.days) > 0 {
			avg = round1(float64(dg.orders) / float64(len(dg.days)))
			mOrders = dg.orders
		}
		if avg <= 0 {
			avg = 8.0
		}

		donors = append(donors, donorCandidate{
			id:          ad.ID,
			name:        ad.Name,
			phone:       ad.Phone,
			imageURL:    ad.PersonalImage,
			keyNumber:   ad.KeyNumber,
			avgPerDay:   avg,
			monthOrders: mOrders,
			tier:        tier,
			reason:      reason,
			reasonLabel: reasonLabel,
			currentCode: mainCode,
		})
	}

	// Attach up to 3 smartest partner recommendations to NEEDS_DOUBLE and AT_RISK identifiers
	for i := range items {
		if items[i].Status != "NEEDS_DOUBLE" && items[i].Status != "AT_RISK" {
			continue
		}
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

		candidates := make([]RecommendedPartnerDTO, 0, len(donors))
		for _, dn := range donors {
			if existingDrivers[dn.id] {
				continue
			}
			combined := round1(primaryAvg + dn.avgPerDay)
			estDays := 0
			if combined > 0 {
				estDays = int(math.Ceil(float64(items[i].RemainingOrders) / combined))
			}
			canReach := remainingDays > 0 && estDays > 0 && estDays <= remainingDays

			recText := dn.reasonLabel + " • متوسطه " +
				strconv.FormatFloat(dn.avgPerDay, 'f', 1, 64) + " طلب/يوم"
			if items[i].PrimaryDriverName != "" {
				recText += " • مع " + items[i].PrimaryDriverName + " = " +
					strconv.FormatFloat(combined, 'f', 1, 64) + " طلب/يوم"
			}
			if canReach {
				recText += " ← يقفّلوا التارجت في " + strconv.Itoa(estDays) + " أيام"
			}

			candidates = append(candidates, RecommendedPartnerDTO{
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
			})
		}

		// Sort: drivers with actual shifts this month first, then canReach, then ACHIEVED_ACCOUNT -> FREE_DRIVER -> AT_RISK_ACCOUNT, then highest avgPerDay
		sort.Slice(candidates, func(a, b int) bool {
			aActive := candidates[a].MonthOrders > 0
			bActive := candidates[b].MonthOrders > 0
			if aActive != bActive {
				return aActive
			}
			if candidates[a].CanReachTarget != candidates[b].CanReachTarget {
				return candidates[a].CanReachTarget
			}
			tierRank := func(r string) int {
				switch r {
				case "ACHIEVED_ACCOUNT":
					return 1
				case "FREE_DRIVER":
					return 2
				default:
					return 3
				}
			}
			if tierRank(candidates[a].SourceReason) != tierRank(candidates[b].SourceReason) {
				return tierRank(candidates[a].SourceReason) < tierRank(candidates[b].SourceReason)
			}
			return candidates[a].AvgPerDay > candidates[b].AvgPerDay
		})

		if len(candidates) > 3 {
			candidates = candidates[:3]
		}
		items[i].RecommendedPartners = candidates
	}

	// Sort identifiers by priority: NEEDS_DOUBLE first (closest to target first), then ON_TRACK, then ACHIEVED, then AT_RISK
	statusOrder := map[string]int{
		"NEEDS_DOUBLE": 1,
		"ON_TRACK":     2,
		"ACHIEVED":     3,
		"AT_RISK":      4,
	}
	sort.Slice(items, func(i, j int) bool {
		if statusOrder[items[i].Status] != statusOrder[items[j].Status] {
			return statusOrder[items[i].Status] < statusOrder[items[j].Status]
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
