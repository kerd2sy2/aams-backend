package hr_legal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"delivery-backend/internal/service"
)

// Per-employee sharded mutex prevents TOCTOU race conditions on the 300 SAR/month & internet advance limits.
var advanceRequestLocks [64]sync.Mutex

const (
	DriverMonthlyAdvanceLimit = 300.0
	InternetAdvanceAmount     = 100.0
)

type CreateMyAdvanceRequest struct {
	Type   string   `json:"type"`
	Amount float64  `json:"amount"`
	Notes  string   `json:"notes"`
	Images []string `json:"images"`
}

type MyAdvancesResponse struct {
	MonthlyLimit          float64                 `json:"monthly_limit"`
	UsedThisMonth         float64                 `json:"used_this_month"`
	RemainingThisMonth    float64                 `json:"remaining_this_month"`
	ApprovedThisMonth     float64                 `json:"approved_this_month"`
	InternetUsedThisMonth bool                    `json:"internet_used_this_month"`
	CurrentMonth          string                  `json:"current_month"`
	Data                  []InvestigationResponse `json:"data"`
}

func resolveAuthenticatedEmployeeID(c *gin.Context) (uuid.UUID, bool) {
	if raw, ok := c.Get("employee_id"); ok && raw != nil {
		if id, ok := raw.(uuid.UUID); ok && id != uuid.Nil {
			return id, true
		}
	}
	if raw, ok := c.Get("user_id"); ok && raw != nil {
		if id, ok := raw.(uuid.UUID); ok && id != uuid.Nil {
			return id, true
		}
	}
	return uuid.Nil, false
}

func isAdvanceInMonth(inv Investigation, monthKey string) bool {
	if dm := strings.TrimSpace(inv.DeductionMonth); dm != "" {
		return dm == monthKey
	}
	return inv.CreatedAt.In(time.Local).Format("2006-01") == monthKey
}

func (s *hrLegalService) GetMyAdvances(ctx context.Context, empID uuid.UUID) (*MyAdvancesResponse, error) {
	list, err := s.repo.FindEmployeeAdvances(ctx, empID)
	if err != nil {
		return nil, err
	}

	monthKey := time.Now().In(time.Local).Format("2006-01")
	var usedThisMonth float64
	var approvedThisMonth float64
	internetUsedThisMonth := false
	items := make([]InvestigationResponse, 0, len(list))

	for i := range list {
		inv := list[i]
		items = append(items, *s.toInvestigationResponse(&inv))
		amt := 0.0
		if inv.Amount != nil && *inv.Amount > 0 {
			amt = *inv.Amount
		}
		if !isAdvanceInMonth(inv, monthKey) {
			continue
		}
		st := strings.ToLower(strings.TrimSpace(inv.Status))
		if inv.Type == "advance" && st != "rejected" {
			usedThisMonth += amt
		}
		if inv.Type == "internet_advance" && st != "rejected" {
			internetUsedThisMonth = true
		}
		// Only actually DISBURSED personal advances are deducted from Expected Salary (internet_advance is never deducted)
		if inv.Type == "advance" && st == "disbursed" {
			approvedThisMonth += amt
		}
	}

	remaining := math.Max(0, DriverMonthlyAdvanceLimit-usedThisMonth)
	return &MyAdvancesResponse{
		MonthlyLimit:          DriverMonthlyAdvanceLimit,
		UsedThisMonth:         usedThisMonth,
		RemainingThisMonth:    remaining,
		ApprovedThisMonth:     approvedThisMonth,
		InternetUsedThisMonth: internetUsedThisMonth,
		CurrentMonth:          monthKey,
		Data:                  items,
	}, nil
}

func isAllowedPersonalAdvanceAmount(amt float64) bool {
	return amt == 50 || amt == 100 || amt == 200 || amt == 300
}

func (s *hrLegalService) RequestMyAdvance(ctx context.Context, empID uuid.UUID, req CreateMyAdvanceRequest) (*InvestigationResponse, error) {
	lockIdx := empID[0] & 63
	advanceRequestLocks[lockIdx].Lock()
	defer advanceRequestLocks[lockIdx].Unlock()

	advType := strings.ToLower(strings.TrimSpace(req.Type))
	if advType == "" {
		advType = "advance"
	}
	if advType != "advance" && advType != "internet_advance" {
		return nil, errors.New("نوع السلفة غير صالح")
	}

	summary, err := s.GetMyAdvances(ctx, empID)
	if err != nil {
		return nil, err
	}

	var amt float64
	var cleanImages []string
	for _, img := range req.Images {
		if u := strings.TrimSpace(img); u != "" {
			if len(u) > 500 || strings.Contains(strings.ToLower(u), "javascript:") {
				return nil, errors.New("رابط الصورة المرفقة غير صالح")
			}
			cleanImages = append(cleanImages, u)
			if len(cleanImages) > 10 {
				return nil, errors.New("الحد الأقصى للصور المرفقة 10 صور")
			}
		}
	}
	cleanNotes := strings.TrimSpace(req.Notes)
	if len([]rune(cleanNotes)) > 1000 {
		cleanNotes = string([]rune(cleanNotes)[:1000])
	}

	if advType == "internet_advance" {
		if summary.InternetUsedThisMonth {
			return nil, errors.New("لقد قمت بطلب أو استلام سلفة الإنترنت لهذا الشهر مسبقاً")
		}
		if len(cleanImages) == 0 {
			return nil, errors.New("يرجى إرفاق صورة (سكرين شوت) تثبت انتهاء باقة الإنترنت")
		}
		amt = InternetAdvanceAmount
	} else {
		amt = req.Amount
		if !isAllowedPersonalAdvanceAmount(amt) {
			return nil, errors.New("فئات السلفة الشخصية المسموحة فقط: 50، 100، 200، 300 ريال (بدون فكة)")
		}
		if amt > DriverMonthlyAdvanceLimit || amt > summary.RemainingThisMonth {
			if summary.RemainingThisMonth <= 0 {
				return nil, fmt.Errorf("لقد استنفدت الحد الأقصى للسلفة هذا الشهر (%.0f ريال) — يمكن للإدارة فقط زيادة المبلغ", DriverMonthlyAdvanceLimit)
			}
			return nil, fmt.Errorf("الحد الأقصى للسلفة %.0f ريال شهرياً — المتبقي لك هذا الشهر %.0f ريال فقط", DriverMonthlyAdvanceLimit, summary.RemainingThisMonth)
		}
	}

	empName := ""
	nationalID := ""
	var empBranchID *uuid.UUID
	if empInfo, err := s.repo.GetEmployeeInfo(ctx, empID); err == nil && empInfo != nil {
		empName = empInfo.Name
		nationalID = empInfo.NationalID
		empBranchID = empInfo.BranchID
	}

	supervisorAdminID, err := s.repo.FindDefaultAdminForBranch(ctx, empBranchID)
	if err != nil {
		return nil, err
	}

	imagesJSON := "[]"
	if len(cleanImages) > 0 {
		if b, mErr := json.Marshal(cleanImages); mErr == nil {
			imagesJSON = string(b)
		}
	}

	monthKey := time.Now().In(time.Local).Format("2006-01")
	isGuilty := false
	inv := &Investigation{
		ID:             uuid.New(),
		EmployeeID:     empID,
		EmployeeName:   empName,
		NationalID:     nationalID,
		SupervisorID:   supervisorAdminID,
		SupervisorName: "طلب من المندوب (التطبيق)",
		Type:           advType,
		Amount:         &amt,
		Notes:          cleanNotes,
		DeductionMonth: monthKey,
		IsGuilty:       &isGuilty,
		Status:         "pending",
		Questions:      "[]",
		Answers:        "[]",
		Items:          "[]",
		Images:         imagesJSON,
	}

	if err := s.repo.CreateInvestigation(ctx, inv); err != nil {
		return nil, err
	}
	return s.toInvestigationResponse(inv), nil
}

func (h *HRLegalHandler) GetMyAdvances(c *gin.Context) {
	empID, ok := resolveAuthenticatedEmployeeID(c)
	if !ok {
		// Pure Admin accounts (e.g. SUPER_ADMIN / developer with no linked employee row)
		// are validly authenticated; return empty advances instead of 401 so mobile clients never force-logout.
		if _, hasAdmin := c.Get("admin_id"); hasAdmin {
			c.JSON(http.StatusOK, &MyAdvancesResponse{
				Data:               []InvestigationResponse{},
				MonthlyLimit:       DriverMonthlyAdvanceLimit,
				RemainingThisMonth: DriverMonthlyAdvanceLimit,
			})
			return
		}
		c.JSON(http.StatusUnauthorized, gin.H{"error": "غير مصرح"})
		return
	}
	resp, err := h.svc.GetMyAdvances(c.Request.Context(), empID)
	if err != nil {
		log.Printf("[HRLegal] GetMyAdvances error: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر تحميل طلبات السلف"})
		return
	}
	c.JSON(http.StatusOK, resp)
}

func (h *HRLegalHandler) RequestMyAdvance(c *gin.Context) {
	empID, ok := resolveAuthenticatedEmployeeID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "غير مصرح"})
		return
	}
	var req CreateMyAdvanceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات الطلب غير صالحة"})
		return
	}
	resp, err := h.svc.RequestMyAdvance(c.Request.Context(), empID, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, resp)
}

func (s *hrLegalService) DisburseAdvance(ctx context.Context, id uuid.UUID, supervisorID uuid.UUID, supervisorName string) (*InvestigationResponse, error) {
	supName := strings.TrimSpace(supervisorName)
	if supName == "" {
		supName = "المشرف"
	}
	var updated *Investigation
	err := s.repo.WithTransaction(ctx, func(txRepo HRLegalRepository) error {
		inv, err := txRepo.FindInvestigationByIDForUpdate(ctx, id)
		if err != nil {
			return ErrInvestigationNotFound
		}
		if inv.Type != "advance" && inv.Type != "internet_advance" {
			return errors.New("هذا السجل ليس طلب سلفة")
		}
		st := strings.ToLower(strings.TrimSpace(inv.Status))
		if st == "disbursed" {
			return errors.New("تم صرف هذه السلفة مسبقاً")
		}
		if st != "approved" {
			return errors.New("لا يمكن الصرف قبل موافقة الإدارة على السلفة")
		}

		now := time.Now()
		inv.Status = "disbursed"
		inv.DisbursedBy = &supervisorID
		inv.DisbursedByName = supName
		inv.DisbursedAt = &now
		inv.DeductionMonth = now.In(time.Local).Format("2006-01")

		if err := txRepo.UpdateInvestigation(ctx, inv); err != nil {
			return err
		}
		updated = inv
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Send 4-language disbursement confirmation notification ONLY to the driver
	_, branchID, empToken, empLang := s.repo.FindEmployeePushInfo(ctx, updated.EmployeeID)
	amt := 0.0
	if updated.Amount != nil {
		amt = *updated.Amount
	}
	amtText := fmt.Sprintf("%.0f", amt)
	if amt != math.Trunc(amt) {
		amtText = fmt.Sprintf("%.2f", amt)
	}

	var title, body string
	switch empLang {
	case "en":
		title = "Financial Advance Received"
		body = fmt.Sprintf("You have received %s SAR financial advance from supervisor %s.", amtText, supName)
	case "ur":
		title = "پیشگی رقم موصول ہو گئی"
		body = fmt.Sprintf("آپ نے سپروائزر %s سے %s ریال پیشگی رقم وصول کر لی ہے۔", supName, amtText)
	case "bn":
		title = "অগ্রিম গ্রহণ সম্পন্ন হয়েছে"
		body = fmt.Sprintf("আপনি সুপারভাইজার %s এর কাছ থেকে %s রিয়াল অগ্রিম গ্রহণ করেছেন।", supName, amtText)
	default:
		title = "تم استلام السلفة"
		body = fmt.Sprintf("لقد استلمت مبلغ %s ريال سلفة مالية من المشرف %s", amtText, supName)
	}

	_ = s.repo.SaveNotification(ctx, updated.EmployeeID, branchID, title, body, "ADVANCE_APPROVED")
	if empToken != "" {
		go service.SendFCMBroadcast([]string{empToken}, title, body, map[string]string{
			"type":       "ADVANCE_DISBURSED",
			"advance_id": updated.ID.String(),
		})
	}

	return s.toInvestigationResponse(updated), nil
}

func (h *HRLegalHandler) DisburseAdvance(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف غير صالح"})
		return
	}
	if _, ok := h.verifyInvestigationBranchAccess(c, id); !ok {
		return
	}
	var supID uuid.UUID
	if v, ok := c.Get("admin_id"); ok {
		if u, ok := v.(uuid.UUID); ok {
			supID = u
		}
	}
	if supID == uuid.Nil {
		if v, ok := c.Get("employee_id"); ok {
			if u, ok := v.(uuid.UUID); ok {
				supID = u
			}
		}
	}
	supName := strings.TrimSpace(c.GetString("admin_name"))
	if supName == "" {
		supName = strings.TrimSpace(c.GetString("user_name"))
	}

	resp, err := h.svc.DisburseAdvance(c.Request.Context(), id, supID, supName)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, resp)
}
