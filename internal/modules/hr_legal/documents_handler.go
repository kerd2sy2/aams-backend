package hr_legal

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func (h *HRLegalHandler) CreateDocument(c *gin.Context) {
	scope, ok := resolveHRBranchScope(c)
	if !ok {
		return
	}
	var req CreateEmployeeDocumentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}
	if !h.verifyEmployeeBranchAccess(c, scope, req.EmployeeID) {
		return
	}

	doc, err := h.svc.CreateDocument(c.Request.Context(), req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, doc)
}

func (h *HRLegalHandler) UpdateDocument(c *gin.Context) {
	scope, ok := resolveHRBranchScope(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف غير صالح"})
		return
	}
	existing, err := h.svc.GetDocumentByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "المستند غير موجود"})
		return
	}
	if !h.verifyEmployeeBranchAccess(c, scope, existing.EmployeeID) {
		return
	}

	var req UpdateEmployeeDocumentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}

	doc, err := h.svc.UpdateDocument(c.Request.Context(), id, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, doc)
}

func (h *HRLegalHandler) DeleteDocument(c *gin.Context) {
	scope, ok := resolveHRBranchScope(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف غير صالح"})
		return
	}
	existing, err := h.svc.GetDocumentByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "المستند غير موجود"})
		return
	}
	if !h.verifyEmployeeBranchAccess(c, scope, existing.EmployeeID) {
		return
	}

	if err := h.svc.DeleteDocument(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "تم حذف المستند بنجاح"})
}

func (h *HRLegalHandler) GetDocumentByID(c *gin.Context) {
	scope, ok := resolveHRBranchScope(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف غير صالح"})
		return
	}

	doc, err := h.svc.GetDocumentByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "المستند غير موجود"})
		return
	}
	if !h.verifyEmployeeBranchAccess(c, scope, doc.EmployeeID) {
		return
	}
	c.JSON(http.StatusOK, doc)
}

func (h *HRLegalHandler) GetAllDocuments(c *gin.Context) {
	scope, ok := resolveHRBranchScope(c)
	if !ok {
		return
	}
	var filter EmployeeDocumentFilter
	if err := c.ShouldBindQuery(&filter); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "فلاتر غير صالحة"})
		return
	}
	if !scope.IsGlobal || scope.BranchID != nil {
		filter.BranchID = scope.BranchID
	}

	list, total, err := h.svc.GetAllDocuments(c.Request.Context(), filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر جلب المستندات"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data":  list,
		"total": total,
		"page":  filter.Page,
		"limit": filter.GetEffectiveLimit(),
	})
}

func (h *HRLegalHandler) GetExpiringDocuments(c *gin.Context) {
	scope, ok := resolveHRBranchScope(c)
	if !ok {
		return
	}
	days, _ := strconv.Atoi(c.DefaultQuery("days", "30"))
	var branchID *uuid.UUID
	if !scope.IsGlobal || scope.BranchID != nil {
		branchID = scope.BranchID
	}
	list, err := h.svc.GetExpiringDocuments(c.Request.Context(), days, branchID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر جلب المستندات المنتهية"})
		return
	}
	c.JSON(http.StatusOK, list)
}
