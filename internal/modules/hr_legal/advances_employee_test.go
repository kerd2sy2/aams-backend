package hr_legal

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

type stubAdvanceRepo struct {
	HRLegalRepository
	mu    sync.Mutex
	items []Investigation
}

func (r *stubAdvanceRepo) FindEmployeeAdvances(_ context.Context, empID uuid.UUID) ([]Investigation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Investigation, 0, len(r.items))
	for _, it := range r.items {
		if it.EmployeeID == empID {
			out = append(out, it)
		}
	}
	return out, nil
}

func (r *stubAdvanceRepo) GetEmployeeInfo(_ context.Context, _ uuid.UUID) (*EmployeeInfo, error) {
	return &EmployeeInfo{Name: "Test Driver", NationalID: "1000000001"}, nil
}

func (r *stubAdvanceRepo) FindDefaultAdminForBranch(_ context.Context, _ *uuid.UUID) (uuid.UUID, error) {
	return uuid.New(), nil
}

func (r *stubAdvanceRepo) CreateInvestigation(_ context.Context, inv *Investigation) error {
	time.Sleep(15 * time.Millisecond) // Widen race window if unlocked
	r.mu.Lock()
	defer r.mu.Unlock()
	r.items = append(r.items, *inv)
	return nil
}

func TestRequestMyAdvance_PreventsConcurrentLimitBypass(t *testing.T) {
	empID := uuid.New()
	repo := &stubAdvanceRepo{}
	svc := &hrLegalService{repo: repo}

	var wg sync.WaitGroup
	successes := 0
	var countMu sync.Mutex

	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := svc.RequestMyAdvance(context.Background(), empID, CreateMyAdvanceRequest{
				Type:   "advance",
				Amount: 300,
			})
			if err == nil {
				countMu.Lock()
				successes++
				countMu.Unlock()
			}
		}()
	}
	wg.Wait()

	if successes != 1 {
		t.Fatalf("expected exactly 1 concurrent 300 SAR advance to succeed, got %d", successes)
	}
}
