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

func writeAnnotations(title string, idempotent bool) *ToolAnnotations {
	return &ToolAnnotations{
		Title:           title,
		ReadOnlyHint:    false,
		DestructiveHint: false,
		IdempotentHint:  idempotent,
		OpenWorldHint:   false,
	}
}

func (h *Handler) buildOperationsTools() []ToolSpec {
	return []ToolSpec{
		{
			ActionType:          "read",
			RequiredPermissions: []string{"vehicles.view", "maintenance.view", "work.view"},
			Definition: ToolDefinition{
				Name:        "get_vehicle_details",
				Description: "الاستعلام عن دباب محدد (برقم اللوحة أو رقم المفتاح أو اسم المندوب): يرجع قراءة العداد الحالية، تاريخ وعداد آخر تغيير زيت، المسافة والأيام منذ آخر تغيير زيت، حالة الدباب، واسم ورقم جوال المندوب.",
				InputSchema: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"query": map[string]interface{}{
							"type":        "string",
							"description": "رقم لوحة الدباب (مثلاً 5449) أو رقم المفتاح أو اسم المندوب",
						},
					},
					"required": []string{"query"},
				},
				Annotations: readOnlyAnnotations("تفاصيل الدباب والعداد وتغيير الزيت"),
			},
			Handler: h.toolGetVehicleDetails,
		},
		{
			ActionType:          "write",
			RequiredPermissions: []string{"vehicles.edit", "vehicles.manage", "maintenance.manage"},
			Definition: ToolDefinition{
				Name:        "update_vehicle_odometer",
				Description: "تعديل قراءة عداد الكيلومترات (current_km) لدباب محدد. يتطلب صلاحية تعديل المركبات (vehicles.edit) ويُسجل في سجل التدقيق.",
				InputSchema: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"vehicle_query": map[string]interface{}{
							"type":        "string",
							"description": "رقم لوحة الدباب أو رقم المفتاح أو اسم المندوب المخصص له الدباب",
						},
						"new_km": map[string]interface{}{
							"type":        "number",
							"description": "قراءة العداد الجديدة بالكيلومتر (رقم موجب)",
						},
						"reason": map[string]interface{}{
							"type":        "string",
							"description": "سبب التعديل (اختياري)",
						},
					},
					"required": []string{"vehicle_query", "new_km"},
				},
				Annotations: writeAnnotations("تعديل عداد الدباب", true),
			},
			Handler: h.toolUpdateVehicleOdometer,
		},
		{
			ActionType:          "write",
			RequiredPermissions: []string{"work.start"},
			Definition: ToolDefinition{
				Name:        "start_work_session",
				Description: "بدء وردية عمل جديدة لمندوب محدد (بالاسم أو رقم المفتاح أو الجوال). يطبق جميع شروط النظام (منع تكرار الوردية وفحص استحقاق تغيير الزيت) ويتطلب صلاحية work.start.",
				InputSchema: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"employee_query": map[string]interface{}{
							"type":        "string",
							"description": "اسم المندوب أو رقم المفتاح أو رقم الجوال",
						},
						"start_km": map[string]interface{}{
							"type":        "number",
							"description": "قراءة عداد البداية (اختياري — إذا لم يُذكر يُستخدم العداد الحالي المسجل للدباب تلقائياً)",
						},
						"motorcycle_number": map[string]interface{}{
							"type":        "string",
							"description": "رقم لوحة الدباب (اختياري — يُستخدم دباب المندوب المسجل افتراضياً)",
						},
						"notes": map[string]interface{}{
							"type":        "string",
							"description": "ملاحظات اختيارية للوردية",
						},
					},
					"required": []string{"employee_query"},
				},
				Annotations: writeAnnotations("بدء وردية عمل لمندوب", false),
			},
			Handler: h.toolStartWorkSession,
		},
		{
			ActionType:          "write",
			RequiredPermissions: []string{"work.end"},
			Definition: ToolDefinition{
				Name:        "end_work_session",
				Description: "إنهاء وردية العمل النشطة حالياً لمندوب محدد مع تسجيل قراءة عداد النهاية، عدد الطلبات، وتكلفة البنزين. يعتمد الوردية ويحدث عداد الدباب ويطبق جميع شروط النظام ويتطلب صلاحية work.end.",
				InputSchema: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"employee_query": map[string]interface{}{
							"type":        "string",
							"description": "اسم المندوب أو رقم المفتاح أو الجوال",
						},
						"end_km": map[string]interface{}{
							"type":        "number",
							"description": "قراءة عداد النهاية بالكيلومتر (يجب أن تكون >= عداد البداية)",
						},
						"orders_count": map[string]interface{}{
							"type":        "integer",
							"description": "عدد الطلبات المنجزة في الوردية (الافتراضي 0)",
						},
						"fuel_cost": map[string]interface{}{
							"type":        "number",
							"description": "تكلفة البنزين بالريال (الافتراضي 0)",
						},
						"notes": map[string]interface{}{
							"type":        "string",
							"description": "ملاحظات اختيارية لإنهاء الوردية",
						},
					},
					"required": []string{"employee_query", "end_km"},
				},
				Annotations: writeAnnotations("إنهاء وردية عمل نشطة لمندوب", false),
			},
			Handler: h.toolEndWorkSession,
		},
		{
			ActionType:          "write",
			RequiredPermissions: []string{"employees.edit", "documents.manage"},
			Definition: ToolDefinition{
				Name:        "update_employee_info",
				Description: "تعديل بيانات موظف أو مندوب محدد (مثل تاريخ انتهاء رخصة القيادة، تاريخ انتهاء الإقامة، تاريخ الميلاد، رقم الجوال، رقم المفتاح، رقم الدباب، الجنسية، أو الوردية). يتطلب صلاحية employees.edit ويُسجل في سجل التدقيق.",
				InputSchema: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"employee_query": map[string]interface{}{
							"type":        "string",
							"description": "اسم الموظف أو رقم المفتاح أو رقم الجوال",
						},
						"license_expiration_date": map[string]interface{}{
							"type":        "string",
							"description": "تاريخ انتهاء رخصة القيادة بصيغة YYYY-MM-DD (اختياري)",
						},
						"iqama_expiration_date": map[string]interface{}{
							"type":        "string",
							"description": "تاريخ انتهاء الإقامة بصيغة YYYY-MM-DD (اختياري)",
						},
						"date_of_birth": map[string]interface{}{
							"type":        "string",
							"description": "تاريخ الميلاد بصيغة YYYY-MM-DD (اختياري)",
						},
						"phone": map[string]interface{}{
							"type":        "string",
							"description": "رقم الجوال الجديد (اختياري)",
						},
						"key_number": map[string]interface{}{
							"type":        "string",
							"description": "رقم المفتاح الجديد (اختياري)",
						},
						"motorcycle_number": map[string]interface{}{
							"type":        "string",
							"description": "رقم لوحة الدباب المخصص (اختياري)",
						},
						"nationality": map[string]interface{}{
							"type":        "string",
							"description": "الجنسية (اختياري)",
						},
						"shift": map[string]interface{}{
							"type":        "string",
							"description": "الوردية (اختياري)",
						},
					},
					"required": []string{"employee_query"},
				},
				Annotations: writeAnnotations("تعديل بيانات وتواريخ الموظف", true),
			},
			Handler: h.toolUpdateEmployeeInfo,
		},
		{
			ActionType:          "write",
			RequiredPermissions: []string{"work.end", "work.edit", "work.manual_entry"},
			Definition: ToolDefinition{
				Name:        "save_manual_work_entries",
				Description: "إدخال أو تعديل يوميات العمل اليدوية لمندوب (الطلبات، البنزين، الكيلومترات) ليوم واحد أو عدة أيام متتالية — مطابقة تماماً لصفحة الإدخال اليدوي (/dashboard/work/manual-entry). تُرجع تلقائياً تاريخ اليوم التالي المقترح (next_suggested_date) لتسهيل الإملاء المتتالي يوم 20 ثم 21 ثم 22.",
				InputSchema: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"employee_query": map[string]interface{}{
							"type":        "string",
							"description": "اسم المندوب أو رقم المفتاح أو الجوال",
						},
						"entries": map[string]interface{}{
							"type":        "array",
							"description": "قائمة الأيام المراد حفظها (يوم واحد أو عدة أيام متتالية)",
							"items": map[string]interface{}{
								"type": "object",
								"properties": map[string]interface{}{
									"date": map[string]interface{}{
										"type":        "string",
										"description": "التاريخ بصيغة YYYY-MM-DD",
									},
									"orders_count": map[string]interface{}{
										"type":        "integer",
										"description": "عدد الطلبات في هذا اليوم",
									},
									"fuel_cost": map[string]interface{}{
										"type":        "number",
										"description": "تكلفة البنزين بالريال (اختياري، الافتراضي 0)",
									},
									"distance": map[string]interface{}{
										"type":        "number",
										"description": "المسافة المقطوعة بالكيلومتر (اختياري، الافتراضي 0)",
									},
									"start_km": map[string]interface{}{
										"type":        "number",
										"description": "عداد البداية (اختياري)",
									},
									"end_km": map[string]interface{}{
										"type":        "number",
										"description": "عداد النهاية (اختياري)",
									},
									"notes": map[string]interface{}{
										"type":        "string",
										"description": "ملاحظات اختيارية",
									},
								},
								"required": []string{"date", "orders_count"},
							},
						},
					},
					"required": []string{"employee_query", "entries"},
				},
				Annotations: writeAnnotations("إدخال يوميات العمل (طلبات وبنزين وكيلوهات)", true),
			},
			Handler: h.toolSaveManualWorkEntries,
		},
		{
			ActionType:          "write",
			RequiredPermissions: []string{"investigations.create", "investigations.approve"},
			Definition: ToolDefinition{
				Name:        "create_advances",
				Description: "تسجيل سلفة عادية (advance) أو سلفة نت (internet_advance) لمندوب واحد أو عدة مناديب دفعة واحدة. يدعم تحديد التاريخ وشهر الخصم وتحديد ما إذا تم صرفها بالفعل (already_disbursed=true). يمنع تكرار سلفة النت في نفس الشهر ويتطلب صلاحية investigations.create أو investigations.approve.",
				InputSchema: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"type": map[string]interface{}{
							"type":        "string",
							"enum":        []string{"internet_advance", "advance"},
							"description": "نوع السلفة: internet_advance (سلفة نت) أو advance (سلفة عادية)",
						},
						"date": map[string]interface{}{
							"type":        "string",
							"description": "تاريخ السلفة YYYY-MM-DD (اختياري، الافتراضي اليوم)",
						},
						"deduction_month": map[string]interface{}{
							"type":        "string",
							"description": "شهر الخصم YYYY-MM (اختياري، يُستنتج من التاريخ تلقائياً)",
						},
						"already_disbursed": map[string]interface{}{
							"type":        "boolean",
							"description": "true إذا كان المندوب قد استلم المبلغ بالفعل (تُسجل كـ disbursed معتمدة ومصروفة)، أو false لإنشائها كطلب معلق pending",
						},
						"items": map[string]interface{}{
							"type":        "array",
							"description": "قائمة المناديب المطلوب تسجيل السلفة لهم (مندوب واحد أو أكثر)",
							"items": map[string]interface{}{
								"type": "object",
								"properties": map[string]interface{}{
									"employee_query": map[string]interface{}{
										"type":        "string",
										"description": "اسم المندوب أو رقم المفتاح أو الجوال",
									},
									"amount": map[string]interface{}{
										"type":        "number",
										"description": "المبلغ بالريال (اختياري لسلفة النت حيث الافتراضي 100 ريال)",
									},
									"notes": map[string]interface{}{
										"type":        "string",
										"description": "ملاحظات اختيارية",
									},
								},
								"required": []string{"employee_query"},
							},
						},
					},
					"required": []string{"items"},
				},
				Annotations: writeAnnotations("تسجيل سلف المناديب (نت أو عادية)", false),
			},
			Handler: h.toolCreateAdvances,
		},
	}
}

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
		Joins("LEFT JOIN employees e ON e.deleted_at IS NULL AND (e.motorcycle_number = v.plate_number OR (v.key_number != '' AND e.key_number = v.key_number))").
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
		Joins("LEFT JOIN employees e ON e.deleted_at IS NULL AND (e.motorcycle_number = v.plate_number OR (v.key_number != '' AND e.key_number = v.key_number))").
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

	// Default start_km to the vehicle's current_km if not explicitly provided
	startKM := 0.0
	if args.StartKM != nil && *args.StartKM >= 0 {
		startKM = *args.StartKM
	} else if bikePlate != "" {
		var curKM float64
		_ = h.db.WithContext(ctx).Table("vehicles").
			Select("COALESCE(current_km, 0)").
			Where("deleted_at IS NULL AND plate_number = ?", bikePlate).
			Limit(1).Scan(&curKM).Error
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

func (h *Handler) toolEndWorkSession(ctx context.Context, auth *AuthContext, rawArgs json.RawMessage) (interface{}, error) {
	if h.workSvc == nil {
		return nil, fmt.Errorf("خدمة إنهاء الوردية غير مفعّلة")
	}

	var args struct {
		EmployeeQuery string  `json:"employee_query"`
		EndKM         float64 `json:"end_km"`
		OrdersCount   int     `json:"orders_count"`
		FuelCost      float64 `json:"fuel_cost"`
		Notes         string  `json:"notes"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("بيانات غير صالحة")
	}
	qStr := strings.TrimSpace(args.EmployeeQuery)
	if qStr == "" {
		return nil, fmt.Errorf("يرجى تحديد اسم المندوب أو رقم المفتاح أو الجوال")
	}
	if args.EndKM < 0 || args.EndKM > 2000000 {
		return nil, fmt.Errorf("قراءة عداد النهاية غير منطقية")
	}
	if args.OrdersCount < 0 || args.OrdersCount > 500 {
		return nil, fmt.Errorf("عدد الطلبات غير منطقي (%d)", args.OrdersCount)
	}
	if args.FuelCost < 0 || args.FuelCost > 1000 {
		return nil, fmt.Errorf("تكلفة البنزين غير منطقية (%.1f)", args.FuelCost)
	}

	like := "%" + qStr + "%"
	type empMatch struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		KeyNumber string `json:"key_number"`
		Phone     string `json:"phone"`
	}
	q := h.db.WithContext(ctx).Table("employees").
		Select("id::text AS id, name, COALESCE(key_number,'') AS key_number, COALESCE(phone,'') AS phone").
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
			"ended":      false,
			"message":    "يوجد أكثر من مندوب مطابق، يرجى تحديد الاسم الكامل أو رقم المفتاح",
			"candidates": matches,
		}, nil
	}
	emp := matches[0]

	notes := strings.TrimSpace(args.Notes)
	if notes == "" {
		notes = fmt.Sprintf("تم إنهاء الوردية عبر Gemini MCP بواسطة %s", auth.Admin.Name)
	}

	adminID := auth.Admin.ID
	sess, err := h.workSvc.EndWork(ctx, work.EndWorkRequest{
		EmployeeID:  emp.ID,
		EndKM:       args.EndKM,
		OrdersCount: args.OrdersCount,
		FuelCost:    args.FuelCost,
		Notes:       notes,
		ReviewNotes: "معتمد عبر إنهاء الوردية من Gemini MCP",
	}, &adminID, auth.Admin.Name, true)
	if err != nil {
		return nil, err
	}

	if h.auditSvc != nil {
		details := fmt.Sprintf("إنهاء وردية عمل عبر Gemini MCP للمندوب [%s] (عداد النهاية: %.0f، المسافة: %.0f كم، الطلبات: %d، البنزين: %.1f ر.س)",
			emp.Name, sess.EndKM, sess.Distance, sess.OrdersCount, sess.FuelCost)
		_ = h.auditSvc.LogAction(ctx, auth.Admin.Name, "MCP_END_WORK_SESSION", details, auth.ClientIP, auth.Admin.BranchID)
	}

	endTimeStr := ""
	if sess.EndTime != nil {
		endTimeStr = sess.EndTime.In(time.Local).Format("2006-01-02 15:04")
	}

	return map[string]interface{}{
		"ended":           true,
		"session_id":      sess.ID.String(),
		"employee_name":   emp.Name,
		"key_number":      emp.KeyNumber,
		"start_km":        sess.StartKM,
		"end_km":          sess.EndKM,
		"distance_km":     round2(sess.Distance),
		"orders_count":    sess.OrdersCount,
		"fuel_cost":       round2(sess.FuelCost),
		"end_time_riyadh": endTimeStr,
		"ended_by":        auth.Admin.Name,
	}, nil
}

func validateYMD(fieldName, val string) (string, error) {
	clean := strings.TrimSpace(val)
	if _, err := time.Parse("2006-01-02", clean); err != nil {
		return "", fmt.Errorf("صيغة %s غير صالحة (%s) — يجب أن تكون YYYY-MM-DD", fieldName, clean)
	}
	return clean, nil
}

func (h *Handler) toolUpdateEmployeeInfo(ctx context.Context, auth *AuthContext, rawArgs json.RawMessage) (interface{}, error) {
	var args struct {
		EmployeeQuery         string `json:"employee_query"`
		LicenseExpirationDate string `json:"license_expiration_date"`
		IqamaExpirationDate   string `json:"iqama_expiration_date"`
		DateOfBirth           string `json:"date_of_birth"`
		Phone                 string `json:"phone"`
		KeyNumber             string `json:"key_number"`
		MotorcycleNumber      string `json:"motorcycle_number"`
		Nationality           string `json:"nationality"`
		Shift                 string `json:"shift"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("بيانات غير صالحة")
	}
	qStr := strings.TrimSpace(args.EmployeeQuery)
	if qStr == "" {
		return nil, fmt.Errorf("يرجى تحديد اسم الموظف أو رقم المفتاح أو الجوال")
	}

	updates := map[string]interface{}{}
	changesSummary := make([]string, 0, 8)

	if strings.TrimSpace(args.LicenseExpirationDate) != "" {
		d, err := validateYMD("تاريخ انتهاء الرخصة", args.LicenseExpirationDate)
		if err != nil {
			return nil, err
		}
		updates["license_expiration_date"] = d
		changesSummary = append(changesSummary, "license_expiration_date="+d)
	}
	if strings.TrimSpace(args.IqamaExpirationDate) != "" {
		d, err := validateYMD("تاريخ انتهاء الإقامة", args.IqamaExpirationDate)
		if err != nil {
			return nil, err
		}
		updates["iqama_expiration_date"] = d
		changesSummary = append(changesSummary, "iqama_expiration_date="+d)
	}
	if strings.TrimSpace(args.DateOfBirth) != "" {
		d, err := validateYMD("تاريخ الميلاد", args.DateOfBirth)
		if err != nil {
			return nil, err
		}
		updates["date_of_birth"] = d
		changesSummary = append(changesSummary, "date_of_birth="+d)
	}
	if v := strings.TrimSpace(args.Phone); v != "" {
		updates["phone"] = v
		changesSummary = append(changesSummary, "phone="+v)
	}
	if v := strings.TrimSpace(args.KeyNumber); v != "" {
		updates["key_number"] = v
		changesSummary = append(changesSummary, "key_number="+v)
	}
	if v := strings.TrimSpace(args.MotorcycleNumber); v != "" {
		updates["motorcycle_number"] = v
		changesSummary = append(changesSummary, "motorcycle_number="+v)
	}
	if v := strings.TrimSpace(args.Nationality); v != "" {
		updates["nationality"] = v
		changesSummary = append(changesSummary, "nationality="+v)
	}
	if v := strings.TrimSpace(args.Shift); v != "" {
		updates["shift"] = v
		changesSummary = append(changesSummary, "shift="+v)
	}

	if len(updates) == 0 {
		return nil, fmt.Errorf("يرجى تحديد حقل واحد على الأقل للتعديل")
	}

	like := "%" + qStr + "%"
	type empMatch struct {
		ID                    string `json:"id"`
		Name                  string `json:"name"`
		KeyNumber             string `json:"key_number"`
		Phone                 string `json:"phone"`
		LicenseExpirationDate string `json:"license_expiration_date"`
		IqamaExpirationDate   string `json:"iqama_expiration_date"`
	}

	q := h.db.WithContext(ctx).Table("employees").
		Select("id::text AS id, name, COALESCE(key_number,'') AS key_number, COALESCE(phone,'') AS phone, COALESCE(license_expiration_date,'') AS license_expiration_date, COALESCE(iqama_expiration_date,'') AS iqama_expiration_date").
		Where("deleted_at IS NULL AND (name ILIKE ? OR key_number = ? OR phone = ?)", like, qStr, qStr)
	if auth.EffectiveBranch != nil {
		q = q.Where("branch_id = ?", *auth.EffectiveBranch)
	}

	var matches []empMatch
	if err := q.Order("name ASC").Limit(5).Scan(&matches).Error; err != nil {
		return nil, err
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("لم يتم العثور على موظف مطابق لـ '%s' ضمن نطاق فرعك", qStr)
	}
	if len(matches) > 1 {
		return map[string]interface{}{
			"updated":    false,
			"message":    "يوجد أكثر من موظف مطابق، يرجى تحديد الاسم الكامل أو رقم المفتاح",
			"candidates": matches,
		}, nil
	}

	emp := matches[0]
	updates["updated_at"] = time.Now()
	if err := h.db.WithContext(ctx).Table("employees").
		Where("id = ?", emp.ID).
		Updates(updates).Error; err != nil {
		return nil, fmt.Errorf("تعذر تحديث بيانات الموظف: %v", err)
	}

	if h.auditSvc != nil {
		details := fmt.Sprintf("تعديل بيانات الموظف [%s] عبر Gemini MCP: %s", emp.Name, strings.Join(changesSummary, ", "))
		_ = h.auditSvc.LogAction(ctx, auth.Admin.Name, "MCP_UPDATE_EMPLOYEE_INFO", details, auth.ClientIP, auth.Admin.BranchID)
	}

	return map[string]interface{}{
		"updated":       true,
		"employee_name": emp.Name,
		"key_number":    emp.KeyNumber,
		"changes":       changesSummary,
		"updated_by":    auth.Admin.Name,
	}, nil
}

func (h *Handler) toolSaveManualWorkEntries(ctx context.Context, auth *AuthContext, rawArgs json.RawMessage) (interface{}, error) {
	if h.workSvc == nil {
		return nil, fmt.Errorf("خدمة الإدخال اليدوي غير مفعّلة")
	}

	var args struct {
		EmployeeQuery string                      `json:"employee_query"`
		Entries       []work.ManualDailyEntryItem `json:"entries"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("بيانات غير صالحة")
	}
	qStr := strings.TrimSpace(args.EmployeeQuery)
	if qStr == "" {
		return nil, fmt.Errorf("يرجى تحديد اسم المندوب أو رقم المفتاح أو الجوال")
	}
	if len(args.Entries) == 0 {
		return nil, fmt.Errorf("يرجى إدخال يوم واحد على الأقل في entries")
	}
	if len(args.Entries) > 31 {
		return nil, fmt.Errorf("الحد الأقصى هو 31 يوماً في الطلب الواحد")
	}

	var lastDate time.Time
	for i := range args.Entries {
		e := &args.Entries[i]
		e.Date = strings.TrimSpace(e.Date)
		parsed, err := time.ParseInLocation("2006-01-02", e.Date, time.Local)
		if err != nil {
			return nil, fmt.Errorf("صيغة التاريخ غير صالحة (%s) — يجب أن تكون YYYY-MM-DD", e.Date)
		}
		if e.OrdersCount < 0 || e.OrdersCount > 500 {
			return nil, fmt.Errorf("عدد الطلبات غير منطقي (%d) ليوم %s", e.OrdersCount, e.Date)
		}
		if e.FuelCost < 0 || e.FuelCost > 1000 {
			return nil, fmt.Errorf("مبلغ البنزين غير منطقي (%.1f) ليوم %s", e.FuelCost, e.Date)
		}
		if e.Distance < 0 || e.Distance > 2000 {
			return nil, fmt.Errorf("المسافة غير منطقية (%.1f كم) ليوم %s", e.Distance, e.Date)
		}
		if strings.TrimSpace(e.Notes) == "" {
			e.Notes = fmt.Sprintf("إدخال يدوي عبر Gemini MCP بواسطة %s", auth.Admin.Name)
		}
		if parsed.After(lastDate) {
			lastDate = parsed
		}
	}

	like := "%" + qStr + "%"
	type empMatch struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		KeyNumber string `json:"key_number"`
	}
	q := h.db.WithContext(ctx).Table("employees").
		Select("id::text AS id, name, COALESCE(key_number,'') AS key_number").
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
			"saved":      false,
			"message":    "يوجد أكثر من مندوب مطابق، يرجى تحديد الاسم الكامل أو رقم المفتاح",
			"candidates": matches,
		}, nil
	}
	emp := matches[0]

	adminID := auth.Admin.ID
	saved, err := h.workSvc.SaveManualEntries(ctx, work.ManualWorkEntryRequest{
		EmployeeID: emp.ID,
		Entries:    args.Entries,
	}, &adminID, auth.Admin.Name)
	if err != nil {
		return nil, err
	}

	type savedItem struct {
		Date        string  `json:"date"`
		OrdersCount int     `json:"orders_count"`
		FuelCost    float64 `json:"fuel_cost"`
		DistanceKM  float64 `json:"distance_km"`
	}
	summary := make([]savedItem, 0, len(saved))
	for _, s := range saved {
		summary = append(summary, savedItem{
			Date:        s.StartTime.In(time.Local).Format("2006-01-02"),
			OrdersCount: s.OrdersCount,
			FuelCost:    s.FuelCost,
			DistanceKM:  s.Distance,
		})
	}

	if h.auditSvc != nil {
		details := fmt.Sprintf("إدخال يوميات عمل يدوية عبر Gemini MCP للمندوب [%s] (%d أيام)", emp.Name, len(saved))
		_ = h.auditSvc.LogAction(ctx, auth.Admin.Name, "MCP_MANUAL_WORK_ENTRY", details, auth.ClientIP, auth.Admin.BranchID)
	}

	nextDate := ""
	if !lastDate.IsZero() {
		nextDate = lastDate.AddDate(0, 0, 1).Format("2006-01-02")
	}

	return map[string]interface{}{
		"saved":               true,
		"employee_name":       emp.Name,
		"key_number":          emp.KeyNumber,
		"saved_days_count":    len(summary),
		"saved_entries":       summary,
		"next_suggested_date": nextDate,
		"saved_by":            auth.Admin.Name,
	}, nil
}

func (h *Handler) toolCreateAdvances(ctx context.Context, auth *AuthContext, rawArgs json.RawMessage) (interface{}, error) {
	var args struct {
		Type             string `json:"type"`
		Date             string `json:"date"`
		DeductionMonth   string `json:"deduction_month"`
		AlreadyDisbursed bool   `json:"already_disbursed"`
		Items            []struct {
			EmployeeQuery string  `json:"employee_query"`
			Amount        float64 `json:"amount"`
			Notes         string  `json:"notes"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("بيانات غير صالحة")
	}
	if len(args.Items) == 0 {
		return nil, fmt.Errorf("يرجى تحديد مندوب واحد على الأقل في items")
	}
	if len(args.Items) > 30 {
		return nil, fmt.Errorf("الحد الأقصى 30 مندوباً في الطلب الواحد")
	}

	advType := strings.ToLower(strings.TrimSpace(args.Type))
	if advType == "" {
		advType = "internet_advance"
	}
	if advType != "internet_advance" && advType != "advance" {
		return nil, fmt.Errorf("نوع السلفة غير صالح (يجب أن يكون internet_advance أو advance)")
	}

	nowLocal := time.Now().In(time.Local)
	createdAt := nowLocal
	dateStr := strings.TrimSpace(args.Date)
	if dateStr != "" {
		parsed, err := time.ParseInLocation("2006-01-02", dateStr, time.Local)
		if err != nil {
			return nil, fmt.Errorf("صيغة التاريخ غير صالحة (%s) — يجب أن تكون YYYY-MM-DD", dateStr)
		}
		createdAt = time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 12, 0, 0, 0, time.Local)
	} else {
		dateStr = nowLocal.Format("2006-01-02")
	}

	deductionMonth := strings.TrimSpace(args.DeductionMonth)
	if deductionMonth == "" {
		deductionMonth = createdAt.Format("2006-01")
	}

	type createdItem struct {
		EmployeeName string  `json:"employee_name"`
		KeyNumber    string  `json:"key_number"`
		Amount       float64 `json:"amount"`
		Status       string  `json:"status"`
	}
	type skippedItem struct {
		Query      string   `json:"query"`
		Reason     string   `json:"reason"`
		Candidates []string `json:"candidates,omitempty"`
	}

	createdList := make([]createdItem, 0, len(args.Items))
	skippedList := make([]skippedItem, 0)
	var totalCreated float64

	for _, item := range args.Items {
		qStr := strings.TrimSpace(item.EmployeeQuery)
		if qStr == "" {
			continue
		}
		amt := item.Amount
		if amt <= 0 && advType == "internet_advance" {
			amt = 100
		}
		if amt <= 0 || amt > 5000 {
			skippedList = append(skippedList, skippedItem{Query: qStr, Reason: fmt.Sprintf("مبلغ غير منطقي (%.1f)", amt)})
			continue
		}

		like := "%" + qStr + "%"
		type empMatch struct {
			ID         string `json:"id"`
			Name       string `json:"name"`
			KeyNumber  string `json:"key_number"`
			NationalID string `json:"national_id"`
		}
		eq := h.db.WithContext(ctx).Table("employees").
			Select("id::text AS id, name, COALESCE(key_number,'') AS key_number, COALESCE(national_id,'') AS national_id").
			Where("deleted_at IS NULL AND (name ILIKE ? OR key_number = ? OR phone = ?)", like, qStr, qStr)
		if auth.EffectiveBranch != nil {
			eq = eq.Where("branch_id = ?", *auth.EffectiveBranch)
		}
		var matches []empMatch
		if err := eq.Order("name ASC").Limit(5).Scan(&matches).Error; err != nil {
			skippedList = append(skippedList, skippedItem{Query: qStr, Reason: "خطأ في البحث"})
			continue
		}
		if len(matches) == 0 {
			skippedList = append(skippedList, skippedItem{Query: qStr, Reason: "لم يتم العثور على مندوب مطابق ضمن فرعك"})
			continue
		}
		if len(matches) > 1 {
			names := make([]string, 0, len(matches))
			for _, m := range matches {
				names = append(names, fmt.Sprintf("%s (مفتاح %s)", m.Name, m.KeyNumber))
			}
			skippedList = append(skippedList, skippedItem{Query: qStr, Reason: "تطابق أكثر من مندوب — يرجى التحديد", Candidates: names})
			continue
		}
		emp := matches[0]

		// Prevent duplicate internet_advance in the same deduction_month
		if advType == "internet_advance" {
			var dupCnt int64
			_ = h.db.WithContext(ctx).Table("investigations").
				Where("deleted_at IS NULL AND employee_id = ? AND type = 'internet_advance' AND LOWER(status) != 'rejected' AND (deduction_month = ? OR to_char(created_at AT TIME ZONE 'Asia/Riyadh','YYYY-MM') = ?)",
					emp.ID, deductionMonth, deductionMonth).
				Count(&dupCnt).Error
			if dupCnt > 0 {
				skippedList = append(skippedList, skippedItem{Query: emp.Name, Reason: fmt.Sprintf("مسجل له سلفة نت بالفعل في شهر %s", deductionMonth)})
				continue
			}
		}

		status := "pending"
		noteText := strings.TrimSpace(item.Notes)
		if noteText == "" {
			if advType == "internet_advance" {
				noteText = fmt.Sprintf("سلفة نت بتاريخ %s (مسجلة عبر Gemini MCP)", dateStr)
			} else {
				noteText = fmt.Sprintf("سلفة بتاريخ %s (مسجلة عبر Gemini MCP)", dateStr)
			}
		}

		row := map[string]interface{}{
			"id":              uuid.New().String(),
			"employee_id":     emp.ID,
			"supervisor_id":   auth.Admin.ID.String(),
			"national_id":     emp.NationalID,
			"employee_name":   emp.Name,
			"supervisor_name": auth.Admin.Name,
			"type":            advType,
			"amount":          amt,
			"deduction_month": deductionMonth,
			"notes":           noteText,
			"status":          status,
			"created_at":      createdAt,
			"updated_at":      nowLocal,
		}
		if args.AlreadyDisbursed {
			status = "disbursed"
			row["status"] = status
			row["approved_by"] = auth.Admin.ID.String()
			row["approved_by_name"] = auth.Admin.Name
			row["approved_by_username"] = auth.Admin.Username
			row["approved_at"] = createdAt
			row["disbursed_by"] = auth.Admin.ID.String()
			row["disbursed_by_name"] = auth.Admin.Name
			row["disbursed_at"] = createdAt
		}

		if err := h.db.WithContext(ctx).Table("investigations").Create(row).Error; err != nil {
			skippedList = append(skippedList, skippedItem{Query: emp.Name, Reason: fmt.Sprintf("تعذر الحفظ: %v", err)})
			continue
		}

		createdList = append(createdList, createdItem{
			EmployeeName: emp.Name,
			KeyNumber:    emp.KeyNumber,
			Amount:       amt,
			Status:       status,
		})
		totalCreated += amt
	}

	if h.auditSvc != nil && len(createdList) > 0 {
		details := fmt.Sprintf("تسجيل %d سلفة (%s) عبر Gemini MCP بإجمالي %.0f ريال (تاريخ: %s، مصروفة=%v)",
			len(createdList), advType, totalCreated, dateStr, args.AlreadyDisbursed)
		_ = h.auditSvc.LogAction(ctx, auth.Admin.Name, "MCP_CREATE_ADVANCES", details, auth.ClientIP, auth.Admin.BranchID)
	}

	return map[string]interface{}{
		"type":            advType,
		"date":            dateStr,
		"deduction_month": deductionMonth,
		"created_count":   len(createdList),
		"total_sar":       round2(totalCreated),
		"created":         createdList,
		"skipped_count":   len(skippedList),
		"skipped":         skippedList,
		"created_by":      auth.Admin.Name,
	}, nil
}
