package inventory

import (
	"bytes"
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"delivery-backend/internal/domain"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func setupInventoryTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open sqlite memory db: %v", err)
	}
	if err := db.AutoMigrate(&InventoryItem{}, &InventoryTransaction{}, &PurchaseInvoice{}, &PurchaseInvoiceItem{}); err != nil {
		t.Fatalf("failed to automigrate inventory: %v", err)
	}
	return db
}

func TestInventory_BranchIsolationAndInvoiceValidation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupInventoryTestDB(t)
	repo := NewInventoryRepository(db)
	svc := NewInventoryService(repo)
	h := NewInventoryHandler(svc)

	branchA := uuid.New()
	branchB := uuid.New()

	item, err := svc.CreateItem(context.Background(), CreateItemRequest{
		Name: "Engine Oil 10W40", Type: "oil", Unit: "bottle", Quantity: 10, BranchID: &branchA,
	}, &branchA, false)
	if err != nil {
		t.Fatalf("CreateItem failed: %v", err)
	}

	// 1. Branch-scoped caller trying to override req.BranchID to branchB must fail
	if _, err := svc.AddStock(context.Background(), AddStockRequest{
		ItemID: item.ID, Quantity: 5, BranchID: &branchB,
	}, &branchA, false); err == nil {
		t.Fatalf("expected AddStock cross-branch req.BranchID override to be rejected")
	}

	// 2. Forged ?branch_id=branchB in HTTP handler must fail closed with 403
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/inventory/items?branch_id="+branchB.String(), nil)
	c.Set("admin_role", "SUPERVISOR")
	c.Set("branch_id", &branchA)
	c.Set("admin", &domain.Admin{ID: uuid.New(), Role: "SUPERVISOR", BranchID: &branchA})
	h.GetItems(c)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on cross-branch ?branch_id, got %d", w.Code)
	}

	// 3. Purchase invoice negative/NaN/over-discount validation
	badInvoices := []CreatePurchaseInvoiceRequest{
		{
			InvoiceNumber: "INV-1", SupplierName: "Sup", InvoiceDate: time.Now(),
			Discount: -10, TaxRate: 15,
			Items: []CreatePurchaseInvoiceItemRequest{{ItemID: item.ID, Quantity: 1, UnitPrice: 50}},
		},
		{
			InvoiceNumber: "INV-2", SupplierName: "Sup", InvoiceDate: time.Now(),
			Discount: 100, TaxRate: 15,
			Items: []CreatePurchaseInvoiceItemRequest{{ItemID: item.ID, Quantity: 1, UnitPrice: 50}},
		},
		{
			InvoiceNumber: "INV-3", SupplierName: "Sup", InvoiceDate: time.Now(),
			Discount: 0, TaxRate: math.NaN(),
			Items: []CreatePurchaseInvoiceItemRequest{{ItemID: item.ID, Quantity: 1, UnitPrice: 50}},
		},
	}
	for _, invReq := range badInvoices {
		if _, err := svc.CreatePurchaseInvoice(context.Background(), invReq, &branchA, false, "Admin"); err == nil {
			t.Fatalf("expected CreatePurchaseInvoice %s to fail validation", invReq.InvoiceNumber)
		}
	}

	// 4. Create valid invoice in branchA, then verify branchB cannot read or delete it
	validInv, err := svc.CreatePurchaseInvoice(context.Background(), CreatePurchaseInvoiceRequest{
		InvoiceNumber: "INV-OK", SupplierName: "Sup", InvoiceDate: time.Now(),
		Discount: 5, TaxRate: 15,
		Items: []CreatePurchaseInvoiceItemRequest{{ItemID: item.ID, Quantity: 2, UnitPrice: 50}},
	}, &branchA, false, "Admin")
	if err != nil {
		t.Fatalf("valid CreatePurchaseInvoice failed: %v", err)
	}
	if _, err := svc.GetPurchaseInvoiceByID(context.Background(), validInv.ID, &branchB, false); err == nil {
		t.Fatalf("expected cross-branch GetPurchaseInvoiceByID to fail")
	}
	if err := svc.DeletePurchaseInvoice(context.Background(), validInv.ID, &branchB, false); err == nil {
		t.Fatalf("expected cross-branch DeletePurchaseInvoice to fail")
	}

	// Cross-branch HTTP DeleteTransaction must fail
	txs, _, err := svc.GetTransactions(context.Background(), &item.ID, &branchA, "in", 1, 10)
	if err != nil || len(txs) == 0 {
		t.Fatalf("expected transactions for branchA")
	}
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Request = httptest.NewRequest(http.MethodDelete, "/inventory/transactions/"+txs[0].ID.String(), bytes.NewReader(nil))
	c2.Params = gin.Params{{Key: "id", Value: txs[0].ID.String()}}
	c2.Set("admin_role", "ADMIN")
	c2.Set("branch_id", &branchB)
	c2.Set("admin", &domain.Admin{ID: uuid.New(), Role: "ADMIN", BranchID: &branchB})
	h.DeleteTransaction(c2)
	if w2.Code != http.StatusBadRequest {
		t.Fatalf("expected cross-branch DeleteTransaction to be rejected, got %d", w2.Code)
	}
}

func TestInventory_RemoveStockPreventsNegativeRace(t *testing.T) {
	db := setupInventoryTestDB(t)
	repo := NewInventoryRepository(db)
	svc := NewInventoryService(repo)
	branchA := uuid.New()

	item, err := svc.CreateItem(context.Background(), CreateItemRequest{
		Name: "Filter", Type: "spare_part", Unit: "pcs", Quantity: 1, BranchID: &branchA,
	}, &branchA, false)
	if err != nil {
		t.Fatalf("CreateItem failed: %v", err)
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := svc.RemoveStock(context.Background(), RemoveStockRequest{
				ItemID: item.ID, Quantity: 1,
			}, &branchA, false); err == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if successes > 1 {
		t.Fatalf("expected at most 1 RemoveStock to succeed on 1 unit, got %d", successes)
	}
}
