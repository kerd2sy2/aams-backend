package target

import (
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	
	
)

type TargetHandler struct {
	targetService      TargetService
	excelImportService ExcelImportService
}

func NewTargetHandler(targetService TargetService, excelImportService ExcelImportService) *TargetHandler {
	return &TargetHandler{
		targetService:      targetService,
		excelImportService: excelImportService,
	}
}

// PreviewExcelImport parses uploaded excel and returns stats & duplicate analysis
func (h *TargetHandler) PreviewExcelImport(c *gin.Context) {
	fileHeader, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "يرجى اختيار ملف إكسل بصيغة .xlsx (Excel file is required)"})
		return
	}

	customDate := strings.TrimSpace(c.PostForm("date"))

	file, err := fileHeader.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "فشل في فتح الملف المرفوع"})
		return
	}
	defer file.Close()

	fileBytes, err := io.ReadAll(file)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في قراءة محتوى الملف"})
		return
	}

	preview, err := h.excelImportService.ParseAndPreviewExcel(c.Request.Context(), fileBytes, fileHeader.Filename, customDate)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, preview)
}

// ConfirmExcelImport saves the verified preview rows to PostgreSQL
func (h *TargetHandler) ConfirmExcelImport(c *gin.Context) {
	var req ConfirmImportRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات الطلب غير صالحة: " + err.Error()})
		return
	}

	adminIDVal, _ := c.Get("admin_id")
	adminID, _ := adminIDVal.(uuid.UUID)
	adminNameVal, _ := c.Get("admin_name")
	adminName, _ := adminNameVal.(string)
	if adminName == "" {
		adminName = "الأدمن"
	}

	resp, err := h.excelImportService.ConfirmImport(c.Request.Context(), req, adminID, adminName)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, resp)
}

// GetDashboardSummary returns top metrics, charts, and alert counts
func (h *TargetHandler) GetDashboardSummary(c *gin.Context) {
	month := strings.TrimSpace(c.Query("month"))
	branch := strings.TrimSpace(c.Query("branch"))
	summary, err := h.targetService.GetDashboardSummary(c.Request.Context(), month, branch)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, summary)
}

// ListIdentifiers returns all identifiers with target performance & status
func (h *TargetHandler) ListIdentifiers(c *gin.Context) {
	search := strings.TrimSpace(c.Query("search"))
	status := strings.TrimSpace(c.Query("status"))
	month := strings.TrimSpace(c.Query("month"))
	branch := strings.TrimSpace(c.Query("branch"))

	list, err := h.targetService.ListIdentifiers(c.Request.Context(), search, status, month, branch)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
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
		ImageURL      string `json:"image_url"`
		Avatar        string `json:"avatar"`
		MonthlyTarget int    `json:"monthly_target"`
		DailyTarget   int    `json:"daily_target"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "اسم المعرف مطلوب"})
		return
	}

	img := strings.TrimSpace(body.ImageURL)
	if img == "" {
		img = strings.TrimSpace(body.Avatar)
	}

	ident, err := h.targetService.CreateIdentifier(c.Request.Context(), body.Name, body.AppName, body.Code, body.MonthlyTarget, body.DailyTarget, img)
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

	_ = h.targetService.UpdateIdentifierByIDOrCode(c.Request.Context(), idStr, name, body.AppName, code, body.MonthlyTarget, body.DailyTarget, isActive, accountStatus, img)

	if body.EmployeeID != nil {
		_ = h.targetService.LinkEmployeeToIdentifier(c.Request.Context(), idStr, body.EmployeeID)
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

	var body struct {
		EmployeeID *string `json:"employee_id"`
	}
	_ = c.ShouldBindJSON(&body)

	_ = h.targetService.LinkEmployeeToIdentifier(c.Request.Context(), idStr, body.EmployeeID)

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "تم ربط الموظف بالمعرف بنجاح"})
}

// BlockIdentifier toggles block status on an identifier
func (h *TargetHandler) BlockIdentifier(c *gin.Context) {
	idStr := strings.TrimSpace(c.Param("id"))
	if idStr == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف غير صالح"})
		return
	}

	var body struct {
		IsBlocked bool   `json:"is_blocked"`
		Reason    string `json:"reason"`
	}
	_ = c.ShouldBindJSON(&body)

	status := "ACTIVE"
	if body.IsBlocked {
		status = "BLOCKED"
	}

	_ = h.targetService.UpdateIdentifierByIDOrCode(c.Request.Context(), idStr, "", "", "", 0, 0, !body.IsBlocked, status)

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "تم تحديث حالة حظر المعرف بنجاح"})
}

// DeleteIdentifier deletes an identifier (Admin only)
func (h *TargetHandler) DeleteIdentifier(c *gin.Context) {
	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف غير صالح"})
		return
	}

	if err := h.targetService.DeleteIdentifier(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "تم حذف المعرف بنجاح"})
}

// DeleteAllIdentifiers wipes all identifiers and related target data (Admin only)
func (h *TargetHandler) DeleteAllIdentifiers(c *gin.Context) {
	if err := h.targetService.DeleteAllIdentifiers(c.Request.Context()); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في مسح المعرفات: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "تم مسح جميع المعرفات والبيانات بنجاح"})
}

// ListDrivers returns all drivers with order summaries
func (h *TargetHandler) ListDrivers(c *gin.Context) {
	search := strings.TrimSpace(c.Query("search"))
	month := strings.TrimSpace(c.Query("month"))
	branch := strings.TrimSpace(c.Query("branch"))

	list, err := h.targetService.ListDrivers(c.Request.Context(), search, month, branch)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, list)
}

// ListAlerts returns underperformance alerts
func (h *TargetHandler) ListAlerts(c *gin.Context) {
	date := strings.TrimSpace(c.Query("date"))
	branch := strings.TrimSpace(c.Query("branch"))
	unresolved := c.Query("unresolved_only") == "true"

	list, err := h.targetService.ListAlerts(c.Request.Context(), date, unresolved, branch)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, list)
}

// ResolveAlert marks an alert as resolved
func (h *TargetHandler) ResolveAlert(c *gin.Context) {
	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف التنبيه غير صالح"})
		return
	}

	if err := h.targetService.ResolveAlert(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "تم تسوية التنبيه بنجاح"})
}

// ResolveAllAlerts marks all unresolved alerts as resolved
func (h *TargetHandler) ResolveAllAlerts(c *gin.Context) {
	branch := c.Query("branch")
	date := c.Query("date")
	if err := h.targetService.ResolveAllAlerts(c.Request.Context(), branch, date); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "تم تسوية جميع التنبيهات بنجاح"})
}

// GetTargetSettings returns default targets
func (h *TargetHandler) GetTargetSettings(c *gin.Context) {
	settings, err := h.targetService.GetTargetSettings(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, settings)
}

// UpdateTargetSettings updates default target settings (Admin only)
func (h *TargetHandler) UpdateTargetSettings(c *gin.Context) {
	var body struct {
		DefaultMonthlyTarget int `json:"default_monthly_target"`
		DefaultDailyTarget   int `json:"default_daily_target"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}

	if err := h.targetService.UpdateTargetSettings(c.Request.Context(), body.DefaultMonthlyTarget, body.DefaultDailyTarget); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "تم تحديث إعدادات التارچت بنجاح"})
}

// ListImportBatches returns recent imported batches (daily sheets)
func (h *TargetHandler) ListImportBatches(c *gin.Context) {
	batches, err := h.targetService.ListImportBatches(c.Request.Context(), 50)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, batches)
}

// DeleteImportBatch deletes a specific batch and its associated daily orders
func (h *TargetHandler) DeleteImportBatch(c *gin.Context) {
	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الرفعة غير صالح"})
		return
	}

	if err := h.targetService.DeleteImportBatch(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في حذف الشيت: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "تم حذف تقرير الشيت وجميع طلباته المرتبطة بنجاح"})
}

// DeleteSheetByDate deletes all imported orders and batches for a specific order date
func (h *TargetHandler) DeleteSheetByDate(c *gin.Context) {
	orderDate := strings.TrimSpace(c.Param("orderDate"))
	if orderDate == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "تاريخ الشيت مطلوب"})
		return
	}

	if err := h.targetService.DeleteSheetByDate(c.Request.Context(), orderDate); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في حذف شيت التاريخ: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "تم حذف شيت وجميع طلبات تاريخ " + orderDate + " بنجاح"})
}
