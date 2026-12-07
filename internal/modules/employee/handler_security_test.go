package employee

import (
	"bytes"
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	rootDomain "delivery-backend/internal/domain"
	sharedRepo "delivery-backend/internal/repository"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

func setupEmployeeTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("sqlite open failed: %v", err)
	}
	if err := db.AutoMigrate(&rootDomain.Branch{}, &rootDomain.Role{}, &Employee{}); err != nil {
		t.Fatalf("automigrate failed: %v", err)
	}
	return db
}

func TestEmployee_PrivilegeEscalationAndCrossBranchBlocked(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupEmployeeTestDB(t)
	repo := NewEmployeeRepository(db)
	svc := NewEmployeeService(repo)
	h := NewEmployeeHandler(svc, nil)

	branchA := uuid.New()
	branchB := uuid.New()
	db.Create(&rootDomain.Branch{ID: branchA, Name: "Branch A"})
	db.Create(&rootDomain.Branch{ID: branchB, Name: "Branch B"})

	empB, err := svc.Create(context.Background(), CreateEmployeeRequest{
		Name:       "Driver B",
		NationalID: "2000000001",
		BranchID:   &branchB,
	})
	if err != nil {
		t.Fatalf("create empB failed: %v", err)
	}

	// 1. SUPERVISOR in Branch A attempting to create employee with ADMIN job_role or permissions -> 403
	for _, body := range []string{
		`{"name":"Esc","national_id":"2000000002","job_role":"ADMIN"}`,
		`{"name":"Esc","national_id":"2000000003","permissions":["*"]}`,
		`{"name":"Esc","national_id":"2000000004","role_name":"SUPER_ADMIN"}`,
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/employees", bytes.NewBufferString(body))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Set("admin_role", "SUPERVISOR")
		c.Set("branch_id", &branchA)
		c.Set("admin", &rootDomain.Admin{ID: uuid.New(), Role: "SUPERVISOR", BranchID: &branchA})
		h.Create(c)
		if w.Code != http.StatusForbidden {
			t.Fatalf("expected 403 on privilege escalation create (%s), got %d", body, w.Code)
		}
	}

	// 2. SUPERVISOR in Branch A attempting to view or update Branch B employee -> blocked
	wGet := httptest.NewRecorder()
	cGet, _ := gin.CreateTestContext(wGet)
	cGet.Request = httptest.NewRequest(http.MethodGet, "/employees/"+empB.ID.String(), nil)
	cGet.Params = gin.Params{{Key: "id", Value: empB.ID.String()}}
	cGet.Set("admin_role", "SUPERVISOR")
	cGet.Set("branch_id", &branchA)
	cGet.Set("admin", &rootDomain.Admin{ID: uuid.New(), Role: "SUPERVISOR", BranchID: &branchA})
	h.GetByID(cGet)
	if wGet.Code == http.StatusOK {
		t.Fatalf("expected cross-branch GetByID to be blocked for SUPERVISOR, got 200")
	}

	wUpd := httptest.NewRecorder()
	cUpd, _ := gin.CreateTestContext(wUpd)
	cUpd.Request = httptest.NewRequest(http.MethodPut, "/employees/"+empB.ID.String(), bytes.NewBufferString(`{"phone":"0500000009"}`))
	cUpd.Request.Header.Set("Content-Type", "application/json")
	cUpd.Params = gin.Params{{Key: "id", Value: empB.ID.String()}}
	cUpd.Set("admin_role", "SUPERVISOR")
	cUpd.Set("branch_id", &branchA)
	cUpd.Set("admin", &rootDomain.Admin{ID: uuid.New(), Role: "SUPERVISOR", BranchID: &branchA})
	h.Update(cUpd)
	if wUpd.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on cross-branch Update for SUPERVISOR, got %d", wUpd.Code)
	}
}

func TestEmployee_ChangePasswordAndValidation(t *testing.T) {
	db := setupEmployeeTestDB(t)
	repo := NewEmployeeRepository(db)
	svc := NewEmployeeService(repo)

	branchA := uuid.New()
	emp, err := svc.Create(context.Background(), CreateEmployeeRequest{
		Name:       "Driver A",
		NationalID: "2000000010",
		BranchID:   &branchA,
	})
	if err != nil {
		t.Fatalf("create emp failed: %v", err)
	}

	// First-login MustChangePassword == true allows empty old_password
	if err := svc.ChangePassword(context.Background(), emp.ID, "", "4321"); err != nil {
		t.Fatalf("expected first-login ChangePassword without old_password to succeed: %v", err)
	}

	// Subsequent change MUST reject empty old_password
	if err := svc.ChangePassword(context.Background(), emp.ID, "", "9876"); err == nil {
		t.Fatalf("expected ChangePassword with empty old_password after setup to fail")
	}

	// Wrong old_password must fail
	if err := svc.ChangePassword(context.Background(), emp.ID, "0000", "9876"); err == nil {
		t.Fatalf("expected ChangePassword with wrong old_password to fail")
	}

	// Valid old_password succeeds
	if err := svc.ChangePassword(context.Background(), emp.ID, "4321", "9876"); err != nil {
		t.Fatalf("expected ChangePassword with valid old_password to succeed: %v", err)
	}
	updated, _ := svc.FindByID(context.Background(), emp.ID)
	if err := bcrypt.CompareHashAndPassword([]byte(updated.PasswordHash), []byte("9876")); err != nil {
		t.Fatalf("password hash not updated properly")
	}

	// Invalid coordinates and unsafe profile URLs rejected
	if err := svc.UpdateLocation(context.Background(), emp.ID, UpdateLocationRequest{Latitude: math.NaN(), Longitude: 40}); err == nil {
		t.Fatalf("expected NaN latitude to fail")
	}
	badImg := "javascript:alert(1)"
	if _, err := svc.UpdateMyProfile(context.Background(), emp.ID, UpdateMyProfileRequest{PersonalImage: &badImg}); err == nil {
		t.Fatalf("expected javascript: image URL to fail")
	}
}

func TestC2_ResetPassword_BlocksPrivilegedAndLinkedAdminTakeover(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupEmployeeTestDB(t)
	if err := db.AutoMigrate(&rootDomain.Admin{}); err != nil {
		t.Fatalf("automigrate admin failed: %v", err)
	}

	repo := NewEmployeeRepository(db)
	adminRepo := sharedRepo.NewAdminRepository(db)
	svc := NewEmployeeService(repo, adminRepo)
	h := NewEmployeeHandler(svc, nil)

	branchA := uuid.New()
	db.Create(&rootDomain.Branch{ID: branchA, Name: "Branch A"})

	// 1. Same-branch employee linked to an OWNER admin account
	linkedEmp, err := svc.Create(context.Background(), CreateEmployeeRequest{
		Name:       "Linked Exec",
		NationalID: "2000000091",
		JobRole:    "DRIVER",
		BranchID:   &branchA,
	})
	if err != nil {
		t.Fatalf("create linkedEmp failed: %v", err)
	}
	origAdminHash, _ := bcrypt.GenerateFromPassword([]byte("OwnerSecret123!"), bcrypt.DefaultCost)
	linkedAdmin := &rootDomain.Admin{
		ID:         uuid.New(),
		Name:       "Owner User",
		Email:      "owner@test.com",
		Username:   "owner1",
		Password:   string(origAdminHash),
		Role:       "OWNER",
		EmployeeID: &linkedEmp.ID,
		BranchID:   &branchA,
	}
	db.Create(linkedAdmin)

	// 2. Same-branch employee with ADMIN JobRole (not linked to admin table)
	adminJobEmp, err := svc.Create(context.Background(), CreateEmployeeRequest{
		Name:       "Branch Admin Emp",
		NationalID: "2000000092",
		JobRole:    "ADMIN",
		BranchID:   &branchA,
	})
	if err != nil {
		t.Fatalf("create adminJobEmp failed: %v", err)
	}

	// 3. Regular DRIVER in same branch (allowed for SUPERVISOR)
	driverEmp, err := svc.Create(context.Background(), CreateEmployeeRequest{
		Name:       "Normal Driver",
		NationalID: "2000000093",
		JobRole:    "DRIVER",
		BranchID:   &branchA,
	})
	if err != nil {
		t.Fatalf("create driverEmp failed: %v", err)
	}

	callReset := func(callerRole string, targetID uuid.UUID) int {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/employees/"+targetID.String()+"/reset-password", bytes.NewBufferString(`{"password":"NewPassword123!"}`))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Params = gin.Params{{Key: "id", Value: targetID.String()}}
		c.Set("admin_role", callerRole)
		c.Set("branch_id", &branchA)
		c.Set("admin", &rootDomain.Admin{ID: uuid.New(), Role: callerRole, BranchID: &branchA})
		h.ResetPassword(c)
		return w.Code
	}

	if code := callReset("SUPERVISOR", linkedEmp.ID); code != http.StatusForbidden {
		t.Fatalf("expected 403 when SUPERVISOR resets employee linked to OWNER, got %d", code)
	}
	var reloadedAdmin rootDomain.Admin
	db.First(&reloadedAdmin, "id = ?", linkedAdmin.ID)
	if reloadedAdmin.Password != string(origAdminHash) {
		t.Fatalf("linked OWNER admin password was overwritten!")
	}

	if code := callReset("SUPERVISOR", adminJobEmp.ID); code != http.StatusForbidden {
		t.Fatalf("expected 403 when SUPERVISOR resets employee with ADMIN JobRole, got %d", code)
	}

	if code := callReset("SUPERVISOR", driverEmp.ID); code != http.StatusOK {
		t.Fatalf("expected 200 when SUPERVISOR resets normal DRIVER in same branch, got %d", code)
	}

	// NV1: extractRealClientIP must not trust raw spoofed CF-Connecting-IP / X-Forwarded-For
	r := gin.New()
	_ = r.SetTrustedProxies(nil)
	var gotIP string
	r.GET("/ip", func(c *gin.Context) {
		gotIP = extractRealClientIP(c)
		c.Status(http.StatusOK)
	})
	req := httptest.NewRequest(http.MethodGet, "/ip", nil)
	req.RemoteAddr = "203.0.113.10:54321"
	req.Header.Set("CF-Connecting-IP", "1.2.3.4")
	req.Header.Set("X-Forwarded-For", "5.6.7.8")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if gotIP != "203.0.113.10" {
		t.Fatalf("expected trusted ClientIP 203.0.113.10, got %q", gotIP)
	}
}
