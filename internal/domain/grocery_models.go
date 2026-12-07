package domain

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// GroceryTransaction represents a standalone grocery ledger entry (completely separate from Custody).
// Type: "PURCHASE" (goods taken from grocery -> increases balance owed to grocery)
// Type: "PAYMENT"  (money paid to grocery    -> decreases balance owed to grocery)
type GroceryTransaction struct {
	ID            uuid.UUID      `gorm:"type:char(36);primaryKey" json:"id"`
	BranchID      *uuid.UUID     `gorm:"type:char(36);index" json:"branch_id,omitempty"`
	Type          string         `gorm:"type:varchar(20);not null;index" json:"type"`
	Amount        float64        `gorm:"not null" json:"amount"`
	PaymentMethod string         `gorm:"type:varchar(20);default:''" json:"payment_method,omitempty"`
	Description   string         `gorm:"type:text" json:"description"`
	ImageURL      string         `gorm:"type:text" json:"image_url,omitempty"`
	Date          string         `gorm:"type:varchar(20);not null;index" json:"date"`
	CreatedByID   *uuid.UUID     `gorm:"type:char(36);index" json:"created_by_id,omitempty"`
	CreatedByName string         `gorm:"type:varchar(150)" json:"created_by_name,omitempty"`
	CreatedByRole string         `gorm:"type:varchar(50)" json:"created_by_role,omitempty"`
	CreatedAt     time.Time      `json:"created_at"`
	UpdatedAt     time.Time      `json:"updated_at"`
	DeletedAt     gorm.DeletedAt `gorm:"index" json:"-"`
}
