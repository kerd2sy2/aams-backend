package hr_legal

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
)

func (s *hrLegalService) CreateLeaveRequest(ctx context.Context, req CreateLeaveRequestRequest) (*LeaveRequest, error) {
	leaveType := "ANNUAL"
	if req.LeaveType != "" {
		leaveType = req.LeaveType
	}
	t1, err1 := time.Parse("2006-01-02", strings.TrimSpace(req.StartDate))
	t2, err2 := time.Parse("2006-01-02", strings.TrimSpace(req.EndDate))
	if err1 != nil || err2 != nil {
		return nil, errors.New("صيغة تاريخ البداية أو النهاية غير صالحة (المطلوب YYYY-MM-DD)")
	}
	if t2.Before(t1) {
		return nil, errors.New("تاريخ نهاية الإجازة لا يمكن أن يكون قبل تاريخ البداية")
	}
	daysCount := int(math.Round(t2.Sub(t1).Hours()/24)) + 1
	if daysCount <= 0 {
		daysCount = 1
	}

	leave := &LeaveRequest{
		ID:         uuid.New(),
		EmployeeID: req.EmployeeID,
		LeaveType:  leaveType,
		StartDate:  t1.Format("2006-01-02"),
		EndDate:    t2.Format("2006-01-02"),
		DaysCount:  daysCount,
		Reason:     req.Reason,
		Status:     "PENDING",
	}

	if err := s.repo.CreateLeaveRequest(ctx, leave); err != nil {
		return nil, err
	}
	return s.repo.FindLeaveRequestByID(ctx, leave.ID)
}

func (s *hrLegalService) UpdateLeaveRequestStatus(ctx context.Context, id uuid.UUID, req UpdateLeaveRequestStatusRequest) (*LeaveRequest, error) {
	leave, err := s.repo.FindLeaveRequestByID(ctx, id)
	if err != nil {
		return nil, errors.New("طلب الإجازة غير موجود")
	}

	newStatus := strings.ToUpper(strings.TrimSpace(req.Status))
	if newStatus != "PENDING" && newStatus != "APPROVED" && newStatus != "REJECTED" {
		return nil, errors.New("حالة طلب الإجازة غير صالحة")
	}
	leave.Status = newStatus
	if req.ApprovedByName != "" {
		leave.ApprovedByName = req.ApprovedByName
	}

	if err := s.repo.UpdateLeaveRequest(ctx, leave); err != nil {
		return nil, err
	}
	return s.repo.FindLeaveRequestByID(ctx, id)
}

func (s *hrLegalService) DeleteLeaveRequest(ctx context.Context, id uuid.UUID) error {
	return s.repo.DeleteLeaveRequest(ctx, id)
}

func (s *hrLegalService) GetLeaveRequestByID(ctx context.Context, id uuid.UUID) (*LeaveRequest, error) {
	return s.repo.FindLeaveRequestByID(ctx, id)
}

func (s *hrLegalService) GetAllLeaveRequests(ctx context.Context, filter LeaveRequestFilter) ([]LeaveRequest, int64, error) {
	return s.repo.FindLeaveRequests(ctx, filter)
}

func (s *hrLegalService) GetPendingLeaveCount(ctx context.Context, branchID *uuid.UUID) (int64, error) {
	return s.repo.CountPendingLeaveRequests(ctx, branchID)
}
