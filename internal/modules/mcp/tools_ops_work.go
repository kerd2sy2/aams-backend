package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"delivery-backend/internal/modules/work"
)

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
