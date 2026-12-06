package work

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	
)

type WorkRepository interface {
	Create(ctx context.Context, session *WorkSession) error
	Update(ctx context.Context, session *WorkSession) error
	FindByID(ctx context.Context, id uuid.UUID) (*WorkSession, error)
	FindByIDForUpdate(ctx context.Context, id uuid.UUID) (*WorkSession, error)
	FindActiveSessionByEmployeeID(ctx context.Context, empID uuid.UUID) (*WorkSession, error)
	FindActiveSessionByEmployeeIDForUpdate(ctx context.Context, empID uuid.UUID) (*WorkSession, error)
	FindLastCompletedSession(ctx context.Context, empID uuid.UUID) (*WorkSession, error)
	FindCompletedSessionsByEmployeeAndDate(ctx context.Context, empID uuid.UUID, dateStr string) ([]WorkSession, error)
	SoftDeleteByIDs(ctx context.Context, ids []uuid.UUID) error
	SoftDeleteByIDsWithCount(ctx context.Context, ids []uuid.UUID) (int64, error)
	CountTodaySessions(ctx context.Context, empID uuid.UUID) (int64, error)
	GetActiveSessions(ctx context.Context, branchID *uuid.UUID) ([]WorkSession, error)
	FindEmployeeAssignedApps(ctx context.Context, empID uuid.UUID) (assignedApps string, applicationID string, err error)
	FindIdentifiersByCodes(ctx context.Context, codes []string) ([]MyIdentifierDTO, error)
	ExecInTx(ctx context.Context, fn func(txRepo WorkRepository) error) error
}

type gormWorkRepository struct {
	db *gorm.DB
}

func NewWorkRepository(db *gorm.DB) WorkRepository {
	return &gormWorkRepository{db: db}
}

func (r *gormWorkRepository) ExecInTx(ctx context.Context, fn func(txRepo WorkRepository) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(&gormWorkRepository{db: tx})
	})
}

func (r *gormWorkRepository) Create(ctx context.Context, session *WorkSession) error {
	if session.ID == uuid.Nil {
		session.ID = uuid.New()
	}
	return r.db.WithContext(ctx).Create(session).Error
}

func (r *gormWorkRepository) Update(ctx context.Context, session *WorkSession) error {
	return r.db.WithContext(ctx).Save(session).Error
}

func (r *gormWorkRepository) FindByID(ctx context.Context, id uuid.UUID) (*WorkSession, error) {
	var session WorkSession
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&session).Error
	if err != nil {
		return nil, err
	}
	return &session, nil
}

func (r *gormWorkRepository) FindByIDForUpdate(ctx context.Context, id uuid.UUID) (*WorkSession, error) {
	var session WorkSession
	err := r.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&session).Error
	if err != nil {
		return nil, err
	}
	return &session, nil
}

func (r *gormWorkRepository) FindActiveSessionByEmployeeID(ctx context.Context, empID uuid.UUID) (*WorkSession, error) {
	var session WorkSession
	err := r.db.WithContext(ctx).Where("employee_id = ? AND status = ?", empID, "ACTIVE").First(&session).Error
	if err != nil {
		return nil, err
	}
	return &session, nil
}

func (r *gormWorkRepository) FindActiveSessionByEmployeeIDForUpdate(ctx context.Context, empID uuid.UUID) (*WorkSession, error) {
	var session WorkSession
	err := r.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("employee_id = ? AND status = ?", empID, "ACTIVE").First(&session).Error
	if err != nil {
		return nil, err
	}
	return &session, nil
}

func (r *gormWorkRepository) FindLastCompletedSession(ctx context.Context, empID uuid.UUID) (*WorkSession, error) {
	var session WorkSession
	err := r.db.WithContext(ctx).Where("employee_id = ? AND status = ? AND is_reviewed = ?", empID, "COMPLETED", true).Order("end_time DESC").First(&session).Error
	if err != nil {
		return nil, err
	}
	return &session, nil
}

func riyadhDayBounds(dateStr string) (time.Time, time.Time, error) {
	riyadh := time.FixedZone("Asia/Riyadh", 3*60*60)
	t, err := time.ParseInLocation("2006-01-02", dateStr, riyadh)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	startOfDay := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, riyadh)
	return startOfDay, startOfDay.Add(24 * time.Hour), nil
}

func (r *gormWorkRepository) FindCompletedSessionsByEmployeeAndDate(ctx context.Context, empID uuid.UUID, dateStr string) ([]WorkSession, error) {
	var sessions []WorkSession
	q := r.db.WithContext(ctx).Where("employee_id = ? AND status = ?", empID, "COMPLETED")
	if startOfDay, endOfDay, err := riyadhDayBounds(dateStr); err == nil {
		q = q.Where("start_time >= ? AND start_time < ?", startOfDay, endOfDay)
	} else {
		q = q.Where("DATE(start_time AT TIME ZONE 'Asia/Riyadh') = ?", dateStr)
	}
	err := q.Order("start_time DESC").Find(&sessions).Error
	return sessions, err
}

func (r *gormWorkRepository) SoftDeleteByIDs(ctx context.Context, ids []uuid.UUID) error {
	_, err := r.SoftDeleteByIDsWithCount(ctx, ids)
	return err
}

func (r *gormWorkRepository) SoftDeleteByIDsWithCount(ctx context.Context, ids []uuid.UUID) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	res := r.db.WithContext(ctx).Where("id IN ?", ids).Delete(&WorkSession{})
	return res.RowsAffected, res.Error
}

func (r *gormWorkRepository) CountTodaySessions(ctx context.Context, empID uuid.UUID) (int64, error) {
	var count int64
	today := time.Now().Format("2006-01-02")
	err := r.db.WithContext(ctx).Model(&WorkSession{}).
		Where("employee_id = ? AND DATE(start_time) = ?", empID, today).
		Count(&count).Error
	return count, err
}

func (r *gormWorkRepository) GetActiveSessions(ctx context.Context, branchID *uuid.UUID) ([]WorkSession, error) {
	var sessions []WorkSession
	q := r.db.WithContext(ctx).Where("status = ?", "ACTIVE")
	if branchID != nil && *branchID != uuid.Nil {
		q = q.Joins("JOIN employees ON employees.id = work_sessions.employee_id").
			Where("employees.branch_id = ?", *branchID)
	}
	err := q.Find(&sessions).Error
	return sessions, err
}

func (r *gormWorkRepository) FindEmployeeAssignedApps(ctx context.Context, empID uuid.UUID) (string, string, error) {
	if r.db == nil {
		return "", "", nil
	}
	var emp struct {
		AssignedApps  string `gorm:"column:assigned_apps"`
		ApplicationID string `gorm:"column:application_id"`
	}
	err := r.db.WithContext(ctx).
		Table("employees").
		Select("assigned_apps, application_id").
		Where("id = ?", empID.String()).
		Scan(&emp).Error
	return emp.AssignedApps, emp.ApplicationID, err
}

func (r *gormWorkRepository) FindIdentifiersByCodes(ctx context.Context, codes []string) ([]MyIdentifierDTO, error) {
	if r.db == nil || len(codes) == 0 {
		return []MyIdentifierDTO{}, nil
	}
	var rows []MyIdentifierDTO
	err := r.db.WithContext(ctx).
		Table("identifiers").
		Select("code, name, app_name, image_url").
		Where("deleted_at IS NULL AND (code IN ? OR name IN ?)", codes, codes).
		Find(&rows).Error
	if rows == nil {
		rows = []MyIdentifierDTO{}
	}
	return rows, err
}
