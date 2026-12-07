package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"delivery-backend/pkg/middleware"
	sharedRepo "delivery-backend/internal/repository"
)

type AdminActor struct {
	ID          uuid.UUID
	Role        string
	BranchID    *uuid.UUID
	IsGlobal    bool
	IsExecutive bool
	Permissions []string
}

func (a *AdminActor) AllowsBranch(targetBranchID *uuid.UUID) bool {
	if a == nil {
		return false
	}
	if a.IsGlobal {
		return true
	}
	if a.BranchID == nil || *a.BranchID == uuid.Nil || targetBranchID == nil || *targetBranchID == uuid.Nil {
		return false
	}
	return *a.BranchID == *targetBranchID
}

type adminService struct {
	repo    AdminRepository
	empRepo sharedRepo.EmployeeRepository
}

func NewAdminService(repo AdminRepository, empRepo ...sharedRepo.EmployeeRepository) AdminService {
	svc := &adminService{repo: repo}
	if len(empRepo) > 0 {
		svc.empRepo = empRepo[0]
	}
	return svc
}

func isProtectedDeveloperAccount(admin *Admin) bool {
	if admin == nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(admin.Role), "SUPER_ADMIN") ||
		strings.EqualFold(strings.TrimSpace(admin.Username), "aams") ||
		strings.EqualFold(strings.TrimSpace(admin.Email), "aams@aams-system.internal")
}

func isExecutiveRoleName(role string) bool {
	r := strings.ToUpper(strings.TrimSpace(role))
	return r == "SUPER_ADMIN" || r == "SUPERADMIN" || r == "OWNER" || r == "GENERAL_MANAGER"
}

func hasWildcardPermission(perms []string) bool {
	for _, p := range perms {
		if strings.TrimSpace(p) == "*" {
			return true
		}
	}
	return false
}

func validateRoleAndPermsAssignment(actor *AdminActor, targetRole string, targetPerms []string) error {
	if actor == nil {
		return ErrUnauthorized
	}
	trimmedRole := strings.ToUpper(strings.TrimSpace(targetRole))
	if trimmedRole == "SUPER_ADMIN" || trimmedRole == "SUPERADMIN" {
		return ErrProtectedDeveloperAccount
	}
	if !actor.IsExecutive {
		if isExecutiveRoleName(trimmedRole) {
			return ErrInsufficientPrivilege
		}
		if trimmedRole == "ADMIN" && !strings.EqualFold(strings.TrimSpace(actor.Role), "ADMIN") {
			return ErrInsufficientPrivilege
		}
		if hasWildcardPermission(targetPerms) {
			return ErrInsufficientPrivilege
		}
	}
	return nil
}

func generateRandomPasswordHex(numBytes int) (string, error) {
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (s *adminService) validateRoleIDAssignment(ctx context.Context, actor *AdminActor, roleID *uuid.UUID) error {
	if roleID == nil || *roleID == uuid.Nil {
		return nil
	}
	role, err := s.repo.FindRoleByID(ctx, *roleID)
	if err != nil || role == nil {
		return ErrRoleNotFound
	}
	var rolePerms []string
	if strings.TrimSpace(role.Permissions) != "" {
		if unmarshalErr := json.Unmarshal([]byte(role.Permissions), &rolePerms); unmarshalErr != nil {
			if actor == nil || !actor.IsExecutive {
				return ErrInsufficientPrivilege
			}
		}
	}
	return validateRoleAndPermsAssignment(actor, role.Name, rolePerms)
}

func (s *adminService) validateLinkedEmployeeBranch(ctx context.Context, actor *AdminActor, empID *uuid.UUID) error {
	if empID == nil || *empID == uuid.Nil || actor.IsGlobal {
		return nil
	}
	if s.empRepo == nil {
		return ErrCrossBranchForbidden
	}
	targetEmp, empErr := s.empRepo.FindByID(ctx, *empID)
	if empErr != nil || targetEmp == nil {
		return errors.New("الموظف غير موجود")
	}
	if !actor.AllowsBranch(targetEmp.BranchID) {
		return ErrCrossBranchForbidden
	}
	return nil
}

func (s *adminService) Create(ctx context.Context, actor *AdminActor, req CreateAdminRequest) (*Admin, error) {
	if actor == nil {
		return nil, ErrUnauthorized
	}
	if strings.EqualFold(strings.TrimSpace(req.Role), "SUPER_ADMIN") ||
		strings.EqualFold(strings.TrimSpace(req.Username), "aams") {
		return nil, ErrProtectedDeveloperAccount
	}
	roleToAssign := strings.TrimSpace(req.Role)
	if roleToAssign == "" {
		roleToAssign = "ADMIN"
	}
	if err := validateRoleAndPermsAssignment(actor, roleToAssign, req.Permissions); err != nil {
		return nil, err
	}
	if err := s.validateRoleIDAssignment(ctx, actor, req.RoleID); err != nil {
		return nil, err
	}
	if err := s.validateLinkedEmployeeBranch(ctx, actor, req.EmployeeID); err != nil {
		return nil, err
	}

	branchID := req.BranchID
	if !actor.IsGlobal {
		if branchID != nil && *branchID != uuid.Nil && !actor.AllowsBranch(branchID) {
			return nil, ErrCrossBranchForbidden
		}
		if actor.BranchID == nil || *actor.BranchID == uuid.Nil {
			return nil, ErrCrossBranchForbidden
		}
		branchID = actor.BranchID
	}

	hashedPwd, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}

	var cleanPerms []string
	if req.Permissions != nil {
		if actor.IsExecutive && len(req.Permissions) == 1 && strings.TrimSpace(req.Permissions[0]) == "*" {
			cleanPerms = []string{"*"}
		} else {
			cleanPerms = sanitizePermissions(req.Permissions)
			if !actor.IsExecutive && hasWildcardPermission(cleanPerms) {
				return nil, ErrInsufficientPrivilege
			}
		}
	}
	permsJSON, _ := json.Marshal(cleanPerms)
	admin := &Admin{
		Name:                  req.Name,
		Email:                 req.Email,
		Username:              req.Username,
		Phone:                 req.Phone,
		Password:              string(hashedPwd),
		Role:                  roleToAssign,
		RoleID:                req.RoleID,
		EmployeeID:            req.EmployeeID,
		Permissions:           string(permsJSON),
		PermissionsConfigured: req.Permissions != nil,
		MustChangePassword:    false,
		BranchID:              branchID,
	}
	if err := s.repo.Create(ctx, admin); err != nil {
		return nil, err
	}
	return admin, nil
}

func (s *adminService) Update(ctx context.Context, actor *AdminActor, id uuid.UUID, req UpdateAdminRequest) (*Admin, error) {
	if actor == nil {
		return nil, ErrUnauthorized
	}
	admin, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, errors.New("المستخدم غير موجود")
	}
	if isProtectedDeveloperAccount(admin) {
		return nil, ErrProtectedDeveloperAccount
	}
	if !actor.IsGlobal && !actor.AllowsBranch(admin.BranchID) {
		return nil, ErrCrossBranchForbidden
	}
	if !actor.IsExecutive && (isExecutiveRoleName(admin.Role) || (admin.RoleObj != nil && isExecutiveRoleName(admin.RoleObj.Name))) {
		return nil, ErrInsufficientPrivilege
	}
	if strings.EqualFold(strings.TrimSpace(req.Role), "SUPER_ADMIN") ||
		strings.EqualFold(strings.TrimSpace(req.Username), "aams") {
		return nil, ErrProtectedDeveloperAccount
	}
	if req.Role != "" || req.Permissions != nil {
		targetRole := req.Role
		if targetRole == "" {
			targetRole = admin.Role
		}
		if err := validateRoleAndPermsAssignment(actor, targetRole, req.Permissions); err != nil {
			return nil, err
		}
	}
	if err := s.validateRoleIDAssignment(ctx, actor, req.RoleID); err != nil {
		return nil, err
	}
	if req.PermissionsConfigured != nil && !*req.PermissionsConfigured && !actor.IsExecutive {
		return nil, ErrInsufficientPrivilege
	}
	if !actor.IsGlobal {
		if req.ClearBranch {
			return nil, ErrCrossBranchForbidden
		}
		if req.BranchID != nil && *req.BranchID != uuid.Nil && !actor.AllowsBranch(req.BranchID) {
			return nil, ErrCrossBranchForbidden
		}
	}
	if err := s.validateLinkedEmployeeBranch(ctx, actor, req.EmployeeID); err != nil {
		return nil, err
	}

	if req.Name != "" {
		admin.Name = req.Name
	}
	if req.Email != "" {
		admin.Email = req.Email
	}
	if req.Username != "" {
		admin.Username = req.Username
	}
	if req.Phone != "" {
		admin.Phone = req.Phone
	}
	if req.Role != "" {
		admin.Role = req.Role
	}
	if req.RoleID != nil {
		admin.RoleID = req.RoleID
	}
	if req.EmployeeID != nil {
		admin.EmployeeID = req.EmployeeID
	}
	if req.Permissions != nil {
		var cleanPerms []string
		if actor.IsExecutive && len(req.Permissions) == 1 && strings.TrimSpace(req.Permissions[0]) == "*" {
			cleanPerms = []string{"*"}
		} else {
			cleanPerms = sanitizePermissions(req.Permissions)
			if !actor.IsExecutive && hasWildcardPermission(cleanPerms) {
				return nil, ErrInsufficientPrivilege
			}
		}
		permsJSON, _ := json.Marshal(cleanPerms)
		admin.Permissions = string(permsJSON)
		admin.PermissionsConfigured = true
	}
	if req.PermissionsConfigured != nil {
		admin.PermissionsConfigured = *req.PermissionsConfigured
	}
	if req.ClearBranch {
		admin.BranchID = nil
	} else if req.BranchID != nil {
		admin.BranchID = req.BranchID
	}
	if req.Password != "" {
		hashed, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
		if err == nil {
			now := time.Now().UTC()
			admin.Password = string(hashed)
			admin.PasswordChangedAt = &now
		}
	}
	if req.Avatar != "" && isSafeAvatarValue(strings.TrimSpace(req.Avatar)) {
		cleanAv := strings.TrimSpace(req.Avatar)
		admin.Avatar = cleanAv
		if admin.GoogleAvatar == "" {
			admin.GoogleAvatar = cleanAv
		}
	}
	admin.Branch = nil
	admin.RoleObj = nil
	if err := s.repo.Update(ctx, admin); err != nil {
		return nil, err
	}

	// Bidirectional sync strictly via explicit admin.EmployeeID (never mutable Phone)
	if s.empRepo != nil && admin.EmployeeID != nil && *admin.EmployeeID != uuid.Nil {
		if targetEmp, empErr := s.empRepo.FindByID(ctx, *admin.EmployeeID); empErr == nil && targetEmp != nil {
			if actor.IsGlobal || actor.AllowsBranch(targetEmp.BranchID) {
				if req.Role != "" {
					targetEmp.JobRole = req.Role
				}
				if req.RoleID != nil {
					targetEmp.RoleID = req.RoleID
				}
				if req.Permissions != nil {
					targetEmp.Permissions = admin.Permissions
				}
				if req.BranchID != nil || req.ClearBranch {
					targetEmp.BranchID = admin.BranchID
				}
				if req.Password != "" && admin.Password != "" {
					now := time.Now().UTC()
					targetEmp.PasswordHash = admin.Password
					targetEmp.PasswordChangedAt = &now
				}
				_ = s.empRepo.Update(ctx, targetEmp)
				middleware.InvalidateAuthCache(targetEmp.ID)
			}
		}
	}

	middleware.InvalidateAuthCache(admin.ID)
	return s.repo.FindByID(ctx, admin.ID)
}

func (s *adminService) Delete(ctx context.Context, actor *AdminActor, id uuid.UUID) error {
	if actor == nil {
		return ErrUnauthorized
	}
	admin, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return errors.New("المستخدم غير موجود")
	}
	if isProtectedDeveloperAccount(admin) {
		return ErrProtectedDeveloperAccount
	}
	if !actor.IsGlobal && !actor.AllowsBranch(admin.BranchID) {
		return ErrCrossBranchForbidden
	}
	if !actor.IsExecutive && isExecutiveRoleName(admin.Role) {
		return ErrInsufficientPrivilege
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	middleware.InvalidateAuthCache(id)
	if admin.EmployeeID != nil && *admin.EmployeeID != uuid.Nil {
		middleware.InvalidateAuthCache(*admin.EmployeeID)
	}
	return nil
}

func (s *adminService) FindByID(ctx context.Context, id uuid.UUID) (*Admin, error) {
	return s.repo.FindByID(ctx, id)
}

func (s *adminService) FindAll(ctx context.Context, actor *AdminActor) ([]Admin, error) {
	if actor == nil {
		return nil, ErrUnauthorized
	}
	all, err := s.repo.FindAll(ctx)
	if err != nil {
		return nil, err
	}
	filtered := make([]Admin, 0, len(all))
	for _, a := range all {
		if isProtectedDeveloperAccount(&a) {
			continue
		}
		if !actor.IsGlobal && !actor.AllowsBranch(a.BranchID) {
			continue
		}
		filtered = append(filtered, a)
	}
	return filtered, nil
}
