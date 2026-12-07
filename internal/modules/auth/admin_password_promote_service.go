package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"delivery-backend/pkg/middleware"
)

func (s *adminService) ChangePassword(ctx context.Context, id uuid.UUID, oldPassword, newPassword string) error {
	admin, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return errors.New("المستخدم غير موجود")
	}
	if isProtectedDeveloperAccount(admin) {
		return ErrProtectedDeveloperAccount
	}
	if admin.MustChangePassword || strings.TrimSpace(admin.Password) == "" {
		// Allow omitting old_password ONLY when MustChangePassword is true (or no password hash exists yet).
		if strings.TrimSpace(oldPassword) != "" {
			if err := bcrypt.CompareHashAndPassword([]byte(admin.Password), []byte(oldPassword)); err != nil {
				return errors.New("كلمة المرور الحالية غير صحيحة")
			}
		}
	} else {
		if strings.TrimSpace(oldPassword) == "" {
			return errors.New("كلمة المرور الحالية مطلوبة")
		}
		if err := bcrypt.CompareHashAndPassword([]byte(admin.Password), []byte(oldPassword)); err != nil {
			return errors.New("كلمة المرور الحالية غير صحيحة")
		}
	}
	hashed, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	admin.Password = string(hashed)
	admin.MustChangePassword = false
	admin.PasswordChangedAt = &now
	if err := s.repo.Update(ctx, admin); err != nil {
		return err
	}
	if s.empRepo != nil && admin.EmployeeID != nil && *admin.EmployeeID != uuid.Nil {
		if targetEmp, empErr := s.empRepo.FindByID(ctx, *admin.EmployeeID); empErr == nil && targetEmp != nil {
			targetEmp.PasswordHash = admin.Password
			targetEmp.MustChangePassword = false
			targetEmp.PasswordChangedAt = &now
			_ = s.empRepo.Update(ctx, targetEmp)
		}
	}
	middleware.InvalidateAuthCache(admin.ID)
	if admin.EmployeeID != nil {
		middleware.InvalidateAuthCache(*admin.EmployeeID)
	}
	return nil
}

func (s *adminService) PromoteEmployee(ctx context.Context, actor *AdminActor, req PromoteEmployeeRequest) (*Admin, error) {
	if actor == nil {
		return nil, ErrUnauthorized
	}
	if req.EmployeeID == uuid.Nil {
		return nil, errors.New("معرف الموظف مطلوب")
	}
	if req.Role == "" {
		return nil, errors.New("الدور الوظيفي مطلوب")
	}
	if err := validateRoleAndPermsAssignment(actor, req.Role, req.Permissions); err != nil {
		return nil, err
	}
	if err := s.validateRoleIDAssignment(ctx, actor, req.RoleID); err != nil {
		return nil, err
	}

	empMap, err := s.repo.FindEmployeeByLogin(ctx, req.EmployeeID.String())
	if err != nil || empMap == nil {
		return nil, errors.New("الموظف غير موجود")
	}

	empBranchID := parseBranchIDFromMap(empMap)
	if !actor.IsGlobal {
		if !actor.AllowsBranch(empBranchID) {
			return nil, ErrCrossBranchForbidden
		}
		if req.BranchID != nil && *req.BranchID != uuid.Nil && !actor.AllowsBranch(req.BranchID) {
			return nil, ErrCrossBranchForbidden
		}
		req.BranchID = actor.BranchID
	}

	empName, _ := empMap["name"].(string)
	empPhone, _ := empMap["phone"].(string)
	empNumber, _ := empMap["employee_number"].(string)

	targetPhone := strings.TrimSpace(req.Phone)
	if targetPhone == "" {
		targetPhone = empPhone
	}

	admin, err := s.repo.FindByEmployeeID(ctx, req.EmployeeID)
	if err != nil || admin == nil {
		if targetPhone != "" {
			variations := NormalizeSaudiPhoneVariations(targetPhone)
			for _, v := range variations {
				if a, pErr := s.repo.FindByPhone(ctx, v); pErr == nil && a != nil {
					admin = a
					break
				}
			}
		}
	}

	var permsJSON []byte
	hasCustomPerms := false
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
		permsJSON, _ = json.Marshal(cleanPerms)
		hasCustomPerms = true
	}

	if admin != nil {
		if isProtectedDeveloperAccount(admin) {
			return nil, ErrProtectedDeveloperAccount
		}
		if !actor.IsGlobal && !actor.AllowsBranch(admin.BranchID) {
			return nil, ErrCrossBranchForbidden
		}
		if !actor.IsExecutive && (isExecutiveRoleName(admin.Role) || (admin.RoleObj != nil && isExecutiveRoleName(admin.RoleObj.Name))) {
			return nil, ErrInsufficientPrivilege
		}
		admin.Role = req.Role
		if req.RoleID != nil {
			admin.RoleID = req.RoleID
		}
		if req.BranchID != nil {
			admin.BranchID = req.BranchID
		}
		if targetPhone != "" {
			admin.Phone = targetPhone
		}
		admin.EmployeeID = &req.EmployeeID
		if hasCustomPerms {
			admin.Permissions = string(permsJSON)
			admin.PermissionsConfigured = true
		}
		if err := s.repo.Update(ctx, admin); err != nil {
			return nil, err
		}
		middleware.InvalidateAuthCache(admin.ID)
		middleware.InvalidateAuthCache(req.EmployeeID)
		return admin, nil
	}

	tempPass, err := generateRandomPasswordHex(16)
	if err != nil {
		return nil, errors.New("فشل توليد كلمة مرور مؤقتة")
	}
	hashedPwd, err := bcrypt.GenerateFromPassword([]byte(tempPass), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}

	email := fmt.Sprintf("emp_%s@aams-logistic.com", req.EmployeeID.String()[:8])
	username := targetPhone
	if username == "" {
		username = empNumber
	}
	if username == "" {
		username = fmt.Sprintf("emp_%s", req.EmployeeID.String()[:8])
	}

	newAdmin := &Admin{
		Name:                  empName,
		Email:                 email,
		Username:              username,
		Phone:                 targetPhone,
		Password:              string(hashedPwd),
		Role:                  req.Role,
		RoleID:                req.RoleID,
		EmployeeID:            &req.EmployeeID,
		Permissions:           string(permsJSON),
		PermissionsConfigured: hasCustomPerms,
		MustChangePassword:    true,
		BranchID:              req.BranchID,
	}

	if err := s.repo.Create(ctx, newAdmin); err != nil {
		return nil, err
	}
	middleware.InvalidateAuthCache(req.EmployeeID)
	return newAdmin, nil
}
