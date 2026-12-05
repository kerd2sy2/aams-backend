package system

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	supervisorNotifTypes = []string{
		"SHIFT_STARTED",
		"MOTORCYCLE_CHANGED",
		"SHIFT_COMPLETED_PENDING_REVIEW",
		"ADVANCE_REQUEST",
		"ADVANCE_APPROVED_SUPERVISOR",
		"MAINTENANCE_REQUEST",
		"INVESTIGATION_REQUEST",
		"OIL_CHANGE_REQUEST",
		"ACCIDENT_REPORT",
	}
	edaraNotifTypes = []string{
		"ADMIN_ALERT",
		"COMPLAINT_CREATED",
		"TICKET_CREATED",
		"SUPPORT_TICKET",
		"TARGET_ALERT",
		"SYSTEM_ALERT",
		"EXPENSE_REPORT",
		"ADVANCE_REQUEST",
		"INVESTIGATION_REQUEST",
	}
	custodyNotifTypes = []string{
		"CUSTODY_ADDED",
		"CUSTODY_UPDATED",
		"EXPENSE_APPROVED",
		"EXPENSE_REJECTED",
		"EXPENSE_SUBMITTED",
		"ADVANCE_APPROVED",
	}
	nonMandobNotifTypes = []string{
		"SHIFT_STARTED",
		"MOTORCYCLE_CHANGED",
		"SHIFT_COMPLETED_PENDING_REVIEW",
		"ADVANCE_REQUEST",
		"ADVANCE_APPROVED_SUPERVISOR",
		"MAINTENANCE_REQUEST",
		"INVESTIGATION_REQUEST",
		"OIL_CHANGE_REQUEST",
		"ACCIDENT_REPORT",
		"ADMIN_ALERT",
		"COMPLAINT_CREATED",
		"TICKET_CREATED",
		"SUPPORT_TICKET",
		"TARGET_ALERT",
		"EXPENSE_REPORT",
		"EXPENSE_SUBMITTED",
	}
)

func deduplicateNotifications(items []Notification) []Notification {
	if len(items) <= 1 {
		return items
	}
	seen := make(map[string]bool, len(items))
	result := make([]Notification, 0, len(items))
	for _, n := range items {
		// Group identical notifications sent within the same minute (e.g. legacy multi-supervisor rows)
		key := fmt.Sprintf("%s|%s|%s|%s",
			strings.ToUpper(strings.TrimSpace(n.Type)),
			strings.TrimSpace(n.Title),
			strings.TrimSpace(n.Body),
			n.CreatedAt.UTC().Format("2006-01-02 15:04"),
		)
		if seen[key] {
			continue
		}
		seen[key] = true
		result = append(result, n)
	}
	return result
}

func applyPortalNotificationFilter(query *gorm.DB, portal string) *gorm.DB {
	switch strings.ToLower(strings.TrimSpace(portal)) {
	case "mandob", "delegate":
		return query.Where("type NOT IN ?", nonMandobNotifTypes)
	case "supervisor", "eshraf":
		return query.Where("type IN ?", supervisorNotifTypes)
	case "edara", "admin":
		return query.Where("type IN ?", edaraNotifTypes)
	case "custody", "ohda":
		return query.Where("type IN ?", custodyNotifTypes)
	default:
		return query
	}
}

func (r *gormSystemRepository) FindNotificationsByAdmin(ctx context.Context, adminID uuid.UUID, branchID *uuid.UUID, status string, portal string) ([]Notification, error) {
	var notifs []Notification
	query := r.db.WithContext(ctx)

	if status == "unread" || status == "read" {
		query = query.Where("status = ?", status)
	}

	p := strings.ToLower(strings.TrimSpace(portal))
	if p == "mandob" || p == "delegate" {
		// On Mandob guard, strictly return personal driver notifications addressed to this actor
		query = query.Where("employee_id = ?", adminID)
	} else if branchID != nil {
		// Strictly match notifications addressed to THIS admin/supervisor or untargeted branch-wide notices
		// (NEVER pull copies addressed to other supervisors in the same branch!)
		query = query.Where(
			"admin_id = ? OR employee_id = ? OR (admin_id IS NULL AND employee_id IS NULL AND (branch_id = ? OR branch_id IS NULL))",
			adminID, adminID, branchID,
		)
	} else {
		query = query.Where(
			"admin_id = ? OR employee_id = ? OR (admin_id IS NULL AND employee_id IS NULL AND branch_id IS NULL)",
			adminID, adminID,
		)
	}

	query = applyPortalNotificationFilter(query, portal)

	if err := query.Order("created_at DESC").Limit(200).Find(&notifs).Error; err != nil {
		return nil, err
	}
	return deduplicateNotifications(notifs), nil
}

func (r *gormSystemRepository) FindNotificationsByEmployee(ctx context.Context, empID uuid.UUID, status string, portal string) ([]Notification, error) {
	var notifs []Notification
	query := r.db.WithContext(ctx).Where("employee_id = ?", empID)
	if status == "unread" || status == "read" {
		query = query.Where("status = ?", status)
	}
	query = applyPortalNotificationFilter(query, portal)
	if err := query.Order("created_at DESC").Limit(200).Find(&notifs).Error; err != nil {
		return nil, err
	}
	return deduplicateNotifications(notifs), nil
}

func (r *gormSystemRepository) ClearAllNotifications(ctx context.Context, actorID uuid.UUID) error {
	return r.db.WithContext(ctx).
		Where("employee_id = ? OR admin_id = ?", actorID, actorID).
		Delete(&Notification{}).Error
}

func (r *gormSystemRepository) MarkNotificationAsRead(ctx context.Context, id uuid.UUID, actorID uuid.UUID, branchID *uuid.UUID) error {
	q := r.db.WithContext(ctx).Model(&Notification{}).Where("id = ?", id)
	if branchID != nil {
		q = q.Where("admin_id = ? OR employee_id = ? OR (admin_id IS NULL AND employee_id IS NULL AND branch_id = ?)", actorID, actorID, *branchID)
	} else {
		q = q.Where("admin_id = ? OR employee_id = ?", actorID, actorID)
	}
	return q.Update("status", "read").Error
}

func (r *gormSystemRepository) MarkAllNotificationsAsRead(ctx context.Context, adminID uuid.UUID) error {
	return r.db.WithContext(ctx).Model(&Notification{}).
		Where("status = ? AND (admin_id = ? OR employee_id = ?)", "unread", adminID, adminID).
		Update("status", "read").Error
}

func (r *gormSystemRepository) CreateNotification(ctx context.Context, notif *Notification) error {
	return r.db.WithContext(ctx).Create(notif).Error
}

func (r *gormSystemRepository) UpdateEmployeePushToken(ctx context.Context, empID uuid.UUID, token, language string) error {
	cleanToken := strings.TrimSpace(token)
	updates := map[string]interface{}{}
	likeOp := r.likeOperator()

	if cleanToken != "" {
		updates["push_token"] = cleanToken

		// Ensure token uniqueness: remove this physical device's token from any other employee or admin
		parts := strings.Split(cleanToken, ",")
		for _, part := range parts {
			trimmed := strings.TrimSpace(part)
			if trimmed != "" {
				likeCond := fmt.Sprintf("id != ? AND push_token %s ?", likeOp)
				_ = r.db.WithContext(ctx).Table("employees").
					Where(likeCond, empID, "%"+trimmed+"%").
					Update("push_token", nil).Error
				_ = r.db.WithContext(ctx).Table("admins").
					Where(likeCond, empID, "%"+trimmed+"%").
					Update("push_token", nil).Error
			}
		}
	} else if strings.TrimSpace(language) == "" {
		// Explicit logout clear (empty token AND no language update)
		updates["push_token"] = nil
	}

	cleanLang := strings.ToLower(strings.TrimSpace(language))
	if cleanLang != "" {
		updates["language"] = cleanLang
	}
	if len(updates) == 0 {
		return nil
	}
	_ = r.db.WithContext(ctx).Table("employees").Where("id = ?", empID).Updates(updates).Error
	adminUpdates := map[string]interface{}{}
	if pt, exists := updates["push_token"]; exists {
		adminUpdates["push_token"] = pt
	}
	if len(adminUpdates) > 0 {
		_ = r.db.WithContext(ctx).Table("admins").Where("id = ? OR employee_id = ?", empID, empID).Updates(adminUpdates).Error
	}
	return nil
}
