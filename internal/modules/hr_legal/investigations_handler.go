package hr_legal

import (
	"net/http"
	"os"
	"strings"

	"delivery-backend/pkg/middleware"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func (h *HRLegalHandler) verifyInvestigationBranchAccess(c *gin.Context, id uuid.UUID) (*InvestigationResponse, bool) {
	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return nil, false
	}
	existing, err := h.svc.GetInvestigationByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "سجل التحقيق غير موجود"})
		return nil, false
	}
	if !scope.IsGlobal {
		empBranchID := h.svc.GetEmployeeBranchID(c.Request.Context(), existing.EmployeeID)
		if !scope.AllowsBranch(empBranchID) {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح بالوصول إلى سجل فرع آخر"})
			return nil, false
		}
	}
	return existing, true
}

func (h *HRLegalHandler) CreateInvestigation(c *gin.Context) {
	scope, ok := resolveHRBranchScope(c)
	if !ok {
		return
	}
	var req CreateInvestigationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}
	empID, parseErr := uuid.Parse(req.EmployeeID)
	if parseErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الموظف غير صالح"})
		return
	}
	if !h.verifyEmployeeBranchAccess(c, scope, empID) {
		return
	}

	supIDVal, exists := c.Get("admin_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "غير مصرح"})
		return
	}
	supervisorID, ok := supIDVal.(uuid.UUID)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "معرف المشرف غير صالح"})
		return
	}

	if req.SupervisorName == "" {
		req.SupervisorName = c.GetString("admin_name")
	}

	resp, err := h.svc.CreateInvestigation(c.Request.Context(), req, supervisorID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, resp)
}

func (h *HRLegalHandler) UpdateInvestigation(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف غير صالح"})
		return
	}
	if _, ok := h.verifyInvestigationBranchAccess(c, id); !ok {
		return
	}
	scope, ok := resolveHRBranchScope(c)
	if !ok {
		return
	}

	var req UpdateInvestigationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}
	if req.EmployeeID != "" {
		if empID, err := uuid.Parse(req.EmployeeID); err == nil {
			if !h.verifyEmployeeBranchAccess(c, scope, empID) {
				return
			}
		}
	}

	resp, err := h.svc.UpdateInvestigation(c.Request.Context(), id, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, resp)
}

func (h *HRLegalHandler) DeleteInvestigation(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف غير صالح"})
		return
	}
	if _, ok := h.verifyInvestigationBranchAccess(c, id); !ok {
		return
	}

	if err := h.svc.DeleteInvestigation(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر حذف السجل"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "تم حذف السجل بنجاح"})
}

func (h *HRLegalHandler) GetAllInvestigations(c *gin.Context) {
	scope, ok := resolveHRBranchScope(c)
	if !ok {
		return
	}
	var branchID *uuid.UUID
	if !scope.IsGlobal || scope.BranchID != nil {
		branchID = scope.BranchID
	}
	list, err := h.svc.GetAllInvestigations(c.Request.Context(), branchID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر جلب السجلات"})
		return
	}
	c.JSON(http.StatusOK, list)
}

func (h *HRLegalHandler) GetInvestigationByID(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف غير صالح"})
		return
	}
	resp, ok := h.verifyInvestigationBranchAccess(c, id)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, resp)
}

func maskNationalID(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) <= 4 {
		return "****"
	}
	return strings.Repeat("*", len(trimmed)-4) + trimmed[len(trimmed)-4:]
}

func (h *HRLegalHandler) GetPublicByID(c *gin.Context) {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("DISABLE_PUBLIC_HR_DOCS")), "true") {
		c.JSON(http.StatusForbidden, gin.H{"error": "الوصول العام للوثائق معطّل"})
		return
	}

	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف غير صالح"})
		return
	}

	resp, err := h.svc.GetInvestigationByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "الوثيقة غير موجودة"})
		return
	}

	// Redact sensitive PII and internal identifiers on unauthenticated public share links
	sanitized := *resp
	if sanitized.NationalID != "" {
		sanitized.NationalID = maskNationalID(sanitized.NationalID)
	}
	sanitized.SupervisorID = uuid.Nil
	sanitized.ApprovedBy = nil
	sanitized.ApprovedByUsername = ""
	sanitized.RejectedByUsername = ""
	sanitized.DisbursedBy = nil

	c.Header("Cache-Control", "private, no-store, no-cache, must-revalidate")
	c.Header("X-Robots-Tag", "noindex, nofollow")
	c.JSON(http.StatusOK, &sanitized)
}

func (h *HRLegalHandler) ApproveInvestigation(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف غير صالح"})
		return
	}
	if _, ok := h.verifyInvestigationBranchAccess(c, id); !ok {
		return
	}

	var body struct {
		DisbursementAt string `json:"disbursement_at"`
	}
	_ = c.ShouldBindJSON(&body)

	adminIDVal, _ := c.Get("admin_id")
	adminID, _ := adminIDVal.(uuid.UUID)
	adminName := c.GetString("admin_name")
	adminUsername := c.GetString("admin_username")
	if adminUsername == "" {
		adminUsername = c.GetString("admin_email")
	}

	resp, err := h.svc.ApproveInvestigation(c.Request.Context(), id, adminID, adminName, adminUsername, body.DisbursementAt)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, resp)
}

func (h *HRLegalHandler) RejectInvestigation(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف غير صالح"})
		return
	}
	if _, ok := h.verifyInvestigationBranchAccess(c, id); !ok {
		return
	}

	adminIDVal, exists := c.Get("admin_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "غير مصرح"})
		return
	}
	adminID, _ := adminIDVal.(uuid.UUID)
	adminName := c.GetString("admin_name")
	adminUsername := c.GetString("admin_username")
	if adminUsername == "" {
		adminUsername = c.GetString("admin_email")
	}

	resp, err := h.svc.RejectInvestigation(c.Request.Context(), id, adminID, adminName, adminUsername)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, resp)
}

func (h *HRLegalHandler) GetPendingInvestigationCount(c *gin.Context) {
	scope, ok := resolveHRBranchScope(c)
	if !ok {
		return
	}
	var branchID *uuid.UUID
	if !scope.IsGlobal || scope.BranchID != nil {
		branchID = scope.BranchID
	}
	count, err := h.svc.GetPendingInvestigationCount(c.Request.Context(), branchID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر جلب عدد الطلبات المعلقة"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"pending_count": count})
}
