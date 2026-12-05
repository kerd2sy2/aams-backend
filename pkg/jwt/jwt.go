package jwt

import (
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

type Claims struct {
	AdminID   uuid.UUID  `json:"admin_id"`
	Email     string     `json:"email"`
	Name      string     `json:"name"`
	Role      string     `json:"role"`
	BranchID  *uuid.UUID `json:"branch_id"`
	TokenType string     `json:"token_type,omitempty"`
	jwt.RegisteredClaims
}

func GenerateTokens(adminID uuid.UUID, email, name, role string, branchID *uuid.UUID, secret, refreshSecret string) (accessToken string, refreshToken string, err error) {
	// Access token (valid for 7 days with automatic silent refresh via refresh token)
	accessClaims := &Claims{
		AdminID:   adminID,
		Email:     email,
		Name:      name,
		Role:      role,
		BranchID:  branchID,
		TokenType: "access",
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(7 * 24 * time.Hour)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			Subject:   adminID.String(),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, accessClaims)
	accessToken, err = token.SignedString([]byte(secret))
	if err != nil {
		return "", "", err
	}

	// Refresh token (valid for 10 years for permanent session maintenance)
	refreshClaims := &Claims{
		AdminID:   adminID,
		Email:     email,
		Name:      name,
		Role:      role,
		BranchID:  branchID,
		TokenType: "refresh",
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(10 * 365 * 24 * time.Hour)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			Subject:   adminID.String(),
		},
	}

	refreshTokenObj := jwt.NewWithClaims(jwt.SigningMethodHS256, refreshClaims)
	refreshToken, err = refreshTokenObj.SignedString([]byte(refreshSecret))
	if err != nil {
		return "", "", err
	}

	return accessToken, refreshToken, nil
}

func GenerateToken(adminID uuid.UUID, email, role, secret string) (string, time.Time, error) {
	expTime := time.Now().Add(365 * 24 * time.Hour)
	claims := &Claims{
		AdminID:   adminID,
		Email:     email,
		Role:      role,
		TokenType: "access",
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(expTime),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			Subject:   adminID.String(),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tokenStr, err := token.SignedString([]byte(secret))
	return tokenStr, expTime, err
}

func ValidateToken(tokenStr, secret string) (*Claims, error) {
	token, err := jwt.ParseWithClaims(tokenStr, &Claims{}, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("unexpected signing method")
		}
		return []byte(secret), nil
	})

	if err != nil {
		return nil, err
	}

	claims, ok := token.Claims.(*Claims)
	if !ok || !token.Valid {
		return nil, errors.New("invalid token")
	}

	return claims, nil
}

// ValidateTokenForRefresh verifies a refresh token strictly against refreshSecret with standard
// expiration/not-before claims validation, and rejects access tokens.
func ValidateTokenForRefresh(tokenStr, _ string, refreshSecret string) (*Claims, error) {
	if refreshSecret == "" {
		return nil, errors.New("refresh secret not configured")
	}

	token, err := jwt.ParseWithClaims(tokenStr, &Claims{}, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("unexpected signing method")
		}
		return []byte(refreshSecret), nil
	})
	if err != nil || token == nil || !token.Valid {
		return nil, errors.New("invalid refresh token")
	}

	claims, ok := token.Claims.(*Claims)
	if !ok || claims.AdminID == uuid.Nil {
		return nil, errors.New("invalid refresh token")
	}
	if claims.TokenType == "access" {
		return nil, errors.New("access token cannot be used as refresh token")
	}

	return claims, nil
}
