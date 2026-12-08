package system

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Dashboard DTOs
type DashboardStatsResponse struct {
	TotalEmployees    int64              `json:"total_employees"`
	TodayEmployees    int64              `json:"today_employees"`
	WorkingEmployees  int64              `json:"working_employees"`
	FinishedEmployees int64              `json:"finished_employees"`
	SickEmployees     int64              `json:"sick_employees"`
	ActiveEmployees   int64              `json:"active_employees"`
	TotalMotorcycles  int64              `json:"total_motorcycles"`
	ActiveMotorcycles int64              `json:"active_motorcycles"`
	TodayOrders       int64              `json:"today_orders"`
	TodayDistance     float64            `json:"today_distance"`
	TodayFuelCost     float64            `json:"today_fuel_cost"`
	AvgWorkingHours   float64            `json:"avg_working_hours"`
	DistanceChart     []ChartDataPoint   `json:"distance_chart"`
	OrdersChart       []ChartDataPoint   `json:"orders_chart"`
	FuelCostChart     []ChartDataPoint   `json:"fuel_cost_chart"`
	LatestActivities  []AuditLogResponse `json:"latest_activities"`
}

type ChartDataPoint struct {
	Date  string  `json:"date"`
	Value float64 `json:"value"`
}

// Report DTOs
type ReportFilter struct {
	StartDate     string     `form:"start_date"`
	EndDate       string     `form:"end_date"`
	EmployeeID    string     `form:"employee_id"`
	ApplicationID string     `form:"application_id"`
	BranchID      *uuid.UUID `form:"-"`
	Status        string     `form:"status"`
	IsReviewed    *bool      `form:"is_reviewed"`
	Page          int        `form:"page,default=1"`
	Limit         int        `form:"limit,default=50"`
}

type DailyAppSummary struct {
	AppType     string  `json:"app_type"`
	AppName     string  `json:"app_name"`
	TotalOrders int     `json:"total_orders"`
	TotalKM     float64 `json:"total_km"`
	TotalFuel   float64 `json:"total_fuel"`
	Count       int     `json:"count"`
}

type DailyEmployeeRow struct {
	EmployeeID       string  `json:"employee_id"`
	EmployeeName     string  `json:"employee_name"`
	BranchName       string  `json:"branch_name"`
	KeyNumber        string  `json:"key_number"`
	AppType          string  `json:"app_type"`
	AppName          string  `json:"app_name"`
	IdentifierCode   string  `json:"identifier_code,omitempty"`
	IdentifierName   string  `json:"identifier_name,omitempty"`
	MotorcycleNumber string  `json:"motorcycle_number"`
	SessionsCount    int     `json:"sessions_count"`
	OrdersCount      int     `json:"orders_count"`
	TotalOrders      int     `json:"total_orders"`
	Distance         float64 `json:"distance"`
	TotalKM          float64 `json:"total_km"`
	FuelCost         float64 `json:"fuel_cost"`
	TotalFuel        float64 `json:"total_fuel"`
	WorkingDuration  string  `json:"working_duration"`
	Status           string  `json:"status"`
	ReviewNotes      string  `json:"review_notes"`
	IsReviewed       bool    `json:"is_reviewed"`
}

type DailyAbsentRow struct {
	EmployeeID       string `json:"employee_id"`
	EmployeeName     string `json:"employee_name"`
	BranchName       string `json:"branch_name"`
	KeyNumber        string `json:"key_number"`
	MotorcycleNumber string `json:"motorcycle_number"`
	Status           string `json:"status"`
	Reason           string `json:"reason"`
}

type DailyReportResponse struct {
	Date            string             `json:"date"`
	TotalOrders     int                `json:"total_orders"`
	TotalKM         float64            `json:"total_km"`
	TotalFuel       float64            `json:"total_fuel"`
	TotalSessions   int                `json:"total_sessions"`
	AppSummaries    []DailyAppSummary  `json:"app_summaries"`
	Employees       []DailyEmployeeRow `json:"employees"`
	Rows            []DailyEmployeeRow `json:"rows"`
	AbsentEmployees []DailyAbsentRow   `json:"absent_employees,omitempty"`
}

// Audit Log DTOs
type AuditLogResponse struct {
	ID        uuid.UUID `json:"id"`
	AdminName string    `json:"admin_name"`
	Action    string    `json:"action"`
	Details   string    `json:"details"`
	IPAddress string    `json:"ip_address"`
	CreatedAt time.Time `json:"created_at"`
}

type BulkDeleteAuditLogsRequest struct {
	IDs []uuid.UUID `json:"ids" binding:"required"`
}

// Settings DTOs
type AppSettingsResponse struct {
	SiteName       string `json:"site_name"`
	LogoURL        string `json:"logo_url"`
	AppDownloadURL string `json:"app_download_url,omitempty"`
}

type UpdateAppSettingsRequest struct {
	SiteName       string `json:"site_name"`
	LogoURL        string `json:"logo_url"`
	AppDownloadURL string `json:"app_download_url"`
}

type PushTokenRequest struct {
	PushToken  string `json:"push_token"`
	DeviceUUID string `json:"device_uuid"`
	Language   string `json:"language"`
}

// Archive DTOs
type ArchivedItemDTO struct {
	ID         uuid.UUID  `json:"id"`
	Type       string     `json:"type"`
	TypeName   string     `json:"type_name"`
	Title      string     `json:"title"`
	Subtitle   string     `json:"subtitle"`
	Details    string     `json:"details"`
	BranchID   *uuid.UUID `json:"branch_id,omitempty"`
	BranchName string     `json:"branch_name,omitempty"`
	ArchivedAt time.Time  `json:"archived_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

type ArchiveFilter struct {
	Type     string     `form:"type"`
	Search   string     `form:"search"`
	BranchID *uuid.UUID `form:"-"`
	Page     int        `form:"page,default=1"`
	Limit    int        `form:"limit,default=50"`
}

type ArchiveStatsDTO struct {
	TotalEmployees    int64 `json:"total_employees"`
	TotalVehicles     int64 `json:"total_vehicles"`
	TotalBranches     int64 `json:"total_branches"`
	TotalDocuments    int64 `json:"total_documents"`
	TotalWorkSessions int64 `json:"total_work_sessions"`
	TotalLeaves       int64 `json:"total_leaves"`
	TotalMaintenance  int64 `json:"total_maintenance"`
	TotalViolations   int64 `json:"total_violations"`
	TotalTickets      int64 `json:"total_tickets"`
	GrandTotal        int64 `json:"grand_total"`
}

type ArchiveResponseDTO struct {
	Data       []ArchivedItemDTO `json:"data"`
	Stats      ArchiveStatsDTO   `json:"stats"`
	Total      int64             `json:"total"`
	Page       int               `json:"page"`
	Limit      int               `json:"limit"`
	TotalPages int               `json:"total_pages"`
}

type RestoreArchiveRequest struct {
	Type string    `json:"type" binding:"required"`
	ID   uuid.UUID `json:"id" binding:"required"`
}

type PermanentDeleteRequest struct {
	Type string    `json:"type" binding:"required"`
	ID   uuid.UUID `json:"id" binding:"required"`
}

type BulkArchiveRequest struct {
	Type string      `json:"type" binding:"required"`
	IDs  []uuid.UUID `json:"ids" binding:"required"`
}

// Cross-module Contracts
type IAuditLogger interface {
	Log(ctx context.Context, adminName, action, details, ipAddress string, branchID *uuid.UUID) error
}

type INotificationSender interface {
	SendNotification(ctx context.Context, branchID, adminID, employeeID *uuid.UUID, title, body, notifType string) error
}
