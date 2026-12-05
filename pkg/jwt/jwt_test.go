package jwt_test

import (
	"testing"
	"time"

	jwtlib "github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"delivery-backend/pkg/jwt"
)

func TestValidateTokenForRefresh(t *testing.T) {
	accessSecret := "access-secret-at-least-32-chars-long"
	refreshSecret := "refresh-secret-at-least-32-chars-long"
	adminID := uuid.New()

	accessToken, refreshToken, err := jwt.GenerateTokens(adminID, "a@b.com", "Admin", "ADMIN", nil, accessSecret, refreshSecret)
	if err != nil {
		t.Fatalf("GenerateTokens failed: %v", err)
	}

	// Expired refresh token
	expiredClaims := &jwt.Claims{
		AdminID:   adminID,
		TokenType: "refresh",
		RegisteredClaims: jwtlib.RegisteredClaims{
			ExpiresAt: jwtlib.NewNumericDate(time.Now().Add(-1 * time.Hour)),
			IssuedAt:  jwtlib.NewNumericDate(time.Now().Add(-2 * time.Hour)),
		},
	}
	expiredToken, _ := jwtlib.NewWithClaims(jwtlib.SigningMethodHS256, expiredClaims).SignedString([]byte(refreshSecret))

	// Legacy refresh token without TokenType (signed by refreshSecret)
	legacyClaims := &jwt.Claims{
		AdminID: adminID,
		RegisteredClaims: jwtlib.RegisteredClaims{
			ExpiresAt: jwtlib.NewNumericDate(time.Now().Add(24 * time.Hour)),
			IssuedAt:  jwtlib.NewNumericDate(time.Now()),
		},
	}
	legacyRefresh, _ := jwtlib.NewWithClaims(jwtlib.SigningMethodHS256, legacyClaims).SignedString([]byte(refreshSecret))

	// Access token even if signed with refreshSecret must be rejected by TokenType check
	accessWithRefreshKey, _ := jwtlib.NewWithClaims(jwtlib.SigningMethodHS256, &jwt.Claims{
		AdminID:   adminID,
		TokenType: "access",
		RegisteredClaims: jwtlib.RegisteredClaims{
			ExpiresAt: jwtlib.NewNumericDate(time.Now().Add(24 * time.Hour)),
		},
	}).SignedString([]byte(refreshSecret))

	cases := []struct {
		name      string
		token     string
		wantError bool
	}{
		{name: "valid refresh token", token: refreshToken, wantError: false},
		{name: "legacy refresh token without token_type", token: legacyRefresh, wantError: false},
		{name: "access token rejected", token: accessToken, wantError: true},
		{name: "access token signed with refresh key rejected", token: accessWithRefreshKey, wantError: true},
		{name: "expired refresh token rejected", token: expiredToken, wantError: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			claims, err := jwt.ValidateTokenForRefresh(tc.token, accessSecret, refreshSecret)
			if tc.wantError && err == nil {
				t.Fatalf("expected error, got claims=%+v", claims)
			}
			if !tc.wantError && (err != nil || claims == nil || claims.AdminID != adminID) {
				t.Fatalf("expected valid claims, got err=%v claims=%+v", err, claims)
			}
		})
	}
}
