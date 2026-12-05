package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"delivery-backend/internal/modules/work"

	"github.com/google/uuid"
)

func (h *Handler) toolGetVehicleDetails(ctx context.Context, auth *AuthContext, rawArgs json.RawMessage) (interface{}, error) {
	var args struct {
		Query string `json:"query"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil || strings.TrimSpace(args.Query) == "" {
		return nil, fmt.Errorf("يرجى تحديد رقم لوحة الدباب أو رقم المفتاح أو اسم المندوب (query)")
	}
	qStr := strings.TrimSpace(args.Query)
	like := "%" + qStr + "%"

	type vehRow struct {
		ID                 string     `json:"id"`
		PlateNumber        string     `json:"plate_number"`
		KeyNumber          string     `json:"key_number"`
		VehicleType        string     `json:"vehicle_type"`
		Brand              string     `json:"brand"`
		Status             string     `json:"status"`
		IsActive           bool       `json:"is_active"`
		IsOdometerBroken   bool       `json:"is_odometer_broken"`
		CurrentKM          float64    `json:"current_km"`
		LastOilChangeKM    float64    `json:"last_oil_change_km"`
		LastOilChangeDate  *time.Time `json:"-"`
		LastOilChangeStr   string     `json:"last_oil_change_date"`
		DaysSinceOilChange *int       `json:"days_since_oil_change"`
		KmSinceOilChange   float64    `json:"km_since_oil_change"`
		DriverName         string     `json:"assigned_driver_name"`
		DriverPhone        string     `json:"assigned_driver_phone"`
	}

	q := h.db.WithContext(ctx).Table("vehicles AS v").
		Select(`v.id::text AS id, COALESCE(v.plate_number,'') AS plate_number, COALESCE(v.key_number,'') AS key_number,
			COALESCE(v.vehicle_type,'') AS vehicle_type, COALESCE(v.brand,'') AS brand, COALESCE(v.status,'') AS status,
			COALESCE(v.is_active,true) AS is_active, COALESCE(v.is_odometer_broken,false) AS is_odometer_broken,
			COALESCE(v.current_km,0) AS current_km, COALESCE(v.last_oil_change_km,0) AS last_oil_change_km,
			v.last_oil_change_date,
			COALESCE(e.name,'') AS driver_name, COALESCE(e.phone,'') AS driver_phone`).
		Joins("LEFT JOIN employees e ON e.deleted_at IS NULL AND (v.branch_id IS NULL OR e.branch_id = v.branch_id) AND (e.motorcycle_number = v.plate_number OR (v.key_number != '' AND e.key_number = v.key_number))").
		Where("v.deleted_at IS NULL AND (v.plate_number ILIKE ? OR v.key_number = ? OR e.name ILIKE ?)", like, qStr, like)
	if auth.EffectiveBranch != nil {
		q = q.Where("v.branch_id = ?", *auth.EffectiveBranch)
	}

	var rows []vehRow
	if err := q.Order("v.updated_at DESC").Limit(10).Scan(&rows).Error; err != nil {
		return nil, err
	}

	for i := range rows {
		diff := rows[i].CurrentKM - rows[i].LastOilChangeKM
		if diff < 0 {
			diff = 0
		}
		rows[i].KmSinceOilChange = diff
		if rows[i].LastOilChangeDate != nil {
			rows[i].LastOilChangeStr = rows[i].LastOilChangeDate.In(time.Local).Format("2006-01-02 15:04")
			d := int(math.Floor(time.Since(*rows[i].LastOilChangeDate).Hours() / 24.0))
			if d < 0 {
				d = 0
			}
			rows[i].DaysSinceOilChange = &d
		}
	}

	return map[string]interface{}{
		"query":    qStr,
		"count":    len(rows),
		"vehicles": rows,
	}, nil
}

func (h *Handler) toolUpdateVehicleOdometer(ctx context.Context, auth *AuthContext, rawArgs json.RawMessage) (interface{}, error) {
	var args struct {
		VehicleQuery string  `json:"vehicle_query"`
		NewKM        float64 `json:"new_km"`
		Reason       string  `json:"reason"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("بيانات غير صالحة")
	}
	qStr := strings.TrimSpace(args.VehicleQuery)
	if qStr == "" {
		return nil, fmt.Errorf("يرجى تحديد رقم لوحة الدباب أو رقم المفتاح أو اسم المندوب")
	}
	if args.NewKM < 0 || args.NewKM > 2000000 {
		return nil, fmt.Errorf("قراءة العداد غير منطقية (يجب أن تكون بين 0 و 2,000,000 كم)")
	}
	like := "%" + qStr + "%"

	type candidate struct {
		ID          string  `json:"id"`
		PlateNumber string  `json:"plate_number"`
		KeyNumber   string  `json:"key_number"`
		CurrentKM   float64 `json:"current_km"`
		DriverName  string  `json:"driver_name"`
	}

	q := h.db.WithContext(ctx).Table("vehicles AS v").
		Select("v.id::text AS id, COALESCE(v.plate_number,'') AS plate_number, COALESCE(v.key_number,'') AS key_number, COALESCE(v.current_km,0) AS current_km, COALESCE(e.name,'') AS driver_name").
		Joins("LEFT JOIN employees e ON e.deleted_at IS NULL AND (v.branch_id IS NULL OR e.branch_id = v.branch_id) AND (e.motorcycle_number = v.plate_number OR (v.key_number != '' AND e.key_number = v.key_number))").
		Where("v.deleted_at IS NULL AND (v.plate_number ILIKE ? OR v.key_number = ? OR e.name ILIKE ?)", like, qStr, like)
	if auth.EffectiveBranch != nil {
		q = q.Where("v.branch_id = ?", *auth.EffectiveBranch)
	}

	var matches []candidate
	if err := q.Limit(5).Scan(&matches).Error; err != nil {
		return nil, err
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("لم يتم العثور على دباب مطابق لـ '%s' ضمن نطاق فرعك", qStr)
	}
	if len(matches) > 1 {
		return map[string]interface{}{
			"updated":    false,
			"message":    "يوجد أكثر من دباب مطابق، يرجى تحديد رقم اللوحة بدقة",
			"candidates": matches,
		}, nil
	}

	target := matches[0]
	if err := h.db.WithContext(ctx).Table("vehicles").
		Where("id = ?", target.ID).
		Updates(map[string]interface{}{
			"current_km": args.NewKM,
			"updated_at": time.Now(),
		}).Error; err != nil {
		return nil, fmt.Errorf("تعذر تحديث قراءة العداد: %v", err)
	}

	if h.auditSvc != nil {
		details := fmt.Sprintf("تعديل عداد الدباب [%s] عبر Gemini MCP من %.0f إلى %.0f كم (السبب: %s)", target.PlateNumber, target.CurrentKM, args.NewKM, strings.TrimSpace(args.Reason))
		_ = h.auditSvc.LogAction(ctx, auth.Admin.Name, "MCP_UPDATE_VEHICLE_ODOMETER", details, auth.ClientIP, auth.Admin.BranchID)
	}

	return map[string]interface{}{
		"updated":      true,
		"plate_number": target.PlateNumber,
		"key_number":   target.KeyNumber,
		"driver_name":  target.DriverName,
		"old_km":       target.CurrentKM,
		"new_km":       args.NewKM,
		"updated_by":   auth.Admin.Name,
	}, nil
}

func (h *Handler) toolStartWorkSession(ctx context.Context, auth *AuthContext, rawArgs json.RawMessage) (interface{}, error) {
	if h.workSvc == nil {
		return nil, fmt.Errorf("خدمة بدء الوردية غير مفعّلة")
	}

	var args struct {
		EmployeeQuery    string   `json:"employee_query"`
		StartKM          *float64 `json:"start_km"`
		MotorcycleNumber string   `json:"motorcycle_number"`
		Notes            string   `json:"notes"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("بيانات غير صالحة")
	}
	qStr := strings.TrimSpace(args.EmployeeQuery)
	if qStr == "" {
		return nil, fmt.Errorf("يرجى تحديد اسم المندوب أو رقم المفتاح أو الجوال")
	}
	like := "%" + qStr + "%"

	type empMatch struct {
		ID               string `json:"id"`
		Name             string `json:"name"`
		KeyNumber        string `json:"key_number"`
		Phone            string `json:"phone"`
		MotorcycleNumber string `json:"motorcycle_number"`
		VehicleType      string `json:"vehicle_type"`
		IsWorking        bool   `json:"is_working"`
	}

	q := h.db.WithContext(ctx).Table("employees").
		Select("id::text AS id, name, COALESCE(key_number,'') AS key_number, COALESCE(phone,'') AS phone, COALESCE(motorcycle_number,'') AS motorcycle_number, COALESCE(vehicle_type,'') AS vehicle_type, COALESCE(is_working,false) AS is_working").
		Where("deleted_at IS NULL AND (name ILIKE ? OR key_number = ? OR phone = ?)", like, qStr, qStr)
	if auth.EffectiveBranch != nil {
		q = q.Where("branch_id = ?", *auth.EffectiveBranch)
	}

	var matches []empMatch
	if err := q.Order("name ASC").Limit(5).Scan(&matches).Error; err != nil {
		return nil, err
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("لم يتم العثور على مندوب مطابق لـ '%s' ضمن نطاق فرعك", qStr)
	}
	if len(matches) > 1 {
		return map[string]interface{}{
			"started":    false,
			"message":    "يوجد أكثر من مندوب مطابق، يرجى تحديد الاسم الكامل أو رقم المفتاح",
			"candidates": matches,
		}, nil
	}

	emp := matches[0]
	bikePlate := strings.TrimSpace(args.MotorcycleNumber)
	if bikePlate == "" {
		bikePlate = strings.TrimSpace(emp.MotorcycleNumber)
	}

	// Verify vehicle belongs to caller's branch (if it already exists) and default start_km safely
	if bikePlate != "" && auth.EffectiveBranch != nil {
		var vehBranch struct {
			BranchID *uuid.UUID `gorm:"column:branch_id"`
		}
		if err := h.db.WithContext(ctx).Table("vehicles").
			Select("branch_id").
			Where("deleted_at IS NULL AND plate_number = ?", bikePlate).
			Limit(1).First(&vehBranch).Error; err == nil {
			if vehBranch.BranchID == nil || *vehBranch.BranchID != *auth.EffectiveBranch {
				return nil, fmt.Errorf("غير مصرح: الدباب '%s' تابع لفرع آخر", bikePlate)
			}
		}
	}

	// Default start_km to the vehicle's current_km if not explicitly provided
	startKM := 0.0
	if args.StartKM != nil && *args.StartKM >= 0 {
		startKM = *args.StartKM
	} else if bikePlate != "" {
		var curKM float64
		vq := h.db.WithContext(ctx).Table("vehicles").
			Select("COALESCE(current_km, 0)").
			Where("deleted_at IS NULL AND plate_number = ?", bikePlate)
		if auth.EffectiveBranch != nil {
			vq = vq.Where("branch_id = ?", *auth.EffectiveBranch)
		}
		_ = vq.Limit(1).Scan(&curKM).Error
		startKM = curKM
	}

	notes := strings.TrimSpace(args.Notes)
	if notes == "" {
		notes = fmt.Sprintf("تم بدء الوردية عبر Gemini MCP بواسطة %s", auth.Admin.Name)
	}

	sess, err := h.workSvc.StartWork(ctx, work.StartWorkRequest{
		EmployeeID:       emp.ID,
		StartKM:          startKM,
		MotorcycleNumber: bikePlate,
		VehicleType:      emp.VehicleType,
		Notes:            notes,
	})
	if err != nil {
		return nil, err
	}

	if h.auditSvc != nil {
		details := fmt.Sprintf("بدء وردية عمل عبر Gemini MCP للمندوب [%s] (دباب: %s، عداد البداية: %.0f كم)", emp.Name, bikePlate, startKM)
		_ = h.auditSvc.LogAction(ctx, auth.Admin.Name, "MCP_START_WORK_SESSION", details, auth.ClientIP, auth.Admin.BranchID)
	}

	return map[string]interface{}{
		"started":           true,
		"session_id":        sess.ID.String(),
		"employee_name":     emp.Name,
		"key_number":        emp.KeyNumber,
		"motorcycle_number": bikePlate,
		"start_km":          sess.StartKM,
		"start_time_riyadh": sess.StartTime.In(time.Local).Format("2006-01-02 15:04"),
		"started_by":        auth.Admin.Name,
	}, nil
}
