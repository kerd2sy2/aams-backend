package target

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestBuildMonthlyTargetReport_MultiDriverAndSmartPairing(t *testing.T) {
	loc := time.FixedZone("Asia/Riyadh", 3*3600)
	day1 := time.Date(2026, 12, 1, 10, 0, 0, 0, loc)
	day2 := time.Date(2026, 12, 2, 10, 0, 0, 0, loc)

	idA := uuid.New()
	idB := uuid.New()
	idC := uuid.New()

	identifiers := []Identifier{
		{ID: idA, Name: "يوزر فهد", Code: "K-100", AppName: "KEETA", Branch: "الرياض", IsActive: true},
		{ID: idB, Name: "يوزر خالد", Code: "K-200", AppName: "KEETA", Branch: "الرياض", IsActive: true},
		{ID: idC, Name: "يوزر سعد", Code: "K-300", AppName: "NINJA", Branch: "الرياض", IsActive: true},
	}

	sessions := []monthlySessionRow{
		// K-100: 2 drivers worked on it -> 180 + 100 = 280 orders (remaining 180 over 10 days = 18/day -> NEEDS_DOUBLE)
		{EmployeeID: "emp-1", EmployeeName: "محمد", ApplicationID: "K-100", OrdersCount: 180, StartTime: day1},
		{EmployeeID: "emp-2", EmployeeName: "علي", ApplicationID: "K-100", OrdersCount: 100, StartTime: day2},
		// K-200: 1 driver achieved 470 orders -> ACHIEVED (becomes Tier 1 donor!)
		{EmployeeID: "emp-3", EmployeeName: "أحمد البطل", ApplicationID: "K-200", OrdersCount: 240, StartTime: day1},
		{EmployeeID: "emp-3", EmployeeName: "أحمد البطل", ApplicationID: "K-200", OrdersCount: 230, StartTime: day2},
		// K-300: 1 driver only 50 orders -> remaining 410 over 10 days = 41/day -> AT_RISK
		{EmployeeID: "emp-4", EmployeeName: "حسن", ApplicationID: "K-300", OrdersCount: 50, StartTime: day1},
	}

	activeDrivers := []activeDriverRow{
		{ID: "emp-1", Name: "محمد", ApplicationID: "K-100"},
		{ID: "emp-2", Name: "علي", ApplicationID: "K-100"},
		{ID: "emp-3", Name: "أحمد البطل", ApplicationID: "K-200"},
		{ID: "emp-4", Name: "حسن", ApplicationID: "K-300"},
		{ID: "emp-5", Name: "يوسف المتاح", ApplicationID: ""},
	}

	// Elapsed 21 days, remaining 10 days in 31-day month
	report := buildMonthlyTargetReport("2026-12", 460, 16, 34, 31, 21, 10, identifiers, sessions, activeDrivers)

	if report.Summary.TotalIdentifiers != 3 {
		t.Fatalf("expected 3 identifiers, got %d", report.Summary.TotalIdentifiers)
	}
	if report.Summary.NeedsDoubleCount != 1 || report.Summary.AchievedCount != 1 || report.Summary.AtRiskCount != 1 {
		t.Fatalf("unexpected status counts: %+v", report.Summary)
	}
	if report.Summary.MultiDriverCount != 1 {
		t.Fatalf("expected 1 multi-driver identifier, got %d", report.Summary.MultiDriverCount)
	}

	// Sorted descending by total orders: K-200 (ACHIEVED) first, K-100 (NEEDS_DOUBLE) second
	if report.Identifiers[0].Code != "K-200" || report.Identifiers[0].Status != "ACHIEVED" {
		t.Fatalf("expected K-200 ACHIEVED first, got %s (%s)", report.Identifiers[0].Code, report.Identifiers[0].Status)
	}
	second := report.Identifiers[1]
	if second.Code != "K-100" || second.Status != "NEEDS_DOUBLE" {
		t.Fatalf("expected K-100 NEEDS_DOUBLE second, got %s (%s)", second.Code, second.Status)
	}
	if second.TotalOrders != 280 || second.DriversCount != 2 || !second.HasMultipleDrivers {
		t.Fatalf("expected 280 orders across 2 drivers, got %d orders / %d drivers", second.TotalOrders, second.DriversCount)
	}
	if len(second.RecommendedPartners) == 0 {
		t.Fatalf("expected partner recommendations for NEEDS_DOUBLE account")
	}
	// Top recommendation must be a working donor from the same platform (KEETA) or bottom AT_RISK account
	if second.RecommendedPartners[0].EmployeeID != "emp-3" && second.RecommendedPartners[0].SourceReason != "AT_RISK_ACCOUNT" {
		t.Fatalf("expected same-platform or AT_RISK donor as #1 partner, got %+v", second.RecommendedPartners[0])
	}
}

func TestExpandSessionAppOrders_SplitsMultiIdentifierSession(t *testing.T) {
	loc := time.FixedZone("Asia/Riyadh", 3*3600)
	day := time.Date(2026, 12, 6, 10, 0, 0, 0, loc)
	raw := []monthlySessionRow{
		{
			EmployeeID:    "emp-1",
			EmployeeName:  "الزيادي",
			ApplicationID: "مستر هانى - فرى لانسر",
			AppType:       "keeta",
			OrdersCount:   37,
			AppOrdersJSON: `[{"app_type":"keeta","app_id":"مستر هانى - فرى لانسر","orders_count":6},{"app_type":"keeta","app_id":"1778436540480028","orders_count":31}]`,
			StartTime:     day,
		},
		{
			EmployeeID:    "emp-2",
			EmployeeName:  "محمود عاشور",
			ApplicationID: "1795528541257474",
			AppType:       "keeta",
			OrdersCount:   19,
			AppOrdersJSON: `[{"app_type":"keeta","app_id":"مستر هانى - فرى لانسر","orders_count":11},{"app_type":"keeta","app_id":"1795528541257474","orders_count":8}]`,
			StartTime:     day,
		},
	}

	expanded := expandSessionAppOrders(raw)
	if len(expanded) != 4 {
		t.Fatalf("expected 4 expanded entries, got %d", len(expanded))
	}

	totals := map[string]int{}
	for _, r := range expanded {
		totals[r.ApplicationID] += r.OrdersCount
	}
	if totals["مستر هانى - فرى لانسر"] != 17 {
		t.Fatalf("expected 17 for مستر هانى, got %d", totals["مستر هانى - فرى لانسر"])
	}
	if totals["1778436540480028"] != 31 {
		t.Fatalf("expected 31 for 1778436540480028, got %d", totals["1778436540480028"])
	}
	if totals["1795528541257474"] != 8 {
		t.Fatalf("expected 8 for 1795528541257474, got %d", totals["1795528541257474"])
	}
}
