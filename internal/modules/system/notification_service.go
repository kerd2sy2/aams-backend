package system

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

type NotificationPreferences struct {
	MuteShiftStart bool `json:"mute_shift_start"`
	MuteShiftEnd   bool `json:"mute_shift_end"`
}

type NotificationService interface {
	INotificationSender
	GetMyNotifications(ctx context.Context, adminID uuid.UUID, branchID *uuid.UUID, status string, portal string) ([]Notification, error)
	GetEmployeePersonalNotifications(ctx context.Context, empID uuid.UUID, status string, portal string) ([]Notification, error)
	MarkAllAsRead(ctx context.Context, adminID uuid.UUID) error
	MarkAsRead(ctx context.Context, id uuid.UUID, actorID uuid.UUID, branchID *uuid.UUID) error
	ClearAll(ctx context.Context, actorID uuid.UUID) error
	SaveEmployeePushToken(ctx context.Context, empID uuid.UUID, req PushTokenRequest) error
	GetNotificationPreferences(ctx context.Context, actorID uuid.UUID) (NotificationPreferences, error)
	UpdateNotificationPreferences(ctx context.Context, actorIDs []uuid.UUID, prefs NotificationPreferences) error
}

type notificationService struct {
	repo SystemRepository
}

func NewNotificationService(repo SystemRepository) NotificationService {
	return &notificationService{repo: repo}
}

func (s *notificationService) SendNotification(ctx context.Context, branchID, adminID, employeeID *uuid.UUID, title, body, notifType string) error {
	notif := &Notification{
		BranchID:   branchID,
		AdminID:    adminID,
		EmployeeID: employeeID,
		Title:      title,
		Body:       body,
		Type:       notifType,
		Status:     "unread",
		CreatedAt:  time.Now(),
	}
	return s.repo.CreateNotification(ctx, notif)
}

func (s *notificationService) GetMyNotifications(ctx context.Context, adminID uuid.UUID, branchID *uuid.UUID, status string, portal string) ([]Notification, error) {
	return s.repo.FindNotificationsByAdmin(ctx, adminID, branchID, status, portal)
}

func (s *notificationService) GetEmployeePersonalNotifications(ctx context.Context, empID uuid.UUID, status string, portal string) ([]Notification, error) {
	return s.repo.FindNotificationsByEmployee(ctx, empID, status, portal)
}

func (s *notificationService) ClearAll(ctx context.Context, actorID uuid.UUID) error {
	return s.repo.ClearAllNotifications(ctx, actorID)
}

func (s *notificationService) MarkAllAsRead(ctx context.Context, adminID uuid.UUID) error {
	return s.repo.MarkAllNotificationsAsRead(ctx, adminID)
}

func (s *notificationService) MarkAsRead(ctx context.Context, id uuid.UUID, actorID uuid.UUID, branchID *uuid.UUID) error {
	return s.repo.MarkNotificationAsRead(ctx, id, actorID, branchID)
}

func (s *notificationService) SaveEmployeePushToken(ctx context.Context, empID uuid.UUID, req PushTokenRequest) error {
	return s.repo.UpdateEmployeePushToken(ctx, empID, req.PushToken, req.Language)
}

func (s *notificationService) GetNotificationPreferences(ctx context.Context, actorID uuid.UUID) (NotificationPreferences, error) {
	var prefs NotificationPreferences
	setting, err := s.repo.GetSettingByKey(ctx, "notif_pref:"+actorID.String())
	if err != nil || setting == nil || setting.Value == "" {
		return prefs, nil
	}
	_ = json.Unmarshal([]byte(setting.Value), &prefs)
	return prefs, nil
}

func (s *notificationService) UpdateNotificationPreferences(ctx context.Context, actorIDs []uuid.UUID, prefs NotificationPreferences) error {
	raw, err := json.Marshal(prefs)
	if err != nil {
		return err
	}
	for _, id := range actorIDs {
		if id == uuid.Nil {
			continue
		}
		if err := s.repo.UpsertSetting(ctx, &AppSetting{Key: "notif_pref:" + id.String(), Value: string(raw)}); err != nil {
			return err
		}
	}
	return nil
}
