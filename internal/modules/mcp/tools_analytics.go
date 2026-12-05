package mcp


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
