package system

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// AuditLog model
type AuditLog struct {
	ID        uuid.UUID  `gorm:"type:char(36);primary_key" json:"id"`
	AdminName string     `gorm:"type:varchar(100);not null" json:"admin_name"`
	Action    string     `gorm:"type:varchar(100);not null;index" json:"action"`
	Details   string     `gorm:"type:text" json:"details"`
	IPAddress string     `gorm:"type:varchar(50)" json:"ip_address"`
	BranchID  *uuid.UUID `gorm:"type:char(36);index" json:"branch_id"`
	CreatedAt time.Time  `gorm:"index" json:"created_at"`
}

func (a *AuditLog) BeforeCreate(tx *gorm.DB) error {
	if a.ID == uuid.Nil {
		a.ID = uuid.New()
	}
	return nil
}

// AppSetting key-value model
type AppSetting struct {
	ID        uuid.UUID      `gorm:"type:char(36);primary_key" json:"id"`
	Key       string         `gorm:"type:varchar(100);uniqueIndex;not null" json:"key"`
	Value     string         `gorm:"type:text" json:"value"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`
}

func (a *AppSetting) BeforeCreate(tx *gorm.DB) error {
	if a.ID == uuid.Nil {
		a.ID = uuid.New()
	}
	return nil
}

// Notification model
type Notification struct {
	ID         uuid.UUID  `gorm:"type:uuid;primary_key" json:"id"`
	BranchID   *uuid.UUID `gorm:"type:uuid;index" json:"branch_id"`
	AdminID    *uuid.UUID `gorm:"type:uuid;index" json:"admin_id"`
	EmployeeID *uuid.UUID `gorm:"type:uuid;index" json:"employee_id"`
	Title      string     `gorm:"type:varchar(255);not null" json:"title"`
	Body       string     `gorm:"type:text;not null" json:"body"`
	ImageURL   string     `gorm:"type:text" json:"image_url,omitempty"`
	Type       string     `gorm:"type:varchar(50);not null;index" json:"type"`
	Status     string     `gorm:"type:varchar(50);default:'unread';index" json:"status"`
	CreatedAt  time.Time  `gorm:"default:CURRENT_TIMESTAMP" json:"created_at"`
	UpdatedAt  time.Time  `gorm:"default:CURRENT_TIMESTAMP" json:"updated_at"`
}

func (n *Notification) BeforeCreate(tx *gorm.DB) error {
	if n.ID == uuid.Nil {
		n.ID = uuid.New()
	}
	return nil
}
