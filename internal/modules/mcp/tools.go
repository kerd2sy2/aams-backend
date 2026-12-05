package mcp

import (
	"math"
	"time"

)

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func riyadhDayBounds(now time.Time) (time.Time, time.Time, string) {
	loc := time.Local
	t := now.In(loc)
	start := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
	end := start.AddDate(0, 0, 1)
	return start, end, start.Format("2006-01-02")
}

func operationalDayBounds(now time.Time) (time.Time, time.Time, string) {
	loc := time.Local
	t := now.In(loc)
	start := time.Date(t.Year(), t.Month(), t.Day(), 6, 0, 0, 0, loc)
	if t.Hour() < 6 {
		start = start.AddDate(0, 0, -1)
	}
	end := start.Add(24 * time.Hour)
	return start, end, start.Format("2006-01-02")
}

func clampLimit(v, def, max int) int {
	if v <= 0 {
		return def
	}
	if v > max {
		return max
	}
	return v
}

func readOnlyAnnotations(title string) *ToolAnnotations {
	return &ToolAnnotations{
		Title:           title,
		ReadOnlyHint:    true,
		DestructiveHint: false,
		IdempotentHint:  true,
		OpenWorldHint:   false,
	}
}

func (h *Handler) buildTools() []ToolSpec {
	return []ToolSpec{
		{
			ActionType:          "read",
			RequiredPermissions: nil, // Any authenticated management/supervisor account
			Definition: ToolDefinition{
				Name:        "get_my_permissions",
				Description: "عرض بيانات المستخدم المتصل حالياً ودوره وفرعه وقائمة أدوات AAMS المصرح له باستخدامها فقط.",
				InputSchema: map[string]interface{}{
					"type":       "object",
					"properties": map[string]interface{}{},
				},
				Annotations: readOnlyAnnotations("صلاحيات حسابي في AAMS"),
			},
			Handler: h.toolGetMyPermissions,
		},
		{
			ActionType:          "read",
			RequiredPermissions: []string{"work.view", "dashboard.view", "reports.view", "apps.eshraf", "apps.edara", "apps.dashboard"},
			Definition: ToolDefinition{
				Name:        "get_daily_operations_summary",
				Description: "ملخص التشغيل اليومي (يبدأ اليوم التشغيلي الساعة 06:00 صباحاً بتوقيت الرياض): عدد الورديات، إجمالي الطلبات، الغيابات اليوم، وعدد وإجمالي السلف المعلقة.",
				InputSchema: map[string]interface{}{
					"type":       "object",
					"properties": map[string]interface{}{},
				},
				Annotations: readOnlyAnnotations("ملخص التشغيل اليومي"),
			},
			Handler: h.toolGetDailyOperationsSummary,
		},
		{
			ActionType:          "read",
			RequiredPermissions: []string{"employees.view", "documents.view"},
			Definition: ToolDefinition{
				Name:        "get_expiring_documents",
				Description: "جلب الموظفين الذين انتهت رخصة قيادتهم أو إقامتهم أو ستنتهي خلال عدد أيام محدد (الافتراضي 30 يوماً).",
				InputSchema: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"doc_type": map[string]interface{}{
							"type":        "string",
							"enum":        []string{"all", "license", "iqama"},
							"description": "نوع الوثيقة: license (رخصة القيادة) أو iqama (الإقامة) أو all (الكل)",
						},
						"days_ahead": map[string]interface{}{
							"type":        "integer",
							"description": "عدد الأيام القادمة للفحص (الافتراضي 30، الحد الأقصى 365)",
						},
						"limit": map[string]interface{}{
							"type":        "integer",
							"description": "الحد الأقصى للنتائج (الافتراضي 25، الأقصى 50)",
						},
					},
				},
				Annotations: readOnlyAnnotations("الوثائق والرخص القريبة من الانتهاء"),
			},
			Handler: h.toolGetExpiringDocuments,
		},
		{
			ActionType:          "read",
			RequiredPermissions: []string{"employees.view"},
			Definition: ToolDefinition{
				Name:        "search_employees",
				Description: "البحث عن موظف أو مندوب بالاسم أو رقم المفتاح أو رقم الدباب أو الجوال وعرض بياناته التشغيلية الأساسية وتواريخ وثائقه.",
				InputSchema: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"query": map[string]interface{}{
							"type":        "string",
							"description": "نص البحث (اسم، رقم مفتاح، رقم دباب، أو رقم جوال)",
						},
						"limit": map[string]interface{}{
							"type":        "integer",
							"description": "الحد الأقصى للنتائج (الافتراضي 15، الأقصى 30)",
						},
					},
					"required": []string{"query"},
				},
				Annotations: readOnlyAnnotations("البحث في الموظفين"),
			},
			Handler: h.toolSearchEmployees,
		},
		{
			ActionType:          "read",
			RequiredPermissions: []string{"vehicles.view", "maintenance.view", "work.view"},
			Definition: ToolDefinition{
				Name:        "get_oil_change_due_bikes",
				Description: "جلب الدبابات المستحقة لتغيير الزيت مع المسافة المقطوعة منذ آخر تغيير زيت واسم ورقم جوال المندوب المخصص لها.",
				InputSchema: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"threshold_km": map[string]interface{}{
							"type":        "number",
							"description": "حد الكيلومترات لاستحقاق تغيير الزيت (الافتراضي 1000 كم)",
						},
						"limit": map[string]interface{}{
							"type":        "integer",
							"description": "الحد الأقصى للنتائج (الافتراضي 30، الأقصى 50)",
						},
					},
				},
				Annotations: readOnlyAnnotations("الدبابات المستحقة لتغيير الزيت"),
			},
			Handler: h.toolGetOilChangeDueBikes,
		},
		{
			ActionType:          "read",
			RequiredPermissions: []string{"advances.view", "investigations.view", "hr.view", "work.view"},
			Definition: ToolDefinition{
				Name:        "get_advances_report",
				Description: "تقرير السلف (سلف عادية وسلف إنترنت) مع إمكانية التصفية حسب الحالة والشهر.",
				InputSchema: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"status": map[string]interface{}{
							"type":        "string",
							"enum":        []string{"all", "pending", "approved", "disbursed", "rejected"},
							"description": "حالة السلفة (الافتراضي pending)",
						},
						"month": map[string]interface{}{
							"type":        "string",
							"description": "الشهر بصيغة YYYY-MM (اختياري)",
						},
						"limit": map[string]interface{}{
							"type":        "integer",
							"description": "الحد الأقصى للنتائج (الافتراضي 25، الأقصى 50)",
						},
					},
				},
				Annotations: readOnlyAnnotations("تقرير السلف"),
			},
			Handler: h.toolGetAdvancesReport,
		},
		{
			ActionType:          "read",
			RequiredPermissions: []string{"attendance.view", "employees.view", "work.view"},
			Definition: ToolDefinition{
				Name:        "get_absences_report",
				Description: "تقرير الغيابات المسجلة ليوم محدد أو لفترة زمنية (الافتراضي اليوم الحالي).",
				InputSchema: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"date_from": map[string]interface{}{
							"type":        "string",
							"description": "تاريخ البداية YYYY-MM-DD (الافتراضي اليوم)",
						},
						"date_to": map[string]interface{}{
							"type":        "string",
							"description": "تاريخ النهاية YYYY-MM-DD (اختياري، يساوي date_from افتراضياً)",
						},
						"limit": map[string]interface{}{
							"type":        "integer",
							"description": "الحد الأقصى للنتائج (الافتراضي 30، الأقصى 50)",
						},
					},
				},
				Annotations: readOnlyAnnotations("تقرير الغيابات"),
			},
			Handler: h.toolGetAbsencesReport,
		},
		{
			ActionType:          "read",
			RequiredPermissions: []string{"custody.view", "custody.manage", "custody.add", "custody.create", "apps.ohda"},
			Definition: ToolDefinition{
				Name:        "get_custody_summary",
				Description: "عرض ملخص العهدة والمصروفات لآخر الأيام (قراءة فقط — متاح فقط لمن يملك صلاحية العهدة، ولا يسمح بالإضافة أو الصرف).",
				InputSchema: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"days": map[string]interface{}{
							"type":        "integer",
							"description": "عدد الأيام الأخيرة للعرض (الافتراضي 7، الأقصى 30)",
						},
					},
				},
				Annotations: readOnlyAnnotations("ملخص العهدة (قراءة فقط)"),
			},
			Handler: h.toolGetCustodySummary,
		},
		{
			ActionType:          "read",
			RequiredPermissions: []string{"vehicles.view", "maintenance.view"},
			Definition: ToolDefinition{
				Name:        "get_fleet_overview",
				Description: "نظرة عامة على حالة الأسطول والدبابات وطلبات الصيانة المفتوحة.",
				InputSchema: map[string]interface{}{
					"type":       "object",
					"properties": map[string]interface{}{},
				},
				Annotations: readOnlyAnnotations("نظرة عامة على الأسطول"),
			},
			Handler: h.toolGetFleetOverview,
		},
	}
}
