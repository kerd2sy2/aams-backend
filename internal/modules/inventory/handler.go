package inventory

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"delivery-backend/pkg/middleware"
)

type InventoryHandler struct {
	invService InventoryService
}

func NewInventoryHandler(invService InventoryService) *InventoryHandler {
	return &InventoryHandler{invService: invService}
}

func resolveInventoryBranchScope(c *gin.Context) (*uuid.UUID, bool, bool) {
	scope, err := middleware.ResolveBranchScope(c)
	if err != nil || scope == nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح بالوصول إلى بيانات هذا الفرع"})
		return nil, false, false
	}
	if !scope.IsGlobal {
		if scope.BranchID == nil || *scope.BranchID == uuid.Nil {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح بالوصول بدون تحديد الفرع"})
			return nil, false, false
		}
		return scope.BranchID, false, true
	}
	if q := strings.TrimSpace(c.Query("branch_id")); q != "" {
		if id, parseErr := uuid.Parse(q); parseErr == nil && id != uuid.Nil {
			return &id, true, true
		}
	}
	return scope.BranchID, true, true
}

func (h *InventoryHandler) GetItems(c *gin.Context) {
	itemType := c.Query("type")
	branchID, _, ok := resolveInventoryBranchScope(c)
	if !ok {
		return
	}

	items, err := h.invService.GetAllItems(c.Request.Context(), itemType, branchID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في جلب الأصناف"})
		return
	}
	c.JSON(http.StatusOK, items)
}

func (h *InventoryHandler) GetItemByID(c *gin.Context) {
	if _, _, ok := resolveInventoryBranchScope(c); !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الصنف غير صالح"})
		return
	}

	item, err := h.invService.GetItemByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, item)
}

func (h *InventoryHandler) FindByBarcode(c *gin.Context) {
	if _, _, ok := resolveInventoryBranchScope(c); !ok {
		return
	}
	barcode := strings.TrimSpace(c.Query("barcode"))
	if barcode == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "الباركود مطلوب"})
		return
	}

	item, err := h.invService.FindByBarcode(c.Request.Context(), barcode)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "الصنف غير موجود"})
		return
	}
	c.JSON(http.StatusOK, item)
}

func (h *InventoryHandler) CreateItem(c *gin.Context) {
	branchID, isGlobal, ok := resolveInventoryBranchScope(c)
	if !ok {
		return
	}
	var req CreateItemRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}

	item, err := h.invService.CreateItem(c.Request.Context(), req, branchID, isGlobal)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, item)
}

func (h *InventoryHandler) UpdateItem(c *gin.Context) {
	if _, _, ok := resolveInventoryBranchScope(c); !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الصنف غير صالح"})
		return
	}

	var req UpdateItemRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}

	item, err := h.invService.UpdateItem(c.Request.Context(), id, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, item)
}

func (h *InventoryHandler) DeleteItem(c *gin.Context) {
	if _, _, ok := resolveInventoryBranchScope(c); !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الصنف غير صالح"})
		return
	}

	if err := h.invService.DeleteItem(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "تم حذف الصنف بنجاح"})
}

func (h *InventoryHandler) AddStock(c *gin.Context) {
	branchID, isGlobal, ok := resolveInventoryBranchScope(c)
	if !ok {
		return
	}
	var req AddStockRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}

	tx, err := h.invService.AddStock(c.Request.Context(), req, branchID, isGlobal)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, tx)
}

func (h *InventoryHandler) RemoveStock(c *gin.Context) {
	branchID, isGlobal, ok := resolveInventoryBranchScope(c)
	if !ok {
		return
	}
	var req RemoveStockRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}

	tx, err := h.invService.RemoveStock(c.Request.Context(), req, branchID, isGlobal)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, tx)
}

func (h *InventoryHandler) DispenseOil(c *gin.Context) {
	branchID, isGlobal, ok := resolveInventoryBranchScope(c)
	if !ok {
		return
	}
	var req DispenseOilRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}

	adminName := c.GetString("admin_name")
	txs, err := h.invService.DispenseOil(c.Request.Context(), req, adminName, branchID, isGlobal)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":      "تم صرف الزيت بنجاح",
		"transactions": txs,
	})
}

func (h *InventoryHandler) GetTransactions(c *gin.Context) {
	branchID, isGlobal, ok := resolveInventoryBranchScope(c)
	if !ok {
		return
	}
	var filter TransactionFilter
	if err := c.ShouldBindQuery(&filter); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معاملات بحث غير صالحة"})
		return
	}

	if isGlobal && filter.BranchID != nil && branchID == nil {
		branchID = filter.BranchID
	}

	limit := filter.Limit
	if limit <= 0 && filter.PageSize > 0 {
		limit = filter.PageSize
	}
	if limit <= 0 {
		limit = 50
	} else if limit > 200 {
		limit = 200
	}
	page := filter.Page
	if page <= 0 {
		page = 1
	}

	txs, total, err := h.invService.GetTransactions(c.Request.Context(), filter.ItemID, branchID, filter.Type, page, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في جلب الحركات"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"data":  txs,
		"total": total,
		"page":  page,
		"limit": limit,
	})
}

func (h *InventoryHandler) DeleteTransaction(c *gin.Context) {
	branchID, isGlobal, ok := resolveInventoryBranchScope(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الحركة غير صالح"})
		return
	}
	if err := h.invService.DeleteTransaction(c.Request.Context(), id, branchID, isGlobal); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "تم حذف الحركة وتحديث الرصيد بنجاح"})
}

func (h *InventoryHandler) DeleteAllTransactions(c *gin.Context) {
	if _, isGlobal, ok := resolveInventoryBranchScope(c); !ok || !isGlobal {
		if ok {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح بتصفير جميع الحركات"})
		}
		return
	}
	if err := h.invService.DeleteAllTransactions(c.Request.Context()); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في تصفير سجل الحركات"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "تم تصفير سجل الحركات بنجاح"})
}

func (h *InventoryHandler) CreatePurchaseInvoice(c *gin.Context) {
	branchID, isGlobal, ok := resolveInventoryBranchScope(c)
	if !ok {
		return
	}
	var req CreatePurchaseInvoiceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}

	adminName := "Admin"
	if name, exists := c.Get("admin_name"); exists && name != nil {
		adminName = fmt.Sprintf("%v", name)
	}

	invoice, err := h.invService.CreatePurchaseInvoice(c.Request.Context(), req, branchID, isGlobal, adminName)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, invoice)
}

func (h *InventoryHandler) GetPurchaseInvoices(c *gin.Context) {
	branchID, isGlobal, ok := resolveInventoryBranchScope(c)
	if !ok {
		return
	}
	var filter PurchaseInvoiceFilter
	if err := c.ShouldBindQuery(&filter); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معاملات بحث غير صالحة"})
		return
	}

	if isGlobal && filter.BranchID != nil && branchID == nil {
		branchID = filter.BranchID
	}

	limit := filter.Limit
	if limit <= 0 && filter.PageSize > 0 {
		limit = filter.PageSize
	}
	if limit <= 0 {
		limit = 50
	} else if limit > 200 {
		limit = 200
	}
	page := filter.Page
	if page <= 0 {
		page = 1
	}

	invoices, total, err := h.invService.GetPurchaseInvoices(c.Request.Context(), branchID, filter.Search, page, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في جلب فواتير المشتريات"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"data":  invoices,
		"total": total,
		"page":  page,
		"limit": limit,
	})
}

func (h *InventoryHandler) GetPurchaseInvoiceByID(c *gin.Context) {
	branchID, isGlobal, ok := resolveInventoryBranchScope(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الفاتورة غير صالح"})
		return
	}

	invoice, err := h.invService.GetPurchaseInvoiceByID(c.Request.Context(), id, branchID, isGlobal)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "الفاتورة غير موجودة أو غير مصرح بالوصول إليها"})
		return
	}
	c.JSON(http.StatusOK, invoice)
}

func (h *InventoryHandler) DeletePurchaseInvoice(c *gin.Context) {
	branchID, isGlobal, ok := resolveInventoryBranchScope(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الفاتورة غير صالح"})
		return
	}

	if err := h.invService.DeletePurchaseInvoice(c.Request.Context(), id, branchID, isGlobal); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "تم حذف فاتورة المشتريات بنجاح"})
}
