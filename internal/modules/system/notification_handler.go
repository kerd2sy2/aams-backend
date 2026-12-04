package system

import (
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type NotificationHandler struct {
	svc NotificationService
}

func NewNotificationHandler(svc NotificationService) *NotificationHandler {
	return &NotificationHandler{svc: svc}
}

func resolveActorID(c *gin.Context) (uuid.UUID, bool) {
	if adminIDVal, exists := c.Get("admin_id"); exists {
		if id, ok := adminIDVal.(uuid.UUID); ok && id != uuid.Nil {
			return id, true
		}
	}
	if empIDVal, exists := c.Get("employee_id"); exists {
		if id, ok := empIDVal.(uuid.UUID); ok && id != uuid.Nil {
			return id, true
		}
	}
	return uuid.Nil, false
}

func (h *NotificationHandler) GetMyNotifications(c *gin.Context) {
	actorID, exists := resolveActorID(c)
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "غير مصرح"})
		return
	}
	status := c.Query("status")
	portal := c.Query("portal")

	isEmp, _ := c.Get("is_employee")
	if isEmp == true {
		if empIDVal, ok := c.Get("employee_id"); ok {
			if empID, ok2 := empIDVal.(uuid.UUID); ok2 && empID != uuid.Nil {
				notifs, err := h.svc.GetEmployeePersonalNotifications(c.Request.Context(), empID, status, portal)
				if err != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل جلب الإشعارات"})
					return
				}
				c.JSON(http.StatusOK, gin.H{"data": notifs})
				return
			}
		}
	}

	branchID := getBranchID(c)
	notifs, err := h.svc.GetMyNotifications(c.Request.Context(), actorID, branchID, status, portal)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل جلب الإشعارات"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": notifs})
}

func (h *NotificationHandler) ClearAll(c *gin.Context) {
	actorID, exists := resolveActorID(c)
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "غير مصرح"})
		return
	}

	if err := h.svc.ClearAll(c.Request.Context(), actorID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل مسح الإشعارات"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "تم مسح جميع الإشعارات"})
}

func (h *NotificationHandler) MarkAllAsRead(c *gin.Context) {
	actorID, exists := resolveActorID(c)
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "غير مصرح"})
		return
	}

	if err := h.svc.MarkAllAsRead(c.Request.Context(), actorID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل تحديث حالة الإشعارات"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "تم تحديد جميع الإشعارات كمقروءة"})
}

func (h *NotificationHandler) MarkAsRead(c *gin.Context) {
	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف إشعار غير صالح"})
		return
	}

	actorID, _ := resolveActorID(c)

	if err := h.svc.MarkAsRead(c.Request.Context(), id, actorID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل تحديث الإشعار"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "تم تحديث الإشعار كمقروء"})
}

func resolveActorEmployeeID(c *gin.Context) (uuid.UUID, bool) {
	if empIDVal, exists := c.Get("employee_id"); exists {
		if id, ok := empIDVal.(uuid.UUID); ok && id != uuid.Nil {
			return id, true
		}
	}
	if qID := c.Query("employee_id"); qID != "" {
		if id, err := uuid.Parse(qID); err == nil && id != uuid.Nil {
			return id, true
		}
	}
	if aIDVal, exists := c.Get("admin_id"); exists {
		if id, ok := aIDVal.(uuid.UUID); ok && id != uuid.Nil {
			return id, true
		}
	}
	return uuid.Nil, false
}

// Legacy mobile broadcast compatibility stubs (broadcast feature retired; keep 200 OK empty responses).
func (h *NotificationHandler) GetEmployeeBroadcasts(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"data": []interface{}{}})
}

func (h *NotificationHandler) GetEmployeeUnreadBroadcasts(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"data": []interface{}{}, "count": 0})
}

func (h *NotificationHandler) MarkEmployeeBroadcastRead(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"message": "ok"})
}

func (h *NotificationHandler) MarkAllEmployeeBroadcastsRead(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"message": "ok"})
}

func (h *NotificationHandler) SubmitVote(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"message": "ok"})
}

func (h *NotificationHandler) SaveEmployeePushToken(c *gin.Context) {
	empID, exists := resolveActorEmployeeID(c)
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "غير مصرح"})
		return
	}

	var req PushTokenRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}
	log.Printf("[PushToken] employee=%s language=%q has_token=%t", empID, req.Language, req.PushToken != "")

	if err := h.svc.SaveEmployeePushToken(c.Request.Context(), empID, req); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل حفظ رمز الإشعارات واللغة"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "تم حفظ رمز الإشعارات واللغة بنجاح"})
}

func (h *NotificationHandler) GetPreferences(c *gin.Context) {
	actorID, exists := resolveActorID(c)
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "غير مصرح"})
		return
	}
	prefs, err := h.svc.GetNotificationPreferences(c.Request.Context(), actorID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل جلب إعدادات الإشعارات"})
		return
	}
	c.JSON(http.StatusOK, prefs)
}

func (h *NotificationHandler) UpdatePreferences(c *gin.Context) {
	actorID, exists := resolveActorID(c)
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "غير مصرح"})
		return
	}
	var req NotificationPreferences
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}
	ids := []uuid.UUID{actorID}
	if empIDVal, ok := c.Get("employee_id"); ok {
		if empID, ok2 := empIDVal.(uuid.UUID); ok2 && empID != uuid.Nil && empID != actorID {
			ids = append(ids, empID)
		}
	}
	if err := h.svc.UpdateNotificationPreferences(c.Request.Context(), ids, req); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل حفظ إعدادات الإشعارات"})
		return
	}
	c.JSON(http.StatusOK, req)
}
