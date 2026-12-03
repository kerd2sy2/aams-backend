package employee

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	sharedRepo "delivery-backend/internal/repository"
	"delivery-backend/pkg/barcode"
)

type EmployeeService interface {
	IEmployeeContract
	Create(ctx context.Context, req CreateEmployeeRequest) (*Employee, error)
	Update(ctx context.Context, id uuid.UUID, req UpdateEmployeeRequest) (*Employee, error)
	Delete(ctx context.Context, id uuid.UUID) error
	FindByID(ctx context.Context, id uuid.UUID) (*Employee, error)
	FindAll(ctx context.Context, filter EmployeeFilter) ([]Employee, int64, error)
	Search(ctx context.Context, query string, branchID *uuid.UUID) ([]Employee, error)
	GetWorkingEmployees(ctx context.Context, branchID *uuid.UUID) ([]Employee, error)
	GetLocations(ctx context.Context, branchID *uuid.UUID) ([]EmployeeLocationDTO, error)
	UpdateLocation(ctx context.Context, id uuid.UUID, req UpdateLocationRequest) error
	SetPhone(ctx context.Context, id uuid.UUID, phone string) error
	SetWorkStatus(ctx context.Context, id uuid.UUID, workStatus string) error
	SetLocalizedName(ctx context.Context, id uuid.UUID, lang, name string) (string, error)
	UpdateMyProfile(ctx context.Context, id uuid.UUID, req UpdateMyProfileRequest) (*Employee, error)
	SaveVehicleRegistrationImage(ctx context.Context, empID uuid.UUID, plate, plateDigits, imageURL string) error
	ChangePassword(ctx context.Context, id uuid.UUID, oldPassword, newPassword string) error
	ResetPassword(ctx context.Context, id uuid.UUID, newPassword string) error
	BatchSetOilChange(ctx context.Context, req BatchOilSetupRequest) (int, error)
	GenerateBarcode(nationalID string) (string, error)
	GenerateQRCode(nationalID string) (string, error)
}

type employeeService struct {
	repo      EmployeeRepository
	adminRepo sharedRepo.AdminRepository
}

func NewEmployeeService(repo EmployeeRepository, adminRepo ...sharedRepo.AdminRepository) EmployeeService {
	svc := &employeeService{repo: repo}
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
	// Security: never escalate a linked admin to SUPER_ADMIN/OWNER/GENERAL_MANAGER or wildcard "*" via employee edits
	if s.adminRepo != nil {
		if linkedAdmin, _ := s.adminRepo.FindByEmployeeID(ctx, emp.ID); linkedAdmin != nil {
			curRole := strings.ToUpper(strings.TrimSpace(linkedAdmin.Role))
			newRole := strings.ToUpper(strings.TrimSpace(emp.JobRole))
			isProtected := curRole == "SUPER_ADMIN" || strings.EqualFold(strings.TrimSpace(linkedAdmin.Username), "aams")
			isEscalation := newRole == "SUPER_ADMIN" || newRole == "OWNER" || newRole == "GENERAL_MANAGER" || strings.Contains(emp.Permissions, `"*"`)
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
	return s.repo.GetLocations(ctx, branchID)
}

func (s *employeeService) UpdateLocation(ctx context.Context, id uuid.UUID, req UpdateLocationRequest) error {
	isVPN := false
	if req.IsVPN != nil {
		isVPN = *req.IsVPN
	}
	isMock := false
	if req.IsMockLocation != nil {
		isMock = *req.IsMockLocation
	}
	return s.repo.UpdateLocation(ctx, id, req.Latitude, req.Longitude, isVPN, isMock, false)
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

func (s *employeeService) SetLocalizedName(ctx context.Context, id uuid.UUID, lang, name string) (string, error) {
	cleanLang := strings.ToLower(strings.TrimSpace(lang))
	cleanName := strings.TrimSpace(name)
	if cleanLang == "" || cleanName == "" {
		return "", errors.New("الاسم واللغة مطلوبان")
	}
	if cleanLang != "en" && cleanLang != "ur" && cleanLang != "bn" {
		return "", errors.New("لغة غير مدعومة")
	}
	emp, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return "", ErrEmployeeNotFound
	}
	namesMap := map[string]string{}
	if strings.TrimSpace(emp.LocalizedNames) != "" {
		_ = json.Unmarshal([]byte(emp.LocalizedNames), &namesMap)
	}
	namesMap[cleanLang] = cleanName
	b, err := json.Marshal(namesMap)
	if err != nil {
		return "", err
	}
	updated := string(b)
	if err := s.repo.UpdateLocalizedNames(ctx, id, updated); err != nil {
		return "", err
	}
	return updated, nil
}

func (s *employeeService) UpdateMyProfile(ctx context.Context, id uuid.UUID, req UpdateMyProfileRequest) (*Employee, error) {
	emp, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, ErrEmployeeNotFound
	}

	// Never allow self-service modification of Arabic emp.Name; only non-Arabic localized_names
	if req.LocalizedName != nil {
		cleanLang := strings.ToLower(strings.TrimSpace(req.Language))
		cleanName := strings.TrimSpace(*req.LocalizedName)
		if (cleanLang == "en" || cleanLang == "ur" || cleanLang == "bn") && cleanName != "" {
			namesMap := map[string]string{}
			if strings.TrimSpace(emp.LocalizedNames) != "" {
				_ = json.Unmarshal([]byte(emp.LocalizedNames), &namesMap)
			}
			namesMap[cleanLang] = cleanName
			if b, errMarshal := json.Marshal(namesMap); errMarshal == nil {
				emp.LocalizedNames = string(b)
			}
		}
	}

	if req.Nationality != nil {
		emp.Nationality = strings.TrimSpace(*req.Nationality)
	}

	// Note: Manual editing of iqama_expiration_date / license_expiration_date is restricted to Supervisors & Admins.
	// For self-service drivers, expiry dates are ONLY updated automatically via verified OCR when uploading a new document photo below.

	if req.Phone != nil {
		v := strings.TrimSpace(*req.Phone)
		if v != "" {
			emp.Phone = v
		}
	}

	if req.PersonalImage != nil {
		v := strings.TrimSpace(*req.PersonalImage)
		if v != "" {
			emp.PersonalImage = v
		}
	}

	if req.NationalIDImage != nil {
		v := strings.TrimSpace(*req.NationalIDImage)
		if v != "" {
			emp.NationalIDImage = v
			// Use server-verified OCR cache from /scan-document first (instant, zero duplicate API call), else run OCR now
			ocr, fromCache := getCachedDocScan(v)
			if !fromCache || ocr.IqamaExpirationDate == "" {
				if imgB64, errImg := resolveDocumentImageBase64("", v); errImg == nil && imgB64 != "" {
					if !fromCache {
						ocr = callLocalDocumentOCR(imgB64, "iqama")
					}
					if ocr.IqamaExpirationDate == "" || ocr.NationalID == "" || ocr.DateOfBirth == "" || ocr.Nationality == "" {
						if gem, errG := callGeminiDocumentOCR(imgB64, "iqama"); errG == nil && gem != nil {
							if ocr.NationalID == "" {
								ocr.NationalID = gem.NationalID
							}
							if ocr.IqamaExpirationDate == "" {
								ocr.IqamaExpirationDate = gem.IqamaExpirationDate
							}
							if ocr.DateOfBirth == "" {
								ocr.DateOfBirth = gem.DateOfBirth
							}
							if ocr.Nationality == "" {
								ocr.Nationality = gem.Nationality
							}
						}
					}
				}
			}
			if ocr.NationalID != "" {
				ownID := extractASCIIOnlyDigits(emp.NationalID)
				cardID := normalizeSaudiID(ocr.NationalID)
				if len(ownID) >= 8 && len(cardID) >= 8 && !isSaudiIDMatch(ownID, cardID) {
					// Re-verify with Gemini Vision before rejecting if result came only from local OCR
					if ocr.Engine != "hybrid_local_gemini" && ocr.Engine != "gemini" {
						if imgB64, errImg := resolveDocumentImageBase64("", v); errImg == nil && imgB64 != "" {
							if gem, errG := callGeminiDocumentOCR(imgB64, "iqama"); errG == nil && gem != nil {
								if gemID := normalizeSaudiID(gem.NationalID); gemID != "" {
									cardID = gemID
									ocr.NationalID = gemID
									ocr.Engine = "hybrid_local_gemini"
								}
							}
						}
					}
					if !isSaudiIDMatch(ownID, cardID) {
						log.Printf("[IqamaOwnershipMismatch] emp=%s ownID=%s cardID=%s engine=%s", emp.ID, ownID, cardID, ocr.Engine)
						return nil, errors.New("هذه الإقامة لا تخصك — رقم الهوية في الصورة لا يطابق رقم هويتك")
					}
				}
			}
			if ocr.IqamaExpirationDate != "" {
				d := ocr.IqamaExpirationDate
				emp.IqamaExpirationDate = &d
			}
			if (emp.DateOfBirth == nil || *emp.DateOfBirth == "") && ocr.DateOfBirth != "" {
				d := ocr.DateOfBirth
				emp.DateOfBirth = &d
			}
			if emp.Nationality == "" && ocr.Nationality != "" {
				emp.Nationality = normalizeDocNationality(ocr.Nationality)
			}
		}
	}

	if req.DrivingLicenseImage != nil {
		v := strings.TrimSpace(*req.DrivingLicenseImage)
		if v != "" {
			emp.DrivingLicenseImage = v
			ocr, fromCache := getCachedDocScan(v)
			if !fromCache || ocr.LicenseExpirationDate == "" {
				if imgB64, errImg := resolveDocumentImageBase64("", v); errImg == nil && imgB64 != "" {
					if !fromCache {
						ocr = callLocalDocumentOCR(imgB64, "license")
					}
					if ocr.LicenseExpirationDate == "" || ocr.NationalID == "" || ocr.DateOfBirth == "" || ocr.Nationality == "" {
						if gem, errG := callGeminiDocumentOCR(imgB64, "license"); errG == nil && gem != nil {
							if ocr.NationalID == "" {
								ocr.NationalID = gem.NationalID
							}
							if ocr.LicenseExpirationDate == "" {
								ocr.LicenseExpirationDate = gem.LicenseExpirationDate
							}
							if ocr.DateOfBirth == "" {
								ocr.DateOfBirth = gem.DateOfBirth
							}
							if ocr.Nationality == "" {
								ocr.Nationality = gem.Nationality
							}
						}
					}
				}
			}
			if ocr.NationalID != "" {
				ownID := extractASCIIOnlyDigits(emp.NationalID)
				cardID := normalizeSaudiID(ocr.NationalID)
				if len(ownID) >= 8 && len(cardID) >= 8 && !isSaudiIDMatch(ownID, cardID) {
					log.Printf("[LicenseOwnershipMismatch] emp=%s ownID=%s cardID=%s engine=%s", emp.ID, ownID, cardID, ocr.Engine)
					return nil, errors.New("هذه الرخصة لا تخصك — رقم الهوية في الصورة لا يطابق رقم هويتك")
				}
			}
			if ocr.LicenseExpirationDate != "" {
				d := ocr.LicenseExpirationDate
				emp.LicenseExpirationDate = &d
			}
			if (emp.DateOfBirth == nil || *emp.DateOfBirth == "") && ocr.DateOfBirth != "" {
				d := ocr.DateOfBirth
				emp.DateOfBirth = &d
			}
			if emp.Nationality == "" && ocr.Nationality != "" {
				emp.Nationality = normalizeDocNationality(ocr.Nationality)
			}
		}
	}

	if err := s.repo.Update(ctx, emp); err != nil {
		return nil, err
	}
	return emp, nil
}

func (s *employeeService) ChangePassword(ctx context.Context, id uuid.UUID, oldPassword, newPassword string) error {
	emp, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return ErrEmployeeNotFound
	}

	cleanOld := strings.TrimSpace(oldPassword)
	cleanNew := strings.TrimSpace(newPassword)

	// Enforce strictly 4 ASCII digits only (no letters, no symbols)
	newDigits := extractASCIIOnlyDigits(cleanNew)
	if len(cleanNew) != 4 || len(newDigits) != 4 {
		return errors.New("كلمة المرور الجديدة يجب أن تتكون من 4 أرقام فقط (بدون حروف أو رموز)")
	}

	// Allow authenticated employee to set new 4-digit PIN without entering old password
	skipOldCheck := cleanOld == ""

	if !skipOldCheck {
		if emp.PasswordHash != "" {
			if err := bcrypt.CompareHashAndPassword([]byte(emp.PasswordHash), []byte(cleanOld)); err != nil {
				return ErrOldPasswordIncorrect
			}
		} else {
			// Default password: last 4 digits of Phone or National ID / Iqama
			matched := false
			if emp.Phone != "" {
				phoneDigits := extractASCIIOnlyDigits(emp.Phone)
				if len(phoneDigits) >= 4 && cleanOld == phoneDigits[len(phoneDigits)-4:] {
					matched = true
				}
			}
			if !matched && emp.NationalID != "" {
				natDigits := extractASCIIOnlyDigits(emp.NationalID)
				if len(natDigits) >= 4 && cleanOld == natDigits[len(natDigits)-4:] {
					matched = true
				} else if cleanOld == emp.NationalID {
					matched = true
				}
			}
			if !matched {
				return errors.New("كلمة المرور الحالية غير صحيحة (كلمة المرور الافتراضية هي آخر 4 أرقام من رقم الجوال)")
			}
		}
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(cleanNew), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	return s.repo.UpdatePassword(ctx, id, string(hashed))
}

func (s *employeeService) SaveVehicleRegistrationImage(ctx context.Context, empID uuid.UUID, plate, plateDigits, imageURL string) error {
	return s.repo.SaveVehicleRegistrationImage(ctx, empID, plate, plateDigits, imageURL)
}

func (s *employeeService) ResetPassword(ctx context.Context, id uuid.UUID, newPassword string) error {
	if newPassword == "" {
		emp, err := s.repo.FindByID(ctx, id)
		if err != nil {
			return ErrEmployeeNotFound
		}
		newPassword = emp.NationalID
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	return s.repo.UpdatePassword(ctx, id, string(hashed))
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

// IEmployeeContract implementation
func (s *employeeService) GetEmployee(ctx context.Context, id uuid.UUID) (*EmployeeDTO, error) {
	emp, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return toEmployeeDTO(emp), nil
}

func (s *employeeService) FindByNationalID(ctx context.Context, nationalID string) (*EmployeeDTO, error) {
	emp, err := s.repo.FindByNationalID(ctx, nationalID)
	if err != nil {
		return nil, err
	}
	return toEmployeeDTO(emp), nil
}

func (s *employeeService) UpdateOnStartWork(ctx context.Context, id uuid.UUID, appID, appType, motorcycleNumber string) error {
	emp, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return err
	}
	emp.IsWorking = true
	if appID != "" {
		emp.ApplicationID = appID
	}
	if appType != "" {
		emp.ApplicationType = appType
	}
	if motorcycleNumber != "" {
		emp.MotorcycleNumber = motorcycleNumber
	}
	return s.repo.Update(ctx, emp)
}

func (s *employeeService) UpdateOnEndWork(ctx context.Context, id uuid.UUID, addedDistance float64, totalOrders int) error {
	emp, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return err
	}
	emp.IsWorking = false
	emp.TotalDistance += addedDistance
	return s.repo.Update(ctx, emp)
}

func toEmployeeDTO(e *Employee) *EmployeeDTO {
	if e == nil {
		return nil
	}
	branchName := ""
	if e.Branch != nil {
		branchName = e.Branch.Name
	}
	return &EmployeeDTO{
		ID:                    e.ID,
		Name:                  e.Name,
		JobRole:               e.JobRole,
		EmployeeNumber:        e.EmployeeNumber,
		Phone:                 e.Phone,
		NationalID:            e.NationalID,
		BranchID:              e.BranchID,
		BranchName:            branchName,
		VehicleType:           e.VehicleType,
		MotorcycleNumber:      e.MotorcycleNumber,
		ApplicationID:         e.ApplicationID,
		ApplicationType:       e.ApplicationType,
		TotalDistance:         e.TotalDistance,
		LastOilChangeDistance: e.LastOilChangeDistance,
		Latitude:              e.Latitude,
		Longitude:             e.Longitude,
	}
}

func extractASCIIOnlyDigits(input string) string {
	var b strings.Builder
	for _, r := range input {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r >= '٠' && r <= '٩':
			b.WriteRune('0' + (r - '٠'))
		case r >= '۰' && r <= '۹':
			b.WriteRune('0' + (r - '۰'))
		}
	}
	return b.String()
}

// normalizeSaudiID returns a valid 10-digit Saudi Citizen (1...) or Resident/Iqama (2...) ID.
// Explicitly rejects 7... establishment/employer IDs (هوية صاحب العمل) and malformed OCR reads.
func normalizeSaudiID(raw string) string {
	d := extractASCIIOnlyDigits(raw)
	if len(d) != 10 {
		return ""
	}
	if d[0] != '1' && d[0] != '2' {
		return ""
	}
	return d
}

// isSaudiIDMatch checks exact match or 1-digit positional OCR tolerance (9/10 exact matches)
// to prevent false rejections from a single blurry Arabic-Indic digit on digital Absher cards.
func isSaudiIDMatch(ownID, cardID string) bool {
	if ownID == cardID {
		return true
	}
	if len(ownID) != 10 || len(cardID) != 10 {
		return false
	}
	if ownID[0] != cardID[0] {
		return false
	}
	diffs := 0
	for i := 0; i < 10; i++ {
		if ownID[i] != cardID[i] {
			diffs++
		}
	}
	return diffs <= 1
}
