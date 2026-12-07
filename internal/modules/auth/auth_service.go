package auth

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"
	"delivery-backend/pkg/config"
	"delivery-backend/pkg/jwt"
	"delivery-backend/pkg/middleware"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

type authService struct {
	adminRepo  AdminRepository
	branchRepo BranchRepository
	cfg        *config.Config
}

func NewAuthService(adminRepo AdminRepository, branchRepo BranchRepository, cfg *config.Config) AuthService {
	return &authService{
		adminRepo:  adminRepo,
		branchRepo: branchRepo,
		cfg:        cfg,
	}
}

func (s *authService) Login(ctx context.Context, req LoginRequest) (*LoginResponse, error) {
	userKey := strings.TrimSpace(req.Phone)
	if userKey == "" {
		userKey = strings.TrimSpace(req.Username)
	}
	if userKey == "" {
		userKey = strings.TrimSpace(req.Login)
	}
	if userKey == "" {
		userKey = strings.TrimSpace(req.Email)
	}
	if userKey == "" || req.Password == "" {
		return nil, errors.New("رقم الجوال وكلمة المرور مطلوبان")
	}

	cleanUserDigits := extractDigits(userKey)
	cleanPassword := strings.TrimSpace(req.Password)

	// Demo Reviewer Account for Google Play Console App Review (opt-in via ENABLE_DEMO_REVIEWER=true only)
	demoEnabled := strings.EqualFold(strings.TrimSpace(os.Getenv("ENABLE_DEMO_REVIEWER")), "true")
	isDemoUser := (userKey == "1234596" || cleanUserDigits == "1234596" || cleanUserDigits == "0500000000" || cleanUserDigits == "500000000" || cleanUserDigits == "966500000000")
	isDemoPass := (cleanPassword == "1234" || cleanPassword == "123456" || cleanPassword == "0000" || cleanPassword == "596")
	if demoEnabled && isDemoUser && isDemoPass {
		demoID := uuid.MustParse("00000000-0000-0000-0000-000001234596")
		token, refreshToken, err := jwt.GenerateTokens(demoID, "demo.driver@kerd2sy.com", "تست جوجل", "EMPLOYEE", nil, s.cfg.JWTSecret, s.cfg.JWTRefreshSecret)
		if err != nil {
			return nil, err
		}
		exp := time.Now().Add(7 * 24 * time.Hour)
		demoEmp := map[string]interface{}{
			"id":                demoID.String(),
			"name":              "تست جوجل",
			"national_id":       "1234596",
			"employee_number":   "EMP-1234596",
			"job_role":          "DRIVER",
			"motorcycle_number": "7777",
			"key_number":        "KEY-01",
			"phone":             "0500000000",
			"branch_name":       "الفرع الرئيسي",
			"shift":             "morning",
			"vehicle_type":      "motorcycle",
			"role":              "DRIVER",
			"permissions":       []string{},
			"is_employee":       true,
		}
		return &LoginResponse{
			Token:                 token,
			AccessToken:           token,
			RefreshToken:          refreshToken,
			ExpiresAt:             exp,
			Type:                  "employee",
			IsEmployee:            true,
			Employee:              demoEmp,
			Admin:                 nil,
			User:                  nil,
			MustChangePassword:    false,
			PermissionsConfigured: false,
		}, nil
	}

	phoneVariations := NormalizeSaudiPhoneVariations(userKey)
	admin, _ := s.adminRepo.FindByLogin(ctx, userKey, phoneVariations)

	if admin == nil {
		// Fallback to Employee (Field Delegate) login
		if empMap, empErr := s.adminRepo.FindEmployeeByLogin(ctx, userKey); empErr == nil && empMap != nil {
			pwdHash, _ := empMap["password_hash"].(string)
			pwdHash = strings.TrimSpace(pwdHash)

			matched := false
			if pwdHash != "" {
				// Custom/stored password exists — strictly verify against bcrypt hash only.
				// Never fall back to the default last-4-digits phone password.
				if err := bcrypt.CompareHashAndPassword([]byte(pwdHash), []byte(cleanPassword)); err == nil {
					matched = true
				}
			} else if parsePasswordChangedAt(empMap["password_changed_at"]) == nil {
				// No custom password set yet — allow default password (last 4 digits of phone).
				empPhone, _ := empMap["phone"].(string)
				if matchesDefaultPhoneLast4(empPhone, cleanPassword) {
					matched = true
				}
			}

			if !matched {
				return nil, errors.New("رقم الجوال أو كلمة المرور غير صحيحة")
			}

			delete(empMap, "password_hash")

			empID, _ := uuid.Parse(empMap["id"].(string))
			empName, _ := empMap["name"].(string)
			empBranchID := parseBranchIDFromMap(empMap)
			middleware.InvalidateAuthCache(empID)

			token, refreshToken, err := jwt.GenerateTokens(empID, userKey, empName, "EMPLOYEE", empBranchID, s.cfg.JWTSecret, s.cfg.JWTRefreshSecret)
			if err != nil {
				return nil, err
			}
			exp := time.Now().Add(7 * 24 * time.Hour)
			resp, empPerms := buildEmployeeLoginResponse(token, refreshToken, exp, empMap)
			empRole, _ := empMap["job_role"].(string)
			if empRole == "" {
				empRole = "DRIVER"
			}
			if req.App != "" && !HasAppAccess(empRole, empPerms, req.App) {
				return nil, errors.New("ليس لديك صلاحية للدخول إلى التطبيق، يرجى مراجعة الإدارة")
			}
			return resp, nil
		}
		return nil, errors.New("رقم الجوال أو كلمة المرور غير صحيحة")
	}

	// Verify Admin password strictly against stored bcrypt hash (or linked employee's bcrypt hash)
	adminPasswordMatched := false
	if strings.TrimSpace(admin.Password) != "" {
		if err := bcrypt.CompareHashAndPassword([]byte(admin.Password), []byte(cleanPassword)); err == nil {
			adminPasswordMatched = true
		}
	}

	var linkedEmpMap map[string]interface{}
	if admin.EmployeeID != nil && (!adminPasswordMatched || admin.BranchID == nil) {
		linkedEmpMap, _ = s.adminRepo.FindEmployeeByLogin(ctx, admin.EmployeeID.String())
	}

	if linkedEmpMap != nil && !adminPasswordMatched {
		empChangedAt := parsePasswordChangedAt(linkedEmpMap["password_changed_at"])
		adminChangedMoreRecently := admin.PasswordChangedAt != nil && !admin.PasswordChangedAt.IsZero() &&
			(empChangedAt == nil || empChangedAt.Before(*admin.PasswordChangedAt))
		if !adminChangedMoreRecently {
			if empHash, ok := linkedEmpMap["password_hash"].(string); ok && strings.TrimSpace(empHash) != "" {
				if err := bcrypt.CompareHashAndPassword([]byte(strings.TrimSpace(empHash)), []byte(cleanPassword)); err == nil {
					adminPasswordMatched = true
				}
			}
		}
	}

	if !adminPasswordMatched {
		return nil, errors.New("رقم الجوال أو كلمة المرور غير صحيحة")
	}

	branchName := ""
	if admin.Branch != nil {
		branchName = admin.Branch.Name
	}
	if admin.BranchID == nil && linkedEmpMap != nil {
		if bid := parseBranchIDFromMap(linkedEmpMap); bid != nil {
			admin.BranchID = bid
			if bn, ok := linkedEmpMap["branch_name"].(string); ok && branchName == "" {
				branchName = bn
			}
		}
	}

	middleware.InvalidateAuthCache(admin.ID)
	token, refreshToken, err := jwt.GenerateTokens(admin.ID, admin.Email, admin.Name, admin.Role, admin.BranchID, s.cfg.JWTSecret, s.cfg.JWTRefreshSecret)
	if err != nil {
		return nil, err
	}
	exp := time.Now().Add(7 * 24 * time.Hour)

	var perms []string
	if admin.Permissions != "" {
		_ = json.Unmarshal([]byte(admin.Permissions), &perms)
	}

	if req.App != "" && !HasAppAccess(admin.Role, perms, req.App) {
		return nil, errors.New("ليس لديك صلاحية للدخول إلى التطبيق، يرجى مراجعة الإدارة")
	}

	return buildAdminLoginResponse(admin, branchName, token, refreshToken, exp, perms), nil
}

func (s *authService) RefreshToken(ctx context.Context, refreshToken string) (*LoginResponse, error) {
	claims, err := jwt.ValidateTokenForRefresh(refreshToken, s.cfg.JWTSecret, s.cfg.JWTRefreshSecret)
	if err != nil {
		return nil, errors.New("رمز التحديث غير صالح أو منتهي الصلاحية")
	}

	admin, err := s.adminRepo.FindByID(ctx, claims.AdminID)
	if err != nil || admin == nil {
		// Fallback to Employee (Delegate) refresh strictly by verified AdminID
		empMap, empErr := s.adminRepo.FindEmployeeByLogin(ctx, claims.AdminID.String())
		if empErr == nil && empMap != nil {
			if rawChangedAt, ok := empMap["password_changed_at"]; ok && rawChangedAt != nil {
				if changedAt, ok := rawChangedAt.(*time.Time); ok && changedAt != nil && !changedAt.IsZero() {
					if claims.IssuedAt == nil || claims.IssuedAt.Before(changedAt.Add(-2*time.Second)) {
						return nil, errors.New("تم تغيير كلمة المرور، يرجى تسجيل الدخول مرة أخرى")
					}
				}
			}
			delete(empMap, "password_hash")
			delete(empMap, "password_changed_at")

			empID, _ := uuid.Parse(empMap["id"].(string))
			empName, _ := empMap["name"].(string)
			empBranchID := parseBranchIDFromMap(empMap)
			userKey, _ := empMap["phone"].(string)
			if userKey == "" {
				userKey = claims.Email
			}

			token, newRefreshToken, genErr := jwt.GenerateTokens(empID, userKey, empName, "EMPLOYEE", empBranchID, s.cfg.JWTSecret, s.cfg.JWTRefreshSecret)
			if genErr != nil {
				return nil, genErr
			}
			exp := time.Now().Add(7 * 24 * time.Hour)
			resp, _ := buildEmployeeLoginResponse(token, newRefreshToken, exp, empMap)
			return resp, nil
		}

		return nil, errors.New("المستخدم غير موجود")
	}

	if admin.PasswordChangedAt != nil && !admin.PasswordChangedAt.IsZero() {
		if claims.IssuedAt == nil || claims.IssuedAt.Before(admin.PasswordChangedAt.Add(-2*time.Second)) {
			return nil, errors.New("تم تغيير كلمة المرور، يرجى تسجيل الدخول مرة أخرى")
		}
	}

	branchName := ""
	if admin.Branch != nil {
		branchName = admin.Branch.Name
	}
	if admin.EmployeeID != nil {
		if empMap, empErr := s.adminRepo.FindEmployeeByLogin(ctx, admin.EmployeeID.String()); empErr == nil && empMap != nil {
			if rawChangedAt, ok := empMap["password_changed_at"]; ok && rawChangedAt != nil {
				if changedAt, ok := rawChangedAt.(*time.Time); ok && changedAt != nil && !changedAt.IsZero() {
					if claims.IssuedAt == nil || claims.IssuedAt.Before(changedAt.Add(-2*time.Second)) {
						return nil, errors.New("تم تغيير كلمة المرور، يرجى تسجيل الدخول مرة أخرى")
					}
				}
			}
			if admin.BranchID == nil {
				if bid := parseBranchIDFromMap(empMap); bid != nil {
					admin.BranchID = bid
					if bn, ok := empMap["branch_name"].(string); ok && branchName == "" {
						branchName = bn
					}
				}
			}
		}
	}

	token, newRefreshToken, err := jwt.GenerateTokens(admin.ID, admin.Email, admin.Name, admin.Role, admin.BranchID, s.cfg.JWTSecret, s.cfg.JWTRefreshSecret)
	if err != nil {
		return nil, err
	}
	exp := time.Now().Add(7 * 24 * time.Hour)

	var perms []string
	if admin.Permissions != "" {
		_ = json.Unmarshal([]byte(admin.Permissions), &perms)
	}

	return buildAdminLoginResponse(admin, branchName, token, newRefreshToken, exp, perms), nil
}

func (s *authService) GetAdminByID(ctx context.Context, id uuid.UUID) (*AdminDTO, error) {
	a, err := s.adminRepo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	branchName := ""
	if a.Branch != nil {
		branchName = a.Branch.Name
	}
	var perms []string
	if a.Permissions != "" {
		_ = json.Unmarshal([]byte(a.Permissions), &perms)
	}
	// Fallback to role permissions ONLY if permissions have not been explicitly configured
	if !a.PermissionsConfigured && len(perms) == 0 && a.RoleObj != nil && a.RoleObj.Permissions != "" {
		_ = json.Unmarshal([]byte(a.RoleObj.Permissions), &perms)
	}
	roleUpper := strings.ToUpper(strings.TrimSpace(a.Role))
	if roleUpper == "SUPER_ADMIN" || roleUpper == "SUPERADMIN" || roleUpper == "OWNER" || roleUpper == "GENERAL_MANAGER" {
		hasWildcard := false
		for _, p := range perms {
			if p == "*" {
				hasWildcard = true
				break
			}
		}
		if !hasWildcard {
			perms = append([]string{"*"}, perms...)
		}
	}
	if perms == nil {
		perms = []string{}
	}

	effectiveAvatar := a.Avatar
	if effectiveAvatar == "" {
		effectiveAvatar = a.GoogleAvatar
	}
	return &AdminDTO{
		ID:                    a.ID,
		Email:                 a.Email,
		Username:              a.Username,
		Name:                  a.Name,
		Role:                  a.Role,
		BranchID:              a.BranchID,
		BranchName:            branchName,
		Permissions:           perms,
		GoogleEmail:           a.GoogleEmail,
		GoogleAvatar:          a.GoogleAvatar,
		Avatar:                effectiveAvatar,
		PermissionsConfigured: a.PermissionsConfigured,
	}, nil
}

func isSafeAvatarValue(avatar string) bool {
	if avatar == "" || len(avatar) > 512*1024 {
		return false
	}
	low := strings.ToLower(avatar)
	if strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "/uploads/") {
		return len(avatar) <= 2048
	}
	if strings.HasPrefix(low, "data:image/png;base64,") ||
		strings.HasPrefix(low, "data:image/jpeg;base64,") ||
		strings.HasPrefix(low, "data:image/jpg;base64,") ||
		strings.HasPrefix(low, "data:image/webp;base64,") {
		return true
	}
	return false
}

func (s *authService) UpdateAvatar(ctx context.Context, adminID uuid.UUID, avatar string) error {
	admin, err := s.adminRepo.FindByID(ctx, adminID)
	if err != nil {
		return errors.New("المستخدم غير موجود")
	}
	cleanAvatar := strings.TrimSpace(avatar)
	if !isSafeAvatarValue(cleanAvatar) {
		return errors.New("رابط أو صيغة الصورة غير صالحة")
	}
	admin.Avatar = cleanAvatar
	if admin.GoogleAvatar == "" {
		admin.GoogleAvatar = cleanAvatar
	}
	return s.adminRepo.Update(ctx, admin)
}

// matchesDefaultPhoneLast4 checks whether password equals the last 4 digits of phone.
// Used ONLY for employees who have never set a custom password.
func matchesDefaultPhoneLast4(phone, password string) bool {
	if len(password) != 4 {
		return false
	}
	phoneDigits := extractDigits(phone)
	if len(phoneDigits) < 4 {
		return false
	}
	return password == phoneDigits[len(phoneDigits)-4:]
}

func parsePasswordChangedAt(raw interface{}) *time.Time {
	switch v := raw.(type) {
	case *time.Time:
		if v != nil && !v.IsZero() {
			return v
		}
	case time.Time:
		if !v.IsZero() {
			return &v
		}
	}
	return nil
}

// OTPService
