package custody

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
)

const maxCustodySingleAmount = 1_000_000.0

func validateCustodyDate(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) != 10 {
		return "", errors.New("صيغة التاريخ غير صالحة (المطلوب YYYY-MM-DD)")
	}
	if _, err := time.Parse("2006-01-02", trimmed); err != nil {
		return "", errors.New("صيغة التاريخ غير صالحة (المطلوب YYYY-MM-DD)")
	}
	return trimmed, nil
}

func validateCustodyAmount(amount float64, allowZero bool) error {
	if math.IsNaN(amount) || math.IsInf(amount, 0) {
		return errors.New("المبلغ غير صالح")
	}
	if allowZero {
		if amount < 0 {
			return errors.New("لا يمكن إدخال مبلغ سالب")
		}
	} else {
		if amount <= 0 {
			return errors.New("يجب أن يكون المبلغ أكبر من صفر")
		}
	}
	if amount > maxCustodySingleAmount {
		return errors.New("المبلغ يتجاوز الحد الأقصى المسموح به للعملية الواحدة")
	}
	return nil
}

func enforceCustodyBranchMatch(callerBranchID, targetBranchID *uuid.UUID) error {
	if callerBranchID == nil || *callerBranchID == uuid.Nil {
		return nil // Global executive/admin scope
	}
	if targetBranchID == nil || *targetBranchID != *callerBranchID {
		return errors.New("غير مصرح: لا يمكنك الوصول أو التعديل على عهدة فرع آخر")
	}
	return nil
}

// sanitizeImageURL converts raw data:image/... base64 blobs into stored /uploads/custody/... URLs
// and rejects unsafe URI schemes (e.g. javascript:, vbscript:, raw data: fallback).
func (s *custodyService) sanitizeImageURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if strings.HasPrefix(trimmed, "data:image") {
		if s.storage == nil {
			return "", errors.New("خدمة تخزين الصور غير متوفرة")
		}
		savedURL, err := s.storage.SaveBase64Image(trimmed, "custody")
		if err != nil || strings.TrimSpace(savedURL) == "" {
			return "", errors.New("فشل في حفظ الصورة المرفقة")
		}
		return savedURL, nil
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(trimmed, "/uploads/") || strings.HasPrefix(trimmed, "/api/v1/uploads/") ||
		strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") {
		if len(trimmed) > 500 || strings.Contains(trimmed, "..") {
			return "", errors.New("رابط الصورة غير صالح")
		}
		return trimmed, nil
	}
	return "", errors.New("رابط الصورة غير صالح")
}

func (s *custodyService) toResponse(day *CustodyDay) *CustodyDayResponse {
	resp := &CustodyDayResponse{
		ID:             day.ID,
		BranchID:       day.BranchID,
		Date:           day.Date,
		OpeningBalance: day.OpeningBalance,
		AddedAmount:    day.AddedAmount,
		CustodyValue:   day.OpeningBalance + day.AddedAmount,
		ClosingBalance: day.ClosingBalance,
		LedgerImageURL: day.LedgerImageURL,
		Expenses:       make([]CustodyExpenseResponse, 0, len(day.Expenses)),
	}

	var totalExp float64
	for _, e := range day.Expenses {
		if !e.IsExcluded {
			totalExp += e.Amount
			switch e.Category {
			case "fuel":
				resp.Totals.Fuel += e.Amount
			case "internet_advance":
				resp.Totals.InternetAdvance += e.Amount
			case "advance":
				resp.Totals.Advance += e.Amount
			case "license":
				resp.Totals.License += e.Amount
			case "spare_parts":
				resp.Totals.SpareParts += e.Amount
			default:
				resp.Totals.Other += e.Amount
			}
		}
		resp.Expenses = append(resp.Expenses, CustodyExpenseResponse{
			ID:                e.ID,
			CustodyDayID:      e.CustodyDayID,
			Category:          e.Category,
			Amount:            e.Amount,
			RecipientName:     e.RecipientName,
			ExportNumber:      e.ExportNumber,
			IsExcluded:        e.IsExcluded,
			ImageURL:          e.ImageURL,
			CreatedByName:     e.CreatedByName,
			CreatedByUsername: e.CreatedByUsername,
			CreatedAt:         e.CreatedAt,
		})
	}
	resp.TotalExpenses = totalExp
	resp.ClosingBalance = resp.CustodyValue - totalExp
	resp.CreatedAt = day.CreatedAt

	return resp
}

func (s *custodyService) sumExpenses(day *CustodyDay) float64 {
	var total float64
	for _, e := range day.Expenses {
		if !e.IsExcluded {
			total += e.Amount
		}
	}
	return total
}

func (s *custodyService) recomputeClosing(day *CustodyDay) {
	day.ClosingBalance = (day.OpeningBalance + day.AddedAmount) - s.sumExpenses(day)
}

func (s *custodyService) cascadeRecalculateChainWithRepo(ctx context.Context, repo CustodyRepository, branchID *uuid.UUID, fromDate string) (*CustodyDay, error) {
	days, err := repo.FindDaysFrom(ctx, branchID, fromDate)
	if err != nil {
		return nil, err
	}
	if len(days) == 0 {
		return nil, nil
	}

	var prevClosing float64
	hasPrev := false
	if prev, errPrev := repo.FindPreviousDay(ctx, branchID, days[0].Date); errPrev == nil && prev != nil {
		s.recomputeClosing(prev)
		prevClosing = prev.ClosingBalance
		hasPrev = true
	}

	for i := range days {
		day := &days[i]
		oldOpening := day.OpeningBalance
		oldClosing := day.ClosingBalance
		if hasPrev {
			day.OpeningBalance = prevClosing
		}
		s.recomputeClosing(day)
		if day.OpeningBalance != oldOpening || day.ClosingBalance != oldClosing {
			if err := repo.UpdateDay(ctx, day); err != nil {
				return nil, err
			}
		}
		prevClosing = day.ClosingBalance
		hasPrev = true
	}
	return &days[0], nil
}

func formatCustodyMethodSuffix(method string) string {
	switch strings.ToLower(strings.TrimSpace(method)) {
	case "transfer":
		return " (تحويل بنكي)"
	case "cash":
		return " (نقدي)"
	default:
		return ""
	}
}
