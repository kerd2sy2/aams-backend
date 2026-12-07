package target

import (
	"io"
	"log"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"delivery-backend/pkg/middleware"
)

const maxTargetExcelBytes = 20 * 1024 * 1024

func (h *TargetHandler) resolveBranchFilter(c *gin.Context, requestedBranch string) (*middleware.BranchScope, string, bool) {
	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return nil, "", false
	}
	if scope.IsGlobal {
		return scope, strings.TrimSpace(requestedBranch), true
	}
	if scope.BranchID == nil {
		c.JSON(http.StatusForbidden, gin.H{"error": middleware.ErrBranchContextMissing.Error()})
		return nil, "", false
	}
	branchName, bErr := h.targetService.GetBranchNameByID(c.Request.Context(), *scope.BranchID)
	if bErr != nil || branchName == "" {
		c.JSON(http.StatusForbidden, gin.H{"error": middleware.ErrBranchContextMissing.Error()})
		return nil, "", false
	}
	return scope, branchName, true
}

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
	scope, scopeErr := middleware.ResolveBranchScope(c)
	if scopeErr != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
		return
	}
	if !scope.IsGlobal {
		c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح باستيراد شيتات التارچت إلا للإدارة العامة"})
		return
	}

	fileHeader, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "يرجى اختيار ملف إكسل بصيغة .xlsx (Excel file is required)"})
		return
	}

	if fileHeader.Size > maxTargetExcelBytes {
		c.JSON(http.StatusBadRequest, gin.H{"error": "حجم ملف الإكسل يتجاوز 20 ميجابايت"})
		return
	}

	customDate := strings.TrimSpace(c.PostForm("date"))

	file, err := fileHeader.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "فشل في فتح الملف المرفوع"})
		return
	}
	defer func() { _ = file.Close() }()

	fileBytes, err := io.ReadAll(io.LimitReader(file, maxTargetExcelBytes+1))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في قراءة محتوى الملف"})
		return
	}
	if len(fileBytes) > maxTargetExcelBytes {
		c.JSON(http.StatusBadRequest, gin.H{"error": "حجم ملف الإكسل يتجاوز 20 ميجابايت"})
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
	scope, scopeErr := middleware.ResolveBranchScope(c)
	if scopeErr != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
		return
	}
	if !scope.IsGlobal {
		c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح بتأكيد استيراد شيتات التارچت إلا للإدارة العامة"})
		return
	}

	var req ConfirmImportRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات الطلب غير صالحة"})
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
	_, branch, ok := h.resolveBranchFilter(c, c.Query("branch"))
	if !ok {
		return
	}
	summary, err := h.targetService.GetDashboardSummary(c.Request.Context(), month, branch)
	if err != nil {
		log.Printf("[Target] GetDashboardSummary error: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر تحميل ملخص لوحة التارچت"})
		return
	}
	c.JSON(http.StatusOK, summary)
}

// ListIdentifiers returns all identifiers with target performance & status
func (h *TargetHandler) ListDrivers(c *gin.Context) {
	search := strings.TrimSpace(c.Query("search"))
	month := strings.TrimSpace(c.Query("month"))
	_, branch, ok := h.resolveBranchFilter(c, c.Query("branch"))
	if !ok {
		return
	}

	list, err := h.targetService.ListDrivers(c.Request.Context(), search, month, branch)
	if err != nil {
		log.Printf("[Target] ListDrivers error: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر تحميل قائمة المناديب"})
		return
	}
	c.JSON(http.StatusOK, list)
}

// ListAlerts returns underperformance alerts
func (h *TargetHandler) ListAlerts(c *gin.Context) {
	date := strings.TrimSpace(c.Query("date"))
	_, branch, ok := h.resolveBranchFilter(c, c.Query("branch"))
	if !ok {
		return
	}
	unresolved := c.Query("unresolved_only") == "true"

	list, err := h.targetService.ListAlerts(c.Request.Context(), date, unresolved, branch)
	if err != nil {
		log.Printf("[Target] ListAlerts error: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر تحميل قائمة التنبيهات"})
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

	scope, branchName, ok := h.resolveBranchFilter(c, "")
	if !ok {
		return
	}
	if !scope.IsGlobal {
		alert, aErr := h.targetService.FindAlertByID(c.Request.Context(), id)
		if aErr != nil || alert == nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "التنبيه غير موجود"})
			return
		}
		if alert.Identifier == nil || strings.TrimSpace(alert.Identifier.Branch) == "" || !strings.EqualFold(strings.TrimSpace(alert.Identifier.Branch), branchName) {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: التنبيه تابع لفرع آخر أو غير مصنف لفرع"})
			return
		}
	}

	if err := h.targetService.ResolveAlert(c.Request.Context(), id); err != nil {
		log.Printf("[Target] ResolveAlert error: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر تسوية التنبيه"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "تم تسوية التنبيه بنجاح"})
}

// ResolveAllAlerts marks all unresolved alerts as resolved
func (h *TargetHandler) ResolveAllAlerts(c *gin.Context) {
	_, branch, ok := h.resolveBranchFilter(c, c.Query("branch"))
	if !ok {
		return
	}
	date := c.Query("date")
	if err := h.targetService.ResolveAllAlerts(c.Request.Context(), branch, date); err != nil {
		log.Printf("[Target] ResolveAllAlerts error: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر تسوية التنبيهات"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "تم تسوية جميع التنبيهات بنجاح"})
}

// GetTargetSettings returns default targets
func (h *TargetHandler) GetTargetSettings(c *gin.Context) {
	settings, err := h.targetService.GetTargetSettings(c.Request.Context())
	if err != nil {
		log.Printf("[Target] GetTargetSettings error: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر تحميل إعدادات التارچت"})
		return
	}
	c.JSON(http.StatusOK, settings)
}

// UpdateTargetSettings updates default target settings (Admin only)
func (h *TargetHandler) UpdateTargetSettings(c *gin.Context) {
	scope, scopeErr := middleware.ResolveBranchScope(c)
	if scopeErr != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
		return
	}
	if !scope.IsGlobal {
		c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح بتعديل إعدادات التارچت العامة إلا للإدارة العامة"})
		return
	}

	var body struct {
		DefaultMonthlyTarget int `json:"default_monthly_target"`
		DefaultDailyTarget   int `json:"default_daily_target"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}

	if err := h.targetService.UpdateTargetSettings(c.Request.Context(), body.DefaultMonthlyTarget, body.DefaultDailyTarget); err != nil {
		log.Printf("[Target] UpdateTargetSettings error: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر تحديث إعدادات التارچت"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "تم تحديث إعدادات التارچت بنجاح"})
}

// ListImportBatches returns recent imported batches (daily sheets)
func (h *TargetHandler) ListImportBatches(c *gin.Context) {
	scope, scopeErr := middleware.ResolveBranchScope(c)
	if scopeErr != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
		return
	}
	if !scope.IsGlobal {
		c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح بعرض دفعات استيراد الفروع الأخرى"})
		return
	}

	batches, err := h.targetService.ListImportBatches(c.Request.Context(), 50)
	if err != nil {
		log.Printf("[Target] ListImportBatches error: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر تحميل سجل دفعات الاستيراد"})
		return
	}
	c.JSON(http.StatusOK, batches)
}

// DeleteImportBatch deletes a specific batch and its associated daily orders
func (h *TargetHandler) DeleteImportBatch(c *gin.Context) {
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
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الرفعة غير صالح"})
		return
	}

	if err := h.targetService.DeleteImportBatch(c.Request.Context(), id); err != nil {
		log.Printf("[Target] DeleteImportBatch error: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في حذف الشيت"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "تم حذف تقرير الشيت وجميع طلباته المرتبطة بنجاح"})
}

// DeleteSheetByDate deletes all imported orders and batches for a specific order date
func (h *TargetHandler) DeleteSheetByDate(c *gin.Context) {
	scope, scopeErr := middleware.ResolveBranchScope(c)
	if scopeErr != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
		return
	}
	if !scope.IsGlobal {
		c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح بحذف بيانات الفروع الأخرى"})
		return
	}

	orderDate := strings.TrimSpace(c.Param("orderDate"))
	if orderDate == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "تاريخ الشيت مطلوب"})
		return
	}

	if err := h.targetService.DeleteSheetByDate(c.Request.Context(), orderDate); err != nil {
		log.Printf("[Target] DeleteSheetByDate error: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في حذف شيت التاريخ"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "تم حذف شيت وجميع طلبات تاريخ " + orderDate + " بنجاح"})
}
