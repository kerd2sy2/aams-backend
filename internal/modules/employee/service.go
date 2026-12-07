package employee

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	sharedRepo "delivery-backend/internal/repository"
	"delivery-backend/pkg/barcode"
)

type EmployeeService interface {
	Create(ctx context.Context, req CreateEmployeeRequest) (*Employee, error)
	Update(ctx context.Context, id uuid.UUID, req UpdateEmployeeRequest) (*Employee, error)
	Delete(ctx context.Context, id uuid.UUID) error
	FindByID(ctx context.Context, id uuid.UUID) (*Employee, error)
	FindAll(ctx context.Context, filter EmployeeFilter) ([]Employee, int64, error)
	Search(ctx context.Context, query string, branchID *uuid.UUID) ([]Employee, error)
	GetWorkingEmployees(ctx context.Context, branchID *uuid.UUID) ([]Employee, error)
	GetLocations(ctx context.Context, branchID *uuid.UUID) ([]EmployeeLocationDTO, error)
	GetGatherings(ctx context.Context, branchID *uuid.UUID) ([]GatheringZoneDTO, error)
	GetEmployeeRoute(ctx context.Context, empID uuid.UUID, sessionID string) (*ShiftRouteResponse, error)
	UpdateLocation(ctx context.Context, id uuid.UUID, req UpdateLocationRequest) error
	AppendLocationBatch(ctx context.Context, id uuid.UUID, req BatchLocationRequest) (float64, int, error)
	SetPhone(ctx context.Context, id uuid.UUID, phone string) error
	SetWorkStatus(ctx context.Context, id uuid.UUID, workStatus string) error
	SetLocalizedName(ctx context.Context, id uuid.UUID, lang, name string) (string, error)
	UpdateMyProfile(ctx context.Context, id uuid.UUID, req UpdateMyProfileRequest) (*Employee, error)
	SaveVehicleRegistrationImage(ctx context.Context, empID uuid.UUID, plate, plateDigits, imageURL string) error
	ChangePassword(ctx context.Context, id uuid.UUID, oldPassword, newPassword string) error
	CheckPasswordResetAllowed(ctx context.Context, id uuid.UUID, callerRole string) error
	ResetPassword(ctx context.Context, id uuid.UUID, newPassword string) error
	BatchSetOilChange(ctx context.Context, req BatchOilSetupRequest) (int, error)
	GenerateBarcode(nationalID string) (string, error)
	GenerateQRCode(nationalID string) (string, error)
}

type employeeService struct {
	repo       EmployeeRepository
	adminRepo  sharedRepo.AdminRepository
	locStore   LiveLocationStore
	routeStore ShiftRouteStore
}

func NewEmployeeService(repo EmployeeRepository, adminRepo ...sharedRepo.AdminRepository) EmployeeService {
	svc := &employeeService{
		repo:       repo,
		locStore:   NewLiveLocationStoreFromEnv(),
		routeStore: NewShiftRouteStoreFromEnv(),
	}
	if len(adminRepo) > 0 {
		svc.adminRepo = adminRepo[0]
	}
	return svc
}

func (s *employeeService) Create(ctx context.Context, req CreateEmployeeRequest) (*Employee, error) {
	existing, _ := s.repo.FindByNationalID(ctx, req.NationalID)
	if existing != nil {
		return nil, ErrNationalIDRegistered
	}

	barcodeData, _ := s.GenerateBarcode(req.NationalID)
	qrData, _ := s.GenerateQRCode(req.NationalID)

	// Default password is national ID
	hashedPwd, _ := bcrypt.GenerateFromPassword([]byte(req.NationalID), bcrypt.DefaultCost)

	emp := &Employee{
		ID:                       uuid.New(),
		Name:                     req.Name,
		JobRole:                  req.JobRole,
		EmployeeNumber:           req.EmployeeNumber,
		Phone:                    req.Phone,
		PersonalImage:            req.PersonalImage,
		NationalID:               req.NationalID,
		PasswordHash:             string(hashedPwd),
		IqamaExpirationDate:      req.IqamaExpirationDate,
		LicenseExpirationDate:    req.LicenseExpirationDate,
		Nationality:              strings.TrimSpace(req.Nationality),
		DateOfBirth:              req.DateOfBirth,
		LocalizedNames:           strings.TrimSpace(req.LocalizedNames),
		NationalIDImage:          req.NationalIDImage,
		DrivingLicenseImage:      req.DrivingLicenseImage,
		PassportImage:            req.PassportImage,
		VehicleRegistrationImage: req.VehicleRegistrationImage,
		KeyNumber:                req.KeyNumber,
		MotorcycleNumber:         req.MotorcycleNumber,
		ApplicationID:            req.ApplicationID,
		ApplicationType:          req.ApplicationType,
		VehicleType:              req.VehicleType,
		Shift:                    req.Shift,
		BranchID:                 req.BranchID,
		RoleID:                   req.RoleID,
		RoleName:                 req.RoleName,
		Permissions:              string(req.Permissions),
		Barcode:                  barcodeData,
		QRCode:                   qrData,
		Language:                 "ar",
		MustChangePassword:       true,
	}

	if emp.JobRole == "" {
		emp.JobRole = "DRIVER"
	}
	if emp.VehicleType == "" {
		emp.VehicleType = "motorcycle"
	}
	if emp.Shift == "" {
		emp.Shift = "morning"
	}
	if req.AssignedApps != nil {
		emp.AssignedApps = *req.AssignedApps
	}

	if err := s.repo.Create(ctx, emp); err != nil {
		return nil, fmt.Errorf("فشل في حفظ الموظف: %w", err)
	}

	return emp, nil
}

func (s *employeeService) Update(ctx context.Context, id uuid.UUID, req UpdateEmployeeRequest) (*Employee, error) {
	emp, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, ErrEmployeeNotFound
	}

	if req.NationalID != "" && req.NationalID != emp.NationalID {
		existing, _ := s.repo.FindByNationalID(ctx, req.NationalID)
		if existing != nil && existing.ID != emp.ID {
			return nil, errors.New("رقم الهوية مسجل لموظف آخر")
		}
		emp.NationalID = req.NationalID
		emp.Barcode, _ = s.GenerateBarcode(req.NationalID)
		emp.QRCode, _ = s.GenerateQRCode(req.NationalID)
	}

	if req.Name != "" {
		emp.Name = req.Name
	}
	if req.JobRole != "" {
		emp.JobRole = req.JobRole
	}
	if req.EmployeeNumber != "" {
		emp.EmployeeNumber = req.EmployeeNumber
	}
	if req.Phone != "" {
		emp.Phone = req.Phone
	}
	if req.PersonalImage != "" {
		emp.PersonalImage = req.PersonalImage
	}
	if req.IqamaExpirationDate != nil {
		emp.IqamaExpirationDate = req.IqamaExpirationDate
	}
	if req.LicenseExpirationDate != nil {
		emp.LicenseExpirationDate = req.LicenseExpirationDate
	}
	if strings.TrimSpace(req.Nationality) != "" {
		emp.Nationality = strings.TrimSpace(req.Nationality)
	}
	if req.DateOfBirth != nil {
		emp.DateOfBirth = req.DateOfBirth
	}
	if strings.TrimSpace(req.LocalizedNames) != "" {
		emp.LocalizedNames = strings.TrimSpace(req.LocalizedNames)
	}
	if req.NationalIDImage != "" {
		emp.NationalIDImage = req.NationalIDImage
	}
	if req.DrivingLicenseImage != "" {
		emp.DrivingLicenseImage = req.DrivingLicenseImage
	}
	if req.PassportImage != "" {
		emp.PassportImage = req.PassportImage
	}
	if req.VehicleRegistrationImage != "" {
		emp.VehicleRegistrationImage = req.VehicleRegistrationImage
	}
	if req.KeyNumber != "" {
		emp.KeyNumber = req.KeyNumber
	}
	if req.ClearMotorcycle {
		emp.MotorcycleNumber = ""
		if req.KeyNumber == "" {
			emp.KeyNumber = ""
		}
		if req.VehicleRegistrationImage == "" {
			emp.VehicleRegistrationImage = ""
		}
	} else if req.MotorcycleNumber != "" {
		newPlate := strings.TrimSpace(req.MotorcycleNumber)
		plateChanged := strings.TrimSpace(emp.MotorcycleNumber) != newPlate
		emp.MotorcycleNumber = newPlate
		// When vehicle changes, ALWAYS sync Istimara from the new vehicle (never carry over old bike's Istimara)
		if plateChanged {
			emp.VehicleRegistrationImage = s.repo.FindVehicleRegistrationByPlate(ctx, newPlate)
		}
	}
	oldAssignedApps := emp.AssignedApps
	oldAppType := emp.ApplicationType
	oldAppID := emp.ApplicationID

	if req.AssignedApps != nil {
		emp.AssignedApps = *req.AssignedApps
		emp.ApplicationID = req.ApplicationID
		emp.ApplicationType = req.ApplicationType
	} else {
		if req.ApplicationID != "" {
			emp.ApplicationID = req.ApplicationID
		}
		if req.ApplicationType != "" {
			emp.ApplicationType = req.ApplicationType
		}
	}
	if req.VehicleType != "" {
		emp.VehicleType = req.VehicleType
	}
	if req.Shift != "" {
		emp.Shift = req.Shift
	}
	if ws := strings.ToUpper(strings.TrimSpace(req.WorkStatus)); ws == "ACTIVE" || ws == "SICK_LEAVE" || ws == "DOC_ISSUE" || ws == "ABSCONDED_RESIGNED" {
		emp.WorkStatus = ws
	}
	if req.IsVerified != nil {
		emp.IsVerified = *req.IsVerified
	}
	if req.ClearBranch {
		emp.BranchID = nil
		emp.Branch = nil
	} else if req.BranchID != nil {
		emp.BranchID = req.BranchID
		emp.Branch = nil
	}
	if req.ClearRole || (req.RoleID == nil && (req.Permissions == "" || req.Permissions == "[]")) {
		emp.RoleID = nil
		emp.RoleObj = nil
		emp.RoleName = ""
		emp.Permissions = ""
	} else if req.RoleID != nil {
		emp.RoleID = req.RoleID
		emp.RoleObj = nil
		emp.RoleName = req.RoleName
		emp.Permissions = string(req.Permissions)
	} else if req.Permissions != "" && req.Permissions != "[]" {
		emp.Permissions = string(req.Permissions)
	}

	// Prevent GORM Save() from overwriting updated foreign keys with stale preloaded associations
	emp.Branch = nil
	emp.RoleObj = nil
	if err := s.repo.Update(ctx, emp); err != nil {
		return nil, fmt.Errorf("فشل في تحديث بيانات الموظف: %w", err)
	}

	s.repo.SyncIdentifierAssignments(
		ctx,
		emp.ID,
		emp.Name,
		oldAssignedApps,
		oldAppType,
		oldAppID,
		emp.AssignedApps,
		emp.ApplicationType,
		emp.ApplicationID,
	)

	// Bidirectional sync: keep any non-executive Admin linked to this Employee aligned
	// Security: never escalate a linked admin to executive/admin/cross-branch roles or wildcard "*" via employee edits
	if s.adminRepo != nil {
		if linkedAdmin, _ := s.adminRepo.FindByEmployeeID(ctx, emp.ID); linkedAdmin != nil {
			curRole := strings.ToUpper(strings.TrimSpace(linkedAdmin.Role))
			newRole := strings.ToUpper(strings.TrimSpace(emp.JobRole))
			permLower := strings.ToLower(emp.Permissions)
			isProtected := curRole == "SUPER_ADMIN" || curRole == "OWNER" || curRole == "GENERAL_MANAGER" ||
				strings.EqualFold(strings.TrimSpace(linkedAdmin.Username), "aams")
			isEscalation := newRole == "SUPER_ADMIN" || newRole == "OWNER" || newRole == "GENERAL_MANAGER" ||
				newRole == "ADMIN" || newRole == "ACCOUNTANT" || newRole == "OPERATIONS" ||
				strings.Contains(permLower, "*") || strings.Contains(permLower, "all_branches") ||
				strings.Contains(permLower, "branches.manage") || strings.Contains(permLower, "branches:all")
			if !isProtected && !isEscalation {
				linkedAdmin.RoleID = emp.RoleID
				linkedAdmin.Permissions = emp.Permissions
				linkedAdmin.PermissionsConfigured = (emp.Permissions != "")
				if emp.JobRole != "" {
					linkedAdmin.Role = emp.JobRole
				}
				linkedAdmin.BranchID = emp.BranchID
				linkedAdmin.Branch = nil
				linkedAdmin.RoleObj = nil
				_ = s.adminRepo.Update(ctx, linkedAdmin)
			}
		}
	}

	return emp, nil
}

func (s *employeeService) Delete(ctx context.Context, id uuid.UUID) error {
	return s.repo.Delete(ctx, id)
}

func (s *employeeService) FindByID(ctx context.Context, id uuid.UUID) (*Employee, error) {
	return s.repo.FindByID(ctx, id)
}

func (s *employeeService) FindAll(ctx context.Context, filter EmployeeFilter) ([]Employee, int64, error) {
	return s.repo.FindAll(ctx, filter)
}

func (s *employeeService) Search(ctx context.Context, query string, branchID *uuid.UUID) ([]Employee, error) {
	return s.repo.Search(ctx, query, branchID)
}

func (s *employeeService) GetWorkingEmployees(ctx context.Context, branchID *uuid.UUID) ([]Employee, error) {
	return s.repo.GetWorkingEmployees(ctx, branchID)
}

func (s *employeeService) GetLocations(ctx context.Context, branchID *uuid.UUID) ([]EmployeeLocationDTO, error) {
	locByID := make(map[string]LiveLocationDoc)
	ids := make([]uuid.UUID, 0)

	if s.locStore != nil {
		docs, err := s.locStore.ListActive(ctx)
		if err != nil {
			return nil, err
		}
		for _, d := range docs {
			uid, parseErr := uuid.Parse(d.EmployeeID)
			if parseErr != nil {
				continue
			}
			locByID[uid.String()] = d
			ids = append(ids, uid)
		}
	}

	profiles, err := s.repo.GetLocationProfilesByIDs(ctx, ids, branchID)
	if err != nil {
		return nil, err
	}

	for i := range profiles {
		if loc, ok := locByID[profiles[i].ID]; ok {
			lat := loc.Latitude
			lng := loc.Longitude
			ts := loc.UpdatedAt.UTC().Format(time.RFC3339)
			profiles[i].Latitude = &lat
			profiles[i].Longitude = &lng
			profiles[i].LastLocationAt = &ts
			profiles[i].IsVPN = loc.IsVPN
			profiles[i].IsMockLocation = loc.IsMockLocation
			profiles[i].OutOfZone = loc.OutOfZone
		}
	}
	return profiles, nil
}

func (s *employeeService) UpdateLocation(ctx context.Context, id uuid.UUID, req UpdateLocationRequest) error {
	if math.IsNaN(req.Latitude) || math.IsInf(req.Latitude, 0) || req.Latitude < -90 || req.Latitude > 90 {
		return errors.New("إحداثيات خط العرض غير صالحة")
	}
	if math.IsNaN(req.Longitude) || math.IsInf(req.Longitude, 0) || req.Longitude < -180 || req.Longitude > 180 {
		return errors.New("إحداثيات خط الطول غير صالحة")
	}
	isVPN := false
	if req.IsVPN != nil {
		isVPN = *req.IsVPN
	}
	isMock := false
	if req.IsMockLocation != nil {
		isMock = *req.IsMockLocation
	}
	doc := LiveLocationDoc{
		EmployeeID:     id.String(),
		Latitude:       req.Latitude,
		Longitude:      req.Longitude,
		Speed:          req.Speed,
		Heading:        req.Heading,
		IsVPN:          isVPN,
		IsMockLocation: isMock,
		OutOfZone:      false,
		UpdatedAt:      time.Now().UTC(),
	}
	if !doc.IsVPN && req.ClientIP != "" {
		if detected, hit := defaultVPNDetector.CheckIPCached(req.ClientIP, func(resolvedVPN bool) {
			if s.locStore != nil {
				updated := doc
				updated.IsVPN = resolvedVPN
				_ = s.locStore.Upsert(context.Background(), updated)
			}
		}); hit {
			doc.IsVPN = detected
		}
	}
	if err := s.locStore.Upsert(ctx, doc); err != nil {
		return err
	}
	if s.routeStore != nil {
		routeKey := fmt.Sprintf("%s:%s", id.String(), time.Now().UTC().Format("2006-01-02"))
		_, _, _ = s.routeStore.AppendPoints(ctx, routeKey, id.String(), "", []RoutePoint{{
			Lat:    req.Latitude,
			Lng:    req.Longitude,
			TS:     time.Now().Unix(),
			Speed:  req.Speed,
			IsMock: isMock,
		}})
	}
	return nil
}

func (s *employeeService) AppendLocationBatch(ctx context.Context, id uuid.UUID, req BatchLocationRequest) (float64, int, error) {
	if len(req.Points) == 0 {
		return 0, 0, errors.New("نقاط الموقع مطلوبة")
	}
	if len(req.Points) > 150 {
		req.Points = req.Points[len(req.Points)-150:]
	}
	routeKey := strings.TrimSpace(req.SessionID)
	if routeKey == "" {
		routeKey = fmt.Sprintf("%s:%s", id.String(), time.Now().UTC().Format("2006-01-02"))
	}

	distKm, accepted, err := s.routeStore.AppendPoints(ctx, routeKey, id.String(), strings.TrimSpace(req.SessionID), req.Points)
	if err != nil {
		return 0, 0, err
	}

	// Always update latest live pin in NoSQL live store (with server-side IP VPN detection)
	last := req.Points[len(req.Points)-1]
	if !math.IsNaN(last.Lat) && !math.IsNaN(last.Lng) && last.Lat >= -90 && last.Lat <= 90 && last.Lng >= -180 && last.Lng <= 180 && !(last.Lat == 0 && last.Lng == 0) {
		ts := time.Now().UTC()
		if last.TS > 0 {
			ts = time.Unix(last.TS, 0).UTC()
		}
		doc := LiveLocationDoc{
			EmployeeID:     id.String(),
			Latitude:       last.Lat,
			Longitude:      last.Lng,
			Speed:          last.Speed,
			IsMockLocation: last.IsMock,
			UpdatedAt:      ts,
		}
		if req.ClientIP != "" {
			if detected, hit := defaultVPNDetector.CheckIPCached(req.ClientIP, func(resolvedVPN bool) {
				if s.locStore != nil {
					updated := doc
					updated.IsVPN = resolvedVPN
					_ = s.locStore.Upsert(context.Background(), updated)
				}
			}); hit {
				doc.IsVPN = detected
			}
		}
		_ = s.locStore.Upsert(ctx, doc)
	}
	return distKm, accepted, nil
}

func (s *employeeService) GetGatherings(ctx context.Context, branchID *uuid.UUID) ([]GatheringZoneDTO, error) {
	locations, err := s.GetLocations(ctx, branchID)
	if err != nil {
		return nil, err
	}
	return DetectGatherings(locations), nil
}

func (s *employeeService) GetEmployeeRoute(ctx context.Context, empID uuid.UUID, sessionID string) (*ShiftRouteResponse, error) {
	if s.routeStore == nil {
		return &ShiftRouteResponse{EmployeeID: empID.String(), SessionID: sessionID, Points: []RoutePoint{}}, nil
	}
	var doc *ShiftRouteDoc
	var err error
	if strings.TrimSpace(sessionID) != "" {
		doc, err = s.routeStore.GetRoute(ctx, strings.TrimSpace(sessionID))
	}
	if doc == nil {
		doc, err = s.routeStore.GetLatestForEmployee(ctx, empID.String())
	}
	if err != nil || doc == nil {
		return &ShiftRouteResponse{EmployeeID: empID.String(), SessionID: sessionID, Points: []RoutePoint{}}, nil
	}
	resp := &ShiftRouteResponse{
		EmployeeID:      doc.EmployeeID,
		SessionID:       doc.SessionID,
		DistanceKm:      doc.DistanceKm,
		PointsCount:     len(doc.Points),
		EncodedPolyline: EncodePolyline(doc.Points),
		Points:          doc.Points,
	}
	if len(doc.Points) > 0 {
		firstTS := doc.Points[0].TS
		lastTS := doc.Points[len(doc.Points)-1].TS
		resp.StartedAt = &firstTS
		resp.LastPointAt = &lastTS
	}
	return resp, nil
}

func (s *employeeService) SetPhone(ctx context.Context, id uuid.UUID, phone string) error {
	return s.repo.UpdatePhone(ctx, id, phone)
}

func (s *employeeService) SetWorkStatus(ctx context.Context, id uuid.UUID, workStatus string) error {
	ws := strings.ToUpper(strings.TrimSpace(workStatus))
	if ws != "ACTIVE" && ws != "SICK_LEAVE" && ws != "DOC_ISSUE" && ws != "ABSCONDED_RESIGNED" {
		return errors.New("حالة الموظف غير صالحة")
	}
	return s.repo.UpdateWorkStatus(ctx, id, ws)
}

func (s *employeeService) SaveVehicleRegistrationImage(ctx context.Context, empID uuid.UUID, plate, plateDigits, imageURL string) error {
	return s.repo.SaveVehicleRegistrationImage(ctx, empID, plate, plateDigits, imageURL)
}

func (s *employeeService) BatchSetOilChange(ctx context.Context, req BatchOilSetupRequest) (int, error) {
	return s.repo.BatchSetOilChange(ctx, req.Entries)
}

func (s *employeeService) GenerateBarcode(nationalID string) (string, error) {
	return barcode.GenerateCode128Base64(nationalID)
}

func (s *employeeService) GenerateQRCode(nationalID string) (string, error) {
	return barcode.GenerateQRCodeBase64(nationalID)
}
