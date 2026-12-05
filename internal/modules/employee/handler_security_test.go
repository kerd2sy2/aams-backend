package employee

import (
	"bytes"
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	rootDomain "delivery-backend/internal/domain"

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
