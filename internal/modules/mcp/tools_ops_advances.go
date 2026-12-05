package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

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

	if args.AlreadyDisbursed && !HasAnyPermission(auth.Admin, "investigations.approve", "advances.disburse") {
		return nil, fmt.Errorf("غير مصرح: تسجيل السلفة كمصروفة ومعتمدة يتطلب صلاحية investigations.approve أو advances.disburse")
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

		var createErrMsg string
		txErr := h.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			// Serialize advance creation per employee row
			var lockRow struct{ ID string }
			if err := tx.Table("employees").Select("id::text AS id").
				Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("id = ? AND deleted_at IS NULL", emp.ID).
				First(&lockRow).Error; err != nil {
				createErrMsg = "الموظف غير موجود"
				return fmt.Errorf("skip")
			}

			// Prevent duplicate internet_advance in the same deduction_month
			if advType == "internet_advance" {
				var dupCnt int64
				_ = tx.Table("investigations").
					Where("deleted_at IS NULL AND employee_id = ? AND type = 'internet_advance' AND LOWER(status) != 'rejected' AND (deduction_month = ? OR to_char(created_at AT TIME ZONE 'Asia/Riyadh','YYYY-MM') = ?)",
						emp.ID, deductionMonth, deductionMonth).
					Count(&dupCnt).Error
				if dupCnt > 0 {
					createErrMsg = fmt.Sprintf("مسجل له سلفة نت بالفعل في شهر %s", deductionMonth)
					return fmt.Errorf("skip")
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

			if err := tx.Table("investigations").Create(row).Error; err != nil {
				createErrMsg = fmt.Sprintf("تعذر الحفظ: %v", err)
				return fmt.Errorf("skip")
			}

			createdList = append(createdList, createdItem{
				EmployeeName: emp.Name,
				KeyNumber:    emp.KeyNumber,
				Amount:       amt,
				Status:       status,
			})
			totalCreated += amt
			return nil
		})
		if txErr != nil {
			skippedList = append(skippedList, skippedItem{Query: emp.Name, Reason: createErrMsg})
			continue
		}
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
