package work

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"

	legacyService "delivery-backend/internal/service"
)

func (a *gormEmployeeAdapter) SendShiftStartedNotificationToSupervisor(ctx context.Context, empID uuid.UUID, session *WorkSession, previousMotorcycle string) error {
	sessionCopy := *session
	prevBike := strings.TrimSpace(previousMotorcycle)
	go func() {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("🚨 [WORK MODULE] Recovered panic in SendShiftStartedNotificationToSupervisor: %v", rec)
			}
		}()

		bgCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()

		info, err := a.loadNotifyEmpContext(bgCtx, empID, sessionCopy.MotorcycleNumber)
		if err != nil || info == nil {
			return
		}

		sid := sessionCopy.ID.String()
		startTitle := "بدء وردية مندوب"
		var startBody string
		if info.KeyNum != "" && info.BikeNum != "" {
			startBody = fmt.Sprintf("بدأ المندوب %s الوردية - مفتاح %s | دباب %s", info.Name, info.KeyNum, info.BikeNum)
		} else if info.KeyNum != "" {
			startBody = fmt.Sprintf("بدأ المندوب %s الوردية - مفتاح رقم %s", info.Name, info.KeyNum)
		} else if info.BikeNum != "" {
			startBody = fmt.Sprintf("بدأ المندوب %s الوردية - دباب رقم %s", info.Name, info.BikeNum)
		} else {
			startBody = fmt.Sprintf("بدأ المندوب %s الوردية الآن", info.Name)
		}

		a.notifyBranchSupervisors(bgCtx, info.BranchID, startTitle, startBody, "SHIFT_STARTED", map[string]string{
			"type":         "SHIFT_STARTED",
			"employee_id":  empID.String(),
			"employeeName": info.Name,
			"keyNumber":    info.KeyNum,
			"key_number":   info.KeyNum,
			"bikeNumber":   info.BikeNum,
			"sessionId":    sid,
			"session_id":   sid,
		})

		currCompact := normalizeBikePlateCompact(sessionCopy.MotorcycleNumber)
		prevCompact := normalizeBikePlateCompact(prevBike)
		if prevCompact != "" && currCompact != "" && prevCompact != currCompact {
			bikeTitle := "تغيير دباب مندوب"
			bikeBody := fmt.Sprintf("قام المندوب %s بتغيير الدباب من %s إلى %s", info.Name, prevBike, info.BikeNum)
			a.notifyBranchSupervisors(bgCtx, info.BranchID, bikeTitle, bikeBody, "MOTORCYCLE_CHANGED", map[string]string{
				"type":                 "MOTORCYCLE_CHANGED",
				"employee_id":          empID.String(),
				"employeeName":         info.Name,
				"keyNumber":            info.KeyNum,
				"key_number":           info.KeyNum,
				"bikeNumber":           info.BikeNum,
				"previous_motorcycle":  prevBike,
				"new_motorcycle":       info.BikeNum,
				"sessionId":            sid,
				"session_id":           sid,
			})
		}
	}()

	return nil
}

func (a *gormEmployeeAdapter) SendShiftEndedNotificationToSupervisor(ctx context.Context, empID uuid.UUID, session *WorkSession) error {
	sessionCopy := *session
	go func() {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("🚨 [WORK MODULE] Recovered panic in SendShiftEndedNotificationToSupervisor: %v", rec)
			}
		}()

		bgCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()

		info, err := a.loadNotifyEmpContext(bgCtx, empID, sessionCopy.MotorcycleNumber)
		if err != nil || info == nil {
			return
		}

		title := "إنهاء وردية مندوب"
		var body string
		if info.KeyNum != "" {
			body = fmt.Sprintf("أنهى المندوب %s - مفتاح رقم %s", info.Name, info.KeyNum)
		} else if info.BikeNum != "" {
			body = fmt.Sprintf("أنهى المندوب %s - دباب رقم %s", info.Name, info.BikeNum)
		} else {
			body = fmt.Sprintf("أنهى المندوب %s الشفت وبانتظار الاعتماد", info.Name)
		}

		sid := sessionCopy.ID.String()
		a.notifyBranchSupervisors(bgCtx, info.BranchID, title, body, "SHIFT_COMPLETED_PENDING_REVIEW", map[string]string{
			"type":         "SHIFT_COMPLETED_PENDING_REVIEW",
			"employee_id":  empID.String(),
			"employeeName": info.Name,
			"keyNumber":    info.KeyNum,
			"key_number":   info.KeyNum,
			"bikeNumber":   info.BikeNum,
			"sessionId":    sid,
			"session_id":   sid,
			"ordersCount":  fmt.Sprintf("%d", sessionCopy.OrdersCount),
			"distance":     fmt.Sprintf("%.1f", sessionCopy.Distance),
		})
	}()

	return nil
}

func (a *gormEmployeeAdapter) SendShiftStartedBySupervisorToEmployee(ctx context.Context, empID uuid.UUID, sessionID uuid.UUID, supervisorName, motorcycleNumber string) error {
	cleanSup := strings.TrimSpace(supervisorName)
	cleanBike := strings.TrimSpace(motorcycleNumber)
	sid := sessionID.String()

	go func() {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("🚨 [WORK MODULE] Recovered panic in SendShiftStartedBySupervisorToEmployee: %v", rec)
			}
		}()

		bgCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		var emp struct {
			PushToken string     `gorm:"column:push_token"`
			BranchID  *uuid.UUID `gorm:"column:branch_id"`
		}
		if err := a.db.WithContext(bgCtx).Table("employees").Select("push_token, branch_id").Where("id = ? AND deleted_at IS NULL", empID).First(&emp).Error; err != nil {
			return
		}

		title := "تم بدء الشفت"
		body := "تم بدء الشفت بواسطة المشرف"
		if cleanSup != "" && cleanBike != "" {
			body = fmt.Sprintf("تم بدء الشفت بواسطة المشرف %s (الدباب: %s)", cleanSup, cleanBike)
		} else if cleanSup != "" {
			body = fmt.Sprintf("تم بدء الشفت بواسطة المشرف %s", cleanSup)
		} else if cleanBike != "" {
			body = fmt.Sprintf("تم بدء الشفت بواسطة المشرف (الدباب: %s)", cleanBike)
		}

		notifRecord := map[string]interface{}{
			"id":          uuid.New(),
			"employee_id": empID,
			"branch_id":   emp.BranchID,
			"title":       title,
			"message":     body,
			"type":        "SHIFT_STARTED_BY_SUPERVISOR",
			"status":      "unread",
			"created_at":  time.Now(),
		}
		_ = a.db.WithContext(bgCtx).Table("notifications").Create(&notifRecord).Error

		if strings.TrimSpace(emp.PushToken) != "" {
			legacyService.SendFCMBroadcast([]string{strings.TrimSpace(emp.PushToken)}, title, body, map[string]string{
				"type":       "SHIFT_STARTED_BY_SUPERVISOR",
				"session_id": sid,
				"bikeNumber": cleanBike,
			})
		}
	}()
	return nil
}
