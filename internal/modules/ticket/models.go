package ticket

import (
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	ErrNotFound = errors.New("support ticket not found")
)

// TicketEmployeeDTO carries lightweight driver info hydrated on ticket reads (no N+1).
type TicketEmployeeDTO struct {
	ID               uuid.UUID `json:"id"`
	Name             string    `json:"name"`
	KeyNumber        string    `json:"key_number,omitempty"`
	Phone            string    `json:"phone,omitempty"`
	PersonalImage    string    `json:"personal_image,omitempty"`
	MotorcycleNumber string    `json:"motorcycle_number,omitempty"`
	BranchName       string    `json:"branch_name,omitempty"`
}

// SupportTicket Model for internal ticketing and complaints
type SupportTicket struct {
	ID            uuid.UUID          `gorm:"type:char(36);primary_key" json:"id"`
	TicketNumber  string             `gorm:"type:varchar(50);index;not null" json:"ticket_number"`
	EmployeeID    *uuid.UUID         `gorm:"type:char(36);index" json:"employee_id"`
	Employee      *TicketEmployeeDTO `gorm:"-" json:"employee,omitempty"`
	ViolationID   *uuid.UUID         `gorm:"type:char(36);index" json:"violation_id"`
	Subject       string             `gorm:"type:varchar(255);not null" json:"subject"`
	Category      string             `gorm:"type:varchar(50);default:'OPERATIONAL';index" json:"category"`
	Priority      string             `gorm:"type:varchar(20);default:'MEDIUM';index" json:"priority"`
	Status        string             `gorm:"type:varchar(30);default:'OPEN';index" json:"status"`
	Description   string             `gorm:"type:text;not null" json:"description"`
	Attachments   string             `gorm:"type:text;default:''" json:"attachments"`
	Resolution    string             `gorm:"type:text" json:"resolution"`
	RepliedByName string             `gorm:"type:varchar(120);default:''" json:"replied_by_name"`
	RepliedAt     *time.Time         `json:"replied_at,omitempty"`
	HistoryLog    string             `gorm:"type:text;default:''" json:"history_log"`
	BranchID      *uuid.UUID         `gorm:"type:char(36);index" json:"branch_id"`
	CreatedAt     time.Time          `json:"created_at"`
	UpdatedAt     time.Time          `json:"updated_at"`
	DeletedAt     gorm.DeletedAt     `gorm:"index" json:"-"`
}

func (t *SupportTicket) BeforeCreate(tx *gorm.DB) error {
	if t.ID == uuid.Nil {
		t.ID = uuid.New()
	}
	return nil
}
