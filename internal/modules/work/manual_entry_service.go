package work

import (
	"context"
	"errors"
	"fmt"

	"strings"
	"time"

	"github.com/google/uuid"

)

func (s *workService) SaveManualEntries(
	ctx context.Context,
	req ManualWorkEntryRequest,
	reviewerID *uuid.UUID,
	reviewerName string,
) ([]WorkSession, error) {
	empUUID, err := uuid.Parse(req.EmployeeID)
	if err != nil {
		return nil, errors.New("معرف الموظف غير صالح")
	}

	emp, err := s.empProvider.GetEmployee(ctx, empUUID)
	if err != nil || emp == nil {
		return nil, errors.New("الموظف غير موجود")
	}

	var savedSessions []WorkSession

	riyadh := time.FixedZone("Asia/Riyadh", 3*60*60)

	err = s.repo.ExecInTx(ctx, func(txRepo WorkRepository) error {
		for _, item := range req.Entries {
			dateStr := strings.TrimSpace(item.Date)
			parsedDay, parseErr := time.ParseInLocation("2006-01-02", dateStr, riyadh)
			if parseErr != nil {
				return fmt.Errorf("صيغة التاريخ غير صالحة (%s)", dateStr)
			}

			startTime := time.Date(parsedDay.Year(), parsedDay.Month(), parsedDay.Day(), 10, 0, 0, 0, riyadh)
			endTime := time.Date(parsedDay.Year(), parsedDay.Month(), parsedDay.Day(), 22, 0, 0, 0, riyadh)

			distance := item.Distance
			startKM := item.StartKM
			endKM := item.EndKM

			if distance <= 0 && endKM > startKM {
				distance = endKM - startKM
			} else if distance > 0 && endKM <= 0 && startKM > 0 {
				endKM = startKM + distance
			} else if distance > 0 && startKM <= 0 && endKM <= 0 {
				endKM = distance
			}

			explicitAppID := strings.TrimSpace(item.ApplicationID)
			explicitAppType := strings.TrimSpace(item.ApplicationType)
			defaultAppID := explicitAppID
			if defaultAppID == "" {
				defaultAppID = emp.ApplicationID
			}
			defaultAppType := explicitAppType
			if defaultAppType == "" {
				defaultAppType = emp.ApplicationType
			}

			noteText := strings.TrimSpace(item.Notes)
			if noteText == "" {
				noteText = "إدخال يدوي من لوحة التحكم"
			}

			// Check if the employee has an ACTIVE session on this same Riyadh date so we never leave an orphaned ACTIVE row
			var sameDayActive *WorkSession
			if activeSess, actErr := txRepo.FindActiveSessionByEmployeeID(ctx, empUUID); actErr == nil && activeSess != nil {
				if activeSess.StartTime.In(riyadh).Format("2006-01-02") == dateStr {
					sameDayActive = activeSess
				}
			}

			existingList, _ := txRepo.FindCompletedSessionsByEmployeeAndDate(ctx, empUUID, dateStr)
			if len(existingList) > 0 {
				existing := &existingList[0]

				var prevReviewedDist float64
				var prevReviewedOrders int
				for _, sess := range existingList {
					if sess.IsReviewed {
						prevReviewedDist += sess.Distance
						prevReviewedOrders += sess.OrdersCount
					}
				}

				existing.OrdersCount = item.OrdersCount
				reconcileAppOrdersJSON(existing, item.OrdersCount)
				existing.Distance = distance
				existing.FuelCost = item.FuelCost
				if startKM > 0 {
					existing.StartKM = startKM
				}
				if endKM > 0 {
					existing.EndKM = endKM
				}
				// Only update identifier/app on an existing session if explicitly provided for this row
				if explicitAppID != "" {
					existing.ApplicationID = explicitAppID
				}
				if explicitAppType != "" {
					existing.ApplicationType = explicitAppType
				}
				existing.Notes = noteText
				existing.IsReviewed = true
				existing.ReviewedBy = reviewerID
				existing.IsEditedBySupervisor = true
				existing.EditedByName = reviewerName
				if existing.ReviewNotes == "" {
					existing.ReviewNotes = "معتمد عبر الإدخال اليدوي"
				}

				if err := txRepo.Update(ctx, existing); err != nil {
					return err
				}

				// Soft-delete any extra duplicate completed sessions or orphaned active session on the same Riyadh date
				var dupIDs []uuid.UUID
				if len(existingList) > 1 {
					for _, dup := range existingList[1:] {
						dupIDs = append(dupIDs, dup.ID)
					}
				}
				if sameDayActive != nil {
					dupIDs = append(dupIDs, sameDayActive.ID)
				}
				if len(dupIDs) > 0 {
					if err := txRepo.SoftDeleteByIDs(ctx, dupIDs); err != nil {
						return err
					}
				}

				if s.empProvider != nil {
					deltaDist := distance - prevReviewedDist
					deltaOrders := item.OrdersCount - prevReviewedOrders
					if deltaDist != 0 || deltaOrders != 0 || sameDayActive != nil {
						_ = s.empProvider.UpdateEmployeeOnEndWork(ctx, empUUID, deltaDist, deltaOrders)
					}
				}

				savedSessions = append(savedSessions, *existing)
			} else if sameDayActive != nil {
				// Convert the same-day ACTIVE session directly into COMPLETED + Reviewed
				sameDayActive.EndTime = &endTime
				sameDayActive.OrdersCount = item.OrdersCount
				reconcileAppOrdersJSON(sameDayActive, item.OrdersCount)
				sameDayActive.Distance = distance
				sameDayActive.FuelCost = item.FuelCost
				if startKM > 0 {
					sameDayActive.StartKM = startKM
				}
				if endKM > 0 {
					sameDayActive.EndKM = endKM
				}
				if explicitAppID != "" {
					sameDayActive.ApplicationID = explicitAppID
				} else if sameDayActive.ApplicationID == "" {
					sameDayActive.ApplicationID = defaultAppID
				}
				if explicitAppType != "" {
					sameDayActive.ApplicationType = explicitAppType
				} else if sameDayActive.ApplicationType == "" {
					sameDayActive.ApplicationType = defaultAppType
				}
				sameDayActive.Status = "COMPLETED"
				sameDayActive.IsReviewed = true
				sameDayActive.ReviewedBy = reviewerID
				sameDayActive.ReviewNotes = "معتمد عبر الإدخال اليدوي"
				sameDayActive.IsEditedBySupervisor = true
				sameDayActive.EditedByName = reviewerName
				sameDayActive.Notes = noteText

				if err := txRepo.Update(ctx, sameDayActive); err != nil {
					return err
				}

				if s.empProvider != nil {
					_ = s.empProvider.UpdateEmployeeOnEndWork(ctx, empUUID, distance, item.OrdersCount)
				}

				savedSessions = append(savedSessions, *sameDayActive)
			} else {
				newSess := &WorkSession{
					ID:                   uuid.New(),
					EmployeeID:           &empUUID,
					StartTime:            startTime,
					EndTime:              &endTime,
					StartKM:              startKM,
					EndKM:                endKM,
					Distance:             distance,
					OrdersCount:          item.OrdersCount,
					FuelCost:             item.FuelCost,
					ApplicationID:        defaultAppID,
					ApplicationType:      defaultAppType,
					VehicleType:          emp.VehicleType,
					MotorcycleNumber:     emp.MotorcycleNumber,
					Status:               "COMPLETED",
					IsReviewed:           true,
					ReviewedBy:           reviewerID,
					ReviewNotes:          "معتمد عبر الإدخال اليدوي",
					IsEditedBySupervisor: true,
					EditedByName:         reviewerName,
					Notes:                noteText,
					OriginalStartKM:      startKM,
					OriginalEndKM:        endKM,
					OriginalOrdersCount:  item.OrdersCount,
				}

				if err := txRepo.Create(ctx, newSess); err != nil {
					return err
				}

				if s.empProvider != nil {
					_ = s.empProvider.UpdateEmployeeOnEndWork(ctx, empUUID, distance, item.OrdersCount)
				}

				savedSessions = append(savedSessions, *newSess)
			}
		}
		return nil
	})

	if err != nil {
		return nil, err
	}

	return savedSessions, nil
}

func (s *workService) DeleteWorkSession(
	ctx context.Context,
	sessionID uuid.UUID,
	branchFilter *uuid.UUID,
	adminName string,
) (*WorkSession, error) {
	session, err := s.repo.FindByID(ctx, sessionID)
	if err != nil || session == nil {
		return nil, errors.New("الشفت غير موجود")
	}

	if branchFilter != nil && *branchFilter != uuid.Nil && session.EmployeeID != nil && s.empProvider != nil {
		emp, empErr := s.empProvider.GetEmployee(ctx, *session.EmployeeID)
		if empErr != nil || emp == nil || emp.BranchID == nil || *emp.BranchID != *branchFilter {
			return nil, errors.New("غير مصرح بحذف شفت تابع لفرع آخر")
		}
	}

	err = s.repo.ExecInTx(ctx, func(txRepo WorkRepository) error {
		if err := txRepo.SoftDeleteByIDs(ctx, []uuid.UUID{sessionID}); err != nil {
			return err
		}

		if session.EmployeeID != nil && s.empProvider != nil {
			if strings.EqualFold(session.Status, "ACTIVE") {
				_ = s.empProvider.UpdateEmployeeOnEndWork(ctx, *session.EmployeeID, 0, 0)
			} else if session.IsReviewed && (session.Distance > 0 || session.OrdersCount > 0) {
				_ = s.empProvider.UpdateEmployeeOnEndWork(ctx, *session.EmployeeID, -session.Distance, -session.OrdersCount)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	return session, nil
}


