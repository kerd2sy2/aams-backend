package maintenance

import (
	"context"
	"errors"
	"math"

	"github.com/google/uuid"
)

type MaintenanceService interface {
	// Maintenance Logs
	GetEmployeeLogs(ctx context.Context, empID uuid.UUID, limit int) ([]MaintenanceLog, error)
	GetAllLogs(ctx context.Context, page, limit int, branchID *uuid.UUID) ([]MaintenanceLog, int64, error)
	GetEmployeeBranchID(ctx context.Context, empID uuid.UUID) (*uuid.UUID, error)

	// Maintenance Requests
	CreateRequest(ctx context.Context, req CreateMaintenanceRequestRequest, adminBranchID *uuid.UUID) (*MaintenanceRequest, error)
	UpdateRequest(ctx context.Context, id uuid.UUID, req UpdateMaintenanceRequestRequest) (*MaintenanceRequest, error)
	DeleteRequest(ctx context.Context, id uuid.UUID) error
	GetRequestByID(ctx context.Context, id uuid.UUID) (*MaintenanceRequest, error)
	GetAllRequests(ctx context.Context, filter MaintenanceRequestFilter, adminBranchID *uuid.UUID) ([]MaintenanceRequest, int64, error)
}

type maintenanceService struct {
	repo MaintenanceRepository
}

func NewMaintenanceService(repo MaintenanceRepository) MaintenanceService {
	return &maintenanceService{repo: repo}
}

func (s *maintenanceService) GetEmployeeLogs(ctx context.Context, empID uuid.UUID, limit int) ([]MaintenanceLog, error) {
	return s.repo.FindByEmployeeID(ctx, empID, limit)
}

func (s *maintenanceService) GetAllLogs(ctx context.Context, page, limit int, branchID *uuid.UUID) ([]MaintenanceLog, int64, error) {
	return s.repo.FindAllLogs(ctx, page, limit, branchID)
}

func (s *maintenanceService) GetEmployeeBranchID(ctx context.Context, empID uuid.UUID) (*uuid.UUID, error) {
	return s.repo.FindEmployeeBranchID(ctx, empID)
}

func (s *maintenanceService) CreateRequest(ctx context.Context, req CreateMaintenanceRequestRequest, adminBranchID *uuid.UUID) (*MaintenanceRequest, error) {
	if math.IsNaN(req.EstimatedCost) || math.IsInf(req.EstimatedCost, 0) || req.EstimatedCost < 0 ||
		math.IsNaN(req.ActualCost) || math.IsInf(req.ActualCost, 0) || req.ActualCost < 0 {
		return nil, errors.New("التكلفة غير صالحة")
	}

	priority := "MEDIUM"
	if req.Priority != "" {
		priority = req.Priority
	}
	status := "OPEN"
	if req.Status != "" {
		status = req.Status
	}

	// Enforce server-resolved branch scope when caller is branch-scoped
	branchID := req.BranchID
	if adminBranchID != nil {
		branchID = adminBranchID
	}

	m := &MaintenanceRequest{
		ID:               uuid.New(),
		VehiclePlate:     req.VehiclePlate,
		EmployeeID:       req.EmployeeID,
		IssueDescription: req.IssueDescription,
		Priority:         priority,
		EstimatedCost:    req.EstimatedCost,
		ActualCost:       req.ActualCost,
		WorkshopName:     req.WorkshopName,
		Status:           status,
		BranchID:         branchID,
		Notes:            req.Notes,
	}

	if err := s.repo.CreateRequest(ctx, m); err != nil {
		return nil, err
	}
	return s.repo.FindRequestByID(ctx, m.ID)
}

func (s *maintenanceService) UpdateRequest(ctx context.Context, id uuid.UUID, req UpdateMaintenanceRequestRequest) (*MaintenanceRequest, error) {
	if req.EstimatedCost != nil && (math.IsNaN(*req.EstimatedCost) || math.IsInf(*req.EstimatedCost, 0) || *req.EstimatedCost < 0) {
		return nil, errors.New("التكلفة المتوقعة غير صالحة")
	}
	if req.ActualCost != nil && (math.IsNaN(*req.ActualCost) || math.IsInf(*req.ActualCost, 0) || *req.ActualCost < 0) {
		return nil, errors.New("التكلفة الفعلية غير صالحة")
	}
	m, err := s.repo.FindRequestByID(ctx, id)
	if err != nil {
		return nil, errors.New("طلب الصيانة غير موجود")
	}

	if req.VehiclePlate != nil {
		m.VehiclePlate = *req.VehiclePlate
	}
	if req.EmployeeID != nil {
		m.EmployeeID = req.EmployeeID
	}
	if req.IssueDescription != nil {
		m.IssueDescription = *req.IssueDescription
	}
	if req.Priority != nil {
		m.Priority = *req.Priority
	}
	if req.EstimatedCost != nil {
		m.EstimatedCost = *req.EstimatedCost
	}
	if req.ActualCost != nil {
		m.ActualCost = *req.ActualCost
	}
	if req.WorkshopName != nil {
		m.WorkshopName = *req.WorkshopName
	}
	if req.Status != nil {
		m.Status = *req.Status
	}
	if req.BranchID != nil {
		m.BranchID = req.BranchID
	}
	if req.Notes != nil {
		m.Notes = *req.Notes
	}

	if err := s.repo.UpdateRequest(ctx, m); err != nil {
		return nil, err
	}
	return s.repo.FindRequestByID(ctx, id)
}

func (s *maintenanceService) DeleteRequest(ctx context.Context, id uuid.UUID) error {
	return s.repo.DeleteRequest(ctx, id)
}

func (s *maintenanceService) GetRequestByID(ctx context.Context, id uuid.UUID) (*MaintenanceRequest, error) {
	return s.repo.FindRequestByID(ctx, id)
}

func (s *maintenanceService) GetAllRequests(ctx context.Context, filter MaintenanceRequestFilter, adminBranchID *uuid.UUID) ([]MaintenanceRequest, int64, error) {
	if adminBranchID != nil {
		filter.BranchID = adminBranchID
	}
	return s.repo.FindAllRequests(ctx, filter)
}
