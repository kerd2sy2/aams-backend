package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"delivery-backend/pkg/jwt"

	"github.com/google/uuid"
)

type verifiedGoogleIdentity struct {
	Sub           string
	Email         string
	EmailVerified bool
	Audience      string
}

var googleTokenHTTPClient = &http.Client{Timeout: 8 * time.Second}

// verifyGoogleIDTokenFn verifies a Google OAuth ID token against Google's tokeninfo endpoint.
// Swappable in unit tests to verify security invariants without external network calls.
var verifyGoogleIDTokenFn = verifyGoogleIDTokenOnline

func verifyGoogleIDTokenOnline(ctx context.Context, idToken string) (*verifiedGoogleIdentity, error) {
	endpoint := "https://oauth2.googleapis.com/tokeninfo?id_token=" + url.QueryEscape(idToken)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("فشل إنشاء طلب التحقق من Google")
	}

	resp, err := googleTokenHTTPClient.Do(req)
	if err != nil {
		return nil, errors.New("تعذر الاتصال بخدمة التحقق من Google")
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("رمز التحقق من Google غير صالح أو منتهي الصلاحية")
	}

	var payload struct {
		Sub           string `json:"sub"`
		Email         string `json:"email"`
		EmailVerified string `json:"email_verified"`
		Aud           string `json:"aud"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, errors.New("استجابة غير صالحة من خدمة Google")
	}

	return &verifiedGoogleIdentity{
		Sub:           strings.TrimSpace(payload.Sub),
		Email:         strings.ToLower(strings.TrimSpace(payload.Email)),
		EmailVerified: strings.EqualFold(strings.TrimSpace(payload.EmailVerified), "true"),
		Audience:      strings.TrimSpace(payload.Aud),
	}, nil
}

func isAllowedGoogleAudience(aud string) bool {
	raw := strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_IDS"))
	if raw == "" {
		raw = strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_ID"))
	}
	if raw == "" {
		// No explicit client ID configured; rely on Google signature + verified email + registered admin binding.
		return true
	}
	for _, part := range strings.Split(raw, ",") {
		if strings.TrimSpace(part) == aud && aud != "" {
			return true
		}
	}
	return false
}

func (s *authService) GoogleLogin(ctx context.Context, req GoogleLoginRequest) (*LoginResponse, error) {
	rawToken := strings.TrimSpace(req.IDToken)
	if rawToken == "" {
		rawToken = strings.TrimSpace(req.Token)
	}
	if rawToken == "" {
		return nil, errors.New("رمز التحقق من Google (ID Token) مطلوب")
	}

	identity, err := verifyGoogleIDTokenFn(ctx, rawToken)
	if err != nil || identity == nil {
		return nil, errors.New("رمز التحقق من Google غير صالح أو منتهي الصلاحية")
	}
	if !identity.EmailVerified || identity.Email == "" || identity.Sub == "" {
		return nil, errors.New("البريد الإلكتروني في حساب Google غير موثّق")
	}
	if !isAllowedGoogleAudience(identity.Audience) {
		return nil, errors.New("رمز Google غير مخصص لهذا التطبيق")
	}
	if reqEmail := strings.ToLower(strings.TrimSpace(req.Email)); reqEmail != "" && reqEmail != identity.Email {
		return nil, errors.New("البريد الإلكتروني لا يطابق رمز Google الموثّق")
	}

	// Strictly look up admin using the cryptographically verified email from Google, never raw request fields.
	admin, err := s.adminRepo.FindByEmail(ctx, identity.Email)
	if err != nil || admin == nil {
		return nil, errors.New("حساب Google هذا غير مرتبط بأي مسؤول مسجل في النظام")
	}

	if admin.GoogleID != "" && admin.GoogleID != identity.Sub {
		return nil, errors.New("حساب Google لا يطابق الحساب المرتبط بهذا المسؤول")
	}
	if admin.GoogleID == "" {
		admin.GoogleID = identity.Sub
		admin.GoogleEmail = identity.Email
		_ = s.adminRepo.Update(ctx, admin)
	}

	token, refreshToken, err := jwt.GenerateTokens(
		admin.ID,
		admin.Email,
		admin.Name,
		admin.Role,
		admin.BranchID,
		s.cfg.JWTSecret,
		s.cfg.JWTRefreshSecret,
	)
	if err != nil {
		return nil, fmt.Errorf("فشل إنشاء رمز الجلسة: %w", err)
	}
	exp := time.Now().Add(7 * 24 * time.Hour)

	var perms []string
	if admin.Permissions != "" {
		_ = json.Unmarshal([]byte(admin.Permissions), &perms)
	}
	branchName := ""
	if admin.Branch != nil {
		branchName = admin.Branch.Name
	}

	effectiveAvatar := admin.Avatar
	if effectiveAvatar == "" {
		effectiveAvatar = admin.GoogleAvatar
	}

	adminInfo := &AdminInfo{
		ID:             admin.ID,
		Email:          admin.Email,
		Username:       admin.Username,
		Name:           admin.Name,
		Role:           admin.Role,
		Permissions:    perms,
		GoogleEmail:    admin.GoogleEmail,
		GoogleAvatar:   admin.GoogleAvatar,
		Avatar:         effectiveAvatar,
		IsGoogleLinked: admin.GoogleID != "",
		BranchID:       admin.BranchID,
		BranchName:     branchName,
	}

	return &LoginResponse{
		Token:        token,
		AccessToken:  token,
		RefreshToken: refreshToken,
		ExpiresAt:    exp,
		Type:         "admin",
		Admin:        adminInfo,
		User:         adminInfo,
	}, nil
}

func (s *authService) LinkGoogle(ctx context.Context, adminID uuid.UUID, req GoogleLinkRequest) error {
	admin, err := s.adminRepo.FindByID(ctx, adminID)
	if err != nil {
		return errors.New("المستخدم غير موجود")
	}
	admin.GoogleID = req.GoogleID
	admin.GoogleEmail = req.Email
	admin.GoogleAvatar = req.Avatar
	if admin.Avatar == "" && req.Avatar != "" {
		admin.Avatar = req.Avatar
	}
	return s.adminRepo.Update(ctx, admin)
}

func (s *authService) UnlinkGoogle(ctx context.Context, adminID uuid.UUID) error {
	admin, err := s.adminRepo.FindByID(ctx, adminID)
	if err != nil {
		return errors.New("المستخدم غير موجود")
	}
	admin.GoogleID = ""
	admin.GoogleEmail = ""
	admin.GoogleAvatar = ""
	return s.adminRepo.Update(ctx, admin)
}

func (s *authService) UpdateAvatar(ctx context.Context, adminID uuid.UUID, avatar string) error {
	admin, err := s.adminRepo.FindByID(ctx, adminID)
	if err != nil {
		return errors.New("المستخدم غير موجود")
	}
	cleanAvatar := strings.TrimSpace(avatar)
	admin.Avatar = cleanAvatar
	if admin.GoogleAvatar == "" {
		admin.GoogleAvatar = cleanAvatar
	}
	return s.adminRepo.Update(ctx, admin)
}
