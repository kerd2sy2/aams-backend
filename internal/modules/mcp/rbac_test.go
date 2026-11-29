package mcp

import (
	"testing"

	"delivery-backend/internal/domain"
)

func TestHasAnyPermission_StrictRBAC(t *testing.T) {
	// Supervisor who ONLY has custody.view (cannot add/spend custody)
	supCustodyViewOnly := &domain.Admin{
		Name:                  "مشرف عرض فقط",
		Role:                  "SUPERVISOR",
		PermissionsConfigured: true,
		Permissions:           `["employees.view","custody.view"]`,
	}

	if !HasAnyPermission(supCustodyViewOnly, "custody.view") {
		t.Fatal("expected supervisor with custody.view to be allowed custody.view")
	}
	if HasAnyPermission(supCustodyViewOnly, "custody.create", "custody.add", "custody.manage") {
		t.Fatal("SECURITY FAILURE: supervisor with custody.view MUST NOT be allowed custody write/manage")
	}
	if HasAnyPermission(supCustodyViewOnly, "vehicles.view") {
		t.Fatal("expected supervisor without vehicles.view to be denied vehicles.view")
	}

	// Supervisor with view-only work/vehicles MUST NOT be allowed to start shifts or edit odometers
	supReadOnlyOps := &domain.Admin{
		Name:                  "مشرف متابعة فقط",
		Role:                  "SUPERVISOR",
		PermissionsConfigured: true,
		Permissions:           `["work.view","vehicles.view"]`,
	}
	if HasAnyPermission(supReadOnlyOps, "work.start") {
		t.Fatal("SECURITY FAILURE: work.view MUST NOT grant work.start")
	}
	if HasAnyPermission(supReadOnlyOps, "vehicles.edit", "vehicles.manage", "maintenance.manage") {
		t.Fatal("SECURITY FAILURE: vehicles.view MUST NOT grant vehicles.edit")
	}
	if HasAnyPermission(supCustodyViewOnly, "employees.edit", "documents.manage") {
		t.Fatal("SECURITY FAILURE: employees.view MUST NOT grant employees.edit")
	}
	if HasAnyPermission(supReadOnlyOps, "work.end", "work.edit", "work.manual_entry") {
		t.Fatal("SECURITY FAILURE: work.view MUST NOT grant manual work entry")
	}
	if HasAnyPermission(supCustodyViewOnly, "investigations.create", "investigations.approve") {
		t.Fatal("SECURITY FAILURE: view-only supervisor MUST NOT be allowed to create advances")
	}

	// Executive roles always have full access
	owner := &domain.Admin{
		Name:                  "المالك",
		Role:                  "OWNER",
		PermissionsConfigured: true,
		Permissions:           `[]`,
	}
	if !HasAnyPermission(owner, "custody.view", "custody.manage") {
		t.Fatal("expected OWNER to have full access")
	}
}

func TestMaskNationalID(t *testing.T) {
	got := MaskNationalID("2481234567")
	if got != "248****567" {
		t.Fatalf("unexpected masked id: got %q, want %q", got, "248****567")
	}
}
