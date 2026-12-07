package target

import (
	"log"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"delivery-backend/pkg/middleware"
)

func (h *TargetHandler) ListIdentifiers(c *gin.Context) {
	search := strings.TrimSpace(c.Query("search"))
	status := strings.TrimSpace(c.Query("status"))
	month := strings.TrimSpace(c.Query("month"))
	_, branch, ok := h.resolveBranchFilter(c, c.Query("branch"))
	if !ok {
		return
	}

	list, err := h.targetService.ListIdentifiers(c.Request.Context(), search, status, month, branch)
	if err != nil {
		log.Printf("[Target] ListIdentifiers error: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر تحميل قائمة المعرفات"})
		return
	}
	c.JSON(http.StatusOK, list)
}

// GetIdentifierDetails returns deep breakdown: linked drivers, apps, predictions
func (h *TargetHandler) GetIdentifierDetails(c *gin.Context) {
	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف غير صالح"})
		return
	}

	scope, branchName, ok := h.resolveBranchFilter(c, "")
	if !ok {
		return
	}
	if !scope.IsGlobal {
		ident, lErr := h.targetService.LookupIdentifier(c.Request.Context(), id.String())
		if lErr != nil || ident == nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "المعرف غير موجود"})
			return
		}
		if strings.TrimSpace(ident.Branch) == "" || !strings.EqualFold(strings.TrimSpace(ident.Branch), branchName) {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: المعرف تابع لفرع آخر أو غير مصنف لفرع"})
			return
		}
	}

	month := strings.TrimSpace(c.Query("month"))
	details, err := h.targetService.GetIdentifierDetails(c.Request.Context(), id, month)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, details)
}

// CreateIdentifier creates a new identifier (Admin only)
func (h *TargetHandler) CreateIdentifier(c *gin.Context) {
	var body struct {
		Name          string `json:"name" binding:"required"`
		AppName       string `json:"app_name"`
		Code          string `json:"code"`
		Branch        string `json:"branch"`
		ImageURL      string `json:"image_url"`
		Avatar        string `json:"avatar"`
		MonthlyTarget int    `json:"monthly_target"`
		DailyTarget   int    `json:"daily_target"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "اسم المعرف مطلوب"})
		return
	}

	_, branchName, ok := h.resolveBranchFilter(c, body.Branch)
	if !ok {
		return
	}

	img := strings.TrimSpace(body.ImageURL)
	if img == "" {
		img = strings.TrimSpace(body.Avatar)
	}

	ident, err := h.targetService.CreateIdentifier(c.Request.Context(), body.Name, body.AppName, body.Code, body.MonthlyTarget, body.DailyTarget, img, branchName)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, ident)
}

// UpdateIdentifier updates identifier info (Admin only)
func (h *TargetHandler) UpdateIdentifier(c *gin.Context) {
	idStr := strings.TrimSpace(c.Param("id"))
	if idStr == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف غير صالح"})
		return
	}

	var body struct {
		Name          string  `json:"name"`
		NameAr        string  `json:"name_ar"`
		NameEn        string  `json:"name_en"`
		AppName       string  `json:"app_name"`
		Code          string  `json:"code"`
		NinjaID       string  `json:"ninja_id"`
		ImageURL      string  `json:"image_url"`
		Avatar        string  `json:"avatar"`
		MonthlyTarget int     `json:"monthly_target"`
		DailyTarget   int     `json:"daily_target"`
		IsActive      *bool   `json:"is_active"`
		IsBlocked     *bool   `json:"is_blocked"`
		BlockedReason string  `json:"blocked_reason"`
		AccountStatus string  `json:"account_status"`
		EmployeeID    *string `json:"employee_id"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}

	isActive := true
	if body.IsActive != nil {
		isActive = *body.IsActive
	} else if body.IsBlocked != nil {
		isActive = !*body.IsBlocked
	}

	name := body.Name
	if name == "" {
		name = body.NameAr
	}
	if name == "" {
		name = body.NameEn
	}

	code := body.Code
	if code == "" {
		code = body.NinjaID
	}

	accountStatus := body.AccountStatus
	if accountStatus == "" && body.IsBlocked != nil {
		if *body.IsBlocked {
			accountStatus = "BLOCKED"
		} else {
			accountStatus = "ACTIVE"
		}
	}

	img := strings.TrimSpace(body.ImageURL)
	if img == "" {
		img = strings.TrimSpace(body.Avatar)
	}

	scope, branchName, ok := h.resolveBranchFilter(c, "")
	if !ok {
		return
	}
	if !scope.IsGlobal {
		ident, lErr := h.targetService.LookupIdentifier(c.Request.Context(), idStr)
		if lErr != nil || ident == nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "المعرف غير موجود"})
			return
		}
		if strings.TrimSpace(ident.Branch) == "" || !strings.EqualFold(strings.TrimSpace(ident.Branch), branchName) {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: المعرف تابع لفرع آخر أو غير مصنف لفرع"})
			return
		}
		if body.EmployeeID != nil && strings.TrimSpace(*body.EmployeeID) != "" {
			empUUID, pErr := uuid.Parse(strings.TrimSpace(*body.EmployeeID))
			if pErr != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الموظف غير صالح"})
				return
			}
			empBranchID, bErr := h.targetService.GetEmployeeBranchID(c.Request.Context(), empUUID)
			if bErr != nil || !scope.AllowsBranch(empBranchID) {
				c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: الموظف تابع لفرع آخر"})
				return
			}
		}
	}

	if err := h.targetService.UpdateIdentifierByIDOrCode(c.Request.Context(), idStr, name, body.AppName, code, body.MonthlyTarget, body.DailyTarget, isActive, accountStatus, img); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if body.EmployeeID != nil {
		if err := h.targetService.LinkEmployeeToIdentifier(c.Request.Context(), idStr, body.EmployeeID); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "تم تحديث بيانات المعرف بنجاح"})
}

// LinkIdentifierEmployee links an identifier (by UUID or string code) to an employee
func (h *TargetHandler) LinkIdentifierEmployee(c *gin.Context) {
	idStr := strings.TrimSpace(c.Param("id"))
	if idStr == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف غير صالح"})
		return
	}

	scope, branchName, ok := h.resolveBranchFilter(c, "")
	if !ok {
		return
	}

	var body struct {
		EmployeeID *string `json:"employee_id"`
		Mode       string  `json:"mode"` // "replace" (default) | "add" | "remove"
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}

	if !scope.IsGlobal {
		ident, lErr := h.targetService.LookupIdentifier(c.Request.Context(), idStr)
		if lErr != nil || ident == nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "المعرف غير موجود"})
			return
		}
		if strings.TrimSpace(ident.Branch) != "" && !strings.EqualFold(strings.TrimSpace(ident.Branch), branchName) {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: المعرف تابع لفرع آخر"})
			return
		}
		if body.EmployeeID != nil && strings.TrimSpace(*body.EmployeeID) != "" {
			empUUID, pErr := uuid.Parse(strings.TrimSpace(*body.EmployeeID))
			if pErr != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الموظف غير صالح"})
				return
			}
			empBranchID, bErr := h.targetService.GetEmployeeBranchID(c.Request.Context(), empUUID)
			if bErr != nil || !scope.AllowsBranch(empBranchID) {
				c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: الموظف تابع لفرع آخر"})
				return
			}
		}
	}

	if err := h.targetService.LinkEmployeeToIdentifierWithMode(c.Request.Context(), idStr, body.EmployeeID, body.Mode); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "تم ربط الموظف بالمعرف بنجاح"})
}

// BlockIdentifier toggles block status on an identifier
func (h *TargetHandler) BlockIdentifier(c *gin.Context) {
	idStr := strings.TrimSpace(c.Param("id"))
	if idStr == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف غير صالح"})
		return
	}

	scope, branchName, ok := h.resolveBranchFilter(c, "")
	if !ok {
		return
	}
	if !scope.IsGlobal {
		ident, lErr := h.targetService.LookupIdentifier(c.Request.Context(), idStr)
		if lErr != nil || ident == nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "المعرف غير موجود"})
			return
		}
		if strings.TrimSpace(ident.Branch) == "" || !strings.EqualFold(strings.TrimSpace(ident.Branch), branchName) {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: المعرف تابع لفرع آخر أو غير مصنف لفرع"})
			return
		}
	}

	var body struct {
		IsBlocked bool   `json:"is_blocked"`
		Reason    string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}

	status := "ACTIVE"
	if body.IsBlocked {
		status = "BLOCKED"
	}

	if err := h.targetService.UpdateIdentifierByIDOrCode(c.Request.Context(), idStr, "", "", "", 0, 0, !body.IsBlocked, status); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "تم تحديث حالة حظر المعرف بنجاح"})
}

// DeleteIdentifier deletes an identifier (Admin only)
func (h *TargetHandler) DeleteIdentifier(c *gin.Context) {
	scope, scopeErr := middleware.ResolveBranchScope(c)
	if scopeErr != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
		return
	}
	if !scope.IsGlobal {
		c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح بحذف بيانات الفروع الأخرى"})
		return
	}

	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف غير صالح"})
		return
	}

	if err := h.targetService.DeleteIdentifier(c.Request.Context(), id); err != nil {
		log.Printf("[Target] DeleteIdentifier error: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في حذف المعرف"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "تم حذف المعرف بنجاح"})
}

// DeleteAllIdentifiers wipes all identifiers and related target data (Admin only)
func (h *TargetHandler) DeleteAllIdentifiers(c *gin.Context) {
	scope, scopeErr := middleware.ResolveBranchScope(c)
	if scopeErr != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
		return
	}
	if !scope.IsGlobal {
		c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح بحذف بيانات الفروع الأخرى"})
		return
	}

	if err := h.targetService.DeleteAllIdentifiers(c.Request.Context()); err != nil {
		log.Printf("[Target] DeleteAllIdentifiers error: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في مسح المعرفات"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "تم مسح جميع المعرفات والبيانات بنجاح"})
}

// ListDrivers returns all drivers with order summaries
