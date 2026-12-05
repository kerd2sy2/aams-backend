package hr_legal

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	legacyService "delivery-backend/internal/service"
)

type violationHistoryStep struct {
	Type    string  `json:"type"`
	Title   string  `json:"title"`
	Details string  `json:"details,omitempty"`
	Amount  float64 `json:"amount,omitempty"`
	At      string  `json:"at"`
}

func appendViolationHistoryStep(v *TrafficViolation, stepType, title, details string, amount float64) {
	if v == nil {
		return
	}
	var steps []violationHistoryStep
	if strings.TrimSpace(v.HistoryLog) != "" {
		_ = json.Unmarshal([]byte(v.HistoryLog), &steps)
	}
	steps = append(steps, violationHistoryStep{
		Type:    stepType,
		Title:   title,
		Details: details,
		Amount:  amount,
		At:      time.Now().UTC().Format(time.RFC3339),
	})
	if encoded, err := json.Marshal(steps); err == nil {
		v.HistoryLog = string(encoded)
	}
}

func violationStatusArabicLabel(st string) string {
	switch strings.ToUpper(st) {
	case "RECORDED":
		return "مسجل"
	case "PARTIAL":
		return "مخصوم جزئياً"
	case "DEDUCTED":
		return "تم الخصم بالكامل"
	case "PAID":
		return "مسدد بالكامل"
	case "DISPUTED":
		return "معترض عليه"
	default:
		return st
	}
}

func (s *hrLegalService) sendViolationNotification(ctx context.Context, v *TrafficViolation, isPayment bool, paymentAmount float64) {
	if v == nil || v.EmployeeID == nil {
		return
	}

	empInfo, err := s.repo.GetEmployeeInfo(ctx, *v.EmployeeID)
	if err != nil || empInfo == nil {
		return
	}

	r := strings.ToLower(v.Reason)
	isPenalty := strings.Contains(r, "جزاء") ||
		strings.Contains(r, "خصم") ||
		strings.Contains(r, "تأخير") ||
		strings.Contains(r, "غياب") ||
		strings.Contains(r, "زي") ||
		strings.Contains(r, "عهدة") ||
		strings.Contains(r, "إهمال") ||
		strings.Contains(r, "سلوك")

	lang := strings.ToLower(strings.TrimSpace(empInfo.Language))

	var title, body string
	if isPayment {
		rem := math.Max(0, v.Amount-v.PaidAmount)
		switch lang {
		case "en":
			title = "Deduction / Payment Notice"
			body = fmt.Sprintf("An amount of %.2f SAR was deducted/paid for (%s). Remaining: %.2f SAR.", paymentAmount, v.Reason, rem)
		case "bn":
			title = "কর্তন ও পরিশোধের বিজ্ঞপ্তি"
			body = fmt.Sprintf("%.2f রিয়াল কর্তন/পরিশোধ করা হয়েছে (%s)। অবশিষ্ট: %.2f রিয়াল।", paymentAmount, v.Reason, rem)
		case "ur":
			title = "کٹوتی اور ادائیگی کا نوٹس"
			body = fmt.Sprintf("(%s) کی مد میں %.2f ریال کٹوتی/ادائیگی کی گئی۔ باقی: %.2f ریال۔", v.Reason, paymentAmount, rem)
		default: // "ar"
			title = "إشعار خصم وسداد"
			body = fmt.Sprintf("تم خصم/سداد دفعة بقيمة %.2f ريال من (%s). المتبقي: %.2f ريال.", paymentAmount, v.Reason, rem)
		}
	} else if isPenalty {
		switch lang {
		case "en":
			title = "New Administrative Penalty"
			body = fmt.Sprintf("An administrative penalty/deduction of %.2f SAR has been recorded for (%s).", v.Amount, v.Reason)
		case "bn":
			title = "নতুন প্রশাসনিক জরিমানা ও কর্তন"
			body = fmt.Sprintf("আপনার উপর %.2f রিয়াল জরিমানা/কর্তন ধার্য করা হয়েছে (%s)।", v.Amount, v.Reason)
		case "ur":
			title = "نیا انتظامی جرمانہ اور کٹوتی"
			body = fmt.Sprintf("آپ پر (%s) کی وجہ سے %.2f ریال کا جرمانہ/کٹوتی عائد کی گئی ہے۔", v.Reason, v.Amount)
		default: // "ar"
			title = "إشعار جزاء وخصم إداري"
			body = fmt.Sprintf("تم تسجيل جزاء/خصم عليك بقيمة %.2f ريال بسبب (%s).", v.Amount, v.Reason)
		}
	} else {
		switch lang {
		case "en":
			title = "New Traffic Violation"
			body = fmt.Sprintf("A traffic violation of %.2f SAR has been recorded for (%s).", v.Amount, v.Reason)
		case "bn":
			title = "নতুন ট্রাফিক জরিমানা"
			body = fmt.Sprintf("আপনার উপর %.2f রিয়াল ট্রাফিক জরিমানা ধার্য করা হয়েছে (%s)।", v.Amount, v.Reason)
		case "ur":
			title = "نئی ٹریفک خلاف ورزی"
			body = fmt.Sprintf("آپ پر (%s) کی وجہ سے %.2f ریال کی ٹریفک خلاف ورزی درج کی گئی۔", v.Reason, v.Amount)
		default: // "ar"
			title = "مخالفة مرورية جديدة"
			body = fmt.Sprintf("تم تسجيل مخالفة مرورية عليك بقيمة %.2f ريال بسبب (%s).", v.Amount, v.Reason)
		}
	}

	// 1. Save in-app notification in DB
	_ = s.repo.SaveNotification(ctx, *v.EmployeeID, v.BranchID, title, body, "VIOLATION")

	// 2. Send push notification to courier's phone
	if empInfo.PushToken != "" {
		token := empInfo.PushToken
		vID := v.ID.String()
		go legacyService.SendFCMBroadcast(
			[]string{token},
			title,
			body,
			map[string]string{
				"type":         "VIOLATION",
				"violation_id": vID,
				"amount":       fmt.Sprintf("%.2f", v.Amount),
			},
		)
	}
}
