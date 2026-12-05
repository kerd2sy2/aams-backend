package custody

import (
	"context"
	"math"
	"sync"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type stubCustodyRepo struct {
	CustodyRepository
	dayByID     map[uuid.UUID]*CustodyDay
	expenseByID map[uuid.UUID]*CustodyExpense
}

func (r *stubCustodyRepo) WithTransaction(_ context.Context, fn func(txRepo CustodyRepository) error) error {
	return fn(r)
}

func (r *stubCustodyRepo) LockBranchDays(_ context.Context, _ *uuid.UUID) error {
	return nil
}

func (r *stubCustodyRepo) FindDayByID(_ context.Context, id uuid.UUID) (*CustodyDay, error) {
	if d, ok := r.dayByID[id]; ok {
		return d, nil
	}
	return nil, context.Canceled
}

func (r *stubCustodyRepo) FindExpenseByID(_ context.Context, id uuid.UUID) (*CustodyExpense, error) {
	if e, ok := r.expenseByID[id]; ok {
		return e, nil
	}
	return nil, context.Canceled
}

func setupCustodyTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open sqlite memory db: %v", err)
	}
	if err := db.AutoMigrate(&CustodyDay{}, &CustodyExpense{}, &CustodyLog{}); err != nil {
		t.Fatalf("failed to automigrate custody models: %v", err)
	}
	return db
}

func TestCustody_RejectsInvalidAmountsAndCrossBranchIDOR(t *testing.T) {
	branch1 := uuid.New()
	branch2 := uuid.New()
	dayID := uuid.New()
	expID := uuid.New()

	repo := &stubCustodyRepo{
		dayByID: map[uuid.UUID]*CustodyDay{
			dayID: {ID: dayID, BranchID: &branch2, Date: "2026-11-28"},
		},
		expenseByID: map[uuid.UUID]*CustodyExpense{
			expID: {ID: expID, CustodyDayID: dayID, Amount: 50},
		},
	}
	svc := NewCustodyService(repo)

	// Negative / Zero / NaN / Overflow amounts must be rejected
	for _, bad := range []float64{-100, 0, math.NaN(), math.Inf(1), 5_000_000} {
		if _, err := svc.AddExpense(context.Background(), dayID, &branch2, CreateCustodyExpenseRequest{
			Category: "fuel",
			Amount:   bad,
		}, nil, "", ""); err == nil {
			t.Fatalf("expected AddExpense to reject invalid amount %v", bad)
		}
		if _, err := svc.AddAmount(context.Background(), AddCustodyAmountRequest{
			CustodyDayID: dayID,
			BranchID:     &branch2,
			AddedAmount:  bad,
		}, nil, "", ""); err == nil {
			t.Fatalf("expected AddAmount to reject invalid amount %v", bad)
		}
	}

	// Branch 1 caller must NOT be able to mutate Branch 2 custody day/expense
	if _, err := svc.AddExpense(context.Background(), dayID, &branch1, CreateCustodyExpenseRequest{
		Category: "fuel",
		Amount:   25,
	}, nil, "", ""); err == nil {
		t.Fatalf("expected cross-branch AddExpense to be rejected")
	}
	if _, err := svc.AddAmount(context.Background(), AddCustodyAmountRequest{
		CustodyDayID: dayID,
		BranchID:     &branch1,
		AddedAmount:  100,
	}, nil, "", ""); err == nil {
		t.Fatalf("expected cross-branch AddAmount to be rejected")
	}
	if _, err := svc.DeleteExpense(context.Background(), expID, &branch1, nil, "", ""); err == nil {
		t.Fatalf("expected cross-branch DeleteExpense to be rejected")
	}
}

func TestCustody_ValidationAndNullBranchIsolation(t *testing.T) {
	db := setupCustodyTestDB(t)
	repo := NewCustodyRepository(db)
	svc := NewCustodyService(repo)

	branchA := uuid.New()
	day, err := svc.Create(context.Background(), CreateCustodyDayRequest{
		Date:        "2026-11-28",
		AddedAmount: 500,
		BranchID:    &branchA,
	}, nil, "Admin", "admin")
	if err != nil {
		t.Fatalf("create day failed: %v", err)
	}

	// Insert a NULL-branch log (must NOT be leaked to branchA)
	if err := repo.CreateLog(context.Background(), &CustodyLog{
		BranchID:     nil,
		CustodyDayID: day.ID,
		Date:         "2026-11-28",
		ActionType:   "ADD_CUSTODY",
		Amount:       100,
	}); err != nil {
		t.Fatalf("create null log failed: %v", err)
	}

	logs, total, err := svc.GetLogs(context.Background(), CustodyLogFilter{BranchID: branchA.String()})
	if err != nil {
		t.Fatalf("GetLogs failed: %v", err)
	}
	if total != 1 || len(logs) != 1 || logs[0].BranchID == nil || *logs[0].BranchID != branchA {
		t.Fatalf("expected strictly 1 branchA log (no NULL leak), got total=%d", total)
	}

	// Invalid dates & unsafe image URLs must be rejected
	cases := []struct {
		name string
		fn   func() error
	}{
		{
			name: "invalid date on Create",
			fn: func() error {
				_, e := svc.Create(context.Background(), CreateCustodyDayRequest{Date: "9999-99-99", BranchID: &branchA}, nil, "", "")
				return e
			},
		},
		{
			name: "nil branch on SetLedgerImage",
			fn: func() error {
				_, e := svc.SetLedgerImage(context.Background(), nil, SetLedgerImageRequest{Date: "2026-11-28", ImageURL: "/uploads/a.png"}, nil, "", "")
				return e
			},
		},
		{
			name: "javascript image URL",
			fn: func() error {
				_, e := svc.AddExpense(context.Background(), day.ID, &branchA, CreateCustodyExpenseRequest{
					Category: "fuel", Amount: 10, ImageURL: "javascript:alert(1)",
				}, nil, "", "")
				return e
			},
		},
	}
	for _, tc := range cases {
		if err := tc.fn(); err == nil {
			t.Fatalf("%s: expected error, got nil", tc.name)
		}
	}

	// Concurrent DeleteLog on the single ADD_CUSTODY log must only subtract once
	var wg sync.WaitGroup
	successes := 0
	var mu sync.Mutex
	logID := logs[0].ID
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := svc.DeleteLog(context.Background(), logID, &branchA, nil, "", ""); err == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if successes != 1 {
		t.Fatalf("expected exactly 1 DeleteLog to succeed, got %d", successes)
	}
}
