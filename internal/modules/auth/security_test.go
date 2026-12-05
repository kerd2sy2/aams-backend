package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"delivery-backend/internal/domain"
	"delivery-backend/pkg/config"
	"delivery-backend/pkg/jwt"
)

func setupAuthTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	if err := db.AutoMigrate(&Branch{}, &Role{}, &Admin{}, &OTPRequest{}, &domain.Employee{}); err != nil {
		t.Fatalf("automigrate failed: %v", err)
	}
	return db
}

func TestAdminAndRoleSecurityInvariants(t *testing.T) {
	db := setupAuthTestDB(t)
	adminRepo, roleRepo, _, _ := NewAuthRepository(db)
	adminSvc := NewAdminService(adminRepo)
	roleSvc := NewRoleService(roleRepo)

	branchA := uuid.New()
	branchB := uuid.New()
	db.Create(&Branch{ID: branchA, Name: "Branch A"})
	db.Create(&Branch{ID: branchB, Name: "Branch B"})

	branchAdminActor := &AdminActor{
		ID:          uuid.New(),
		Role:        "ADMIN",
		BranchID:    &branchA,
		IsGlobal:    false,
		IsExecutive: false,
	}
	supervisorActor := &AdminActor{
		ID:          uuid.New(),
		Role:        "SUPERVISOR",
		BranchID:    &branchA,
		IsGlobal:    false,
		IsExecutive: false,
		Permissions: []string{"users.manage"},
	}

	targetBranchBAdmin := &Admin{
		ID:       uuid.New(),
		Name:     "Branch B Admin",
		Email:    "branchb@test.com",
		Username: "branchb",
		Password: "hashed",
		Role:     "ADMIN",
		BranchID: &branchB,
	}
	db.Create(targetBranchBAdmin)

	sysRole := &Role{
		ID:          uuid.New(),
		Name:        "SUPERVISOR",
		DisplayName: "Supervisor",
		Permissions: `["employees.view"]`,
		IsSystem:    true,
	}
	db.Create(sysRole)

	t.Run("branch admin cannot create OWNER or GENERAL_MANAGER or wildcard", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			role  string
			perms []string
		}{
			{"assign OWNER", "OWNER", nil},
			{"assign GENERAL_MANAGER", "GENERAL_MANAGER", nil},
			{"assign wildcard", "SUPERVISOR", []string{"*"}},
		} {
			_, err := adminSvc.Create(context.Background(), branchAdminActor, CreateAdminRequest{
				Name:        "Test",
				Email:       uuid.NewString() + "@test.com",
				Username:    "u_" + uuid.NewString()[:8],
				Password:    "StrongPass123!",
				Role:        tc.role,
				Permissions: tc.perms,
				BranchID:    &branchA,
			})
			if err == nil {
				t.Fatalf("%s: expected error, got nil", tc.name)
			}
		}
	})

	t.Run("supervisor with users.manage cannot create ADMIN", func(t *testing.T) {
		_, err := adminSvc.Create(context.Background(), supervisorActor, CreateAdminRequest{
			Name:     "Escalate",
			Email:    "esc@test.com",
			Username: "escuser",
			Password: "StrongPass123!",
			Role:     "ADMIN",
			BranchID: &branchA,
		})
		if err == nil {
			t.Fatalf("expected error when supervisor tries to create ADMIN")
		}
	})

	t.Run("branch admin cannot modify or delete cross-branch admin or clear branch", func(t *testing.T) {
		if _, err := adminSvc.Update(context.Background(), branchAdminActor, targetBranchBAdmin.ID, UpdateAdminRequest{Name: "Hacked"}); err == nil {
			t.Fatalf("expected cross-branch Update to fail")
		}
		if err := adminSvc.Delete(context.Background(), branchAdminActor, targetBranchBAdmin.ID); err == nil {
			t.Fatalf("expected cross-branch Delete to fail")
		}
		ownAdmin := &Admin{
			ID:       uuid.New(),
			Name:     "Branch A Sup",
			Email:    "supa@test.com",
			Username: "supa",
			Password: "hashed",
			Role:     "SUPERVISOR",
			BranchID: &branchA,
		}
		db.Create(ownAdmin)
		if _, err := adminSvc.Update(context.Background(), branchAdminActor, ownAdmin.ID, UpdateAdminRequest{ClearBranch: true}); err == nil {
			t.Fatalf("expected ClearBranch by non-global admin to fail")
		}
	})

	t.Run("non-executive cannot modify or delete system role or grant wildcard role", func(t *testing.T) {
		if _, err := roleSvc.Update(context.Background(), branchAdminActor, sysRole.ID, UpdateRoleRequest{Permissions: []string{"*"}}); err == nil {
			t.Fatalf("expected system role Update to fail for non-executive")
		}
		if err := roleSvc.Delete(context.Background(), branchAdminActor, sysRole.ID); err == nil {
			t.Fatalf("expected system role Delete to fail")
		}
		if _, err := roleSvc.Create(context.Background(), branchAdminActor, CreateRoleRequest{Name: "CUSTOM_WILD", DisplayName: "Wild", Permissions: []string{"*"}}); err == nil {
			t.Fatalf("expected wildcard role creation to fail for non-executive")
		}
	})
}

func TestChangePasswordAndLast4LoginFallbackRemoved(t *testing.T) {
	db := setupAuthTestDB(t)
	adminRepo, _, _, branchRepo := NewAuthRepository(db)
	adminSvc := NewAdminService(adminRepo)
	cfg := &config.Config{
		JWTSecret:        "test-access-secret-32-chars-minimum",
		JWTRefreshSecret: "test-refresh-secret-32-chars-minimum",
	}
	authSvc := NewAuthService(adminRepo, branchRepo, cfg)

	hash, _ := bcrypt.GenerateFromPassword([]byte("InitialPass123!"), bcrypt.DefaultCost)
	admID := uuid.New()
	db.Create(&Admin{
		ID:                 admID,
		Name:               "Test Admin",
		Email:              "adm@test.com",
		Username:           "adm1",
		Phone:              "0501234567",
		Password:           string(hash),
		Role:               "ADMIN",
		MustChangePassword: true,
	})

	// Last-4-digit login fallback must be rejected even when MustChangePassword == true
	if _, err := authSvc.Login(context.Background(), LoginRequest{Phone: "0501234567", Password: "4567"}); err == nil {
		t.Fatalf("expected last-4-digit login fallback to be rejected")
	}

	// Omitting old_password is allowed ONLY when MustChangePassword == true
	if err := adminSvc.ChangePassword(context.Background(), admID, "", "NewPass123!"); err != nil {
		t.Fatalf("expected ChangePassword without old_password to succeed when MustChangePassword==true, got %v", err)
	}

	// Now MustChangePassword == false; omitting old_password MUST fail
	if err := adminSvc.ChangePassword(context.Background(), admID, "", "AnotherPass123!"); err == nil {
		t.Fatalf("expected ChangePassword without old_password to fail when MustChangePassword==false")
	}

	// Wrong old_password MUST fail
	if err := adminSvc.ChangePassword(context.Background(), admID, "WrongOldPass", "AnotherPass123!"); err == nil {
		t.Fatalf("expected ChangePassword with wrong old_password to fail")
	}

	// RefreshToken must reject access token
	accessToken, refreshToken, err := jwt.GenerateTokens(admID, "adm@test.com", "Test Admin", "ADMIN", nil, cfg.JWTSecret, cfg.JWTRefreshSecret)
	if err != nil {
		t.Fatalf("GenerateTokens failed: %v", err)
	}
	if _, err := authSvc.RefreshToken(context.Background(), accessToken); err == nil {
		t.Fatalf("expected RefreshToken to reject access token")
	}
	if resp, err := authSvc.RefreshToken(context.Background(), refreshToken); err != nil || resp.AccessToken == "" {
		t.Fatalf("expected RefreshToken to accept valid refresh token, got err=%v", err)
	}
}

func TestOTPHandler_BranchIsolation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupAuthTestDB(t)
	_, _, otpRepo, _ := NewAuthRepository(db)
	cfg := &config.Config{
		JWTSecret:        "test-access-secret-32-chars-minimum",
		JWTRefreshSecret: "test-refresh-secret-32-chars-minimum",
	}
	otpSvc := NewOTPService(otpRepo, cfg)
	handler := NewOTPHandler(otpSvc)

	branchA := uuid.New()
	branchB := uuid.New()
	otpB := &OTPRequest{
		ID:         uuid.New(),
		NationalID: "2000000002",
		BranchID:   &branchB,
		OTPCode:    "654321",
		Status:     "PENDING",
	}
	db.Create(otpB)

	r := gin.New()
	r.POST("/otp-requests/:id/cancel", func(c *gin.Context) {
		c.Set("admin_role", "ADMIN")
		c.Set("branch_id", &branchA)
		c.Set("admin", &domain.Admin{ID: uuid.New(), Role: "ADMIN", BranchID: &branchA})
		c.Next()
	}, handler.CancelOTP)

	req := httptest.NewRequest(http.MethodPost, "/otp-requests/"+otpB.ID.String()+"/cancel", bytes.NewBuffer(nil))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		var body map[string]interface{}
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		t.Fatalf("expected 403 for cross-branch CancelOTP, got %d (%v)", w.Code, body)
	}
}
