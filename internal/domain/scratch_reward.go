package domain

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ScratchReward represents an instant scratch-card bonus issued to a specific employee.
// Intentionally isolated from payroll/salary calculations — confirmed manually by a supervisor.
type ScratchReward struct {
	ID               uuid.UUID      `gorm:"type:char(36);primary_key" json:"id"`
	BranchID         *uuid.UUID     `gorm:"type:char(36);index" json:"branch_id"`
	EmployeeID       uuid.UUID      `gorm:"type:char(36);index;not null" json:"employee_id"`
	Employee         *Employee      `gorm:"foreignKey:EmployeeID" json:"employee,omitempty"`
	EmployeeName     string         `gorm:"type:varchar(255)" json:"employee_name"`
	Amount           float64        `gorm:"type:decimal(10,2);not null" json:"amount"`
	Title            string         `gorm:"type:varchar(120);default:'مكافأة خاصة'" json:"title"`
	Note             string         `gorm:"type:text" json:"note"`
	Status           string         `gorm:"type:varchar(20);default:'PENDING';index" json:"status"` // PENDING, SCRATCHED, PAID
	CreatedByAdminID *uuid.UUID     `gorm:"type:char(36)" json:"created_by_admin_id"`
	CreatedByName    string         `gorm:"type:varchar(120)" json:"created_by_name"`
	ScratchedAt      *time.Time     `json:"scratched_at"`
	PaidByAdminID    *uuid.UUID     `gorm:"type:char(36)" json:"paid_by_admin_id"`
	PaidByName       string         `gorm:"type:varchar(120)" json:"paid_by_name"`
	PaidAt           *time.Time     `json:"paid_at"`
	CreatedAt        time.Time      `json:"created_at"`
	UpdatedAt        time.Time      `json:"updated_at"`
	DeletedAt        gorm.DeletedAt `gorm:"index" json:"-"`
}

func (r *ScratchReward) BeforeCreate(tx *gorm.DB) error {
	if r.ID == uuid.Nil {
		r.ID = uuid.New()
	}
	if r.Status == "" {
		r.Status = "PENDING"
	}
	if r.Title == "" {
		r.Title = "مكافأة خاصة"
	}
	return nil
}
