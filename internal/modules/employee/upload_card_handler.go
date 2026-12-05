package employee

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"delivery-backend/pkg/middleware"
)

func (h *EmployeeHandler) GetBarcode(c *gin.Context) {
	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الموظف غير صالح"})
		return
	}

	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	emp, err := h.svc.FindByID(c.Request.Context(), id)
	if err != nil || !scope.AllowsBranch(emp.BranchID) {
		c.JSON(http.StatusNotFound, gin.H{"error": "الموظف غير موجود"})
		return
	}

	if emp.Barcode == "" {
		emp.Barcode, _ = h.svc.GenerateBarcode(emp.NationalID)
	}

	c.JSON(http.StatusOK, gin.H{"barcode": emp.Barcode})
}

func (h *EmployeeHandler) GetQRCode(c *gin.Context) {
	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الموظف غير صالح"})
		return
	}

	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	emp, err := h.svc.FindByID(c.Request.Context(), id)
	if err != nil || !scope.AllowsBranch(emp.BranchID) {
		c.JSON(http.StatusNotFound, gin.H{"error": "الموظف غير موجود"})
		return
	}

	if emp.QRCode == "" {
		emp.QRCode, _ = h.svc.GenerateQRCode(emp.NationalID)
	}

	c.JSON(http.StatusOK, gin.H{"qrcode": emp.QRCode})
}

func (h *EmployeeHandler) GetPrintCard(c *gin.Context) {
	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الموظف غير صالح"})
		return
	}

	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	emp, err := h.svc.FindByID(c.Request.Context(), id)
	if err != nil || !scope.AllowsBranch(emp.BranchID) {
		c.JSON(http.StatusNotFound, gin.H{"error": "الموظف غير موجود"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": emp})
}

func (h *EmployeeHandler) UploadImage(c *gin.Context) {
	file, err := c.FormFile("image")
	if err != nil {
		file, err = c.FormFile("file")
	}
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "الصورة مطلوبة"})
		return
	}

	// Strict extension allowlist (defense against XSS / HTML / SVG uploads)
	ext := strings.ToLower(filepath.Ext(file.Filename))
	if ext != ".jpg" && ext != ".jpeg" && ext != ".png" && ext != ".webp" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "نوع الصورة غير مدعوم، الصيغ المسموحة: jpg, jpeg, png, webp"})
		return
	}

	// Validate file size (max 15MB for images)
	if file.Size > 15*1024*1024 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "حجم الصورة يتجاوز الحد الأقصى المسموح (15 ميجابايت)"})
		return
	}

	// Inspect magic bytes for real image content
	src, err := file.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "تعذر قراءة ملف الصورة"})
		return
	}
	buf := make([]byte, 512)
	n, readErr := src.Read(buf)
	_ = src.Close()
	if readErr != nil && n == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ملف الصورة فارغ أو تالف"})
		return
	}

	mimeType := http.DetectContentType(buf[:n])
	isValidImage := mimeType == "image/jpeg" || mimeType == "image/png" || mimeType == "image/webp"
	if !isValidImage && ext == ".webp" && n >= 12 {
		if string(buf[0:4]) == "RIFF" && string(buf[8:12]) == "WEBP" {
			isValidImage = true
		}
	}
	if !isValidImage {
		c.JSON(http.StatusBadRequest, gin.H{"error": "محتوى الملف لا يطابق صيغة صورة صالحة (JPEG, PNG, WEBP فقط)"})
		return
	}

	if err := os.MkdirAll("uploads", 0755); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في تهيئة مسار الحفظ"})
		return
	}

	filename := fmt.Sprintf("%s%s", uuid.New().String(), ext)
	savePath := filepath.Join("uploads", filename)
	if err := c.SaveUploadedFile(file, savePath); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في حفظ الصورة"})
		return
	}

	cat := strings.ToLower(strings.TrimSpace(c.PostForm("category")))
	if cat == "national_id" || cat == "iqama" || cat == "license" || cat == "passport" || cat == "registration" {
		if croppedPath, ok := tryAutoCropDocumentFile(savePath); ok {
			filename = filepath.Base(croppedPath)
		}
	}

	c.JSON(http.StatusOK, gin.H{"url": "/uploads/" + filename})
}

func (h *EmployeeHandler) UploadFile(c *gin.Context) {
	file, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "الملف مطلوب"})
		return
	}

	// Strict document & attachment allowlist
	ext := strings.ToLower(filepath.Ext(file.Filename))
	allowedExts := map[string]bool{
		".pdf":  true,
		".jpg":  true,
		".jpeg": true,
		".png":  true,
		".webp": true,
		".xlsx": true,
		".xls":  true,
		".csv":  true,
		".docx": true,
		".doc":  true,
		".txt":  true,
	}
	if !allowedExts[ext] {
		c.JSON(http.StatusBadRequest, gin.H{"error": "نوع الملف غير مدعوم، الصيغ المسموحة: pdf, xlsx, xls, csv, docx, doc, txt, والـ صور"})
		return
	}

	// Validate file size (max 50MB)
	if file.Size > 50*1024*1024 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "حجم الملف يتجاوز الحد الأقصى المسموح (50 ميجابايت)"})
		return
	}

	// Inspect magic bytes & up to 64KB prefix for polyglot/padded HTML/JS/SVG payloads
	src, err := file.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "تعذر قراءة الملف"})
		return
	}
	buf := make([]byte, 64*1024)
	n, readErr := io.ReadFull(src, buf)
	_ = src.Close()
	if readErr != nil && readErr != io.EOF && readErr != io.ErrUnexpectedEOF && n == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "الملف فارغ أو تالف"})
		return
	}
	if n == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "الملف فارغ أو تالف"})
		return
	}
	head := buf[:n]
	sniffLen := n
	if sniffLen > 512 {
		sniffLen = 512
	}

	detectedMime := http.DetectContentType(head[:sniffLen])
	lowerMime := strings.ToLower(detectedMime)
	if strings.Contains(lowerMime, "html") || strings.Contains(lowerMime, "javascript") || strings.Contains(lowerMime, "svg") || strings.Contains(lowerMime, "executable") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "نوع الملف يحتوي على محتوى غير آمن أو غير مصرح به"})
		return
	}
	lowerPrefix := strings.ToLower(string(head))
	if strings.Contains(lowerPrefix, "<script") || strings.Contains(lowerPrefix, "<html") || strings.Contains(lowerPrefix, "<!doctype html") || strings.Contains(lowerPrefix, "<svg") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "نوع الملف يحتوي على محتوى غير آمن أو غير مصرح به"})
		return
	}

	// Enforce per-extension magic headers
	switch ext {
	case ".pdf":
		if n < 4 || string(head[:4]) != "%PDF" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "محتوى الملف لا يطابق صيغة PDF حقيقية"})
			return
		}
	case ".docx", ".xlsx":
		if n < 4 || !bytes.HasPrefix(head, []byte{'P', 'K', 0x03, 0x04}) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "محتوى الملف لا يطابق صيغة Office صالحة"})
			return
		}
	case ".doc", ".xls":
		if n < 8 || !bytes.HasPrefix(head, []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "محتوى الملف لا يطابق صيغة Office صالحة"})
			return
		}
	case ".jpg", ".jpeg", ".png", ".webp":
		isImg := detectedMime == "image/jpeg" || detectedMime == "image/png" || detectedMime == "image/webp"
		if !isImg && ext == ".webp" && n >= 12 && string(head[0:4]) == "RIFF" && string(head[8:12]) == "WEBP" {
			isImg = true
		}
		if !isImg {
			c.JSON(http.StatusBadRequest, gin.H{"error": "محتوى الملف لا يطابق صيغة صورة صالحة"})
			return
		}
	case ".txt", ".csv":
		if !utf8.Valid(head) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "محتوى الملف النصي غير صالح"})
			return
		}
	}

	if err := os.MkdirAll("uploads", 0755); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في تهيئة مسار الحفظ"})
		return
	}

	filename := fmt.Sprintf("%s%s", uuid.New().String(), ext)
	savePath := filepath.Join("uploads", filename)
	if err := c.SaveUploadedFile(file, savePath); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في حفظ الملف"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"url": "/uploads/" + filename})
}
