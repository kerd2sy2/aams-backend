package hr_legal

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
)

func (s *hrLegalService) CreateViolation(ctx context.Context, req CreateTrafficViolationRequest) (*TrafficViolation, error) {
	if math.IsNaN(req.Amount) || math.IsInf(req.Amount, 0) || req.Amount <= 0 {
		return nil, errors.New("قيمة المخالفة يجب أن تكون أكبر من صفر")
	}
	status := "RECORDED"
	if req.Status != "" {
		status = req.Status
	}

	var paidAmount float64
	if req.PaidAmount != nil {
		if math.IsNaN(*req.PaidAmount) || math.IsInf(*req.PaidAmount, 0) || *req.PaidAmount < 0 || *req.PaidAmount > req.Amount {
			return nil, errors.New("المبلغ المسدد غير صالح")
		}
		paidAmount = *req.PaidAmount
	}

	var violationDate time.Time
	if req.ViolationDate != "" {
		if t, err := time.Parse("2006-01-02", req.ViolationDate); err == nil {
			violationDate = t
		}
	}

	branchID := req.BranchID
	if branchID == nil && req.EmployeeID != nil {
		if empInfo, err := s.repo.GetEmployeeInfo(ctx, *req.EmployeeID); err == nil && empInfo != nil {
			branchID = empInfo.BranchID
		}
	}

	recordType := strings.ToUpper(strings.TrimSpace(req.RecordType))
	if recordType != "PENALTY" && recordType != "TRAFFIC" {
		if strings.HasPrefix(strings.ToUpper(req.ViolationNumber), "PEN-") {
			recordType = "PENALTY"
		} else {
			recordType = "TRAFFIC"
		}
	}

	v := &TrafficViolation{
		ID:              uuid.New(),
		ViolationNumber: req.ViolationNumber,
		EmployeeID:      req.EmployeeID,
		VehiclePlate:    req.VehiclePlate,
		Amount:          req.Amount,
		PaidAmount:      paidAmount,
		Reason:          req.Reason,
		ViolationDate:   violationDate,
		City:            req.City,
		Status:          status,
		RecordType:      recordType,
		BranchID:        branchID,
		Notes:           req.Notes,
	}

	appendViolationHistoryStep(
		v,
		"RECORDED",
		"تم تسجيل الخصم",
		fmt.Sprintf("المبلغ: %.0f ر.س", req.Amount),
		req.Amount,
	)

	if err := s.repo.CreateViolation(ctx, v); err != nil {
		return nil, err
	}

	created, err := s.repo.FindViolationByID(ctx, v.ID)
	if err == nil && created != nil {
		s.sendViolationNotification(ctx, created, false, 0)
	}
	return created, err
}

func (s *hrLegalService) UpdateViolation(ctx context.Context, id uuid.UUID, req UpdateTrafficViolationRequest) (*TrafficViolation, error) {
	if req.Amount != nil && (math.IsNaN(*req.Amount) || math.IsInf(*req.Amount, 0) || *req.Amount <= 0) {
		return nil, errors.New("قيمة المخالفة يجب أن تكون أكبر من صفر")
	}
	if req.PaidAmount != nil && (math.IsNaN(*req.PaidAmount) || math.IsInf(*req.PaidAmount, 0) || *req.PaidAmount < 0) {
		return nil, errors.New("المبلغ المسدد غير صالح")
	}
	if req.AddPayment != nil && (math.IsNaN(*req.AddPayment) || math.IsInf(*req.AddPayment, 0) || *req.AddPayment <= 0) {
		return nil, errors.New("قيمة الدفعة المضافة غير صالحة")
	}

	var paymentAdded float64
	err := s.repo.WithTransaction(ctx, func(txRepo HRLegalRepository) error {
		v, err := txRepo.FindViolationByIDForUpdate(ctx, id)
		if err != nil {
			return errors.New("المخالفة غير موجودة")
		}

		oldAmount := v.Amount
		oldPaid := v.PaidAmount
		oldStatus := v.Status
		oldReason := v.Reason
		oldNotes := v.Notes

		if req.ViolationNumber != nil {
			v.ViolationNumber = *req.ViolationNumber
		}
		if req.EmployeeID != nil {
			v.EmployeeID = req.EmployeeID
			if v.BranchID == nil {
				if empInfo, err := txRepo.GetEmployeeInfo(ctx, *req.EmployeeID); err == nil && empInfo != nil {
					v.BranchID = empInfo.BranchID
				}
			}
		}
		if req.VehiclePlate != nil {
			v.VehiclePlate = *req.VehiclePlate
		}
		if req.Amount != nil {
			v.Amount = *req.Amount
		}
		if req.PaidAmount != nil {
			if *req.PaidAmount > v.Amount {
				return errors.New("المبلغ المسدد لا يمكن أن يتجاوز قيمة المخالفة")
			}
			if *req.PaidAmount > v.PaidAmount {
				paymentAdded = *req.PaidAmount - v.PaidAmount
			}
			v.PaidAmount = *req.PaidAmount
		}
		if req.AddPayment != nil && *req.AddPayment > 0 {
			v.PaidAmount += *req.AddPayment
			paymentAdded = *req.AddPayment
			if v.PaidAmount >= v.Amount && v.Amount > 0 {
				v.PaidAmount = v.Amount
				v.Status = "DEDUCTED"
			} else if v.PaidAmount > 0 {
				v.Status = "PARTIAL"
			}
		}
		if req.Reason != nil {
			v.Reason = *req.Reason
		}
		if req.ViolationDate != nil && *req.ViolationDate != "" {
			if t, err := time.Parse("2006-01-02", *req.ViolationDate); err == nil {
				v.ViolationDate = t
			}
		}
		if req.City != nil {
			v.City = *req.City
		}
		if req.Status != nil {
			v.Status = *req.Status
			if (*req.Status == "DEDUCTED" || *req.Status == "PAID") && v.PaidAmount < v.Amount {
				paymentAdded = v.Amount - v.PaidAmount
				v.PaidAmount = v.Amount
			} else if *req.Status == "RECORDED" {
				v.PaidAmount = 0
			}
		}
		if req.RecordType != nil {
			rt := strings.ToUpper(strings.TrimSpace(*req.RecordType))
			if rt == "PENALTY" || rt == "TRAFFIC" {
				v.RecordType = rt
			}
		}
		if req.Notes != nil {
			v.Notes = *req.Notes
		}

		// Ensure legacy violations get an initial recorded step before appending edits
		if strings.TrimSpace(v.HistoryLog) == "" || strings.TrimSpace(v.HistoryLog) == "[]" {
			appendViolationHistoryStep(
				v,
				"RECORDED",
				"تم تسجيل الخصم",
				fmt.Sprintf("المبلغ: %.0f ر.س", oldAmount),
				oldAmount,
			)
		}

		if v.Amount != oldAmount {
			appendViolationHistoryStep(
				v,
				"AMOUNT_UPDATED",
				"تم تعديل قيمة الخصم",
				fmt.Sprintf("من %.0f إلى %.0f ر.س", oldAmount, v.Amount),
				v.Amount,
			)
		}
		if paymentAdded > 0 {
			rem := math.Max(0, v.Amount-v.PaidAmount)
			if rem <= 0 {
				appendViolationHistoryStep(
					v,
					"DEDUCTED",
					"تم خصم كامل المبلغ",
					fmt.Sprintf("دفعة %.0f ر.س • اكتمل الخصم", paymentAdded),
					paymentAdded,
				)
			} else {
				appendViolationHistoryStep(
					v,
					"PAYMENT",
					"تم خصم دفعة جزئية",
					fmt.Sprintf("خصم %.0f ر.س • المتبقي %.0f ر.س", paymentAdded, rem),
					paymentAdded,
				)
			}
		} else if v.PaidAmount < oldPaid && v.Status == "RECORDED" {
			appendViolationHistoryStep(
				v,
				"STATUS_CHANGED",
				"تم إعادة الحالة إلى مسجل",
				"تم تصفير المبلغ المخصوم",
				0,
			)
		} else if v.Status != oldStatus {
			appendViolationHistoryStep(
				v,
				"STATUS_CHANGED",
				"تم تغيير الحالة",
				fmt.Sprintf("الحالة الجديدة: %s", violationStatusArabicLabel(v.Status)),
				0,
			)
		}
		if strings.TrimSpace(v.Reason) != strings.TrimSpace(oldReason) {
			appendViolationHistoryStep(v, "REASON_UPDATED", "تم تعديل السبب", v.Reason, 0)
		}
		if strings.TrimSpace(v.Notes) != strings.TrimSpace(oldNotes) && strings.TrimSpace(v.Notes) != "" {
			appendViolationHistoryStep(v, "NOTE_UPDATED", "تم تحديث التقرير", v.Notes, 0)
		}

		return txRepo.UpdateViolation(ctx, v)
	})
	if err != nil {
		return nil, err
	}

	updated, err := s.repo.FindViolationByID(ctx, id)
	if err == nil && updated != nil && paymentAdded > 0 {
		s.sendViolationNotification(ctx, updated, true, paymentAdded)
	}
	return updated, err
}

func (s *hrLegalService) DeleteViolation(ctx context.Context, id uuid.UUID) error {
	return s.repo.DeleteViolation(ctx, id)
}

func (s *hrLegalService) GetViolationByID(ctx context.Context, id uuid.UUID) (*TrafficViolation, error) {
	return s.repo.FindViolationByID(ctx, id)
}

func (s *hrLegalService) GetAllViolations(ctx context.Context, filter TrafficViolationFilter, adminBranchID *uuid.UUID) ([]TrafficViolation, int64, float64, float64, error) {
	if adminBranchID != nil {
		filter.BranchID = adminBranchID
	}
	return s.repo.FindViolations(ctx, filter)
}
