package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"delivery-backend/pkg/config"
	"delivery-backend/pkg/jwt"
)

const (
	maxOTPFailedAttempts = 5
	otpLockoutWindow     = 10 * time.Minute
)

type otpAttemptState struct {
	failures  int
	windowEnd time.Time
}

type otpService struct {
	otpRepo OTPRepository
	cfg     *config.Config
	mu      sync.Mutex
	failed  map[string]*otpAttemptState
}

func NewOTPService(otpRepo OTPRepository, cfg *config.Config) OTPService {
	return &otpService{
		otpRepo: otpRepo,
		cfg:     cfg,
		failed:  make(map[string]*otpAttemptState),
	}
}

func (s *otpService) isLockedOut(nationalID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.failed[nationalID]
	if !ok {
		return false
	}
	if time.Now().After(st.windowEnd) {
		delete(s.failed, nationalID)
		return false
	}
	return st.failures >= maxOTPFailedAttempts
}

func (s *otpService) recordFailure(ctx context.Context, nationalID string) {
	s.mu.Lock()
	now := time.Now()
	st, ok := s.failed[nationalID]
	if !ok || now.After(st.windowEnd) {
		st = &otpAttemptState{failures: 1, windowEnd: now.Add(otpLockoutWindow)}
		s.failed[nationalID] = st
	} else {
		st.failures++
	}
	shouldInvalidate := st.failures >= maxOTPFailedAttempts
	s.mu.Unlock()

	if shouldInvalidate && s.otpRepo != nil {
		_ = s.otpRepo.InvalidatePrevious(ctx, nationalID)
	}
}

func (s *otpService) clearFailures(nationalID string) {
	s.mu.Lock()
	delete(s.failed, nationalID)
	s.mu.Unlock()
}

func (s *otpService) RequestOTP(ctx context.Context, req RequestOTPRequest) (*RequestOTPResponse, error) {
	_ = s.otpRepo.InvalidatePrevious(ctx, req.NationalID)

	// Generate 6-digit cryptographically random code (100000 - 999999)
	n, err := rand.Int(rand.Reader, big.NewInt(900000))
	if err != nil {
		return nil, errors.New("فشل توليد رمز التحقق")
	}
	code := fmt.Sprintf("%06d", n.Int64()+100000)

	exp := time.Now().Add(5 * time.Minute)
	otp := &OTPRequest{
		NationalID: req.NationalID,
		OTPCode:    code,
		DeviceInfo: req.DeviceInfo,
		DeviceUUID: req.DeviceUUID,
		Status:     "PENDING",
		ExpiresAt:  exp,
		CreatedAt:  time.Now(),
	}

	if err := s.otpRepo.Create(ctx, otp); err != nil {
		return nil, err
	}

	return &RequestOTPResponse{
		Success:    true,
		Message:    "تم إرسال رمز التحقق بنجاح",
		NationalID: req.NationalID,
		ExpiresAt:  exp,
	}, nil
}

func (s *otpService) VerifyOTP(ctx context.Context, req VerifyOTPRequest) (*LoginResponse, error) {
	natID := strings.TrimSpace(req.NationalID)
	cleanCode := strings.TrimSpace(req.OTPCode)
	if natID == "" || cleanCode == "" {
		return nil, errors.New("رقم الهوية ورمز التحقق مطلوبان")
	}

	if s.isLockedOut(natID) {
		return nil, errors.New("تم تجاوز الحد الأقصى لمحاولات التحقق. يرجى طلب رمز جديد لاحقاً")
	}

	otp, err := s.otpRepo.FindByCode(ctx, natID, cleanCode)
	if err != nil || otp == nil {
		s.recordFailure(ctx, natID)
		return nil, errors.New("رمز التحقق غير صحيح أو منتهي الصلاحية")
	}

	s.clearFailures(natID)
	otp.Status = "VERIFIED"
	_ = s.otpRepo.Update(ctx, otp)

	// Resolve Employee ID and Full Profile
	var empID uuid.UUID
	var empName string
	var empData map[string]interface{}
	if emp, fErr := s.otpRepo.FindEmployeeByNationalID(ctx, natID); fErr == nil && emp != nil {
		if idStr, ok := emp["id"].(string); ok {
			if parsed, pErr := uuid.Parse(idStr); pErr == nil {
				empID = parsed
			}
		}
		if n, ok := emp["name"].(string); ok {
			empName = n
		}
		empData = emp
	}

	if empID == uuid.Nil {
		if otp.EmployeeID != nil && *otp.EmployeeID != uuid.Nil {
			empID = *otp.EmployeeID
		} else {
			empID = otp.ID
		}
		empName = otp.EmployeeName
		empData = map[string]interface{}{
			"id":          empID.String(),
			"name":        otp.EmployeeName,
			"national_id": otp.NationalID,
			"job_role":    "DRIVER",
			"is_employee": true,
			"role":        "DRIVER",
			"branch_name": otp.BranchName,
		}
	}

	token, refreshToken, err := jwt.GenerateTokens(
		empID,
		natID,
		empName,
		"EMPLOYEE",
		nil,
		s.cfg.JWTSecret,
		s.cfg.JWTRefreshSecret,
	)
	if err != nil {
		return nil, err
	}
	exp := time.Now().Add(7 * 24 * time.Hour)

	return &LoginResponse{
		Token:        token,
		AccessToken:  token,
		RefreshToken: refreshToken,
		ExpiresAt:    exp,
		Type:         "employee",
		IsEmployee:   true,
		Employee:     empData,
	}, nil
}

func (s *otpService) GetOTPList(ctx context.Context, query OTPListQuery) ([]OTPRequest, int64, error) {
	return s.otpRepo.FindAll(ctx, query)
}

func (s *otpService) CancelOTP(ctx context.Context, id uuid.UUID) error {
	otp, err := s.otpRepo.FindByID(ctx, id)
	if err != nil {
		return errors.New("الطلب غير موجود")
	}
	otp.Status = "rejected"
	return s.otpRepo.Update(ctx, otp)
}

func (s *otpService) GetDevices(ctx context.Context, nationalID string) ([]map[string]interface{}, error) {
	return s.otpRepo.GetDevicesByNationalID(ctx, nationalID)
}

func (s *otpService) RevokeDevice(ctx context.Context, nationalID, deviceUUID string) error {
	return s.otpRepo.RevokeDevice(ctx, nationalID, deviceUUID)
}
