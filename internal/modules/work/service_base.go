package work

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"

)

type EmployeeData struct {
	ID                    uuid.UUID
	Name                  string
	NationalID            string
	BranchID              *uuid.UUID
	VehicleType           string
	MotorcycleNumber      string
	ApplicationID         string
	ApplicationType       string
	TotalDistance         float64
	LastOilChangeDistance float64
	LastOilChangeDate     *time.Time
}

type ExternalEmployeeProvider interface {
	GetEmployee(ctx context.Context, id uuid.UUID) (*EmployeeData, error)
	UpdateEmployeeOnStartWork(ctx context.Context, id uuid.UUID, appID, appType, motorcycleNumber string) error
	UpdateEmployeeOnEndWork(ctx context.Context, id uuid.UUID, addedDistance float64, totalOrders int) error
	SendShiftApprovalNotification(ctx context.Context, empID uuid.UUID, sessionID uuid.UUID, ordersCount int, fuelCost float64, supervisorName string) error
	SendShiftStartedNotificationToSupervisor(ctx context.Context, empID uuid.UUID, session *WorkSession, previousMotorcycle string) error
	SendShiftStartedBySupervisorToEmployee(ctx context.Context, empID uuid.UUID, sessionID uuid.UUID, supervisorName, motorcycleNumber string) error
	SendShiftEndedNotificationToSupervisor(ctx context.Context, empID uuid.UUID, session *WorkSession) error
}

type VehicleData struct {
	ID                uuid.UUID
	PlateNumber       string
	VehicleType       string
	Brand             string
	CurrentKM         float64
	LastOilChangeKM   float64
	LastOilChangeDate *time.Time
	TotalDistance     float64
	IsOdometerBroken  bool
	RegistrationImage string
	Status            string
	BranchID          *uuid.UUID
}

type ExternalVehicleProvider interface {
	GetVehicleInfo(ctx context.Context, plateNumber string) (*VehicleData, error)
	UpdateVehicleKM(ctx context.Context, plateNumber string, km float64) error
	SyncVehicleKMOnStart(ctx context.Context, plateNumber string, km float64) error
	HasActiveMaintenance(ctx context.Context, motorcycleNumber string) (bool, error)
	EnsureVehicleExists(ctx context.Context, plateNumber string, vehicleType string, branchID *uuid.UUID, startKM float64) (*VehicleData, error)
	GetOilHistoryRaw(ctx context.Context, plateNumber string) ([]rawOilTxRow, []rawShiftRow, error)
}

type StorageProvider interface {
	SaveBase64Image(data, folder string) (string, error)
}

type WorkService interface {
	GetActiveSession(ctx context.Context, empID uuid.UUID) (*WorkSessionDTO, error)
	CountTodaySessions(ctx context.Context, empID uuid.UUID) (int64, error)
	StartWork(ctx context.Context, req StartWorkRequest) (*WorkSession, error)
	EndWork(ctx context.Context, req EndWorkRequest, reviewerID *uuid.UUID, reviewerName string, isSupervisor bool) (*WorkSession, error)
	SwapVehicle(ctx context.Context, req SwapVehicleRequest, actorName, actorRole string, actorBranchID *uuid.UUID, isSupervisor bool) (*WorkSession, error)
	UpdateWorkSession(ctx context.Context, sessionID uuid.UUID, req UpdateWorkSessionRequest, adminName string) (*WorkSession, error)
	DeleteWorkSession(ctx context.Context, sessionID uuid.UUID, branchFilter *uuid.UUID, adminName string) (*WorkSession, error)
	ReviewSession(ctx context.Context, sessionID uuid.UUID, req ReviewWorkSessionRequest, reviewerID *uuid.UUID, reviewerName string) (*WorkSession, error)
	GetLastSessionOrVehicleKM(ctx context.Context, empID uuid.UUID, motorcycleNumber string) (*LastKMResponse, error)
	ScanPlateImage(ctx context.Context, imageBase64 string) (map[string]interface{}, error)
	RecordPlateFeedback(ctx context.Context, req PlateFeedbackRequest) error
	CheckOilChange(ctx context.Context, empID uuid.UUID, motorcycleNumber string) (*OilChangeCheckResponse, error)
	GetOilChangeHistory(ctx context.Context, empID uuid.UUID, motorcycleNumber string) (*OilHistoryResponse, error)
	GetSessionByID(ctx context.Context, sessionID uuid.UUID) (*WorkSession, error)
	GetEmployeeBranchID(ctx context.Context, empID uuid.UUID) *uuid.UUID
	GetVehicleBranchID(ctx context.Context, plateNumber string) (*uuid.UUID, bool)
	GetActiveSessions(ctx context.Context, branchID *uuid.UUID) ([]WorkSession, error)
	SupervisorStartShift(ctx context.Context, req SupervisorStartShiftRequest, supervisorID uuid.UUID, supervisorName, supervisorRole string, supervisorBranchID *uuid.UUID) (*WorkSession, error)
	SupervisorEndShift(ctx context.Context, req SupervisorEndShiftRequest, supervisorID uuid.UUID, supervisorName, supervisorRole string, supervisorBranchID *uuid.UUID) (*WorkSession, error)
	SaveManualEntries(ctx context.Context, req ManualWorkEntryRequest, reviewerID *uuid.UUID, reviewerName string) ([]WorkSession, error)
	GetMyIdentifiers(ctx context.Context, empID uuid.UUID) ([]MyIdentifierDTO, error)
}

type workService struct {
	repo            WorkRepository
	empProvider     ExternalEmployeeProvider
	vehicleProvider ExternalVehicleProvider
	storage         StorageProvider
}

func NewWorkService(
	repo WorkRepository,
	empProvider ExternalEmployeeProvider,
	vehicleProvider ExternalVehicleProvider,
	storage StorageProvider,
) WorkService {
	return &workService{
		repo:            repo,
		empProvider:     empProvider,
		vehicleProvider: vehicleProvider,
		storage:         storage,
	}
}

func oilChangeInterval(vehicleType string) float64 {
	vt := strings.TrimSpace(vehicleType)
	if strings.EqualFold(vt, "car") || vt == "سيارة" {
		return 10000
	}
	return 1000 // motorcycle default
}

// isBoxerBrand returns true for Bajaj Boxer motorcycles whose 6th odometer digit is tenths-of-km.
func isBoxerBrand(brand string) bool {
	b := strings.ToLower(strings.TrimSpace(brand))
	if b == "" {
		return false
	}
	return strings.Contains(b, "boxer") ||
		strings.Contains(b, "bajaj") ||
		strings.Contains(b, "بوكسر") ||
		strings.Contains(b, "بوكسير") ||
		strings.Contains(b, "باجاج")
}

// normalizeOdometerByBrand drops the 6th digit (tenths) on Boxer motorcycles when 6 digits are entered; Honda keeps all 6 digits.
func normalizeOdometerByBrand(km float64, brand string) float64 {
	if km >= 100000 && km < 1000000 && isBoxerBrand(brand) {
		return math.Floor(km / 10)
	}
	return km
}

func (s *workService) GetMyIdentifiers(ctx context.Context, empID uuid.UUID) ([]MyIdentifierDTO, error) {
	if empID == uuid.Nil {
		return []MyIdentifierDTO{}, nil
	}

	assignedApps, applicationID, err := s.repo.FindEmployeeAssignedApps(ctx, empID)
	if err != nil {
		return []MyIdentifierDTO{}, nil
	}

	codeSet := make(map[string]struct{})
	addCode := func(raw string) {
		clean := strings.TrimSpace(raw)
		if clean != "" {
			codeSet[clean] = struct{}{}
		}
	}

	rawAssigned := strings.TrimSpace(assignedApps)
	if strings.HasPrefix(rawAssigned, "{") {
		var obj map[string]interface{}
		if err := json.Unmarshal([]byte(rawAssigned), &obj); err == nil {
			for _, v := range obj {
				switch val := v.(type) {
				case string:
					addCode(val)
				case map[string]interface{}:
					if str, ok := val["app_id"].(string); ok {
						addCode(str)
					} else if str, ok := val["id"].(string); ok {
						addCode(str)
					}
				}
			}
		}
	} else if strings.HasPrefix(rawAssigned, "[") {
		var arr []map[string]interface{}
		if err := json.Unmarshal([]byte(rawAssigned), &arr); err == nil {
			for _, item := range arr {
				if str, ok := item["app_id"].(string); ok {
					addCode(str)
				} else if str, ok := item["id"].(string); ok {
					addCode(str)
				}
			}
		}
	}
	addCode(applicationID)

	if len(codeSet) == 0 {
		return []MyIdentifierDTO{}, nil
	}

	codes := make([]string, 0, len(codeSet))
	for code := range codeSet {
		codes = append(codes, code)
	}

	rows, err := s.repo.FindIdentifiersByCodes(ctx, codes)
	if err != nil || rows == nil {
		return []MyIdentifierDTO{}, nil
	}
	return rows, nil
}
