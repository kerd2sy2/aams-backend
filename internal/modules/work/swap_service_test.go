package work

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
)

type fakeWorkRepo struct {
	WorkRepository
	session *WorkSession
}

func (f *fakeWorkRepo) FindActiveSessionByEmployeeID(_ context.Context, _ uuid.UUID) (*WorkSession, error) {
	return f.session, nil
}

func (f *fakeWorkRepo) FindActiveSessionByEmployeeIDForUpdate(_ context.Context, _ uuid.UUID) (*WorkSession, error) {
	return f.session, nil
}

func (f *fakeWorkRepo) FindByIDForUpdate(_ context.Context, _ uuid.UUID) (*WorkSession, error) {
	return f.session, nil
}

func (f *fakeWorkRepo) Update(_ context.Context, s *WorkSession) error {
	f.session = s
	return nil
}

func (f *fakeWorkRepo) ExecInTx(_ context.Context, fn func(txRepo WorkRepository) error) error {
	return fn(f)
}

type fakeVehicleProv struct {
	ExternalVehicleProvider
	updatedKM map[string]float64
	syncedKM  map[string]float64
}

func (f *fakeVehicleProv) GetVehicleInfo(_ context.Context, _ string) (*VehicleData, error) {
	return &VehicleData{Brand: "Honda"}, nil
}

func (f *fakeVehicleProv) UpdateVehicleKM(_ context.Context, plate string, km float64) error {
	f.updatedKM[plate] = km
	return nil
}

func (f *fakeVehicleProv) EnsureVehicleExists(_ context.Context, plate, vt string, _ *uuid.UUID, km float64) (*VehicleData, error) {
	return &VehicleData{PlateNumber: plate, VehicleType: vt, CurrentKM: km}, nil
}

func (f *fakeVehicleProv) SyncVehicleKMOnStart(_ context.Context, plate string, km float64) error {
	f.syncedKM[plate] = km
	return nil
}

type fakeEmpProv struct {
	ExternalEmployeeProvider
	emp *EmployeeData
}

func (f *fakeEmpProv) GetEmployee(_ context.Context, _ uuid.UUID) (*EmployeeData, error) {
	return f.emp, nil
}

func (f *fakeEmpProv) UpdateEmployeeOnStartWork(_ context.Context, _ uuid.UUID, _, _, _ string) error {
	return nil
}

func (f *fakeEmpProv) UpdateEmployeeOnEndWork(_ context.Context, _ uuid.UUID, _ float64, _ int) error {
	return nil
}

func (f *fakeEmpProv) SendShiftEndedNotificationToSupervisor(_ context.Context, _ uuid.UUID, _ *WorkSession) error {
	return nil
}

func TestSwapVehicle_PreservesStartTimeUpdatesBothBikesAndSumsDistanceOnEnd(t *testing.T) {
	empID := uuid.New()
	branchID := uuid.New()
	originalStart := time.Now().Add(-3 * time.Hour).Truncate(time.Second)

	repo := &fakeWorkRepo{
		session: &WorkSession{
			ID:               uuid.New(),
			EmployeeID:       &empID,
			StartTime:        originalStart,
			StartKM:          10000,
			MotorcycleNumber: "أ ب ج 1234",
			VehicleType:      "motorcycle",
			Status:           "ACTIVE",
		},
	}
	vehProv := &fakeVehicleProv{
		updatedKM: map[string]float64{},
		syncedKM:  map[string]float64{},
	}
	empProv := &fakeEmpProv{
		emp: &EmployeeData{ID: empID, BranchID: &branchID},
	}

	svc := NewWorkService(repo, empProv, vehProv, nil)

	swapped, err := svc.SwapVehicle(context.Background(), SwapVehicleRequest{
		EmployeeID:          empID.String(),
		OldEndKM:            10050,
		NewMotorcycleNumber: "س ص ع 5678",
		NewVehicleType:      "motorcycle",
		NewStartKM:          25000,
	}, "المندوب", "EMPLOYEE", nil, false)
	if err != nil {
		t.Fatalf("SwapVehicle failed: %v", err)
	}

	if !swapped.StartTime.Equal(originalStart) {
		t.Fatalf("expected StartTime %v preserved, got %v", originalStart, swapped.StartTime)
	}
	if swapped.MotorcycleNumber != "س ص ع 5678" {
		t.Fatalf("expected new plate, got %s", swapped.MotorcycleNumber)
	}
	if swapped.PriorDistance != 50 {
		t.Fatalf("expected PriorDistance 50, got %v", swapped.PriorDistance)
	}
	if vehProv.updatedKM["أ ب ج 1234"] != 10050 {
		t.Fatalf("expected old bike KM 10050, got %v", vehProv.updatedKM["أ ب ج 1234"])
	}
	if vehProv.syncedKM["س ص ع 5678"] != 25000 {
		t.Fatalf("expected new bike synced KM 25000, got %v", vehProv.syncedKM["س ص ع 5678"])
	}

	var history []VehicleSwapEntry
	if err := json.Unmarshal([]byte(swapped.VehicleSwapsJSON), &history); err != nil || len(history) != 1 {
		t.Fatalf("expected 1 swap history item, got %d (err=%v)", len(history), err)
	}

	ended, err := svc.EndWork(context.Background(), EndWorkRequest{
		EmployeeID:  empID.String(),
		EndKM:       25090,
		OrdersCount: 18,
	}, nil, "", false)
	if err != nil {
		t.Fatalf("EndWork failed: %v", err)
	}
	if ended.Distance != 140 {
		t.Fatalf("expected total Distance 140 (50 + 90), got %v", ended.Distance)
	}
}
