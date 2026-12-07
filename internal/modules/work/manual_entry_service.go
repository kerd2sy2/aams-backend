package work

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

func normalizeManualAppTypeKey(raw string) string {
	clean := strings.TrimSpace(raw)
	upper := strings.ToUpper(clean)
	switch {
	case strings.Contains(upper, "KEETA") || strings.Contains(clean, "كيتا"):
		return "keeta"
	case strings.Contains(upper, "NINJA") || strings.Contains(clean, "نينجا"):
		return "ninja"
	case strings.Contains(upper, "HUNGER") || strings.Contains(clean, "هنجر") || strings.Contains(clean, "هنقر"):
		return "hungerstation"
	case strings.Contains(upper, "TOYOU") || strings.Contains(upper, "TOYO") || strings.Contains(clean, "تو يو"):
		return "toyou"
	default:
		return strings.ToLower(clean)
	}
}

type manualAppOrderEntry struct {
	AppType     string `json:"app_type"`
	AppID       string `json:"app_id,omitempty"`
	OrdersCount int    `json:"orders_count"`
}

func buildAppOrdersJSON(entries []manualAppOrderEntry) string {
	merged := make([]manualAppOrderEntry, 0, len(entries))
	idxByKey := make(map[string]int, len(entries))
	for _, entry := range entries {
		normType := normalizeManualAppTypeKey(entry.AppType)
		cleanID := strings.TrimSpace(entry.AppID)
		if normType == "" && cleanID == "" {
			continue
		}
		orders := entry.OrdersCount
		if orders < 0 {
			orders = 0
		}
		key := normType + "||" + strings.ToLower(cleanID)
		if idx, exists := idxByKey[key]; exists {
			merged[idx].OrdersCount += orders
			continue
		}
		idxByKey[key] = len(merged)
		merged = append(merged, manualAppOrderEntry{
			AppType:     normType,
			AppID:       cleanID,
			OrdersCount: orders,
		})
	}
	if len(merged) == 0 {
		return ""
	}
	encoded, err := json.Marshal(merged)
	if err != nil {
		return ""
	}
	return string(encoded)
}

func buildSingleAppOrdersJSON(appType, appID string, ordersCount int) string {
	return buildAppOrdersJSON([]manualAppOrderEntry{{
		AppType:     appType,
		AppID:       appID,
		OrdersCount: ordersCount,
	}})
}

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

	// Group entries by date (preserving order) so multiple rows on the same date
	// with different apps/identifiers are intelligently combined into one multi-app WorkSession.
	type dateGroup struct {
		dateStr string
		items   []ManualDailyEntryItem
	}
	groups := make([]dateGroup, 0, len(req.Entries))
	groupIdxByDate := make(map[string]int, len(req.Entries))
	for _, item := range req.Entries {
		dateStr := strings.TrimSpace(item.Date)
		if idx, exists := groupIdxByDate[dateStr]; exists {
			groups[idx].items = append(groups[idx].items, item)
		} else {
			groupIdxByDate[dateStr] = len(groups)
			groups = append(groups, dateGroup{
				dateStr: dateStr,
				items:   []ManualDailyEntryItem{item},
			})
		}
	}

	err = s.repo.ExecInTx(ctx, func(txRepo WorkRepository) error {
		for _, grp := range groups {
			dateStr := grp.dateStr
			parsedDay, parseErr := time.ParseInLocation("2006-01-02", dateStr, riyadh)
			if parseErr != nil {
				return fmt.Errorf("صيغة التاريخ غير صالحة (%s)", dateStr)
			}

			startTime := time.Date(parsedDay.Year(), parsedDay.Month(), parsedDay.Day(), 10, 0, 0, 0, riyadh)
			endTime := time.Date(parsedDay.Year(), parsedDay.Month(), parsedDay.Day(), 22, 0, 0, 0, riyadh)

			// Aggregate orders, distance, fuel, apps/identifiers, and notes across all rows for this date
			totalOrders := 0
			totalDistance := 0.0
			totalFuel := 0.0
			var startKM, endKM float64
			explicitAppID := ""
			explicitAppType := ""
			appEntries := make([]manualAppOrderEntry, 0, len(grp.items))
			noteSet := make(map[string]bool)
			notesList := make([]string, 0, len(grp.items))

			for _, item := range grp.items {
				totalOrders += item.OrdersCount
				totalFuel += item.FuelCost

				itemDist := item.Distance
				if itemDist <= 0 && item.EndKM > item.StartKM {
					itemDist = item.EndKM - item.StartKM
				}
				totalDistance += itemDist
				if startKM == 0 && item.StartKM > 0 {
					startKM = item.StartKM
				}
				if item.EndKM > endKM {
					endKM = item.EndKM
				}

				aID := strings.TrimSpace(item.ApplicationID)
				aType := strings.TrimSpace(item.ApplicationType)
				if explicitAppID == "" && aID != "" {
					explicitAppID = aID
				}
				if explicitAppType == "" && aType != "" {
					explicitAppType = aType
				}

				effID := aID
				if effID == "" {
					effID = emp.ApplicationID
				}
				effType := aType
				if effType == "" {
					effType = emp.ApplicationType
				}
				if effType != "" || effID != "" {
					appEntries = append(appEntries, manualAppOrderEntry{
						AppType:     effType,
						AppID:       effID,
						OrdersCount: item.OrdersCount,
					})
				}

				n := strings.TrimSpace(item.Notes)
				if n != "" && n != "إدخال يدوي من لوحة التحكم" && !noteSet[n] {
					noteSet[n] = true
					notesList = append(notesList, n)
				}
			}

			distance := totalDistance
			if distance > 0 && endKM <= 0 && startKM > 0 {
				endKM = startKM + distance
			} else if distance > 0 && startKM <= 0 && endKM <= 0 {
				endKM = distance
			}

			defaultAppID := explicitAppID
			if defaultAppID == "" {
				defaultAppID = emp.ApplicationID
			}
			defaultAppType := explicitAppType
			if defaultAppType == "" {
				defaultAppType = emp.ApplicationType
			}

			combinedAppOrdersJSON := buildAppOrdersJSON(appEntries)
			noteText := "إدخال يدوي من لوحة التحكم"
			if len(notesList) > 0 {
				noteText = strings.Join(notesList, " | ")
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

				existing.OrdersCount = totalOrders
				existing.Distance = distance
				existing.FuelCost = totalFuel
				if startKM > 0 {
					existing.StartKM = startKM
				}
				if endKM > 0 {
					existing.EndKM = endKM
				}
				// Update identifier/app AND keep app_orders_json in sync so multi-app days are preserved
				if explicitAppID != "" {
					existing.ApplicationID = explicitAppID
				}
				if explicitAppType != "" {
					existing.ApplicationType = explicitAppType
				}
				if combinedAppOrdersJSON != "" {
					existing.AppOrdersJSON = combinedAppOrdersJSON
				} else if explicitAppType != "" || explicitAppID != "" {
					if synced := buildSingleAppOrdersJSON(existing.ApplicationType, existing.ApplicationID, totalOrders); synced != "" {
						existing.AppOrdersJSON = synced
					}
				} else {
					reconcileAppOrdersJSON(existing, totalOrders)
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
					deltaOrders := totalOrders - prevReviewedOrders
					if deltaDist != 0 || deltaOrders != 0 || sameDayActive != nil {
						if err := s.empProvider.UpdateEmployeeOnEndWork(ctx, empUUID, deltaDist, deltaOrders); err != nil {
							return err
						}
					}
				}

				savedSessions = append(savedSessions, *existing)
			} else if sameDayActive != nil {
				// Convert the same-day ACTIVE session directly into COMPLETED + Reviewed
				sameDayActive.EndTime = &endTime
				sameDayActive.OrdersCount = totalOrders
				sameDayActive.Distance = distance
				sameDayActive.FuelCost = totalFuel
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
				if combinedAppOrdersJSON != "" {
					sameDayActive.AppOrdersJSON = combinedAppOrdersJSON
				} else if explicitAppType != "" || explicitAppID != "" || sameDayActive.AppOrdersJSON == "" {
					if synced := buildSingleAppOrdersJSON(sameDayActive.ApplicationType, sameDayActive.ApplicationID, totalOrders); synced != "" {
						sameDayActive.AppOrdersJSON = synced
					}
				} else {
					reconcileAppOrdersJSON(sameDayActive, totalOrders)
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
					if err := s.empProvider.UpdateEmployeeOnEndWork(ctx, empUUID, distance, totalOrders); err != nil {
						return err
					}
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
					OrdersCount:          totalOrders,
					FuelCost:             totalFuel,
					ApplicationID:        defaultAppID,
					ApplicationType:      defaultAppType,
					AppOrdersJSON:        combinedAppOrdersJSON,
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
					OriginalOrdersCount:  totalOrders,
				}

				if err := txRepo.Create(ctx, newSess); err != nil {
					return err
				}

				if s.empProvider != nil {
					if err := s.empProvider.UpdateEmployeeOnEndWork(ctx, empUUID, distance, totalOrders); err != nil {
						return err
					}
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
	var session *WorkSession

	err := s.repo.ExecInTx(ctx, func(txRepo WorkRepository) error {
		lockedSess, err := txRepo.FindByIDForUpdate(ctx, sessionID)
		if err != nil || lockedSess == nil {
			return errors.New("الشفت غير موجود")
		}
		session = lockedSess

		if branchFilter != nil && *branchFilter != uuid.Nil && session.EmployeeID != nil && s.empProvider != nil {
			emp, empErr := s.empProvider.GetEmployee(ctx, *session.EmployeeID)
			if empErr != nil || emp == nil || emp.BranchID == nil || *emp.BranchID != *branchFilter {
				return errors.New("غير مصرح بحذف شفت تابع لفرع آخر")
			}
		}

		rowsAffected, delErr := txRepo.SoftDeleteByIDsWithCount(ctx, []uuid.UUID{sessionID})
		if delErr != nil {
			return delErr
		}
		if rowsAffected == 0 {
			return errors.New("الشفت غير موجود")
		}

		if session.EmployeeID != nil && s.empProvider != nil {
			if strings.EqualFold(session.Status, "ACTIVE") {
				if err := s.empProvider.UpdateEmployeeOnEndWork(ctx, *session.EmployeeID, 0, 0); err != nil {
					return err
				}
			} else if session.IsReviewed && (session.Distance > 0 || session.OrdersCount > 0) {
				if err := s.empProvider.UpdateEmployeeOnEndWork(ctx, *session.EmployeeID, -session.Distance, -session.OrdersCount); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	return session, nil
}


