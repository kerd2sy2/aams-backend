package operation_video

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"delivery-backend/pkg/middleware"
)

// List returns operation videos filtered by date, employee name, or order number
func (h *OperationVideoHandler) List(c *gin.Context) {
	scope, sErr := middleware.ResolveBranchScope(c)
	if sErr != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": sErr.Error()})
		return
	}

	var filter OperationVideoFilter
	if err := c.ShouldBindQuery(&filter); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معاملات البحث غير صالحة"})
		return
	}

	if !scope.IsGlobal {
		if scope.BranchID == nil {
			c.JSON(http.StatusForbidden, gin.H{"error": middleware.ErrBranchContextMissing.Error()})
			return
		}
		filter.BranchID = scope.BranchID.String()
	}

	items, total, err := h.service.ListVideos(c.Request.Context(), filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في جلب قائمة الفيديوهات"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"data":  items,
		"total": total,
	})
}

// GetByID returns single operation video details
func (h *OperationVideoHandler) GetByID(c *gin.Context) {
	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الفيديو غير صالح"})
		return
	}

	scope, sErr := middleware.ResolveBranchScope(c)
	if sErr != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": sErr.Error()})
		return
	}

	video, err := h.service.GetVideo(c.Request.Context(), id)
	if err != nil || video == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "الفيديو غير موجود"})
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
			c.JSON(http.StatusNotFound, gin.H{"error": "الفيديو غير موجود"})
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{"data": video})
}

// Delete marks video deleted and purges disk file
func (h *OperationVideoHandler) Delete(c *gin.Context) {
	scope, sErr := middleware.ResolveBranchScope(c)
	if sErr != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": sErr.Error()})
		return
	}

	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الفيديو غير صالح"})
		return
	}

	video, err := h.service.GetVideo(c.Request.Context(), id)
	if err != nil || video == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "الفيديو غير موجود"})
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
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: الفيديو تابع لفرع آخر"})
			return
		}
	}

	if err := h.service.DeleteVideo(c.Request.Context(), id, h.uploadBaseDir); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في حذف الفيديو"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "تم حذف الفيديو بنجاح"})
}

// Update updates video notes and/or order number
func (h *OperationVideoHandler) Update(c *gin.Context) {
	scope, sErr := middleware.ResolveBranchScope(c)
	if sErr != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": sErr.Error()})
		return
	}

	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الفيديو غير صالح"})
		return
	}

	video, err := h.service.GetVideo(c.Request.Context(), id)
	if err != nil || video == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "الفيديو غير موجود"})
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
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح: الفيديو تابع لفرع آخر"})
			return
		}
	}

	var req struct {
		OrderNumber string `json:"order_number"`
		Notes       string `json:"notes"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات التعديل غير صالحة"})
		return
	}

	if err := h.service.UpdateVideo(c.Request.Context(), id, req.OrderNumber, req.Notes); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في تحديث بيانات الفيديو"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "تم تحديث بيانات الفيديو بنجاح"})
}
