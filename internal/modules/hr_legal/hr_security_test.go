package hr_legal

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"delivery-backend/internal/domain"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func setupHRTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("sqlite open failed: %v", err)
	}
	if err := db.AutoMigrate(
		&domain.Branch{},
		&domain.Employee{},
		&domain.Admin{},
		&Investigation{},
		&EmployeeDocument{},
		&EmployeeBankAccount{},
		&LeaveRequest{},
		&TrafficViolation{},
		&FuelLog{},
	); err != nil {
		t.Fatalf("automigrate failed: %v", err)
	}
	return db
}

func TestHRLegal_AdvanceStateMachineAndConcurrentDisburse(t *testing.T) {
	db := setupHRTestDB(t)
	repo := NewHRLegalRepository(db)
	svc := NewHRLegalService(repo)

	branchA := uuid.New()
	empID := uuid.New()
	adminID := uuid.New()
	db.Create(&domain.Branch{ID: branchA, Name: "Branch A"})
	db.Create(&domain.Employee{ID: empID, Name: "Driver A", NationalID: "2000000001", BranchID: &branchA})

	amt := 200.0
	inv := &Investigation{
		ID:           uuid.New(),
		EmployeeID:   empID,
		SupervisorID: adminID,
		Type:         "advance",
		Amount:       &amt,
		Status:       "pending",
	}
	if err := repo.CreateInvestigation(context.Background(), inv); err != nil {
		t.Fatalf("create inv failed: %v", err)
	}

	if _, err := svc.ApproveInvestigation(context.Background(), inv.ID, adminID, "Admin", "admin", ""); err != nil {
		t.Fatalf("first approve failed: %v", err)
	}

	// Concurrent DisburseAdvance: at most 1 may succeed
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := svc.DisburseAdvance(context.Background(), inv.ID, adminID, "Sup"); err == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if successes != 1 {
		t.Fatalf("expected exactly 1 DisburseAdvance to succeed, got %d", successes)
	}

	// Re-approving a disbursed advance must fail
	if _, err := svc.ApproveInvestigation(context.Background(), inv.ID, adminID, "Admin", "admin", ""); err == nil {
		t.Fatalf("expected re-approving disbursed advance to fail")
	}
}

func TestHRLegal_CrossBranchAndDriverIsolation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupHRTestDB(t)
	repo := NewHRLegalRepository(db)
	svc := NewHRLegalService(repo)
	h := NewHRLegalHandler(svc)

	branchA := uuid.New()
	branchB := uuid.New()
	empA := uuid.New()
	empB := uuid.New()
	db.Create(&domain.Branch{ID: branchA, Name: "Branch A"})
	db.Create(&domain.Branch{ID: branchB, Name: "Branch B"})
	db.Create(&domain.Employee{ID: empA, Name: "Driver A", NationalID: "2000000011", BranchID: &branchA})
	db.Create(&domain.Employee{ID: empB, Name: "Driver B", NationalID: "2000000012", BranchID: &branchB})

	// Seed a bank account and a violation for empB in branchB
	bankB, err := svc.CreateBankAccount(context.Background(), CreateEmployeeBankAccountRequest{
		EmployeeID: empB, BankName: "AlRajhi", IBAN: "SA0000000000000000000001", AccountOwnerName: "Driver B", IsDefault: true,
	})
	if err != nil {
		t.Fatalf("CreateBankAccount failed: %v", err)
	}
	violB, err := svc.CreateViolation(context.Background(), CreateTrafficViolationRequest{
		EmployeeID: &empB, Amount: 300, Reason: "Speeding", BranchID: &branchB,
	})
	if err != nil {
		t.Fatalf("CreateViolation failed: %v", err)
	}

	// 1. Branch A supervisor cannot create/update/delete branchB employee's bank account
	w1 := httptest.NewRecorder()
	c1, _ := gin.CreateTestContext(w1)
	c1.Request = httptest.NewRequest(http.MethodPost, "/bank-accounts", bytes.NewBufferString(fmt.Sprintf(
		`{"employee_id":"%s","bank_name":"Evil","iban":"SA999","account_owner_name":"Evil","is_default":true}`, empB.String(),
	)))
	c1.Request.Header.Set("Content-Type", "application/json")
	c1.Set("admin_role", "SUPERVISOR")
	c1.Set("branch_id", &branchA)
	c1.Set("admin", &domain.Admin{ID: uuid.New(), Role: "SUPERVISOR", BranchID: &branchA})
	h.CreateBankAccount(c1)
	if w1.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on cross-branch CreateBankAccount, got %d", w1.Code)
	}

	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Request = httptest.NewRequest(http.MethodDelete, "/bank-accounts/"+bankB.ID.String(), nil)
	c2.Params = gin.Params{{Key: "id", Value: bankB.ID.String()}}
	c2.Set("admin_role", "ADMIN")
	c2.Set("branch_id", &branchA)
	c2.Set("admin", &domain.Admin{ID: uuid.New(), Role: "ADMIN", BranchID: &branchA})
	h.DeleteBankAccount(c2)
	if w2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on cross-branch DeleteBankAccount, got %d", w2.Code)
	}

	// 2. Branch A supervisor cannot delete branchB violation
	w3 := httptest.NewRecorder()
	c3, _ := gin.CreateTestContext(w3)
	c3.Request = httptest.NewRequest(http.MethodDelete, "/violations/"+violB.ID.String(), nil)
	c3.Params = gin.Params{{Key: "id", Value: violB.ID.String()}}
	c3.Set("admin_role", "SUPERVISOR")
	c3.Set("branch_id", &branchA)
	c3.Set("admin", &domain.Admin{ID: uuid.New(), Role: "SUPERVISOR", BranchID: &branchA})
	h.DeleteViolation(c3)
	if w3.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on cross-branch DeleteViolation, got %d", w3.Code)
	}

	// 3. Driver A submitting leave request with empB's ID gets bound to empA
	w4 := httptest.NewRecorder()
	c4, _ := gin.CreateTestContext(w4)
	c4.Request = httptest.NewRequest(http.MethodPost, "/leave-requests", bytes.NewBufferString(fmt.Sprintf(
		`{"employee_id":"%s","start_date":"2026-12-10","end_date":"2026-12-12","days_count":1}`, empB.String(),
	)))
	c4.Request.Header.Set("Content-Type", "application/json")
	c4.Set("is_employee", true)
	c4.Set("employee_id", empA)
	c4.Set("admin_role", "DRIVER")
	c4.Set("branch_id", &branchA)
	h.CreateLeaveRequest(c4)
	if w4.Code != http.StatusCreated {
		t.Fatalf("expected 201 on driver leave request bound to self, got %d", w4.Code)
	}
	var leaves []LeaveRequest
	db.Find(&leaves)
	if len(leaves) != 1 || leaves[0].EmployeeID != empA || leaves[0].DaysCount != 3 {
		t.Fatalf("expected leave bound to empA with server-computed 3 days, got %+v", leaves)
	}

	// 4. Negative / NaN amounts rejected on Violations & FuelLogs
	if _, err := svc.CreateViolation(context.Background(), CreateTrafficViolationRequest{
		EmployeeID: &empA, Amount: -100, Reason: "Bad", BranchID: &branchA,
	}); err == nil {
		t.Fatalf("expected negative violation amount to fail")
	}
	if _, err := svc.CreateFuelLog(context.Background(), CreateFuelLogRequest{
		EmployeeID: &empA, Amount: math.NaN(), BranchID: &branchA,
	}, &branchA); err == nil {
		t.Fatalf("expected NaN fuel amount to fail")
	}
}
