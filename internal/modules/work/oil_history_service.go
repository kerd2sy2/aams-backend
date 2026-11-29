package work

import (
	"context"
	"errors"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

type OilHistorySummary struct {
	PlateNumber           string  `json:"plate_number"`
	VehicleType           string  `json:"vehicle_type"`
	CurrentKM             float64 `json:"current_km"`
	LastOilChangeKM       float64 `json:"last_oil_change_km"`
	LastOilChangeDate     string  `json:"last_oil_change_date"`
	DistanceSinceOil      float64 `json:"distance_since_oil"`
	RemainingDistance     float64 `json:"remaining_distance"`
	Interval              float64 `json:"interval"`
	Percentage            float64 `json:"percentage"`
	NeedsOilChange        bool    `json:"needs_oil_change"`
	IsOdometerBroken      bool    `json:"is_odometer_broken"`
	RemainingDays         int     `json:"remaining_days"`
	TotalOilChanges       int     `json:"total_oil_changes"`
	TotalShiftsRecorded   int     `json:"total_shifts_recorded"`
	TotalDistanceRecorded float64 `json:"total_distance_recorded"`
}

type OilHistoryEvent struct {
	ID            string  `json:"id"`
	Type          string  `json:"type"` // "oil_change" | "shift"
	Timestamp     string  `json:"timestamp"`
	EndTime       string  `json:"end_time,omitempty"`
	OdometerKM    float64 `json:"odometer_km,omitempty"`
	StartKM       float64 `json:"start_km,omitempty"`
	EndKM         float64 `json:"end_km,omitempty"`
	Distance      float64 `json:"distance,omitempty"`
	CycleKM       float64 `json:"cycle_km,omitempty"`
	OilName       string  `json:"oil_name,omitempty"`
	OilUnit       string  `json:"oil_unit,omitempty"`
	Quantity      int     `json:"quantity,omitempty"`
	ActorName     string  `json:"actor_name,omitempty"`
	DriverName    string  `json:"driver_name,omitempty"`
	IsOtherDriver bool    `json:"is_other_driver,omitempty"`
	OrdersCount   int     `json:"orders_count,omitempty"`
	FuelCost      float64 `json:"fuel_cost,omitempty"`
	Status        string  `json:"status,omitempty"`
	IsReviewed    bool    `json:"is_reviewed,omitempty"`
	Notes         string  `json:"notes,omitempty"`
}

type OilHistoryResponse struct {
	Summary OilHistorySummary `json:"summary"`
	Events  []OilHistoryEvent `json:"events"`
}

type rawOilTxRow struct {
	ID         uuid.UUID  `gorm:"column:id"`
	CreatedAt  time.Time  `gorm:"column:created_at"`
	Quantity   int        `gorm:"column:quantity"`
	Notes      string     `gorm:"column:notes"`
	ItemName   string     `gorm:"column:item_name"`
	ItemUnit   string     `gorm:"column:item_unit"`
	EmployeeID *uuid.UUID `gorm:"column:employee_id"`
	DriverName string     `gorm:"column:driver_name"`
}

type rawShiftRow struct {
	ID          uuid.UUID  `gorm:"column:id"`
	EmployeeID  *uuid.UUID `gorm:"column:employee_id"`
	DriverName  string     `gorm:"column:driver_name"`
	StartTime   time.Time  `gorm:"column:start_time"`
	EndTime     *time.Time `gorm:"column:end_time"`
	StartKM     float64    `gorm:"column:start_km"`
	EndKM       float64    `gorm:"column:end_km"`
	Distance    float64    `gorm:"column:distance"`
	OrdersCount int        `gorm:"column:orders_count"`
	FuelCost    float64    `gorm:"column:fuel_cost"`
	Status      string     `gorm:"column:status"`
	IsReviewed  bool       `gorm:"column:is_reviewed"`
	Notes       string     `gorm:"column:notes"`
}

var (
	reOdometerKM = regexp.MustCompile(`(?:عداد|كم)\s*[:：]?\s*([0-9]+(?:\.[0-9]+)?)`)
	reActorBy    = regexp.MustCompile(`بواسطة\s+(?:المشرف\s+)?([^\-\n]+)`)
)

func parseOdometerFromNotes(notes string) float64 {
	m := reOdometerKM.FindStringSubmatch(notes)
	if len(m) >= 2 {
		if val, err := strconv.ParseFloat(m[1], 64); err == nil {
			return val
		}
	}
	return 0
}

func parseActorFromNotes(notes string) string {
	m := reActorBy.FindStringSubmatch(notes)
	if len(m) >= 2 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

func (v *gormVehicleAdapter) GetOilHistoryRaw(ctx context.Context, plateNumber string) ([]rawOilTxRow, []rawShiftRow, error) {
	clean := strings.TrimSpace(plateNumber)
	digits := extractPlateDigits(clean)
	if clean == "" && digits == "" {
		return nil, nil, nil
	}

	var oilRows []rawOilTxRow
	oilQ := v.db.WithContext(ctx).
		Table("inventory_transactions t").
		Select("t.id, t.created_at, t.quantity, t.notes, i.name AS item_name, i.unit AS item_unit, t.employee_id, COALESCE(e.name, '') AS driver_name").
		Joins("JOIN inventory_items i ON i.id = t.item_id").
		Joins("LEFT JOIN employees e ON e.id = t.employee_id").
		Where("i.type = ? AND t.type = ?", "oil", "out")

	if len(digits) >= 3 {
		oilQ = oilQ.Where("(t.notes ILIKE ? OR t.notes ILIKE ?)", "%"+clean+"%", "%"+digits+"%")
	} else {
		oilQ = oilQ.Where("t.notes ILIKE ?", "%"+clean+"%")
	}
	_ = oilQ.Order("t.created_at DESC").Limit(60).Scan(&oilRows).Error

	var shiftRows []rawShiftRow
	shiftQ := v.db.WithContext(ctx).
		Table("work_sessions ws").
		Select("ws.id, ws.employee_id, COALESCE(e.name, '') AS driver_name, ws.start_time, ws.end_time, ws.start_km, ws.end_km, ws.distance, ws.orders_count, ws.fuel_cost, ws.status, ws.is_reviewed, ws.notes").
		Joins("LEFT JOIN employees e ON e.id = ws.employee_id").
		Where("ws.deleted_at IS NULL")

	if len(digits) >= 3 {
		shiftQ = shiftQ.Where("(TRIM(ws.motorcycle_number) = ? OR ws.motorcycle_number ILIKE ? OR ws.motorcycle_number ILIKE ?)", clean, "%"+clean+"%", "%"+digits+"%")
	} else {
		shiftQ = shiftQ.Where("(TRIM(ws.motorcycle_number) = ? OR ws.motorcycle_number ILIKE ?)", clean, "%"+clean+"%")
	}
	_ = shiftQ.Order("ws.start_time DESC").Limit(120).Scan(&shiftRows).Error

	return oilRows, shiftRows, nil
}

func (s *workService) GetOilChangeHistory(ctx context.Context, empID uuid.UUID, motorcycleNumber string) (*OilHistoryResponse, error) {
	bike := strings.TrimSpace(motorcycleNumber)
	var emp *EmployeeData
	if empID != uuid.Nil {
		emp, _ = s.empProvider.GetEmployee(ctx, empID)
		if bike == "" && emp != nil {
			bike = strings.TrimSpace(emp.MotorcycleNumber)
		}
	}
	if bike == "" {
		return nil, errors.New("لا توجد مركبة مسجلة")
	}

	check, _ := s.CheckOilChange(ctx, empID, bike)
	var vehicleInfo *VehicleData
	if s.vehicleProvider != nil {
		vehicleInfo, _ = s.vehicleProvider.GetVehicleInfo(ctx, bike)
	}

	resolvedPlate := bike
	if vehicleInfo != nil && vehicleInfo.PlateNumber != "" {
		resolvedPlate = vehicleInfo.PlateNumber
	}

	var oilRows []rawOilTxRow
	var shiftRows []rawShiftRow
	if s.vehicleProvider != nil {
		oilRows, shiftRows, _ = s.vehicleProvider.GetOilHistoryRaw(ctx, resolvedPlate)
	}

	type timedEvent struct {
		ts    time.Time
		event OilHistoryEvent
	}
	var all []timedEvent

	// Build oil change events
	var oilEvents []timedEvent
	for _, r := range oilRows {
		km := parseOdometerFromNotes(r.Notes)
		actor := parseActorFromNotes(r.Notes)
		oilEvents = append(oilEvents, timedEvent{
			ts: r.CreatedAt,
			event: OilHistoryEvent{
				ID:         "oil-" + r.ID.String(),
				Type:       "oil_change",
				Timestamp:  r.CreatedAt.Format(time.RFC3339),
				OdometerKM: km,
				OilName:    r.ItemName,
				OilUnit:    r.ItemUnit,
				Quantity:   r.Quantity,
				ActorName:  actor,
				DriverName: r.DriverName,
				Notes:      r.Notes,
			},
		})
	}

	// Ensure vehicle.LastOilChangeDate is represented even if recorded manually without inventory tx
	if vehicleInfo != nil && vehicleInfo.LastOilChangeDate != nil {
		lastDate := *vehicleInfo.LastOilChangeDate
		alreadyListed := false
		for i := range oilEvents {
			if math.Abs(oilEvents[i].ts.Sub(lastDate).Minutes()) <= 15 {
				alreadyListed = true
				if oilEvents[i].event.OdometerKM <= 0 && vehicleInfo.LastOilChangeKM > 0 {
					oilEvents[i].event.OdometerKM = vehicleInfo.LastOilChangeKM
				}
				break
			}
		}
		if !alreadyListed {
			oilEvents = append(oilEvents, timedEvent{
				ts: lastDate,
				event: OilHistoryEvent{
					ID:         "oil-last-" + vehicleInfo.ID.String(),
					Type:       "oil_change",
					Timestamp:  lastDate.Format(time.RFC3339),
					OdometerKM: vehicleInfo.LastOilChangeKM,
					OilName:    "غيار زيت",
					Quantity:   1,
					Notes:      "آخر غيار زيت مسجل للمركبة",
				},
			})
		}
	}

	// Sort oil events ascending briefly to compute km driven between consecutive oil changes
	sort.Slice(oilEvents, func(i, j int) bool {
		return oilEvents[i].ts.Before(oilEvents[j].ts)
	})
	for i := 1; i < len(oilEvents); i++ {
		prev := oilEvents[i-1].event.OdometerKM
		curr := oilEvents[i].event.OdometerKM
		if curr > prev && prev > 0 {
			oilEvents[i].event.CycleKM = math.Round(curr - prev)
		}
	}
	all = append(all, oilEvents...)

	// Build shift events
	totalShiftDist := 0.0
	for _, r := range shiftRows {
		dist := r.Distance
		if dist <= 0 && r.EndKM > r.StartKM {
			dist = r.EndKM - r.StartKM
		}
		if dist > 0 {
			totalShiftDist += dist
		}
		ts := r.StartTime
		endStr := ""
		if r.EndTime != nil {
			endStr = r.EndTime.Format(time.RFC3339)
			ts = *r.EndTime
		}
		isOther := empID != uuid.Nil && r.EmployeeID != nil && *r.EmployeeID != empID
		all = append(all, timedEvent{
			ts: ts,
			event: OilHistoryEvent{
				ID:            "shift-" + r.ID.String(),
				Type:          "shift",
				Timestamp:     r.StartTime.Format(time.RFC3339),
				EndTime:       endStr,
				StartKM:       r.StartKM,
				EndKM:         r.EndKM,
				Distance:      math.Round(dist),
				OrdersCount:   r.OrdersCount,
				FuelCost:      r.FuelCost,
				Status:        r.Status,
				IsReviewed:    r.IsReviewed,
				DriverName:    r.DriverName,
				IsOtherDriver: isOther,
				Notes:         r.Notes,
			},
		})
	}

	// Sort strictly DESCENDING (newest first)
	sort.SliceStable(all, func(i, j int) bool {
		return all[i].ts.After(all[j].ts)
	})

	events := make([]OilHistoryEvent, 0, len(all))
	for _, item := range all {
		events = append(events, item.event)
	}

	summary := OilHistorySummary{
		PlateNumber:           resolvedPlate,
		TotalOilChanges:       len(oilEvents),
		TotalShiftsRecorded:   len(shiftRows),
		TotalDistanceRecorded: math.Round(totalShiftDist),
	}
	if check != nil {
		summary.VehicleType = check.VehicleType
		summary.CurrentKM = check.CurrentDistance
		summary.LastOilChangeKM = check.LastOilChangeDistance
		summary.LastOilChangeDate = check.LastOilChangeDate
		summary.DistanceSinceOil = check.DistanceSinceOil
		summary.RemainingDistance = check.RemainingDistance
		summary.Interval = check.Interval
		summary.Percentage = check.Percentage
		summary.NeedsOilChange = check.NeedsOilChange
		summary.IsOdometerBroken = check.IsOdometerBroken
		summary.RemainingDays = check.RemainingDays
	}

	return &OilHistoryResponse{
		Summary: summary,
		Events:  events,
	}, nil
}
