package attendance

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Attendance model
type Attendance struct {
	ID         uuid.UUID `gorm:"type:char(36);primary_key" json:"id"`
	EmployeeID uuid.UUID `gorm:"type:char(36);not null;uniqueIndex:idx_emp_date" json:"employee_id"`
	Date       string    `gorm:"type:varchar(10);not null;uniqueIndex:idx_emp_date" json:"date"`
	Status     string    `gorm:"type:varchar(20);not null;default:present" json:"status"`
	Note       string    `gorm:"type:text" json:"note"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func (a *Attendance) BeforeCreate(tx *gorm.DB) error {
	if a.ID == uuid.Nil {
		a.ID = uuid.New()
	}
	if a.Status == "" {
		a.Status = "present"
	}
	return nil
}

type AttendanceInfo struct {
	EmployeeID       uuid.UUID  `json:"employee_id"`
	EmployeeName     string     `json:"employee_name"`
	KeyNumber        string     `json:"key_number"`
	NationalID       string     `json:"national_id"`
	BranchName       string     `json:"branch_name"`
	VehicleType      string     `json:"vehicle_type"`
	Shift            string     `json:"shift"`
	ApplicationType  string     `json:"application_type,omitempty"`
	IsFlexible       bool       `json:"is_flexible"`
	LastShiftStartAt *time.Time `json:"last_shift_start_at,omitempty"`
	CutoffAt         *time.Time `json:"cutoff_at,omitempty"`
	Status           string     `json:"status"`
	Note             string     `json:"note"`
	HasWorkSession   bool       `json:"has_work_session"`
	IsManualEntry    bool       `json:"is_manual_entry"`
	IsManualStatus   bool       `json:"is_manual_status"`
	OrdersCount      int        `json:"orders_count"`
	SessionID        *uuid.UUID `json:"session_id,omitempty"`
	StartTime        *time.Time `json:"start_time,omitempty"`
	EndTime          *time.Time `json:"end_time,omitempty"`
	SessionStatus    string     `json:"session_status,omitempty"`
}
