package mcp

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
