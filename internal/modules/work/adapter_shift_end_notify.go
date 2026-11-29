package work

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"

	
	legacyService "delivery-backend/internal/service"
)

type notifyEmpContext struct {
	Name      string
	KeyNum    string
	BikeNum   string
	BranchID  *uuid.UUID
}

func normalizeBikePlateCompact(plate string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(plate), " ", ""))
}

func (a *gormEmployeeAdapter) loadNotifyEmpContext(ctx context.Context, empID uuid.UUID, sessionBike string) (*notifyEmpContext, error) {
	var emp struct {
		Name             string     `gorm:"column:name"`
		KeyNumber        string     `gorm:"column:key_number"`
		EmployeeNumber   string     `gorm:"column:employee_number"`
		MotorcycleNumber string     `gorm:"column:motorcycle_number"`
		BranchID         *uuid.UUID `gorm:"column:branch_id"`
	}
	if err := a.db.WithContext(ctx).Table("employees").Where("id = ? AND deleted_at IS NULL", empID).First(&emp).Error; err != nil {
		return nil, err
	}

	empName := strings.TrimSpace(emp.Name)
	if empName == "" {
		empName = "المندوب"
	}
	bikeNum := strings.TrimSpace(sessionBike)
	if bikeNum == "" {
		bikeNum = strings.TrimSpace(emp.MotorcycleNumber)
	}

	keyNum := strings.TrimSpace(emp.KeyNumber)
	if keyNum == "" && bikeNum != "" {
		var v struct {
			KeyNumber string `gorm:"column:key_number"`
		}
		cleanBike := strings.ReplaceAll(bikeNum, " ", "")
		if err := a.db.WithContext(ctx).Table("vehicles").
			Where("(plate_number = ? OR REPLACE(plate_number, ' ', '') = ?) AND deleted_at IS NULL", bikeNum, cleanBike).
			First(&v).Error; err == nil {
			keyNum = strings.TrimSpace(v.KeyNumber)
		}
	}

	return &notifyEmpContext{
		Name:     empName,
		KeyNum:   keyNum,
		BikeNum:  bikeNum,
		BranchID: emp.BranchID,
	}, nil
}

type mutedSupervisorFilter struct {
	ids    map[string]bool
	tokens map[string]bool
	phones map[string]bool
}

func normalizePhoneForMute(phone string) string {
	var b strings.Builder
	for _, r := range phone {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	digits := b.String()
	if len(digits) < 8 {
		return ""
	}
	if len(digits) > 9 {
		return digits[len(digits)-9:]
	}
	return digits
}

func (f *mutedSupervisorFilter) isMuted(id uuid.UUID, pushToken, phone string) bool {
	if f == nil {
		return false
	}
	if f.ids[id.String()] {
		return true
	}
	if tok := strings.TrimSpace(pushToken); tok != "" && f.tokens[tok] {
		return true
	}
	if np := normalizePhoneForMute(phone); np != "" && f.phones[np] {
		return true
	}
	return false
}

func (a *gormEmployeeAdapter) loadMutedSupervisors(ctx context.Context, notifType string) *mutedSupervisorFilter {
	filter := &mutedSupervisorFilter{
		ids:    make(map[string]bool),
		tokens: make(map[string]bool),
		phones: make(map[string]bool),
	}
	isStart := notifType == "SHIFT_STARTED"
	isEnd := notifType == "SHIFT_COMPLETED_PENDING_REVIEW"
	if !isStart && !isEnd {
		return filter
	}
	var rows []struct {
		Key   string `gorm:"column:key"`
		Value string `gorm:"column:value"`
	}
	if err := a.db.WithContext(ctx).Table("app_settings").
		Select("key, value").
		Where("key LIKE 'notif_pref:%' AND deleted_at IS NULL").
		Find(&rows).Error; err != nil {
		return filter
	}
	var mutedUUIDs []uuid.UUID
	for _, r := range rows {
		idStr := strings.TrimPrefix(r.Key, "notif_pref:")
		if idStr == "" {
			continue
		}
		var pref struct {
			MuteShiftStart bool `json:"mute_shift_start"`
			MuteShiftEnd   bool `json:"mute_shift_end"`
		}
		if json.Unmarshal([]byte(r.Value), &pref) == nil {
			if (isStart && pref.MuteShiftStart) || (isEnd && pref.MuteShiftEnd) {
				filter.ids[idStr] = true
				if parsed, err := uuid.Parse(idStr); err == nil && parsed != uuid.Nil {
					mutedUUIDs = append(mutedUUIDs, parsed)
				}
			}
		}
	}
	if len(mutedUUIDs) == 0 {
		return filter
	}

	// Cross-link muted IDs across both admins and employees tables (by id, employee_id, push_token, and phone)
	// so a user with both an admin account and an employee supervisor record never leaks notifications.
	var mutedAdmins []struct {
		ID         uuid.UUID  `gorm:"column:id"`
		EmployeeID *uuid.UUID `gorm:"column:employee_id"`
		PushToken  string     `gorm:"column:push_token"`
		Phone      string     `gorm:"column:phone"`
	}
	_ = a.db.WithContext(ctx).Table("admins").
		Select("id, employee_id, push_token, phone").
		Where("(id IN ? OR employee_id IN ?) AND deleted_at IS NULL", mutedUUIDs, mutedUUIDs).
		Find(&mutedAdmins).Error
	for _, adm := range mutedAdmins {
		filter.ids[adm.ID.String()] = true
		if adm.EmployeeID != nil && *adm.EmployeeID != uuid.Nil {
			filter.ids[adm.EmployeeID.String()] = true
			mutedUUIDs = append(mutedUUIDs, *adm.EmployeeID)
		}
		if tok := strings.TrimSpace(adm.PushToken); tok != "" {
			filter.tokens[tok] = true
		}
		if np := normalizePhoneForMute(adm.Phone); np != "" {
			filter.phones[np] = true
		}
	}

	var mutedEmps []struct {
		ID        uuid.UUID `gorm:"column:id"`
		PushToken string    `gorm:"column:push_token"`
		Phone     string    `gorm:"column:phone"`
	}
	_ = a.db.WithContext(ctx).Table("employees").
		Select("id, push_token, phone").
		Where("id IN ? AND deleted_at IS NULL", mutedUUIDs).
		Find(&mutedEmps).Error
	for _, emp := range mutedEmps {
		filter.ids[emp.ID.String()] = true
		if tok := strings.TrimSpace(emp.PushToken); tok != "" {
			filter.tokens[tok] = true
		}
		if np := normalizePhoneForMute(emp.Phone); np != "" {
			filter.phones[np] = true
		}
	}

	return filter
}

func (a *gormEmployeeAdapter) notifyBranchSupervisors(
	ctx context.Context,
	branchID *uuid.UUID,
	title string,
	body string,
	notifType string,
	pushData map[string]string,
) {
	var tokens []string
	tokenSet := make(map[string]bool)

	type supervisorRec struct {
		ID        uuid.UUID  `gorm:"column:id"`
		BranchID  *uuid.UUID `gorm:"column:branch_id"`
		PushToken string     `gorm:"column:push_token"`
		Phone     string     `gorm:"column:phone"`
	}
	var empSupervisors []supervisorRec
	empQuery := a.db.WithContext(ctx).Table("employees").
		Select("id, branch_id, push_token, phone").
		Where("(LOWER(job_role) = 'supervisor' OR LOWER(role_name) = 'supervisor') AND deleted_at IS NULL")
	if branchID != nil {
		empQuery = empQuery.Where("branch_id = ?", *branchID)
	} else {
		empQuery = empQuery.Where("branch_id IS NULL")
	}
	_ = empQuery.Find(&empSupervisors).Error

	now := time.Now()
	muted := a.loadMutedSupervisors(ctx, notifType)
	for _, s := range empSupervisors {
		if muted.isMuted(s.ID, s.PushToken, s.Phone) {
			continue
		}
		tok := strings.TrimSpace(s.PushToken)
		if tok != "" && !tokenSet[tok] {
			tokenSet[tok] = true
			tokens = append(tokens, tok)
		}
		_ = a.db.WithContext(ctx).Table("notifications").Create(map[string]interface{}{
			"id":          uuid.New(),
			"employee_id": s.ID,
			"branch_id":   s.BranchID,
			"title":       title,
			"body":        body,
			"type":        notifType,
			"status":      "unread",
			"created_at":  now,
			"updated_at":  now,
		}).Error
	}

	type adminRec struct {
		ID        uuid.UUID  `gorm:"column:id"`
		BranchID  *uuid.UUID `gorm:"column:branch_id"`
		PushToken string     `gorm:"column:push_token"`
		Phone     string     `gorm:"column:phone"`
		Role      string     `gorm:"column:role"`
	}
	var adminSupervisors []adminRec
	adminQuery := a.db.WithContext(ctx).Table("admins").
		Select("id, branch_id, push_token, phone, role").
		Where("(LOWER(role) = 'supervisor') AND deleted_at IS NULL")
	if branchID != nil {
		adminQuery = adminQuery.Where("branch_id = ?", *branchID)
	} else {
		adminQuery = adminQuery.Where("branch_id IS NULL")
	}
	_ = adminQuery.Find(&adminSupervisors).Error

	for _, adm := range adminSupervisors {
		if muted.isMuted(adm.ID, adm.PushToken, adm.Phone) {
			continue
		}
		tok := strings.TrimSpace(adm.PushToken)
		if tok != "" && !tokenSet[tok] {
			tokenSet[tok] = true
			tokens = append(tokens, tok)
		}
		_ = a.db.WithContext(ctx).Table("notifications").Create(map[string]interface{}{
			"id":         uuid.New(),
			"admin_id":   adm.ID,
			"branch_id":  adm.BranchID,
			"title":      title,
			"body":       body,
			"type":       notifType,
			"status":     "unread",
			"created_at": now,
			"updated_at": now,
		}).Error
	}

	if len(tokens) > 0 {
		legacyService.SendFCMBroadcast(tokens, title, body, pushData)
	}
}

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
