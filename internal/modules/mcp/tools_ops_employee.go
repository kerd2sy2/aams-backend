package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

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
		if !HasAnyPermission(auth.Admin, "employees.edit") {
			return nil, fmt.Errorf("غير مصرح: تعديل رقم الجوال يتطلب صلاحية employees.edit")
		}
		updates["phone"] = v
		changesSummary = append(changesSummary, "phone="+v)
	}
	if v := strings.TrimSpace(args.KeyNumber); v != "" {
		if !HasAnyPermission(auth.Admin, "employees.edit") {
			return nil, fmt.Errorf("غير مصرح: تعديل رقم المفتاح يتطلب صلاحية employees.edit")
		}
		updates["key_number"] = v
		changesSummary = append(changesSummary, "key_number="+v)
	}
	if v := strings.TrimSpace(args.MotorcycleNumber); v != "" {
		if !HasAnyPermission(auth.Admin, "employees.edit") {
			return nil, fmt.Errorf("غير مصرح: تعديل رقم الدباب يتطلب صلاحية employees.edit")
		}
		updates["motorcycle_number"] = v
		changesSummary = append(changesSummary, "motorcycle_number="+v)
	}
	if v := strings.TrimSpace(args.Nationality); v != "" {
		if !HasAnyPermission(auth.Admin, "employees.edit") {
			return nil, fmt.Errorf("غير مصرح: تعديل الجنسية يتطلب صلاحية employees.edit")
		}
		updates["nationality"] = v
		changesSummary = append(changesSummary, "nationality="+v)
	}
	if v := strings.TrimSpace(args.Shift); v != "" {
		if !HasAnyPermission(auth.Admin, "employees.edit") {
			return nil, fmt.Errorf("غير مصرح: تعديل الوردية يتطلب صلاحية employees.edit")
		}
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
