package auth

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"

	"delivery-backend/internal/domain"
	"delivery-backend/pkg/middleware"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type AdminHandler struct {
	svc AdminService
}

func NewAdminHandler(svc AdminService) *AdminHandler {
	return &AdminHandler{svc: svc}
}

func resolveAdminActor(c *gin.Context) (*AdminActor, error) {
	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		return nil, err
	}
	var uid uuid.UUID
	if adminIDVal, exists := c.Get("admin_id"); exists {
		uid, _ = adminIDVal.(uuid.UUID)
	}
	role := strings.TrimSpace(c.GetString("admin_role"))
	isExec := isExecutiveRoleName(role)
	var perms []string
	if adminVal, ok := c.Get("admin"); ok && adminVal != nil {
		if adm, okAdm := adminVal.(*domain.Admin); okAdm && adm != nil {
			if isExecutiveRoleName(adm.Role) || (adm.RoleObj != nil && isExecutiveRoleName(adm.RoleObj.Name)) {
				isExec = true
			}
			if adm.Permissions != "" {
				_ = json.Unmarshal([]byte(adm.Permissions), &perms)
			}
		}
	}
	return &AdminActor{
		ID:          uid,
		Role:        role,
		BranchID:    scope.BranchID,
		IsGlobal:    scope.IsGlobal,
		IsExecutive: isExec,
		Permissions: perms,
	}, nil
}

func mapAdminMutationStatus(err error) (int, string) {
	switch {
	case errors.Is(err, ErrUnauthorized), errors.Is(err, ErrCrossBranchForbidden), errors.Is(err, ErrInsufficientPrivilege), errors.Is(err, ErrProtectedDeveloperAccount), errors.Is(err, ErrProtectedSystemRole):
		return http.StatusForbidden, err.Error()
	default:
		return http.StatusBadRequest, "فشل تنفيذ العملية على بيانات المستخدم"
	}
}

func (h *AdminHandler) Create(c *gin.Context) {
	actor, err := resolveAdminActor(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	var req CreateAdminRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات المستخدم غير صالحة"})
		return
	}

	admin, err := h.svc.Create(c.Request.Context(), actor, req)
	if err != nil {
		log.Printf("[AdminHandler] Create failed: %v", err)
		status, msg := mapAdminMutationStatus(err)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	c.JSON(http.StatusCreated, gin.H{"message": "تم إنشاء المستخدم بنجاح", "data": admin})
}

func (h *AdminHandler) Promote(c *gin.Context) {
	actor, err := resolveAdminActor(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	var req PromoteEmployeeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات الترقية غير صالحة"})
		return
	}

	admin, err := h.svc.PromoteEmployee(c.Request.Context(), actor, req)
	if err != nil {
		log.Printf("[AdminHandler] Promote failed: %v", err)
		status, msg := mapAdminMutationStatus(err)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "تم ترقية الموظف وربط الحساب بنجاح", "data": admin})
}

func (h *AdminHandler) Update(c *gin.Context) {
	actor, err := resolveAdminActor(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف المستخدم غير صالح"})
		return
	}

	var req UpdateAdminRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}

	admin, err := h.svc.Update(c.Request.Context(), actor, id, req)
	if err != nil {
		log.Printf("[AdminHandler] Update failed: %v", err)
		if errors.Is(err, ErrProtectedDeveloperAccount) {
			c.JSON(http.StatusNotFound, gin.H{"error": "المستخدم غير موجود"})
			return
		}
		status, msg := mapAdminMutationStatus(err)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "تم تحديث بيانات المستخدم بنجاح", "data": admin})
}

func (h *AdminHandler) Delete(c *gin.Context) {
	actor, err := resolveAdminActor(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف المستخدم غير صالح"})
		return
	}

	if err := h.svc.Delete(c.Request.Context(), actor, id); err != nil {
		log.Printf("[AdminHandler] Delete failed: %v", err)
		if errors.Is(err, ErrProtectedDeveloperAccount) {
			c.JSON(http.StatusNotFound, gin.H{"error": "المستخدم غير موجود"})
			return
		}
		status, msg := mapAdminMutationStatus(err)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "تم حذف المستخدم بنجاح"})
}

func (h *AdminHandler) GetAll(c *gin.Context) {
	actor, err := resolveAdminActor(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	admins, err := h.svc.FindAll(c.Request.Context(), actor)
	if err != nil {
		log.Printf("[AdminHandler] GetAll failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل جلب قائمة المستخدمين"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": admins})
}

func (h *AdminHandler) ChangePassword(c *gin.Context) {
	adminIDVal, exists := c.Get("admin_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "غير مصرح"})
		return
	}
	adminID, _ := adminIDVal.(uuid.UUID)

	var req ChangePasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}

	if err := h.svc.ChangePassword(c.Request.Context(), adminID, req.OldPassword, req.NewPassword); err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, ErrProtectedDeveloperAccount) {
			status = http.StatusForbidden
		}
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "تم تغيير كلمة المرور بنجاح"})
}

// BranchHandler
