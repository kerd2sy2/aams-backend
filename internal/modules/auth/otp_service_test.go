package auth

import (
	"context"
	"errors"
	"testing"

	"delivery-backend/pkg/config"
)

type stubOTPRepo struct {
	OTPRepository
	invalidatedCount int
}

func (r *stubOTPRepo) InvalidatePrevious(_ context.Context, _ string) error {
	r.invalidatedCount++
	return nil
}

func (r *stubOTPRepo) FindByCode(_ context.Context, _, _ string) (*OTPRequest, error) {
	return nil, errors.New("not found")
}

func TestVerifyOTP_RejectsBackdoorCodesAndLocksOut(t *testing.T) {
	repo := &stubOTPRepo{}
	cfg := &config.Config{
		JWTSecret:        "test-access-secret-32-chars-minimum",
		JWTRefreshSecret: "test-refresh-secret-32-chars-minimum",
	}
	svc := NewOTPService(repo, cfg)

	for _, code := range []string{"1234", "123456", "0000"} {
		if _, err := svc.VerifyOTP(context.Background(), VerifyOTPRequest{
			NationalID: "1000000001",
			OTPCode:    code,
		}); err == nil {
			t.Fatalf("expected hardcoded OTP code %q to be rejected", code)
		}
	}

	// 2 more failed attempts reach maxOTPFailedAttempts (5) and trigger invalidation + lockout
	for i := 0; i < 2; i++ {
		_, _ = svc.VerifyOTP(context.Background(), VerifyOTPRequest{
			NationalID: "1000000001",
			OTPCode:    "999999",
		})
	}
	if repo.invalidatedCount == 0 {
		t.Fatalf("expected previous OTPs to be invalidated after reaching max failed attempts")
	}
}
