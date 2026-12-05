package hr_legal

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"delivery-backend/internal/service"

	"github.com/google/uuid"
)

func (r *gormHRLegalRepository) FindEmployeePushInfo(ctx context.Context, empID uuid.UUID) (string, *uuid.UUID, string, string) {
	var row struct {
		Name     string     `gorm:"column:name"`
		BranchID *uuid.UUID `gorm:"column:branch_id"`
		FCMToken string     `gorm:"column:fcm_token"`
		Language string     `gorm:"column:language"`
	}
	if err := r.db.WithContext(ctx).
		Table("employees").
		Select("name, branch_id, COALESCE(fcm_token, '') AS fcm_token, COALESCE(NULLIF(language, ''), 'ar') AS language").
		Where("id = ? AND deleted_at IS NULL", empID).
		First(&row).Error; err != nil {
		return "", nil, "", "ar"
	}
	return strings.TrimSpace(row.Name), row.BranchID, strings.TrimSpace(row.FCMToken), strings.ToLower(strings.TrimSpace(row.Language))
}

func (r *gormHRLegalRepository) FindBranchSupervisorPushTokens(ctx context.Context, branchID *uuid.UUID) ([]uuid.UUID, []string) {
	if branchID == nil || *branchID == uuid.Nil {
		return nil, nil
	}
	var rows []struct {
		EmpID    uuid.UUID `gorm:"column:emp_id"`
		FCMToken string    `gorm:"column:fcm_token"`
	}
	_ = r.db.WithContext(ctx).Raw(`
		SELECT e.id AS emp_id, COALESCE(e.fcm_token, '') AS fcm_token
		FROM admins a
		JOIN employees e ON e.deleted_at IS NULL AND (
			a.username = 'emp_' || e.national_id
			OR (a.phone <> '' AND a.phone = e.phone)
		)
		WHERE a.deleted_at IS NULL
		  AND UPPER(a.role) = 'SUPERVISOR'
		  AND a.branch_id = ?
	`, *branchID).Scan(&rows).Error

	seenIDs := make(map[uuid.UUID]bool)
	seenTok := make(map[string]bool)
	var ids []uuid.UUID
	var tokens []string
	for _, r := range rows {
		if r.EmpID != uuid.Nil && !seenIDs[r.EmpID] {
			seenIDs[r.EmpID] = true
			ids = append(ids, r.EmpID)
		}
		tok := strings.TrimSpace(r.FCMToken)
		if tok != "" && !seenTok[tok] {
			seenTok[tok] = true
			tokens = append(tokens, tok)
		}
	}
	return ids, tokens
}

func formatDisbursementArabic(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		now := time.Now().In(time.Local)
		ampm := "صباحاً"
		h := now.Hour()
		if h >= 12 {
			ampm = "مساءً"
			if h > 12 {
				h -= 12
			}
		}
		if h == 0 {
			h = 12
		}
		return fmt.Sprintf("%s الساعة %02d:%02d %s", now.Format("2006/01/02"), h, now.Minute(), ampm)
	}
	layouts := []string{
		"2006-01-02T15:04",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04",
		"2006-01-02 15:04:05",
		time.RFC3339,
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, trimmed, time.Local); err == nil {
			ampm := "صباحاً"
			h := t.Hour()
			if h >= 12 {
				ampm = "مساءً"
				if h > 12 {
					h -= 12
				}
			}
			if h == 0 {
				h = 12
			}
			return fmt.Sprintf("%s الساعة %02d:%02d %s", t.Format("2006/01/02"), h, t.Minute(), ampm)
		}
	}
	return trimmed
}

func formatDisbursementEnglish(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Now().In(time.Local).Format("2006/01/02 03:04 PM")
	}
	layouts := []string{
		"2006-01-02T15:04",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04",
		"2006-01-02 15:04:05",
		time.RFC3339,
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, trimmed, time.Local); err == nil {
			return t.Format("2006/01/02 03:04 PM")
		}
	}
	return trimmed
}

func (s *hrLegalService) notifyAdvanceApproved(ctx context.Context, inv *Investigation, disbursementAt string) {
	empName, branchID, empToken, empLang := s.repo.FindEmployeePushInfo(ctx, inv.EmployeeID)
	if empName == "" {
		empName = strings.TrimSpace(inv.EmployeeName)
	}
	if empName == "" {
		empName = "الموظف"
	}

	amt := 0.0
	if inv.Amount != nil {
		amt = *inv.Amount
	}
	amtText := fmt.Sprintf("%.0f", amt)
	if amt != math.Trunc(amt) {
		amtText = fmt.Sprintf("%.2f", amt)
	}
	whenAr := formatDisbursementArabic(disbursementAt)
	whenEn := formatDisbursementEnglish(disbursementAt)

	// 1. Localized notification ONLY to the requesting driver (4 languages: ar/en/ur/bn)
	var driverTitle, driverBody string
	switch empLang {
	case "en":
		driverTitle = "Your Financial Advance is Approved"
		driverBody = fmt.Sprintf("Your financial advance of %s SAR has been approved. Please visit your supervisor to collect it on %s.", amtText, whenEn)
	case "ur":
		driverTitle = "آپ کی پیشگی رقم منظور ہو گئی ہے"
		driverBody = fmt.Sprintf("آپ کی %s ریال کی پیشگی رقم منظور ہو گئی ہے۔ براہ کرم %s کو سپروائزر سے رقم وصول کریں۔", amtText, whenEn)
	case "bn":
		driverTitle = "আপনার অগ্রিম অনুমোদিত হয়েছে"
		driverBody = fmt.Sprintf("আপনার %s রিয়াল অগ্রিম অনুমোদিত হয়েছে। অনুগ্রহ করে %s তারিখে সুপারভাইজারের কাছ থেকে সংগ্রহ করুন।", amtText, whenEn)
	default:
		driverTitle = "تم صرف السلفة الخاصة بك"
		driverBody = fmt.Sprintf("تم صرف السلفة الخاصة بك بقيمة %s ريال، اذهب إلى المشرف لاستلام السلفة في %s", amtText, whenAr)
	}
	_ = s.repo.SaveNotification(ctx, inv.EmployeeID, branchID, driverTitle, driverBody, "ADVANCE_APPROVED")
	if empToken != "" {
		go service.SendFCMBroadcast([]string{empToken}, driverTitle, driverBody, map[string]string{
			"type":       "ADVANCE_APPROVED",
			"advance_id": inv.ID.String(),
		})
	}

	// 2. Notification ONLY to the branch supervisor(s) of this employee's branch
	supTitle := "تمت الموافقة على سلفة"
	supBody := fmt.Sprintf("تمت الموافقة على السلفة المقدمة من %s بقيمة %s ريال، تُصرف في %s", empName, amtText, whenAr)
	supEmpIDs, supTokens := s.repo.FindBranchSupervisorPushTokens(ctx, branchID)
	if len(supEmpIDs) > 0 {
		if batcher, ok := s.repo.(interface {
			SaveNotificationsBatch(ctx context.Context, empIDs []uuid.UUID, branchID *uuid.UUID, title, body, notifType string) error
		}); ok {
			_ = batcher.SaveNotificationsBatch(ctx, supEmpIDs, branchID, supTitle, supBody, "ADVANCE_APPROVED_SUPERVISOR")
		} else {
			for _, sid := range supEmpIDs {
				_ = s.repo.SaveNotification(ctx, sid, branchID, supTitle, supBody, "ADVANCE_APPROVED_SUPERVISOR")
			}
		}
	} else {
		_ = s.repo.SaveNotification(ctx, inv.EmployeeID, branchID, supTitle, supBody, "ADVANCE_APPROVED_SUPERVISOR")
	}
	if len(supTokens) > 0 {
		go service.SendFCMBroadcast(supTokens, supTitle, supBody, map[string]string{
			"type":       "ADVANCE_APPROVED_SUPERVISOR",
			"advance_id": inv.ID.String(),
		})
	}
}
