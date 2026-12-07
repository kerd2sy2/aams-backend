package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"delivery-backend/internal/domain"
	sharedRepo "delivery-backend/internal/repository"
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

func TestEmployeeDefaultPhoneLast4InvalidatedAfterCustomPassword(t *testing.T) {
	db := setupAuthTestDB(t)
	adminRepo, _, _, branchRepo := NewAuthRepository(db)
	adminSvc := NewAdminService(adminRepo)
	cfg := &config.Config{
		JWTSecret:        "test-access-secret-32-chars-minimum",
		JWTRefreshSecret: "test-refresh-secret-32-chars-minimum",
	}
	authSvc := NewAuthService(adminRepo, branchRepo, cfg)

	// 1. Employee who has NEVER set a custom password (PasswordHash == "" && PasswordChangedAt == nil)
	empID := uuid.New()
	if err := db.Create(&domain.Employee{
		ID:                 empID,
		Name:               "Default Pass Driver",
		NationalID:         "2100000001",
		Phone:              "0501234567",
		JobRole:            "DRIVER",
		PasswordHash:       "",
		MustChangePassword: true,
	}).Error; err != nil {
		t.Fatalf("create employee failed: %v", err)
	}

	// Default last 4 digits of phone ("4567") MUST succeed when no custom password is set
	if resp, err := authSvc.Login(context.Background(), LoginRequest{Phone: "0501234567", Password: "4567"}); err != nil || resp == nil || resp.AccessToken == "" {
		t.Fatalf("expected default last-4 phone password to succeed before custom password is set, got err=%v", err)
	}
	// Wrong password MUST fail
	if _, err := authSvc.Login(context.Background(), LoginRequest{Phone: "0501234567", Password: "9999"}); err == nil {
		t.Fatalf("expected wrong password to fail")
	}

	// 2. User sets a custom password ("7890")
	customHash, err := bcrypt.GenerateFromPassword([]byte("7890"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatalf("bcrypt failed: %v", err)
	}
	now := time.Now().UTC()
	if err := db.Model(&domain.Employee{}).Where("id = ?", empID).Updates(map[string]interface{}{
		"password_hash":        string(customHash),
		"must_change_password": false,
		"password_changed_at":  &now,
	}).Error; err != nil {
		t.Fatalf("update employee custom password failed: %v", err)
	}

	// Custom password MUST succeed
	if resp, err := authSvc.Login(context.Background(), LoginRequest{Phone: "0501234567", Password: "7890"}); err != nil || resp == nil || resp.AccessToken == "" {
		t.Fatalf("expected custom password to succeed, got err=%v", err)
	}
	// Default last 4 digits of phone ("4567") MUST now be STRICTLY REJECTED
	if _, err := authSvc.Login(context.Background(), LoginRequest{Phone: "0501234567", Password: "4567"}); err == nil {
		t.Fatalf("expected default last-4 phone password to be rejected after custom password is set")
	}

	// 3. Linked Admin + Employee: changing admin password invalidates stale linked-employee password hash
	linkedEmpID := uuid.New()
	oldDefaultHash, _ := bcrypt.GenerateFromPassword([]byte("6789"), bcrypt.DefaultCost)
	if err := db.Create(&domain.Employee{
		ID:           linkedEmpID,
		Name:         "Linked Supervisor",
		NationalID:   "2100000002",
		Phone:        "0505556789",
		JobRole:      "SUPERVISOR",
		PasswordHash: string(oldDefaultHash),
	}).Error; err != nil {
		t.Fatalf("create linked employee failed: %v", err)
	}
	linkedAdmID := uuid.New()
	if err := db.Create(&Admin{
		ID:                 linkedAdmID,
		Name:               "Linked Supervisor",
		Email:              "linked.sup@test.com",
		Username:           "linked_sup",
		Phone:              "0505556789",
		Password:           string(oldDefaultHash),
		Role:               "SUPERVISOR",
		EmployeeID:         &linkedEmpID,
		MustChangePassword: true,
	}).Error; err != nil {
		t.Fatalf("create linked admin failed: %v", err)
	}

	if err := adminSvc.ChangePassword(context.Background(), linkedAdmID, "", "CustomSup99!"); err != nil {
		t.Fatalf("linked admin ChangePassword failed: %v", err)
	}
	// New custom password MUST succeed
	if resp, err := authSvc.Login(context.Background(), LoginRequest{Phone: "0505556789", Password: "CustomSup99!"}); err != nil || resp == nil || resp.AccessToken == "" {
		t.Fatalf("expected new custom password to succeed for linked admin, got err=%v", err)
	}
	// Old default last-4 password ("6789") MUST be strictly rejected (no stale linked-employee fallback)
	if _, err := authSvc.Login(context.Background(), LoginRequest{Phone: "0505556789", Password: "6789"}); err == nil {
		t.Fatalf("expected stale linked-employee default password to be rejected after admin changed password")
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

func TestC1_H1_RoleIDPrivilegeEscalation_PermissionsConfiguredReset_CrossBranchEmployeeID(t *testing.T) {
	db := setupAuthTestDB(t)
	adminRepo, _, _, _ := NewAuthRepository(db)
	empRepo := sharedRepo.NewEmployeeRepository(db)
	adminSvc := NewAdminService(adminRepo, empRepo)

	branchA := uuid.New()
	branchB := uuid.New()
	db.Create(&Branch{ID: branchA, Name: "Branch A"})
	db.Create(&Branch{ID: branchB, Name: "Branch B"})

	ownerRole := &Role{ID: uuid.New(), Name: "OWNER", DisplayName: "Owner", Permissions: `["*"]`, IsSystem: true}
	superRole := &Role{ID: uuid.New(), Name: "SUPER_ADMIN", DisplayName: "Super Admin", Permissions: `["*"]`, IsSystem: true}
	wildRole := &Role{ID: uuid.New(), Name: "CUSTOM_WILD", DisplayName: "Wild", Permissions: `["*"]`, IsSystem: false}
	db.Create(ownerRole)
	db.Create(superRole)
	db.Create(wildRole)

	branchAdminActor := &AdminActor{
		ID:          uuid.New(),
		Role:        "ADMIN",
		BranchID:    &branchA,
		IsGlobal:    false,
		IsExecutive: false,
	}

	ownAdmin := &Admin{
		ID:                    uuid.New(),
		Name:                  "Branch A Sup",
		Email:                 "supa_c1@test.com",
		Username:              "supa_c1",
		Password:              "hashed",
		Role:                  "SUPERVISOR",
		BranchID:              &branchA,
		PermissionsConfigured: true,
	}
	db.Create(ownAdmin)

	// C1: Non-executive cannot escalate via role_id in Create, Update, or PromoteEmployee
	for _, rID := range []uuid.UUID{ownerRole.ID, superRole.ID, wildRole.ID} {
		idCopy := rID
		if _, err := adminSvc.Create(context.Background(), branchAdminActor, CreateAdminRequest{
			Name:     "Esc",
			Email:    uuid.NewString() + "@test.com",
			Username: "esc_" + uuid.NewString()[:8],
			Password: "StrongPass123!",
			Role:     "SUPERVISOR",
			RoleID:   &idCopy,
			BranchID: &branchA,
		}); err == nil {
			t.Fatalf("expected Create with privileged role_id %s to fail", idCopy)
		}
		if _, err := adminSvc.Update(context.Background(), branchAdminActor, ownAdmin.ID, UpdateAdminRequest{
			RoleID: &idCopy,
		}); err == nil {
			t.Fatalf("expected Update with privileged role_id %s to fail", idCopy)
		}
	}

	empA := &domain.Employee{ID: uuid.New(), Name: "Emp A", NationalID: "2111111111", Phone: "0501111111", BranchID: &branchA}
	empB := &domain.Employee{ID: uuid.New(), Name: "Emp B", NationalID: "2222222222", Phone: "0502222222", BranchID: &branchB, PasswordHash: "orig_hash"}
	db.Create(empA)
	db.Create(empB)

	if _, err := adminSvc.PromoteEmployee(context.Background(), branchAdminActor, PromoteEmployeeRequest{
		EmployeeID: empA.ID,
		Role:       "SUPERVISOR",
		RoleID:     &ownerRole.ID,
		BranchID:   &branchA,
	}); err == nil {
		t.Fatalf("expected PromoteEmployee with OWNER role_id to fail")
	}

	// C1: Non-executive cannot reset permissions_configured to false
	falseVal := false
	if _, err := adminSvc.Update(context.Background(), branchAdminActor, ownAdmin.ID, UpdateAdminRequest{
		PermissionsConfigured: &falseVal,
	}); err == nil {
		t.Fatalf("expected Update clearing permissions_configured to false by non-executive to fail")
	}

	// H1: Branch-scoped admin cannot link req.EmployeeID from another branch and overwrite their password
	if _, err := adminSvc.Update(context.Background(), branchAdminActor, ownAdmin.ID, UpdateAdminRequest{
		EmployeeID: &empB.ID,
		Password:   "TakeoverPass123!",
	}); err == nil {
		t.Fatalf("expected Update with cross-branch employee_id to fail")
	}
	var reloadedEmpB domain.Employee
	db.First(&reloadedEmpB, "id = ?", empB.ID)
	if reloadedEmpB.PasswordHash != "orig_hash" {
		t.Fatalf("cross-branch employee password was mutated!")
	}
}

func TestM2_BranchHandler_BranchScopeEnforcement(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupAuthTestDB(t)
	_, _, _, branchRepo := NewAuthRepository(db)
	branchSvc := NewBranchService(branchRepo)
	h := NewBranchHandler(branchSvc)

	branchA := uuid.New()
	branchB := uuid.New()
	db.Create(&Branch{ID: branchA, Name: "Branch A"})
	db.Create(&Branch{ID: branchB, Name: "Branch B"})

	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("admin_role", "ADMIN")
		c.Set("branch_id", &branchA)
		c.Set("admin", &domain.Admin{ID: uuid.New(), Role: "ADMIN", BranchID: &branchA})
		c.Next()
	})
	r.POST("/branches", h.Create)
	r.PUT("/branches/:id", h.Update)
	r.DELETE("/branches/:id", h.Delete)

	// Non-global cannot Create
	w1 := httptest.NewRecorder()
	req1 := httptest.NewRequest(http.MethodPost, "/branches", bytes.NewBufferString(`{"name":"New Branch"}`))
	req1.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w1, req1)
	if w1.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-global Create branch, got %d", w1.Code)
	}

	// Non-global cannot Update another branch
	w2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPut, "/branches/"+branchB.String(), bytes.NewBufferString(`{"name":"Hacked B"}`))
	req2.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w2, req2)
	if w2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-branch Update branch, got %d", w2.Code)
	}

	// Non-global CAN Update own branch
	w3 := httptest.NewRecorder()
	req3 := httptest.NewRequest(http.MethodPut, "/branches/"+branchA.String(), bytes.NewBufferString(`{"name":"Branch A Updated"}`))
	req3.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w3, req3)
	if w3.Code != http.StatusOK {
		t.Fatalf("expected 200 for own-branch Update, got %d (%s)", w3.Code, w3.Body.String())
	}

	// Non-global cannot Delete branch
	w4 := httptest.NewRecorder()
	req4 := httptest.NewRequest(http.MethodDelete, "/branches/"+branchA.String(), nil)
	r.ServeHTTP(w4, req4)
	if w4.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-global Delete branch, got %d", w4.Code)
	}
}
