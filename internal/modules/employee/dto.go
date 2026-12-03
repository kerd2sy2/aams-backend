package employee

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"
)

type FlexiblePermissions string

func (p *FlexiblePermissions) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*p = ""
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		*p = FlexiblePermissions(s)
		return nil
	}
	var arr []interface{}
	if err := json.Unmarshal(data, &arr); err == nil {
		b, errMarshal := json.Marshal(arr)
		if errMarshal != nil {
			*p = FlexiblePermissions(trimmed)
			return nil
		}
		*p = FlexiblePermissions(string(b))
		return nil
	}
	*p = FlexiblePermissions(trimmed)
	return nil
}

func (p FlexiblePermissions) String() string {
	return string(p)
}

type CreateEmployeeRequest struct {
	Name                     string              `json:"name" binding:"required"`
	JobRole                  string              `json:"job_role"`
	EmployeeNumber           string              `json:"employee_number"`
	Phone                    string              `json:"phone"`
	PersonalImage            string              `json:"personal_image"`
	NationalID               string              `json:"national_id" binding:"required"`
	IqamaExpirationDate      *string             `json:"iqama_expiration_date"`
	LicenseExpirationDate    *string             `json:"license_expiration_date"`
	Nationality              string              `json:"nationality"`
	DateOfBirth              *string             `json:"date_of_birth"`
	LocalizedNames           string              `json:"localized_names"`
	NationalIDImage          string              `json:"national_id_image"`
	DrivingLicenseImage      string              `json:"driving_license_image"`
	PassportImage            string              `json:"passport_image"`
	VehicleRegistrationImage string              `json:"vehicle_registration_image"`
	KeyNumber                string              `json:"key_number"`
	MotorcycleNumber         string              `json:"motorcycle_number"`
	ClearMotorcycle          bool                `json:"clear_motorcycle"`
	ApplicationID            string              `json:"application_id"`
	ApplicationType          string              `json:"application_type"`
	AssignedApps             *string             `json:"assigned_apps"`
	VehicleType              string              `json:"vehicle_type"`
	Shift                    string              `json:"shift"`
	WorkStatus               string              `json:"work_status"`
	IsVerified               *bool               `json:"is_verified"`
	BranchID                 *uuid.UUID          `json:"branch_id"`
	ClearBranch              bool                `json:"clear_branch"`
	RoleID                   *uuid.UUID          `json:"role_id"`
	RoleName                 string              `json:"role_name"`
	Permissions              FlexiblePermissions `json:"permissions"`
}

type UpdateEmployeeRequest struct {
	Name                     string              `json:"name"`
	JobRole                  string              `json:"job_role"`
	EmployeeNumber           string              `json:"employee_number"`
	Phone                    string              `json:"phone"`
	PersonalImage            string              `json:"personal_image"`
	NationalID               string              `json:"national_id"`
	IqamaExpirationDate      *string             `json:"iqama_expiration_date"`
	LicenseExpirationDate    *string             `json:"license_expiration_date"`
	Nationality              string              `json:"nationality"`
	DateOfBirth              *string             `json:"date_of_birth"`
	LocalizedNames           string              `json:"localized_names"`
	NationalIDImage          string              `json:"national_id_image"`
	DrivingLicenseImage      string              `json:"driving_license_image"`
	PassportImage            string              `json:"passport_image"`
	VehicleRegistrationImage string              `json:"vehicle_registration_image"`
	KeyNumber                string              `json:"key_number"`
	MotorcycleNumber         string              `json:"motorcycle_number"`
	ClearMotorcycle          bool                `json:"clear_motorcycle"`
	ApplicationID            string              `json:"application_id"`
	ApplicationType          string              `json:"application_type"`
	AssignedApps             *string             `json:"assigned_apps"`
	VehicleType              string              `json:"vehicle_type"`
	Shift                    string              `json:"shift"`
	WorkStatus               string              `json:"work_status"`
	IsVerified               *bool               `json:"is_verified"`
	BranchID                 *uuid.UUID          `json:"branch_id"`
	ClearBranch              bool                `json:"clear_branch"`
	RoleID                   *uuid.UUID          `json:"role_id"`
	RoleName                 string              `json:"role_name"`
	ClearRole                bool                `json:"clear_role"`
	Permissions              FlexiblePermissions `json:"permissions"`
}

type SetPhoneRequest struct {
	Phone string `json:"phone" binding:"required"`
}

type SetLocalizedNameRequest struct {
	Language string `json:"language" binding:"required"`
	Name     string `json:"name" binding:"required"`
}

type UpdateMyProfileRequest struct {
	Language              string  `json:"language"`
	LocalizedName         *string `json:"localized_name"`
	Nationality           *string `json:"nationality"`
	IqamaExpirationDate   *string `json:"iqama_expiration_date"`
	LicenseExpirationDate *string `json:"license_expiration_date"`
	DateOfBirth           *string `json:"date_of_birth"`
	Phone                 *string `json:"phone"`
	PersonalImage         *string `json:"personal_image"`
	NationalIDImage       *string `json:"national_id_image"`
	DrivingLicenseImage   *string `json:"driving_license_image"`
}

type UpdateLocationRequest struct {
	Latitude       float64  `json:"latitude" binding:"required"`
	Longitude      float64  `json:"longitude" binding:"required"`
	Speed          *float64 `json:"speed"`
	Heading        *float64 `json:"heading"`
	IsVPN          *bool    `json:"is_vpn"`
	IsMockLocation *bool    `json:"is_mock_location"`
}

type EmployeeLocationDTO struct {
	ID                 string   `json:"id"`
	Name               string   `json:"name"`
	JobRole            string   `json:"job_role"`
	EmployeeNumber     string   `json:"employee_number"`
	Phone              string   `json:"phone"`
	PersonalImage      string   `json:"personal_image"`
	NationalID         string   `json:"national_id"`
	KeyNumber          string   `json:"key_number"`
	MotorcycleNumber   string   `json:"motorcycle_number"`
	ApplicationType    string   `json:"application_type"`
	Shift              string   `json:"shift"`
	BranchID           *string  `json:"branch_id"`
	BranchName         string   `json:"branch_name"`
	Latitude           *float64 `json:"latitude"`
	Longitude          *float64 `json:"longitude"`
	LastLocationAt     *string  `json:"last_location_at"`
	IsShiftActive      bool     `json:"is_shift_active"`
	ActiveSessionID    *string  `json:"active_session_id"`
	IsVPN              bool     `json:"is_vpn"`
	IsMockLocation     bool     `json:"is_mock_location"`
	OutOfZone          bool     `json:"out_of_zone"`
	DistanceFromTaifKm *float64 `json:"distance_from_taif_km"`
}

type EmployeeFilter struct {
	Search          string     `form:"search"`
	ApplicationID   string     `form:"application_id"`
	ApplicationType string     `form:"application_type"`
	BranchIDStr     string     `form:"branch_id"`
	BranchID        *uuid.UUID `form:"-"`
	JobRole         string     `form:"job_role"`
	CrossBranch     bool       `form:"cross_branch"`
	Page            int        `form:"page,default=1"`
	Limit           int        `form:"limit,default=10"`
	SortBy          string     `form:"sort_by,default=created_at"`
	Order           string     `form:"order,default=desc"`
}

type PaginatedEmployeeResponse struct {
	Data       interface{} `json:"data"`
	Total      int64       `json:"total"`
	Page       int         `json:"page"`
	Limit      int         `json:"limit"`
	TotalPages int         `json:"total_pages"`
}

type OilSetupEntry struct {
	EmployeeID            string  `json:"employee_id" binding:"required,uuid"`
	LastOilChangeDistance float64 `json:"last_oil_change_distance"`
}

type BatchOilSetupRequest struct {
	Entries []OilSetupEntry `json:"entries" binding:"required,dive"`
}

type ChangePasswordRequest struct {
	OldPassword string `json:"old_password"`
	NewPassword string `json:"new_password" binding:"required"`
}

// Cross-module Contract DTOs
type EmployeeDTO struct {
	ID                    uuid.UUID  `json:"id"`
	Name                  string     `json:"name"`
	JobRole               string     `json:"job_role"`
	EmployeeNumber        string     `json:"employee_number"`
	Phone                 string     `json:"phone"`
	NationalID            string     `json:"national_id"`
	BranchID              *uuid.UUID `json:"branch_id"`
	BranchName            string     `json:"branch_name"`
	VehicleType           string     `json:"vehicle_type"`
	MotorcycleNumber      string     `json:"motorcycle_number"`
	ApplicationID         string     `json:"application_id"`
	ApplicationType       string     `json:"application_type"`
	TotalDistance         float64    `json:"total_distance"`
	LastOilChangeDistance float64    `json:"last_oil_change_distance"`
	Latitude              *float64   `json:"latitude"`
	Longitude             *float64   `json:"longitude"`
}

type IEmployeeContract interface {
	GetEmployee(ctx context.Context, id uuid.UUID) (*EmployeeDTO, error)
	FindByNationalID(ctx context.Context, nationalID string) (*EmployeeDTO, error)
	UpdateOnStartWork(ctx context.Context, id uuid.UUID, appID, appType, motorcycleNumber string) error
	UpdateOnEndWork(ctx context.Context, id uuid.UUID, addedDistance float64, totalOrders int) error
}
