package grocery

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"

	"delivery-backend/internal/domain"
)

func setupTestService(t *testing.T) GroceryService {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&domain.GroceryTransaction{}); err != nil {
		t.Fatalf("failed to migrate: %v", err)
	}
	return NewGroceryService(NewGroceryRepository(db), nil)
}

func TestGroceryLedgerPurchasePaymentAndBalance(t *testing.T) {
	svc := setupTestService(t)
	ctx := context.Background()
	branchA := uuid.New()
	branchB := uuid.New()
	callerID := uuid.New()
	caller := CallerInfo{ID: &callerID, Name: "إبراهيم", Role: "SUPERVISOR"}

	// 1. Purchase 250 with optional empty description
	p1, err := svc.Create(ctx, &branchA, CreateGroceryTransactionRequest{
		Type:   "PURCHASE",
		Amount: 250,
	}, caller)
	if err != nil {
		t.Fatalf("purchase failed: %v", err)
	}
	if p1.Description != "" || p1.CreatedByName != "إبراهيم" {
		t.Fatalf("unexpected purchase fields: %+v", p1)
	}

	// 2. Payment 100 cash
	_, err = svc.Create(ctx, &branchA, CreateGroceryTransactionRequest{
		Type:          "PAYMENT",
		Amount:        100,
		PaymentMethod: "cash",
		Description:   "دفعة أولى",
	}, caller)
	if err != nil {
		t.Fatalf("payment failed: %v", err)
	}

	// 3. Verify summary: 250 - 100 = 150 owed
	res, err := svc.List(ctx, &branchA, callerID, "", 50)
	if err != nil {
		t.Fatalf("list failed: %v", err)
	}
	if res.Summary.TotalPurchases != 250 || res.Summary.TotalPayments != 100 || res.Summary.BalanceOwed != 150 {
		t.Fatalf("unexpected summary: %+v", res.Summary)
	}
	if len(res.Transactions) != 2 {
		t.Fatalf("expected 2 transactions, got %d", len(res.Transactions))
	}

	// 4. Branch isolation: branchB cannot delete branchA's record
	if err := svc.Delete(ctx, p1.ID, &branchB, callerID); err == nil {
		t.Fatalf("expected branch isolation error, got nil")
	}

	// 5. Reject invalid amounts (negative, zero, NaN)
	for _, bad := range []float64{0, -50, math.NaN(), math.Inf(1)} {
		if _, err := svc.Create(ctx, &branchA, CreateGroceryTransactionRequest{Type: "PURCHASE", Amount: bad}, caller); err == nil {
			t.Fatalf("expected error for invalid amount %v", bad)
		}
	}

	// 6. Delete from own branch succeeds and updates balance
	if err := svc.Delete(ctx, p1.ID, &branchA, callerID); err != nil {
		t.Fatalf("delete failed: %v", err)
	}
	resAfter, _ := svc.List(ctx, &branchA, callerID, "", 50)
	if resAfter.Summary.TotalPurchases != 0 || resAfter.Summary.BalanceOwed != -100 {
		t.Fatalf("unexpected summary after delete: %+v", resAfter.Summary)
	}
}

func TestGroceryPerUserIsolationSameBranch(t *testing.T) {
	svc := setupTestService(t)
	ctx := context.Background()
	sharedBranch := uuid.New()

	userAID := uuid.New()
	userBID := uuid.New()
	userA := CallerInfo{ID: &userAID, Name: "إبراهيم", Role: "SUPERVISOR"}
	userB := CallerInfo{ID: &userBID, Name: "مندوب آخر", Role: "DRIVER"}

	// User A creates a purchase (300) and payment (120) in sharedBranch
	pA, err := svc.Create(ctx, &sharedBranch, CreateGroceryTransactionRequest{
		Type:        "PURCHASE",
		Amount:      300,
		Description: "سحب بضاعة أ",
	}, userA)
	if err != nil {
		t.Fatalf("userA purchase failed: %v", err)
	}
	if _, err := svc.Create(ctx, &sharedBranch, CreateGroceryTransactionRequest{
		Type:          "PAYMENT",
		Amount:        120,
		PaymentMethod: "cash",
		Description:   "دفعة أ",
	}, userA); err != nil {
		t.Fatalf("userA payment failed: %v", err)
	}

	// User A sees their own 2 transactions and balance 180
	listA, err := svc.List(ctx, &sharedBranch, userAID, "", 50)
	if err != nil {
		t.Fatalf("userA list failed: %v", err)
	}
	if len(listA.Transactions) != 2 || listA.Summary.TotalPurchases != 300 || listA.Summary.TotalPayments != 120 || listA.Summary.BalanceOwed != 180 {
		t.Fatalf("unexpected userA list/summary: count=%d summary=%+v", len(listA.Transactions), listA.Summary)
	}

	// User B in the SAME branch must see 0 transactions and 0 balance
	listB, err := svc.List(ctx, &sharedBranch, userBID, "", 50)
	if err != nil {
		t.Fatalf("userB list failed: %v", err)
	}
	if len(listB.Transactions) != 0 || listB.Summary.TotalPurchases != 0 || listB.Summary.TotalPayments != 0 || listB.Summary.BalanceOwed != 0 || listB.Summary.TransactionCount != 0 {
		t.Fatalf("expected complete isolation for userB, got count=%d summary=%+v", len(listB.Transactions), listB.Summary)
	}

	// User B cannot update User A's transaction
	newAmt := 999.0
	if _, err := svc.Update(ctx, pA.ID, &sharedBranch, userBID, UpdateGroceryTransactionRequest{Amount: &newAmt}); err == nil {
		t.Fatalf("expected error when userB tries to update userA's transaction")
	}

	// User B cannot delete User A's transaction
	if err := svc.Delete(ctx, pA.ID, &sharedBranch, userBID); err == nil {
		t.Fatalf("expected error when userB tries to delete userA's transaction")
	}

	// User A cannot switch PURCHASE to PAYMENT on update
	payType := "PAYMENT"
	if _, err := svc.Update(ctx, pA.ID, &sharedBranch, userAID, UpdateGroceryTransactionRequest{Type: &payType}); err == nil {
		t.Fatalf("expected error when switching PURCHASE to PAYMENT")
	}

	// User A can update their own purchase amount while keeping PURCHASE type
	updatedAmt := 350.0
	sameType := "PURCHASE"
	updated, err := svc.Update(ctx, pA.ID, &sharedBranch, userAID, UpdateGroceryTransactionRequest{
		Type:   &sameType,
		Amount: &updatedAmt,
	})
	if err != nil {
		t.Fatalf("userA valid update failed: %v", err)
	}
	if updated.Amount != 350 || updated.Type != "PURCHASE" {
		t.Fatalf("unexpected updated transaction: %+v", updated)
	}

	// User B creates their own purchase; balances remain strictly isolated
	if _, err := svc.Create(ctx, &sharedBranch, CreateGroceryTransactionRequest{
		Type:   "PURCHASE",
		Amount: 50,
	}, userB); err != nil {
		t.Fatalf("userB purchase failed: %v", err)
	}
	listBAfter, _ := svc.List(ctx, &sharedBranch, userBID, "", 50)
	if len(listBAfter.Transactions) != 1 || listBAfter.Summary.TotalPurchases != 50 || listBAfter.Summary.BalanceOwed != 50 {
		t.Fatalf("unexpected userB summary after own create: %+v", listBAfter.Summary)
	}
	listAAfter, _ := svc.List(ctx, &sharedBranch, userAID, "", 50)
	if len(listAAfter.Transactions) != 2 || listAAfter.Summary.TotalPurchases != 350 || listAAfter.Summary.BalanceOwed != 230 {
		t.Fatalf("unexpected userA summary after userB create: %+v", listAAfter.Summary)
	}

	// Nil caller ID must be rejected everywhere
	if _, err := svc.List(ctx, &sharedBranch, uuid.Nil, "", 50); err == nil {
		t.Fatalf("expected error for nil ownerID on List")
	}
	if _, err := svc.Create(ctx, &sharedBranch, CreateGroceryTransactionRequest{Type: "PURCHASE", Amount: 10}, CallerInfo{}); err == nil {
		t.Fatalf("expected error for nil callerID on Create")
	}
}

func TestExtractCallerInfoAndMissingCaller403(t *testing.T) {
	gin.SetMode(gin.TestMode)

	empID := uuid.New()
	adminID := uuid.New()
	linkedEmpID := uuid.New()

	// 1. Employee context resolves employee.ID
	w1 := httptest.NewRecorder()
	c1, _ := gin.CreateTestContext(w1)
	c1.Set("employee", &domain.Employee{ID: empID, Name: "إبراهيم", JobRole: "SUPERVISOR"})
	info1 := extractCallerInfo(c1)
	if info1.ID == nil || *info1.ID != empID {
		t.Fatalf("expected employee ID %v, got %+v", empID, info1)
	}

	// 2. Admin with linked EmployeeID resolves admin.EmployeeID
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Set("admin", &domain.Admin{ID: adminID, EmployeeID: &linkedEmpID, Name: "إبراهيم", Role: "SUPERVISOR"})
	info2 := extractCallerInfo(c2)
	if info2.ID == nil || *info2.ID != linkedEmpID {
		t.Fatalf("expected linked employee ID %v, got %+v", linkedEmpID, info2)
	}

	// 3. Admin without EmployeeID falls back to admin.ID
	w3 := httptest.NewRecorder()
	c3, _ := gin.CreateTestContext(w3)
	c3.Set("admin", &domain.Admin{ID: adminID, Name: "مدير", Role: "ADMIN"})
	info3 := extractCallerInfo(c3)
	if info3.ID == nil || *info3.ID != adminID {
		t.Fatalf("expected admin ID %v, got %+v", adminID, info3)
	}

	// 4. Missing caller ID returns 403 Forbidden
	w4 := httptest.NewRecorder()
	c4, _ := gin.CreateTestContext(w4)
	_, _, ok := resolveCallerInfo(c4)
	if ok || w4.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden when no caller ID, got ok=%v status=%d", ok, w4.Code)
	}
}
