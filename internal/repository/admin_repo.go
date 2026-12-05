package repository

import (
	"context"

	"delivery-backend/internal/domain"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type gormAdminRepository struct {
	db *gorm.DB
}

func NewAdminRepository(db *gorm.DB) AdminRepository {
	return &gormAdminRepository{db: db}
}

func (r *gormAdminRepository) FindByEmail(ctx context.Context, email string) (*domain.Admin, error) {
	var admin domain.Admin
	if err := r.db.WithContext(ctx).Preload("RoleObj").Preload("Branch").Where("LOWER(email) = LOWER(?)", email).First(&admin).Error; err != nil {
		return nil, err
	}
	return &admin, nil
}

func (r *gormAdminRepository) FindByID(ctx context.Context, id uuid.UUID) (*domain.Admin, error) {
	var admin domain.Admin
	if err := r.db.WithContext(ctx).Preload("RoleObj").Preload("Branch").First(&admin, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &admin, nil
}

func (r *gormAdminRepository) FindByEmployeeID(ctx context.Context, employeeID uuid.UUID) (*domain.Admin, error) {
	var admin domain.Admin
	if err := r.db.WithContext(ctx).Preload("RoleObj").Preload("Branch").Where("employee_id = ?", employeeID).First(&admin).Error; err != nil {
		return nil, err
	}
	return &admin, nil
}

func (r *gormAdminRepository) FindByUsername(ctx context.Context, username string) (*domain.Admin, error) {
	var admin domain.Admin
	if err := r.db.WithContext(ctx).Preload("RoleObj").Preload("Branch").Where("LOWER(username) = LOWER(?)", username).First(&admin).Error; err != nil {
		return nil, err
	}
	return &admin, nil
}

func (r *gormAdminRepository) FindByPhone(ctx context.Context, phone string) (*domain.Admin, error) {
	var admin domain.Admin
	if err := r.db.WithContext(ctx).Preload("RoleObj").Preload("Branch").Where("phone = ?", phone).First(&admin).Error; err != nil {
		return nil, err
	}
	return &admin, nil
}

func (r *gormAdminRepository) FindByLogin(ctx context.Context, login string) (*domain.Admin, error) {
	var admin domain.Admin
	if err := r.db.WithContext(ctx).Preload("RoleObj").Preload("Branch").Where(
		"LOWER(email) = LOWER(?) OR LOWER(username) = LOWER(?) OR phone = ?",
		login, login, login,
	).First(&admin).Error; err != nil {
		return nil, err
	}
	return &admin, nil
}

func (r *gormAdminRepository) Create(ctx context.Context, admin *domain.Admin) error {
	return r.db.WithContext(ctx).Create(admin).Error
}

func (r *gormAdminRepository) Update(ctx context.Context, admin *domain.Admin) error {
	return r.db.WithContext(ctx).Save(admin).Error
}

func (r *gormAdminRepository) Delete(ctx context.Context, id uuid.UUID) error {
	return r.db.WithContext(ctx).Delete(&domain.Admin{}, "id = ?", id).Error
}

func (r *gormAdminRepository) FindAll(ctx context.Context) ([]domain.Admin, error) {
	var admins []domain.Admin
	if err := r.db.WithContext(ctx).Preload("RoleObj").Preload("Branch").Order("created_at DESC").Find(&admins).Error; err != nil {
		return nil, err
	}
	return admins, nil
}

// GORM Employee Repository