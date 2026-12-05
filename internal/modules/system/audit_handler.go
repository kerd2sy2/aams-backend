package system

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type AuditHandler struct {
	svc AuditService
}

func NewAuditHandler(svc AuditService) *AuditHandler {
	return &AuditHandler{svc: svc}
}

func (h *AuditHandler) GetLogs(c *gin.Context) {
	_, branchID, err := resolveSystemBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	if page <= 0 {
		page = 1
	}
	if limit <= 0 {
		limit = 50
	} else if limit > 200 {
		limit = 200
	}

	logs, total, err := h.svc.GetLogs(c.Request.Context(), branchID, page, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل جلب سجلات التدقيق"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"data":  logs,
		"total": total,
		"page":  page,
		"limit": limit,
	})
}

func (h *AuditHandler) ClearLogs(c *gin.Context) {
	scope, branchID, err := resolveSystemBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}
	if !scope.IsGlobal && branchID == nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: الفرع غير محدد"})
		return
	}
	if err := h.svc.ClearLogs(c.Request.Context(), branchID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل مسح السجلات"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "تم مسح سجلات التدقيق بنجاح"})
}

func (h *AuditHandler) BulkDeleteLogs(c *gin.Context) {
	_, branchID, err := resolveSystemBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	var req BulkDeleteAuditLogsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرفات غير صالحة"})
		return
	}

	if err := h.svc.BulkDeleteLogs(c.Request.Context(), req.IDs, branchID); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "تم حذف السجلات المحددة بنجاح"})
}

func (h *AuditHandler) DeleteLog(c *gin.Context) {
	_, branchID, err := resolveSystemBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف سجل غير صالح"})
		return
	}

	if err := h.svc.DeleteLog(c.Request.Context(), id, branchID); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "تم حذف السجل بنجاح"})
}
