package ticket

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"delivery-backend/pkg/middleware"
)

func isFieldEmployeeCaller(c *gin.Context) (uuid.UUID, bool) {
	isEmp, _ := c.Get("is_employee")
	role := strings.ToUpper(strings.TrimSpace(c.GetString("admin_role")))
	isSupervisorOrAdmin := role == "SUPERVISOR" || role == "ADMIN" || role == "SUPER_ADMIN" ||
		role == "OWNER" || role == "GENERAL_MANAGER" || role == "OPERATIONS_MANAGER" || role == "ACCOUNTANT"
	if !isSupervisorOrAdmin && (isEmp == true || role == "DRIVER" || role == "EMPLOYEE" || role == "DELEGATE") {
		if authEmpID, exists := c.Get("employee_id"); exists {
			if aUUID, ok := authEmpID.(uuid.UUID); ok && aUUID != uuid.Nil {
				return aUUID, true
			}
		}
	}
	return uuid.Nil, false
}

type SupportTicketHandler struct {
	ticketService SupportTicketService
}

func NewSupportTicketHandler(ticketService SupportTicketService) *SupportTicketHandler {
	return &SupportTicketHandler{ticketService: ticketService}
}

func (h *SupportTicketHandler) Create(c *gin.Context) {
	scope, scopeErr := middleware.ResolveBranchScope(c)
	if scopeErr != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
		return
	}

	var req CreateSupportTicketRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}

	enforceCooldown := false
	var branchID *uuid.UUID
	if !scope.IsGlobal {
		branchID = scope.BranchID
	}

	if empUUID, isFieldEmp := isFieldEmployeeCaller(c); isFieldEmp {
		req.EmployeeID = &empUUID
		enforceCooldown = true
		if scope.BranchID != nil {
			branchID = scope.BranchID
		}
	} else if !scope.IsGlobal && req.EmployeeID != nil && *req.EmployeeID != uuid.Nil {
		empBranchID, bErr := h.ticketService.GetEmployeeBranchID(c.Request.Context(), *req.EmployeeID)
		if bErr != nil || !scope.AllowsBranch(empBranchID) {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: الموظف تابع لفرع آخر"})
			return
		}
	}

	ticket, err := h.ticketService.Create(c.Request.Context(), req, branchID, enforceCooldown)
	if err != nil {
		if errors.Is(err, ErrComplaintCooldown) {
			c.JSON(http.StatusTooManyRequests, gin.H{"error": err.Error(), "code": "COMPLAINT_COOLDOWN"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, ticket)
}

func isValidTicketAttachmentMagic(ext string, head []byte) bool {
	if len(head) < 4 {
		return false
	}
	mime := http.DetectContentType(head)
	switch ext {
	case ".jpg", ".jpeg":
		return mime == "image/jpeg"
	case ".png":
		return mime == "image/png"
	case ".webp":
		return mime == "image/webp" || (len(head) >= 12 && bytes.Equal(head[0:4], []byte("RIFF")) && bytes.Equal(head[8:12], []byte("WEBP")))
	case ".heic":
		return len(head) >= 12 && bytes.Equal(head[4:8], []byte("ftyp"))
	case ".mp4", ".mov", ".m4v", ".3gp":
		return len(head) >= 12 && bytes.Equal(head[4:8], []byte("ftyp"))
	case ".webm":
		return bytes.HasPrefix(head, []byte{0x1a, 0x45, 0xdf, 0xa3})
	default:
		return false
	}
}

func (h *SupportTicketHandler) UploadAttachment(c *gin.Context) {
	file, err := c.FormFile("file")
	if err != nil {
		file, err = c.FormFile("image")
	}
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "يرجى إرفاق صورة أو فيديو"})
		return
	}

	ext := strings.ToLower(filepath.Ext(file.Filename))
	mediaType := ""
	switch ext {
	case ".jpg", ".jpeg", ".png", ".webp", ".heic":
		mediaType = "image"
		if file.Size > 10*1024*1024 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "حجم الصورة يتجاوز 10 ميجابايت"})
			return
		}
	case ".mp4", ".mov", ".m4v", ".webm", ".3gp":
		mediaType = "video"
		if file.Size > 35*1024*1024 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "حجم الفيديو يتجاوز 35 ميجابايت"})
			return
		}
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "نوع الملف غير مدعوم — يُسمح بالصور والفيديوهات فقط"})
		return
	}

	fReader, openErr := file.Open()
	if openErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "تعذر قراءة الملف المرفق"})
		return
	}
	head := make([]byte, 512)
	n, _ := io.ReadFull(fReader, head)
	_ = fReader.Close()
	if !isValidTicketAttachmentMagic(ext, head[:n]) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "محتوى الملف لا يطابق صيغة الصورة أو الفيديو المسموح بها"})
		return
	}

	targetDir := filepath.Join("uploads", "tickets")
	if err := os.MkdirAll(targetDir, 0755); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر تهيئة مجلد المرفقات"})
		return
	}

	filename := fmt.Sprintf("ticket_%s%s", uuid.New().String(), ext)
	savePath := filepath.Join(targetDir, filename)
	if err := c.SaveUploadedFile(file, savePath); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في حفظ المرفق"})
		return
	}
	_ = os.Chmod(savePath, 0644)

	c.JSON(http.StatusOK, gin.H{
		"url":  fmt.Sprintf("/uploads/tickets/%s", filename),
		"type": mediaType,
	})
}

func (h *SupportTicketHandler) Update(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف غير صالح"})
		return
	}

	scope, scopeErr := middleware.ResolveBranchScope(c)
	if scopeErr != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
		return
	}

	existing, err := h.ticketService.GetByID(c.Request.Context(), id)
	if err != nil || existing == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "التذكرة غير موجودة"})
		return
	}
	if !scope.IsGlobal && !scope.AllowsBranch(existing.BranchID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: التذكرة تابعة لفرع آخر"})
		return
	}

	var req UpdateSupportTicketRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}

	adminName := strings.TrimSpace(c.GetString("admin_name"))
	if adminName == "" {
		adminName = strings.TrimSpace(c.GetString("user_name"))
	}

	ticket, err := h.ticketService.Update(c.Request.Context(), id, req, adminName)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, ticket)
}

func (h *SupportTicketHandler) Delete(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف غير صالح"})
		return
	}

	scope, scopeErr := middleware.ResolveBranchScope(c)
	if scopeErr != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
		return
	}

	existing, err := h.ticketService.GetByID(c.Request.Context(), id)
	if err != nil || existing == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "التذكرة غير موجودة"})
		return
	}
	if !scope.IsGlobal && !scope.AllowsBranch(existing.BranchID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: التذكرة تابعة لفرع آخر"})
		return
	}

	if err := h.ticketService.Delete(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "تم حذف التذكرة بنجاح"})
}

func (h *SupportTicketHandler) GetAll(c *gin.Context) {
	scope, scopeErr := middleware.ResolveBranchScope(c)
	if scopeErr != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
		return
	}

	var filter SupportTicketFilter
	if err := c.ShouldBindQuery(&filter); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "فلاتر غير صالحة"})
		return
	}
	if s := strings.TrimSpace(filter.EmployeeIDStr); s != "" {
		if parsed, err := uuid.Parse(s); err == nil {
			filter.EmployeeID = &parsed
		}
	}
	if s := strings.TrimSpace(filter.BranchIDStr); s != "" {
		if parsed, err := uuid.Parse(s); err == nil {
			filter.BranchID = &parsed
		}
	}

	var branchID *uuid.UUID
	if empUUID, isFieldEmp := isFieldEmployeeCaller(c); isFieldEmp {
		filter.EmployeeID = &empUUID
		branchID = scope.BranchID
	} else if !scope.IsGlobal {
		branchID = scope.BranchID
		filter.BranchID = scope.BranchID
	}

	list, total, err := h.ticketService.GetAll(c.Request.Context(), filter, branchID)
	if err != nil {
		log.Printf("[Ticket] GetAll error: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "تعذر تحميل التذاكر"})
		return
	}

	limit := filter.Limit
	if limit == 0 && filter.PageSize > 0 {
		limit = filter.PageSize
	}
	if limit == 0 {
		limit = 50
	}

	c.JSON(http.StatusOK, gin.H{
		"data":  list,
		"total": total,
		"page":  filter.Page,
		"limit": limit,
	})
}
