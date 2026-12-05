package target

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
)

func (r *gormTargetRepository) FindDriverByName(ctx context.Context, name string) (*Driver, error) {
	var d Driver
	if err := r.db.WithContext(ctx).Where("TRIM(LOWER(name)) = TRIM(LOWER(?))", name).First(&d).Error; err != nil {
		return nil, err
	}
	return &d, nil
}

func (r *gormTargetRepository) FindOrCreateDriver(ctx context.Context, name string) (*Driver, error) {
	d, err := r.FindDriverByName(ctx, name)
	if err == nil && d != nil {
		return d, nil
	}

	newDriver := Driver{
		Name:     name,
		IsActive: true,
	}
	if err := r.db.WithContext(ctx).Create(&newDriver).Error; err != nil {
		return r.FindDriverByName(ctx, name)
	}
	return &newDriver, nil
}

func (r *gormTargetRepository) ListDrivers(ctx context.Context, search string) ([]Driver, error) {
	var list []Driver
	q := r.db.WithContext(ctx).Model(&Driver{})
	if search != "" {
		like := "%" + search + "%"
		q = q.Where("name ILIKE ?", like)
	}
	if err := q.Order("name ASC").Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (r *gormTargetRepository) LinkDriverToIdentifier(ctx context.Context, identifierID, driverID uuid.UUID, orderDate string) error {
	var link IdentifierDriver
	err := r.db.WithContext(ctx).Where("identifier_id = ? AND driver_id = ?", identifierID, driverID).First(&link).Error
	if err == nil {
		if orderDate > link.LastSeenDate {
			link.LastSeenDate = orderDate
			link.IsActive = true
			return r.db.WithContext(ctx).Save(&link).Error
		}
		return nil
	}

	newLink := IdentifierDriver{
		IdentifierID:  identifierID,
		DriverID:      driverID,
		IsActive:      true,
		FirstSeenDate: orderDate,
		LastSeenDate:  orderDate,
	}
	return r.db.WithContext(ctx).Create(&newLink).Error
}

func (r *gormTargetRepository) GetActiveAssignments(ctx context.Context) (map[string]ActiveAssignmentInfo, error) {
	out := make(map[string]ActiveAssignmentInfo)
	var rows []struct {
		IdentifierCode string    `gorm:"column:identifier_code"`
		EmployeeID     string    `gorm:"column:employee_id"`
		EmployeeName   string    `gorm:"column:employee_name"`
		BranchName     string    `gorm:"column:branch_name"`
		StartedAt      time.Time `gorm:"column:started_at"`
	}
	err := r.db.WithContext(ctx).
		Table("identifier_assignments").
		Select("identifier_assignments.identifier_code, identifier_assignments.employee_id, identifier_assignments.employee_name, COALESCE(branches.name, '') AS branch_name, identifier_assignments.started_at").
		Joins("LEFT JOIN employees ON CAST(employees.id AS TEXT) = CAST(identifier_assignments.employee_id AS TEXT)").
		Joins("LEFT JOIN branches ON branches.id = employees.branch_id").
		Where("identifier_assignments.ended_at IS NULL").
		Order("identifier_assignments.started_at DESC").
		Scan(&rows).Error
	if err != nil {
		return out, err
	}
	for _, row := range rows {
		code := strings.ToLower(strings.TrimSpace(row.IdentifierCode))
		if code == "" {
			continue
		}
		if _, exists := out[code]; !exists {
			out[code] = ActiveAssignmentInfo{
				EmployeeID:   strings.TrimSpace(row.EmployeeID),
				EmployeeName: strings.TrimSpace(row.EmployeeName),
				BranchName:   strings.TrimSpace(row.BranchName),
				StartedAt:    row.StartedAt,
			}
		}
	}
	return out, nil
}
