package custody

import (
	"context"
	"math"
	"testing"

	"github.com/google/uuid"
)

type stubCustodyRepo struct {
	CustodyRepository
	dayByID     map[uuid.UUID]*CustodyDay
	expenseByID map[uuid.UUID]*CustodyExpense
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
