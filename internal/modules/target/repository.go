package target

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type ActiveAssignmentInfo struct {
	EmployeeID   string
	EmployeeName string
	BranchName   string
	StartedAt    time.Time
}

type TargetRepository interface {
	// Identifiers
	FindIdentifierByID(ctx context.Context, id uuid.UUID) (*Identifier, error)
	FindIdentifierByNameAndApp(ctx context.Context, name, appName string) (*Identifier, error)
	FindOrCreateIdentifier(ctx context.Context, name, appName string) (*Identifier, error)
	ListIdentifiers(ctx context.Context, search string, isActive *bool) ([]Identifier, error)
	CreateIdentifier(ctx context.Context, ident *Identifier) error
	UpdateIdentifier(ctx context.Context, ident *Identifier) error
	FindIdentifierByIDOrCode(ctx context.Context, idOrCode string) (*Identifier, error)
	LinkEmployeeToIdentifierCode(ctx context.Context, idOrCode string, employeeID *string) error
	LinkEmployeeToIdentifierCodeWithMode(ctx context.Context, idOrCode string, employeeID *string, mode string) error
	GetActiveAssignments(ctx context.Context) (map[string]ActiveAssignmentInfo, error)
	DeleteIdentifier(ctx context.Context, id uuid.UUID) error
	DeleteAllIdentifiers(ctx context.Context) error

	// Branch / Employee helpers
	GetBranchNameByID(ctx context.Context, branchID uuid.UUID) (string, error)
	GetEmployeeBranchID(ctx context.Context, empID uuid.UUID) (*uuid.UUID, error)
	LookupIdentifierByIDOrCode(ctx context.Context, idOrCode string) (*Identifier, error)
	FindAlertByID(ctx context.Context, id uuid.UUID) (*TargetAlert, error)
	FindDriverByName(ctx context.Context, name string) (*Driver, error)
	FindOrCreateDriver(ctx context.Context, name string) (*Driver, error)
	ListDrivers(ctx context.Context, search string) ([]Driver, error)

	// Identifier-Driver Links
	LinkDriverToIdentifier(ctx context.Context, identifierID, driverID uuid.UUID, orderDate string) error

	// Daily Orders
	CreateDailyOrdersBatch(ctx context.Context, orders []DailyOrder) error
	DeleteOrdersByDateAndApp(ctx context.Context, orderDate, appName string, identifierID *uuid.UUID, driverID uuid.UUID) error
	CheckDuplicates(ctx context.Context, orderDate string, identifierID *uuid.UUID, driverID uuid.UUID, appName string) (bool, error)
	GetDailyOrders(ctx context.Context, orderDate string, identifierID *uuid.UUID) ([]DailyOrder, error)
	GetOrdersForMonth(ctx context.Context, monthPrefix string) ([]DailyOrder, error)
	GetOrdersForIdentifierMonth(ctx context.Context, identifierID uuid.UUID, monthPrefix string) ([]DailyOrder, error)

	// Batches
	CreateImportBatch(ctx context.Context, batch *ImportBatch) error
	UpdateImportBatch(ctx context.Context, batch *ImportBatch) error
	ListImportBatches(ctx context.Context, limit int) ([]ImportBatch, error)
	DeleteImportBatch(ctx context.Context, id uuid.UUID) error
	DeleteOrdersByDate(ctx context.Context, orderDate string) error

	// Alerts
	CreateTargetAlert(ctx context.Context, alert *TargetAlert) error
	ListTargetAlerts(ctx context.Context, alertDate string, unresolvedOnly bool) ([]TargetAlert, error)
	ResolveAlert(ctx context.Context, id uuid.UUID) error
	ResolveAllAlerts(ctx context.Context, branch string, alertDate string) error

	// Settings
	GetTargetSetting(ctx context.Context, key string) (string, error)
	SetTargetSetting(ctx context.Context, key, val string) error
	UpdateAllIdentifiersTargets(ctx context.Context, monthlyTarget, dailyTarget int) error
}

type gormTargetRepository struct {
	db *gorm.DB
}

func NewTargetRepository(db *gorm.DB) TargetRepository {
	return &gormTargetRepository{db: db}
}

func (r *gormTargetRepository) GetBranchNameByID(ctx context.Context, branchID uuid.UUID) (string, error) {
	var row struct {
		Name string `gorm:"column:name"`
	}
	if err := r.db.WithContext(ctx).Table("branches").Select("name").Where("id = ? AND deleted_at IS NULL", branchID).First(&row).Error; err != nil {
		return "", err
	}
	return strings.TrimSpace(row.Name), nil
}

func (r *gormTargetRepository) GetEmployeeBranchID(ctx context.Context, empID uuid.UUID) (*uuid.UUID, error) {
	var row struct {
		BranchID *uuid.UUID `gorm:"column:branch_id"`
	}
	if err := r.db.WithContext(ctx).Table("employees").Select("branch_id").Where("id = ? AND deleted_at IS NULL", empID).First(&row).Error; err != nil {
		return nil, err
	}
	return row.BranchID, nil
}

func (r *gormTargetRepository) LookupIdentifierByIDOrCode(ctx context.Context, idOrCode string) (*Identifier, error) {
	clean := strings.TrimSpace(idOrCode)
	if clean == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var ident Identifier
	if parsed, err := uuid.Parse(clean); err == nil {
		if err := r.db.WithContext(ctx).First(&ident, "id = ?", parsed).Error; err == nil {
			return &ident, nil
		}
	}
	lowerClean := strings.ToLower(clean)
	stripped := strings.TrimPrefix(
		strings.TrimPrefix(
			strings.TrimPrefix(
				strings.TrimPrefix(lowerClean, "ninja_"),
				"keeta_",
			),
			"hungerstation_",
		),
		"hunger_",
	)
	if err := r.db.WithContext(ctx).
		Where("LOWER(TRIM(code)) = ? OR LOWER(TRIM(code)) = ? OR LOWER(TRIM(name)) = ? OR LOWER(TRIM(name)) = ?", lowerClean, stripped, lowerClean, stripped).
		First(&ident).Error; err != nil {
		return nil, err
	}
	return &ident, nil
}

func (r *gormTargetRepository) FindAlertByID(ctx context.Context, id uuid.UUID) (*TargetAlert, error) {
	var alert TargetAlert
	if err := r.db.WithContext(ctx).Preload("Identifier").First(&alert, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &alert, nil
}

