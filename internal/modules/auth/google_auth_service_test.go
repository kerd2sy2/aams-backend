package auth

import (
	"context"
	"errors"
	"testing"

	"delivery-backend/pkg/config"
	"delivery-backend/pkg/jwt"

	"github.com/google/uuid"
)

type stubAdminRepo struct {
	AdminRepository
	adminByEmail map[string]*Admin
}

func (r *stubAdminRepo) FindByEmail(_ context.Context, email string) (*Admin, error) {
	if a, ok := r.adminByEmail[email]; ok {
		return a, nil
	}
	return nil, errors.New("not found")
}

func (r *stubAdminRepo) Update(_ context.Context, _ *Admin) error {
	return nil
}

func TestGoogleLogin_SecurityInvariants(t *testing.T) {
	origVerifier := verifyGoogleIDTokenFn
	defer func() { verifyGoogleIDTokenFn = origVerifier }()

	adminID := uuid.New()
	repo := &stubAdminRepo{
		adminByEmail: map[string]*Admin{
			"boss@kerd2sy.com": {
				ID:       adminID,
				Email:    "boss@kerd2sy.com",
				Name:     "Super Admin",
				Role:     "SUPER_ADMIN",
				GoogleID: "google-sub-123",
			},
		},
	}
	cfg := &config.Config{
		JWTSecret:        "test-access-secret-32-chars-minimum",
		JWTRefreshSecret: "test-refresh-secret-32-chars-minimum",
	}
	svc := NewAuthService(repo, nil, cfg)

	t.Run("rejects missing token (prevents email-only takeover)", func(t *testing.T) {
		_, err := svc.GoogleLogin(context.Background(), GoogleLoginRequest{
			Email: "boss@kerd2sy.com",
		})
		if err == nil {
			t.Fatalf("expected error when Google ID token is missing")
		}
	})

	t.Run("rejects forged or invalid token", func(t *testing.T) {
		verifyGoogleIDTokenFn = func(_ context.Context, _ string) (*verifiedGoogleIdentity, error) {
			return nil, errors.New("invalid token")
		}
		_, err := svc.GoogleLogin(context.Background(), GoogleLoginRequest{
			Email: "boss@kerd2sy.com",
			Token: "forged.jwt.token",
		})
		if err == nil {
			t.Fatalf("expected error for forged token")
		}
	})

	t.Run("rejects mismatched Google sub", func(t *testing.T) {
		verifyGoogleIDTokenFn = func(_ context.Context, _ string) (*verifiedGoogleIdentity, error) {
			return &verifiedGoogleIdentity{
				Sub:           "attacker-sub-999",
				Email:         "boss@kerd2sy.com",
				EmailVerified: true,
			}, nil
		}
		_, err := svc.GoogleLogin(context.Background(), GoogleLoginRequest{
			Email:   "boss@kerd2sy.com",
			IDToken: "valid-token-wrong-sub",
		})
		if err == nil {
			t.Fatalf("expected error when Google sub does not match bound admin")
		}
	})

	t.Run("accepts verified token and mints distinct access and refresh tokens", func(t *testing.T) {
		verifyGoogleIDTokenFn = func(_ context.Context, _ string) (*verifiedGoogleIdentity, error) {
			return &verifiedGoogleIdentity{
				Sub:           "google-sub-123",
				Email:         "boss@kerd2sy.com",
				EmailVerified: true,
			}, nil
		}
		resp, err := svc.GoogleLogin(context.Background(), GoogleLoginRequest{
			Email:   "boss@kerd2sy.com",
			IDToken: "valid-google-id-token",
		})
		if err != nil {
			t.Fatalf("unexpected error for verified Google login: %v", err)
		}
		if resp.Token == "" || resp.RefreshToken == "" || resp.Token == resp.RefreshToken {
			t.Fatalf("expected distinct non-empty access and refresh tokens")
		}
		if _, err := jwt.ValidateToken(resp.Token, cfg.JWTSecret); err != nil {
			t.Fatalf("access token failed validation with JWTSecret: %v", err)
		}
		if _, err := jwt.ValidateToken(resp.RefreshToken, cfg.JWTRefreshSecret); err != nil {
			t.Fatalf("refresh token failed validation with JWTRefreshSecret: %v", err)
		}
	})
}
