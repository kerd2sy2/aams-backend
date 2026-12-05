package work

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// reconcileAppOrdersJSON keeps session.AppOrdersJSON in sync whenever a supervisor/admin edits OrdersCount.
func reconcileAppOrdersJSON(session *WorkSession, newTotal int) {
	if session == nil || session.AppOrdersJSON == "" {
		return
	}
	var items []struct {
		AppType     string `json:"app_type"`
		AppID       string `json:"app_id,omitempty"`
		OrdersCount int    `json:"orders_count"`
	}
	if err := json.Unmarshal([]byte(session.AppOrdersJSON), &items); err != nil || len(items) == 0 {
		return
	}
	if newTotal < 0 {
		newTotal = 0
	}
	if len(items) == 1 {
		items[0].OrdersCount = newTotal
	} else {
		sum := 0
		for _, it := range items {
			if it.OrdersCount > 0 {
				sum += it.OrdersCount
			}
		}
		if sum != newTotal {
			delta := newTotal - sum
			for i := 0; i < len(items) && delta != 0; i++ {
				updated := items[i].OrdersCount + delta
				if updated < 0 {
					delta = updated
					items[i].OrdersCount = 0
				} else {
					items[i].OrdersCount = updated
					delta = 0
				}
			}
		}
	}
	if b, err := json.Marshal(items); err == nil {
		session.AppOrdersJSON = string(b)
	}
}

func (s *workService) UpdateWorkSession(ctx context.Context, sessionID uuid.UUID, req UpdateWorkSessionRequest, adminName string) (*WorkSession, error) {
	if math.IsNaN(req.StartKM) || math.IsInf(req.StartKM, 0) || math.IsNaN(req.EndKM) || math.IsInf(req.EndKM, 0) || math.IsNaN(req.FuelCost) || math.IsInf(req.FuelCost, 0) {
		return nil, errors.New("قيم رقمية غير صالحة")
	}

	var updated *WorkSession
	err := s.repo.ExecInTx(ctx, func(txRepo WorkRepository) error {
		session, err := txRepo.FindByIDForUpdate(ctx, sessionID)
		if err != nil {
			return errors.New("جلسة العمل غير موجودة")
		}

		session.IsEditedBySupervisor = true
		session.EditedByName = adminName

		if req.EmployeeID != "" {
			if empUUID, parseErr := uuid.Parse(req.EmployeeID); parseErr == nil && empUUID != uuid.Nil {
				session.EmployeeID = &empUUID
			}
		}

		if st := req.StartTime.Time(); st != nil && !st.IsZero() {
			session.StartTime = *st
		}
		if et := req.EndTime.Time(); et != nil && !et.IsZero() {
			session.EndTime = et
			if session.Status == "ACTIVE" {
				session.Status = "COMPLETED"
			}
		}

		if session.EndTime != nil && !session.EndTime.IsZero() && session.EndTime.Before(session.StartTime) {
			return errors.New("وقت النهاية يجب أن يكون بعد وقت البداية")
		}

		if req.StartKM > 0 {
			session.StartKM = req.StartKM
		}
		if req.EndKM > 0 {
			session.EndKM = req.EndKM
		}
		if session.EndKM >= session.StartKM {
			session.Distance = session.PriorDistance + (session.EndKM - session.StartKM)
		}
		if len(req.AppOrders) > 0 {
			if b, mErr := json.Marshal(req.AppOrders); mErr == nil {
				session.AppOrdersJSON = string(b)
			}
			if req.AppOrders[0].AppType != "" {
				session.ApplicationType = req.AppOrders[0].AppType
			}
			sum := 0
			for _, ao := range req.AppOrders {
				if ao.OrdersCount > 0 {
					sum += ao.OrdersCount
				}
			}
			session.OrdersCount = sum
		} else if req.OrdersCount >= 0 {
			session.OrdersCount = req.OrdersCount
			reconcileAppOrdersJSON(session, req.OrdersCount)
		}
		if req.FuelCost >= 0 {
			session.FuelCost = req.FuelCost
		}
		if req.ApplicationType != "" {
			session.ApplicationType = req.ApplicationType
		}
		if plate := strings.TrimSpace(req.MotorcycleNumber); plate != "" {
			session.MotorcycleNumber = plate
		}
		if vt := strings.TrimSpace(req.VehicleType); vt != "" {
			session.VehicleType = vt
		}
		if req.Notes != "" {
			session.Notes = req.Notes
		}

		if err := txRepo.Update(ctx, session); err != nil {
			return err
		}
		updated = session
		return nil
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func (s *workService) ReviewSession(ctx context.Context, sessionID uuid.UUID, req ReviewWorkSessionRequest, reviewerID *uuid.UUID, reviewerName string) (*WorkSession, error) {
	if req.OrdersCount != nil && *req.OrdersCount < 0 {
		return nil, errors.New("عدد الطلبات لا يمكن أن يكون سالباً")
	}
	if req.FuelCost != nil && (math.IsNaN(*req.FuelCost) || math.IsInf(*req.FuelCost, 0) || *req.FuelCost < 0) {
		return nil, errors.New("تكلفة البنزين غير صالحة")
	}
	if req.StartKM != nil && (math.IsNaN(*req.StartKM) || math.IsInf(*req.StartKM, 0) || *req.StartKM < 0) {
		return nil, errors.New("قراءة عداد البداية غير صالحة")
	}
	if req.EndKM != nil && (math.IsNaN(*req.EndKM) || math.IsInf(*req.EndKM, 0) || *req.EndKM < 0) {
		return nil, errors.New("قراءة عداد النهاية غير صالحة")
	}

	var session *WorkSession
	var wasReviewed bool
	var bikeChanged bool

	err := s.repo.ExecInTx(ctx, func(txRepo WorkRepository) error {
		lockedSess, err := txRepo.FindByIDForUpdate(ctx, sessionID)
		if err != nil {
			return errors.New("جلسة العمل غير موجودة")
		}
		session = lockedSess
		wasReviewed = session.IsReviewed
		session.IsReviewed = req.IsReviewed
		session.ReviewNotes = req.ReviewNotes
		session.ReviewedBy = reviewerID

		// If session is approved/reviewed by supervisor, ensure it is marked COMPLETED if it was ACTIVE
		if req.IsReviewed && (session.Status == "ACTIVE" || session.EndTime == nil) {
			session.Status = "COMPLETED"
			if session.EndTime == nil {
				now := time.Now()
				session.EndTime = &now
			}
		}

		if len(req.AppOrders) > 0 {
			if b, mErr := json.Marshal(req.AppOrders); mErr == nil {
				session.AppOrdersJSON = string(b)
			}
			if req.AppOrders[0].AppType != "" {
				session.ApplicationType = req.AppOrders[0].AppType
			}
			sum := 0
			for _, ao := range req.AppOrders {
				if ao.OrdersCount < 0 {
					return errors.New("عدد الطلبات لا يمكن أن يكون سالباً")
				}
				sum += ao.OrdersCount
			}
			if session.OriginalOrdersCount == 0 && session.OrdersCount > 0 {
				session.OriginalOrdersCount = session.OrdersCount
			}
			if sum != session.OrdersCount {
				session.IsEditedBySupervisor = true
				if reviewerName != "" {
					session.EditedByName = reviewerName
				}
			}
			session.OrdersCount = sum
		} else if req.OrdersCount != nil {
			if session.OriginalOrdersCount == 0 && session.OrdersCount > 0 {
				session.OriginalOrdersCount = session.OrdersCount
			}
			if *req.OrdersCount != session.OrdersCount {
				session.IsEditedBySupervisor = true
				if reviewerName != "" {
					session.EditedByName = reviewerName
				}
			}
			session.OrdersCount = *req.OrdersCount
			reconcileAppOrdersJSON(session, *req.OrdersCount)
		}
		if req.EndKM != nil {
			if session.OriginalEndKM == 0 && session.EndKM > 0 {
				session.OriginalEndKM = session.EndKM
			}
			if *req.EndKM != session.EndKM {
				session.IsEditedBySupervisor = true
				if reviewerName != "" {
					session.EditedByName = reviewerName
				}
			}
			session.EndKM = *req.EndKM
		}
		if req.StartKM != nil {
			session.StartKM = *req.StartKM
		}
		if req.FuelCost != nil {
			session.FuelCost = *req.FuelCost
		}
		if req.StartTime != nil && req.StartTime.Time() != nil {
			session.StartTime = *req.StartTime.Time()
			session.IsEditedBySupervisor = true
		}
		if req.EndTime != nil && req.EndTime.Time() != nil {
			session.EndTime = req.EndTime.Time()
			session.IsEditedBySupervisor = true
		}
		if req.ApplicationID != nil && *req.ApplicationID != "" {
			session.ApplicationID = *req.ApplicationID
			session.IsEditedBySupervisor = true
			if session.EmployeeID != nil && s.empProvider != nil {
				_ = s.empProvider.UpdateEmployeeOnStartWork(ctx, *session.EmployeeID, *req.ApplicationID, "", "")
			}
		}
		if req.MotorcycleNumber != nil {
			if plate := strings.TrimSpace(*req.MotorcycleNumber); plate != "" && plate != session.MotorcycleNumber {
				session.MotorcycleNumber = plate
				session.IsEditedBySupervisor = true
				if reviewerName != "" {
					session.EditedByName = reviewerName
				}
				bikeChanged = true
			}
		}
		if req.VehicleType != nil {
			if vt := strings.TrimSpace(*req.VehicleType); vt != "" {
				session.VehicleType = vt
			}
		}
		if req.ReviewVideoURL != nil && *req.ReviewVideoURL != "" {
			session.ReviewVideoURL = *req.ReviewVideoURL
		}
		if session.EndKM >= session.StartKM {
			session.Distance = session.PriorDistance + (session.EndKM - session.StartKM)
		}

		if err := txRepo.Update(ctx, session); err != nil {
			return err
		}

		if !wasReviewed && session.IsReviewed && session.EmployeeID != nil && s.empProvider != nil {
			if err := s.empProvider.UpdateEmployeeOnEndWork(ctx, *session.EmployeeID, session.Distance, session.OrdersCount); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Sync vehicle odometer and notify employee after commit
	if !wasReviewed && session.IsReviewed && session.EmployeeID != nil {
		if s.vehicleProvider != nil && session.MotorcycleNumber != "" {
			_ = s.vehicleProvider.UpdateVehicleKM(ctx, session.MotorcycleNumber, session.EndKM)
		}
		if s.empProvider != nil {
			_ = s.empProvider.SendShiftApprovalNotification(ctx, *session.EmployeeID, session.ID, session.OrdersCount, session.FuelCost, reviewerName)
		}
	} else if wasReviewed && session.IsReviewed && (req.EndKM != nil || bikeChanged) && s.vehicleProvider != nil && session.MotorcycleNumber != "" {
		// If supervisor corrected EndKM or Vehicle on an already-reviewed shift, sync the odometer to the corrected vehicle
		_ = s.vehicleProvider.UpdateVehicleKM(ctx, session.MotorcycleNumber, session.EndKM)
	}

	return session, nil
}

func (s *workService) GetSessionByID(ctx context.Context, sessionID uuid.UUID) (*WorkSession, error) {
	return s.repo.FindByID(ctx, sessionID)
}

func (s *workService) GetEmployeeBranchID(ctx context.Context, empID uuid.UUID) *uuid.UUID {
	if s.empProvider == nil {
		return nil
	}
	emp, err := s.empProvider.GetEmployee(ctx, empID)
	if err != nil || emp == nil {
		return nil
	}
	return emp.BranchID
}

func (s *workService) GetActiveSessions(ctx context.Context, branchID *uuid.UUID) ([]WorkSession, error) {
	return s.repo.GetActiveSessions(ctx, branchID)
}

// IWorkContract implementation
func (s *workService) GetActiveSession(ctx context.Context, empID uuid.UUID) (*WorkSessionDTO, error) {
	sess, err := s.repo.FindActiveSessionByEmployeeID(ctx, empID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return toContractDTO(sess), nil
}

func (s *workService) CountTodaySessions(ctx context.Context, empID uuid.UUID) (int64, error) {
	return s.repo.CountTodaySessions(ctx, empID)
}

func toContractDTO(s *WorkSession) *WorkSessionDTO {
	if s == nil {
		return nil
	}
	return &WorkSessionDTO{
		ID:               s.ID,
		EmployeeID:       s.EmployeeID,
		StartTime:        s.StartTime,
		EndTime:          s.EndTime,
		StartKM:          s.StartKM,
		EndKM:            s.EndKM,
		Distance:         s.Distance,
		OrdersCount:      s.OrdersCount,
		FuelCost:         s.FuelCost,
		ApplicationID:    s.ApplicationID,
		ApplicationType:  s.ApplicationType,
		VehicleType:      s.VehicleType,
		MotorcycleNumber: s.MotorcycleNumber,
		Status:           s.Status,
	}
}
