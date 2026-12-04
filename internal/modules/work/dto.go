package work

import (
	"fmt"
	"strings"
	"time"
)

type FlexibleTime time.Time

func (ft *FlexibleTime) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), "\"")
	if s == "" || s == "null" {
		return nil
	}
	formats := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05Z07:00",
		"2006-01-02T15:04:05",
		"2006-01-02T15:04",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02",
	}
	for _, layout := range formats {
		if t, err := time.Parse(layout, s); err == nil {
			*ft = FlexibleTime(t)
			return nil
		}
	}
	return fmt.Errorf("cannot parse time: %s", s)
}

func (ft *FlexibleTime) Time() *time.Time {
	if ft == nil {
		return nil
	}
	t := time.Time(*ft)
	return &t
}

type StartWorkRequest struct {
	EmployeeID       string  `json:"employee_id" binding:"required,uuid"`
	StartKM          float64 `json:"start_km" binding:"gte=0"`
	StartKMImage     string  `json:"start_km_image"`
	StartPlateImage  string  `json:"start_plate_image"`
	ApplicationID    string  `json:"application_id"`
	ApplicationType  string  `json:"application_type"`
	VehicleType      string  `json:"vehicle_type"`
	MotorcycleNumber string  `json:"motorcycle_number"`
	Notes            string  `json:"notes"`
}

type AppOrderItem struct {
	AppType     string `json:"app_type"`
	AppID       string `json:"app_id,omitempty"`
	OrdersCount int    `json:"orders_count"`
}

type EndWorkRequest struct {
	EmployeeID      string         `json:"employee_id" binding:"required,uuid"`
	EndKM           float64        `json:"end_km" binding:"gte=0"`
	EndKMImage      string         `json:"end_km_image"`
	OrdersCount     int            `json:"orders_count"`
	AppOrders       []AppOrderItem `json:"app_orders,omitempty"`
	FuelCost        float64        `json:"fuel_cost"`
	ApplicationID   string         `json:"application_id"`
	ApplicationType string         `json:"application_type"`
	Notes           string         `json:"notes"`
	IsReviewed      *bool          `json:"is_reviewed"`
	ReviewNotes     string         `json:"review_notes"`
	RecordForDate   string         `json:"record_for_date,omitempty"`
}

type ReviewWorkSessionRequest struct {
	IsReviewed     bool           `json:"is_reviewed"`
	ReviewNotes    string         `json:"review_notes"`
	OrdersCount    *int           `json:"orders_count,omitempty"`
	AppOrders      []AppOrderItem `json:"app_orders,omitempty"`
	EndKM          *float64       `json:"end_km,omitempty"`
	StartKM        *float64       `json:"start_km,omitempty"`
	FuelCost       *float64       `json:"fuel_cost,omitempty"`
	ReviewVideoURL *string        `json:"review_video_url,omitempty"`
	StartTime        *FlexibleTime  `json:"start_time,omitempty"`
	EndTime          *FlexibleTime  `json:"end_time,omitempty"`
	ApplicationID    *string        `json:"application_id,omitempty"`
	MotorcycleNumber *string        `json:"motorcycle_number,omitempty"`
	VehicleType      *string        `json:"vehicle_type,omitempty"`
}

type UpdateWorkSessionRequest struct {
	EmployeeID       string         `json:"employee_id"`
	StartKM          float64        `json:"start_km"`
	StartKMImage     string         `json:"start_km_image"`
	StartPlateImage  string         `json:"start_plate_image"`
	EndKM            float64        `json:"end_km"`
	EndKMImage       string         `json:"end_km_image"`
	OrdersCount      int            `json:"orders_count"`
	AppOrders        []AppOrderItem `json:"app_orders,omitempty"`
	FuelCost         float64        `json:"fuel_cost"`
	StartTime        *FlexibleTime  `json:"start_time"`
	EndTime          *FlexibleTime  `json:"end_time"`
	ApplicationType  string         `json:"application_type"`
	MotorcycleNumber string         `json:"motorcycle_number"`
	VehicleType      string         `json:"vehicle_type"`
	Notes            string         `json:"notes"`
}

type OilChangeCheckResponse struct {
	NeedsOilChange          bool    `json:"needs_oil_change"`
	CurrentDistance         float64 `json:"current_distance"`
	LastOilChangeDistance   float64 `json:"last_oil_change_distance"`
	DistanceSinceOil        float64 `json:"distance_since_oil"`
	RemainingDistance       float64 `json:"remaining_distance"`
	Percentage              float64 `json:"percentage"`
	Interval                float64 `json:"interval"`
	VehicleType             string  `json:"vehicle_type"`
	HasActiveMaintenanceReq bool    `json:"has_active_maintenance_request"`
	LastOilChangeDate       string  `json:"last_oil_change_date"`
	IsOdometerBroken        bool    `json:"is_odometer_broken"`
	RemainingDays           int     `json:"remaining_days"`
	OilStatusMessage        string  `json:"oil_status_message"`
}

type LastKMResponse struct {
	LastKM            float64 `json:"last_km"`
	VehicleBrand      string  `json:"vehicle_brand,omitempty"`
	LastEndKM         float64 `json:"last_end_km"`
	LastStartKM       float64 `json:"last_start_km"`
	VehicleLastKM     float64 `json:"vehicle_last_km"`
	IsDifferentBike   bool    `json:"is_different_bike"`
	MotorcycleNumber  string  `json:"motorcycle_number"`
	HasGap            bool    `json:"has_gap"`
	GapKM             float64 `json:"gap_km"`
	IsOdometerBroken  bool    `json:"is_odometer_broken"`
	RegistrationImage string  `json:"registration_image"`
	NeedsOilChange    bool    `json:"needs_oil_change"`
	RemainingOilKM    float64 `json:"remaining_oil_km"`
	DistanceSinceOil  float64 `json:"distance_since_oil"`
	RemainingDays     int     `json:"remaining_days"`
	OilStatusMessage  string  `json:"oil_status_message"`
}

type SupervisorStartShiftRequest struct {
	EmployeeID       string  `json:"employee_id"` // Optional: if provided, overrides delegate shift; if omitted, starts supervisor's own shift
	StartKM          float64 `json:"start_km" binding:"gte=0"`
	StartKMImage     string  `json:"start_km_image"`
	StartPlateImage  string  `json:"start_plate_image"`
	ApplicationID    string  `json:"application_id"`
	ApplicationType  string  `json:"application_type"`
	VehicleType      string  `json:"vehicle_type"`
	MotorcycleNumber string  `json:"motorcycle_number"`
	OverrideReason   string  `json:"override_reason"` // e.g. "جهاز المندوب معطل"
	Notes            string  `json:"notes"`
}

type SupervisorEndShiftRequest struct {
	EmployeeID      string  `json:"employee_id"` // Optional: if provided, overrides delegate shift; if omitted, ends supervisor's own shift
	EndKM           float64 `json:"end_km" binding:"gte=0"`
	EndKMImage      string  `json:"end_km_image"`
	OrdersCount     int     `json:"orders_count" binding:"gte=0"`
	FuelCost        float64 `json:"fuel_cost" binding:"gte=0"`
	ApplicationID   string  `json:"application_id"`
	ApplicationType string  `json:"application_type"`
	OverrideReason  string  `json:"override_reason"`
	ReviewNotes     string  `json:"review_notes"`
	Notes           string  `json:"notes"`
}

type ManualDailyEntryItem struct {
	Date            string  `json:"date" binding:"required"` // YYYY-MM-DD
	OrdersCount     int     `json:"orders_count" binding:"gte=0"`
	Distance        float64 `json:"distance" binding:"gte=0"`
	FuelCost        float64 `json:"fuel_cost" binding:"gte=0"`
	StartKM         float64 `json:"start_km" binding:"gte=0"`
	EndKM           float64 `json:"end_km" binding:"gte=0"`
	ApplicationID   string  `json:"application_id"`
	ApplicationType string  `json:"application_type"`
	Notes           string  `json:"notes"`
}

type ManualWorkEntryRequest struct {
	EmployeeID string                 `json:"employee_id" binding:"required,uuid"`
	Entries    []ManualDailyEntryItem `json:"entries" binding:"required,min=1,dive"`
}



