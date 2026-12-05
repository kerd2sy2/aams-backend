package operation_video

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"delivery-backend/internal/service"
	"delivery-backend/pkg/middleware"
)

const maxOperationVideoBytes = 50 * 1024 * 1024

func isValidOperationVideoMagic(ext string, head []byte) bool {
	switch ext {
	case ".mp4", ".mov", ".m4v", ".3gp":
		return len(head) >= 12 && bytes.Equal(head[4:8], []byte("ftyp"))
	case ".webm":
		return bytes.HasPrefix(head, []byte{0x1a, 0x45, 0xdf, 0xa3})
	default:
		return false
	}
}

type OperationVideoHandler struct {
	service       OperationVideoService
	uploadBaseDir string
}

func NewOperationVideoHandler(service OperationVideoService, uploadBaseDir string) *OperationVideoHandler {
	if uploadBaseDir == "" {
		uploadBaseDir = "./uploads"
	}
	return &OperationVideoHandler{
		service:       service,
		uploadBaseDir: uploadBaseDir,
	}
}

// Upload handles silent video upload and metadata recording
func (h *OperationVideoHandler) Upload(c *gin.Context) {
	scope, scopeErr := middleware.ResolveBranchScope(c)
	if scopeErr != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": scopeErr.Error()})
		return
	}

	file, err := c.FormFile("video")
	if err != nil {
		file, err = c.FormFile("file")
	}
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ملف الفيديو مطلوب"})
		return
	}
	if file.Size <= 0 || file.Size > maxOperationVideoBytes {
		c.JSON(http.StatusBadRequest, gin.H{"error": "حجم ملف الفيديو غير صالح أو يتجاوز 50 ميجابايت"})
		return
	}

	ext := strings.ToLower(filepath.Ext(file.Filename))
	if ext == "" {
		ext = ".mp4"
	}
	if ext != ".mp4" && ext != ".mov" && ext != ".m4v" && ext != ".webm" && ext != ".3gp" {
		c.JSON(http.StatusBadRequest, gin.H{"error": ErrInvalidVideoFile.Error()})
		return
	}

	fReader, openErr := file.Open()
	if openErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "تعذر قراءة ملف الفيديو"})
		return
	}
	head := make([]byte, 512)
	n, _ := io.ReadFull(fReader, head)
	_ = fReader.Close()
	if !isValidOperationVideoMagic(ext, head[:n]) {
		c.JSON(http.StatusBadRequest, gin.H{"error": ErrInvalidVideoFile.Error()})
		return
	}

	targetDir := filepath.Join(h.uploadBaseDir, "operation_videos")
	if err := os.MkdirAll(targetDir, 0755); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في تهيئة مسار حفظ الفيديو"})
		return
	}

	videoUUID := uuid.New()
	targetFilename := fmt.Sprintf("%s%s", videoUUID.String(), ext)
	savePath := filepath.Join(targetDir, targetFilename)

	if err := c.SaveUploadedFile(file, savePath); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في حفظ ملف الفيديو على السيرفر"})
		return
	}

	silentPath := filepath.Join(targetDir, fmt.Sprintf("silent_%s", targetFilename))
	cmd := exec.CommandContext(c.Request.Context(), "ffmpeg", "-y", "-i", savePath, "-an", "-vcodec", "copy", silentPath)
	if err := cmd.Run(); err == nil {
		_ = os.Remove(savePath)
		_ = os.Rename(silentPath, savePath)
	} else {
		_ = os.Remove(silentPath)
	}
	_ = os.Chmod(savePath, 0644)

	fileSize := file.Size
	if fi, err := os.Stat(savePath); err == nil {
		fileSize = fi.Size()
	}

	videoURL := fmt.Sprintf("/api/v1/operation-videos/%s/stream", videoUUID.String())

	employeeName := strings.TrimSpace(c.PostForm("employee_name"))
	orderNumber := strings.TrimSpace(c.PostForm("order_number"))
	notes := strings.TrimSpace(c.PostForm("notes"))

	var branchID *uuid.UUID
	if !scope.IsGlobal {
		branchID = scope.BranchID
	} else {
		branchIDStr := strings.TrimSpace(c.PostForm("branch_id"))
		if branchIDStr != "" {
			if parsedBID, err := uuid.Parse(branchIDStr); err == nil && parsedBID != uuid.Nil {
				branchID = &parsedBID
			}
		} else if scope.BranchID != nil {
			branchID = scope.BranchID
		}
	}

	var employeeID *uuid.UUID
	isEmp, _ := c.Get("is_employee")
	if isEmp == true {
		if authEmpID, exists := c.Get("employee_id"); exists {
			if aUUID, ok := authEmpID.(uuid.UUID); ok && aUUID != uuid.Nil {
				employeeID = &aUUID
			}
		}
	} else {
		empIDStr := strings.TrimSpace(c.PostForm("employee_id"))
		if empIDStr != "" {
			if parsedEID, err := uuid.Parse(empIDStr); err == nil && parsedEID != uuid.Nil {
				employeeID = &parsedEID
			}
		}
	}

	var sessionID *uuid.UUID
	sessIDStr := strings.TrimSpace(c.PostForm("session_id"))
	if sessIDStr != "" {
		if parsedSID, err := uuid.Parse(sessIDStr); err == nil && parsedSID != uuid.Nil {
			sessionID = &parsedSID
		}
	}

	durationSec := 0
	if dStr := c.PostForm("duration_sec"); dStr != "" {
		durationSec, _ = strconv.Atoi(dStr)
	}

	now := time.Now()
	opVideo := OperationVideo{
		ID:           videoUUID,
		BranchID:     branchID,
		EmployeeID:   employeeID,
		EmployeeName: employeeName,
		OrderNumber:  orderNumber,
		SessionID:    sessionID,
		VideoURL:     videoURL,
		DurationSec:  durationSec,
		FileSize:     fileSize,
		Notes:        notes,
		RecordedAt:   now,
		ExpiresAt:    now.AddDate(0, 0, 60), // Strictly 60 days
		IsDeleted:    false,
	}

	result, err := h.service.SaveVideo(c.Request.Context(), &opVideo)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في حفظ بيانات الفيديو"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "تم حفظ وتوثيق الفيديو بنجاح، متاح لمدة 60 يوماً",
		"data":    result,
	})
}

// StreamVideo streams the operational proof video with HTTP Range support.
func (h *OperationVideoHandler) StreamVideo(c *gin.Context) {
	idStr := c.Param("id")
	videoID, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الفيديو غير صالح"})
		return
	}

	roleVal, _ := c.Get("admin_role")
	userRole := strings.ToUpper(strings.TrimSpace(fmt.Sprint(roleVal)))
	if roleVal == nil {
		userRole = ""
	}
	isEmployeeVal, _ := c.Get("is_employee")
	isEmployee, _ := isEmployeeVal.(bool)

	if isEmployee || (userRole != "SUPER_ADMIN" && userRole != "ADMIN" && userRole != "SUPERVISOR" && userRole != "MANAGEMENT" && userRole != "OWNER" && userRole != "GENERAL_MANAGER") {
		c.JSON(http.StatusForbidden, gin.H{"error": ErrForbiddenVideoView.Error()})
		return
	}

	scope, sErr := middleware.ResolveBranchScope(c)
	if sErr != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": sErr.Error()})
		return
	}

	video, err := h.service.GetVideo(c.Request.Context(), videoID)
	if err != nil || video == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": ErrVideoNotFound.Error()})
		return
	}

	if !scope.IsGlobal {
		var vBranchUUID *uuid.UUID
		if video.BranchID != nil {
			if parsed, pErr := uuid.Parse(*video.BranchID); pErr == nil {
				vBranchUUID = &parsed
			}
		}
		if !scope.AllowsBranch(vBranchUUID) {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: لا يمكنك مشاهدة فيديوهات توثيق فرع آخر"})
			return
		}
	}

	var filePath string
	if strings.Contains(video.VideoURL, "/uploads/operation_videos/") {
		fileName := filepath.Base(video.VideoURL)
		filePath = filepath.Join(h.uploadBaseDir, "operation_videos", fileName)
	} else {
		matches, _ := filepath.Glob(filepath.Join(h.uploadBaseDir, "operation_videos", fmt.Sprintf("%s.*", videoID.String())))
		if len(matches) > 0 {
			filePath = matches[0]
		} else {
			filePath = filepath.Join(h.uploadBaseDir, "operation_videos", fmt.Sprintf("%s.mp4", videoID.String()))
		}
	}

	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		if dm := service.GetGlobalDriveMedia(); dm != nil {
			relPath := "operation_videos/" + filepath.Base(filePath)
			if foundRel, ok := dm.LookupByPrefix("operation_videos/" + videoID.String() + "."); ok {
				relPath = foundRel
			}
			if dm.ServeRelPath(c, relPath, true) {
				return
			}
		}
		c.JSON(http.StatusNotFound, gin.H{"error": ErrVideoFileMissing.Error()})
		return
	}

	c.Header("Content-Type", "video/mp4")
	c.Header("Cache-Control", "private, no-cache, no-store, must-revalidate")
	c.File(filePath)
}

