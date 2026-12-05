package fleet

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type VehicleRepository interface {
	Create(ctx context.Context, vehicle *Vehicle) error
	Update(ctx context.Context, vehicle *Vehicle) error
	Delete(ctx context.Context, id uuid.UUID) error
	FindByID(ctx context.Context, id uuid.UUID) (*Vehicle, error)
	FindByPlateNumber(ctx context.Context, plateNumber string) (*Vehicle, error)
	FindByPlateNumberUnscoped(ctx context.Context, plateNumber string) (*Vehicle, error)
	RestoreVehicle(ctx context.Context, vehicle *Vehicle) error
	FindAll(ctx context.Context, filter VehicleFilter) ([]Vehicle, int64, error)
	SearchByPlateDigits(ctx context.Context, digits string, limit int, branchID *uuid.UUID) ([]Vehicle, error)
	FindAssignedDriversMap(ctx context.Context, branchID *uuid.UUID) (byPlate map[string][2]string, byKey map[string][2]string)
	FindActiveSessionPlates(ctx context.Context) map[string]bool
	RecordOilChange(ctx context.Context, id uuid.UUID, currentKM float64) error
	FindLatestVehicleKM(ctx context.Context, plateNumber string) (float64, error)
}

type gormVehicleRepository struct {
	db *gorm.DB
}

func NewVehicleRepository(db *gorm.DB) VehicleRepository {
	return &gormVehicleRepository{db: db}
}

func (r *gormVehicleRepository) likeOp() string {
	if r.db.Name() == "postgres" {
		return "ILIKE"
	}
	return "LIKE"
}

func (r *gormVehicleRepository) Create(ctx context.Context, vehicle *Vehicle) error {
	if vehicle.BranchID == nil {
		defaultBranch := uuid.MustParse("0b52c83c-4a37-4950-8040-fcb00fa718b3")
		vehicle.BranchID = &defaultBranch
	}
	return r.db.WithContext(ctx).Create(vehicle).Error
}

func (r *gormVehicleRepository) Update(ctx context.Context, vehicle *Vehicle) error {
	return r.db.WithContext(ctx).Save(vehicle).Error
}

func (r *gormVehicleRepository) Delete(ctx context.Context, id uuid.UUID) error {
	return r.db.WithContext(ctx).Delete(&Vehicle{}, "id = ?", id).Error
}

func (r *gormVehicleRepository) FindByID(ctx context.Context, id uuid.UUID) (*Vehicle, error) {
	var vehicle Vehicle
	err := r.db.WithContext(ctx).First(&vehicle, "id = ?", id).Error
	if err != nil {
		return nil, err
	}
	return &vehicle, nil
}

func (r *gormVehicleRepository) FindByPlateNumber(ctx context.Context, plateNumber string) (*Vehicle, error) {
	clean := strings.TrimSpace(plateNumber)
	if clean == "" {
		return nil, errors.New("رقم اللوحة فارغ")
	}
	like := r.likeOp()
	var vehicle Vehicle
	if err := r.db.WithContext(ctx).Where("TRIM(plate_number) = ?", clean).First(&vehicle).Error; err == nil {
		return &vehicle, nil
	}
	if err := r.db.WithContext(ctx).Where(fmt.Sprintf("plate_number %s ?", like), clean+"%").First(&vehicle).Error; err == nil {
		return &vehicle, nil
	}
	if err := r.db.WithContext(ctx).Where(fmt.Sprintf("plate_number %s ?", like), "%"+clean+"%").First(&vehicle).Error; err == nil {
		return &vehicle, nil
	}
	return nil, gorm.ErrRecordNotFound
}

func (r *gormVehicleRepository) FindByPlateNumberUnscoped(ctx context.Context, plateNumber string) (*Vehicle, error) {
	clean := strings.TrimSpace(plateNumber)
	if clean == "" {
		return nil, errors.New("رقم اللوحة فارغ")
	}
	like := r.likeOp()
	var vehicle Vehicle
	cond := fmt.Sprintf("TRIM(plate_number) = ? OR plate_number %s ? OR plate_number %s ?", like, like)
	if err := r.db.WithContext(ctx).Unscoped().Where(cond, clean, clean+"%", "%"+clean+"%").First(&vehicle).Error; err == nil {
		return &vehicle, nil
	}
	return nil, gorm.ErrRecordNotFound
}

func (r *gormVehicleRepository) RestoreVehicle(ctx context.Context, vehicle *Vehicle) error {
	return r.db.WithContext(ctx).Unscoped().Model(vehicle).Updates(map[string]interface{}{
		"deleted_at":         nil,
		"brand":              vehicle.Brand,
		"model_year":         vehicle.ModelYear,
		"key_number":         vehicle.KeyNumber,
		"current_km":         vehicle.CurrentKM,
		"last_oil_change_km": vehicle.LastOilChangeKM,
		"status":             vehicle.Status,
		"is_odometer_broken": vehicle.IsOdometerBroken,
		"registration_image": vehicle.RegistrationImage,
		"branch_id":          vehicle.BranchID,
		"notes":              vehicle.Notes,
		"vehicle_type":       vehicle.VehicleType,
	}).Error
}

func (r *gormVehicleRepository) FindAll(ctx context.Context, filter VehicleFilter) ([]Vehicle, int64, error) {
	var vehicles []Vehicle
	var total int64

	query := r.db.WithContext(ctx).Model(&Vehicle{})

	if filter.BranchID != nil {
		query = query.Where("branch_id = ?", *filter.BranchID)
	}
	if filter.VehicleType != "" {
		query = query.Where("vehicle_type = ?", filter.VehicleType)
	}
	if filter.Status != "" {
		query = query.Where("status = ?", filter.Status)
	}
	if filter.Search != "" {
		search := "%" + filter.Search + "%"
		like := r.likeOp()
		searchCond := fmt.Sprintf("plate_number %s ? OR brand %s ? OR key_number %s ? OR notes %s ?", like, like, like, like)
		query = query.Where(searchCond, search, search, search, search)
	}

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	limit := filter.Limit
	if limit <= 0 && filter.PageSize > 0 {
		limit = filter.PageSize
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	page := filter.Page
	if page <= 0 {
		page = 1
	}
	offset := (page - 1) * limit

	var orderClause string
	if r.db.Name() == "postgres" {
		orderClause = "NULLIF(regexp_replace(key_number, '\\D', '', 'g'), '')::numeric ASC NULLS LAST, key_number ASC, plate_number ASC"
	} else {
		orderClause = "key_number ASC, plate_number ASC"
	}

	err := query.Order(orderClause).Offset(offset).Limit(limit).Find(&vehicles).Error
	if err != nil {
		return nil, 0, err
	}

	return vehicles, total, nil
}

func (r *gormVehicleRepository) SearchByPlateDigits(ctx context.Context, digits string, limit int, branchID *uuid.UUID) ([]Vehicle, error) {
	if limit <= 0 || limit > 50 {
		limit = 30
	}
	var vehicles []Vehicle
	like := r.likeOp()
	pattern := "%" + digits + "%"
	q := r.db.WithContext(ctx).
		Model(&Vehicle{}).
		Where(fmt.Sprintf("plate_number %s ?", like), pattern)
	if branchID != nil && *branchID != uuid.Nil {
		q = q.Where("branch_id = ?", *branchID)
	}
	err := q.Order("plate_number ASC").
		Limit(limit).
		Find(&vehicles).Error
	return vehicles, err
}

func (r *gormVehicleRepository) FindAssignedDriversMap(ctx context.Context, branchID *uuid.UUID) (map[string][2]string, map[string][2]string) {
	byPlate := make(map[string][2]string)
	byKey := make(map[string][2]string)
	var rows []struct {
		Name             string `gorm:"column:name"`
		Phone            string `gorm:"column:phone"`
		MotorcycleNumber string `gorm:"column:motorcycle_number"`
		KeyNumber        string `gorm:"column:key_number"`
	}
	q := r.db.WithContext(ctx).Table("employees").
		Select("name, phone, motorcycle_number, key_number").
		Where("deleted_at IS NULL AND ((motorcycle_number IS NOT NULL AND TRIM(motorcycle_number) != '') OR (key_number IS NOT NULL AND TRIM(key_number) != ''))")
	if branchID != nil && *branchID != uuid.Nil {
		q = q.Where("branch_id = ?", *branchID)
	}
	if err := q.Find(&rows).Error; err != nil {
		return byPlate, byKey
	}
	for _, row := range rows {
		p := strings.ToLower(strings.TrimSpace(row.MotorcycleNumber))
		k := strings.ToLower(strings.TrimSpace(row.KeyNumber))
		if p != "" {
			if _, exists := byPlate[p]; !exists {
				byPlate[p] = [2]string{row.Name, row.Phone}
			}
		}
		if k != "" {
			if _, exists := byKey[k]; !exists {
				byKey[k] = [2]string{row.Name, row.Phone}
			}
		}
	}
	return byPlate, byKey
}

func (r *gormVehicleRepository) FindActiveSessionPlates(ctx context.Context) map[string]bool {
	active := make(map[string]bool)
	var rows []struct {
		SessionPlate string `gorm:"column:session_plate"`
		EmpPlate     string `gorm:"column:emp_plate"`
	}
	err := r.db.WithContext(ctx).
		Table("work_sessions ws").
		Select("COALESCE(ws.motorcycle_number, '') AS session_plate, COALESCE(e.motorcycle_number, '') AS emp_plate").
		Joins("LEFT JOIN employees e ON e.id = ws.employee_id").
		Where("ws.status = ? AND ws.deleted_at IS NULL", "ACTIVE").
		Scan(&rows).Error
	if err != nil {
		return active
	}
	for _, row := range rows {
		if sp := strings.ToLower(strings.TrimSpace(row.SessionPlate)); sp != "" {
			active[sp] = true
		}
		if ep := strings.ToLower(strings.TrimSpace(row.EmpPlate)); ep != "" {
			active[ep] = true
		}
	}
	return active
}

func (r *gormVehicleRepository) RecordOilChange(ctx context.Context, id uuid.UUID, currentKM float64) error {
	now := time.Now()
	err := r.db.WithContext(ctx).Model(&Vehicle{}).Where("id = ?", id).Updates(map[string]interface{}{
		"last_oil_change_km":   currentKM,
		"last_oil_change_date": now,
		"updated_at":           now,
	}).Error
	if err != nil {
		return err
	}

	// Connect to Warehouse (Inventory): Automatically deduct 1 oil container for this vehicle
	var veh struct {
		PlateNumber string     `gorm:"column:plate_number"`
		BranchID    *uuid.UUID `gorm:"column:branch_id"`
	}
	if err := r.db.WithContext(ctx).Table("vehicles").Where("id = ?", id).First(&veh).Error; err == nil {
		var oilItem struct {
			ID uuid.UUID `gorm:"column:id"`
		}
		itemQuery := r.db.WithContext(ctx).Table("inventory_items").
			Where("deleted_at IS NULL AND type = 'oil'")
		if veh.BranchID != nil {
			itemQuery = itemQuery.Where("branch_id = ? OR branch_id IS NULL", veh.BranchID).Order("branch_id DESC NULLS LAST")
		}
		if err := itemQuery.First(&oilItem).Error; err == nil && oilItem.ID != uuid.Nil {
			note := fmt.Sprintf("صرف وتغيير زيت للدباب (%s) عداد: %.0f كم", veh.PlateNumber, currentKM)
			_ = r.db.WithContext(ctx).Table("inventory_transactions").Create(map[string]interface{}{
				"id":         uuid.New(),
				"item_id":    oilItem.ID,
				"branch_id":  veh.BranchID,
				"type":       "out",
				"quantity":   1,
				"notes":      note,
				"created_at": now,
			}).Error
		}
	}

	return nil
}

func (r *gormVehicleRepository) FindLatestVehicleKM(ctx context.Context, plateNumber string) (float64, error) {
	cleanPlate := strings.TrimSpace(plateNumber)
	if cleanPlate == "" {
		return 0, errors.New("رقم اللوحة فارغ")
	}

	var vehicle Vehicle
	if err := r.db.WithContext(ctx).Where("plate_number = ?", cleanPlate).First(&vehicle).Error; err == nil {
		return vehicle.CurrentKM, nil
	}
	return 0, nil
}
