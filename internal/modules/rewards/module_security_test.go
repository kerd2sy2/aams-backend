package rewards

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"delivery-backend/internal/domain"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func setupRewardsTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open sqlite memory db: %v", err)
	}
	if err := db.AutoMigrate(&domain.ScratchReward{}); err != nil {
		t.Fatalf("failed to automigrate ScratchReward: %v", err)
	}
	return db
}

func TestRewards_DeletePaidBlockedAndScratchSafe(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupRewardsTestDB(t)
	mod := NewModule(db)

	branchA := uuid.New()
	empID := uuid.New()
	paidReward := domain.ScratchReward{
		ID:         uuid.New(),
		BranchID:   &branchA,
		EmployeeID: empID,
		Amount:     100,
		Status:     "PAID",
	}
	if err := db.Create(&paidReward).Error; err != nil {
		t.Fatalf("create reward failed: %v", err)
	}

	// Deleting PAID reward must be rejected
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodDelete, "/rewards/"+paidReward.ID.String(), nil)
	c.Params = gin.Params{{Key: "id", Value: paidReward.ID.String()}}
	c.Set("admin_role", "ADMIN")
	c.Set("branch_id", &branchA)
	c.Set("admin", &domain.Admin{ID: uuid.New(), Role: "ADMIN", BranchID: &branchA})
	mod.Handler.DeleteReward(c)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when deleting PAID reward, got %d", w.Code)
	}

	// Scratching a PAID reward must return 410 Gone and keep PAID status
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Request = httptest.NewRequest(http.MethodPost, "/rewards/"+paidReward.ID.String()+"/scratch", nil)
	c2.Params = gin.Params{{Key: "id", Value: paidReward.ID.String()}}
	c2.Set("employee_id", empID)
	mod.Handler.ScratchMyReward(c2)
	if w2.Code != http.StatusGone {
		t.Fatalf("expected 410 Gone when scratching PAID reward, got %d", w2.Code)
	}
}
