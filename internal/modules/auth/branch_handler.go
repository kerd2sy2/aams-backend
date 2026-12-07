package auth

import (
	"log"
	"net/http"
	"strings"

	"delivery-backend/pkg/middleware"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type BranchHandler struct {
	svc BranchService
}

func NewBranchHandler(svc BranchService) *BranchHandler {
	return &BranchHandler{svc: svc}
}

func (h *BranchHandler) Create(c *gin.Context) {
	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}
	if !scope.IsGlobal {
		c.JSON(http.StatusForbidden, gin.H{"error": ErrCrossBranchForbidden.Error()})
		return
	}

	var req CreateBranchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "اسم الفرع مطلوب"})
		return
	}

	b, err := h.svc.Create(c.Request.Context(), req)
	if err != nil {
		log.Printf("[BranchHandler] Create failed: %v", err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "فشل إنشاء الفرع"})
		return
	}

	c.JSON(http.StatusCreated, gin.H{"message": "تم إنشاء الفرع بنجاح", "data": b})
}

func (h *BranchHandler) Update(c *gin.Context) {
	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الفرع غير صالح"})
		return
	}

	if !scope.IsGlobal && !scope.AllowsBranch(&id) {
		c.JSON(http.StatusForbidden, gin.H{"error": ErrCrossBranchForbidden.Error()})
		return
	}

	var req UpdateBranchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "اسم الفرع مطلوب"})
		return
	}

	b, err := h.svc.Update(c.Request.Context(), id, req)
	if err != nil {
		log.Printf("[BranchHandler] Update failed: %v", err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "فشل تحديث الفرع"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "تم تحديث الفرع بنجاح", "data": b})
}

func (h *BranchHandler) Delete(c *gin.Context) {
	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}
	if !scope.IsGlobal {
		c.JSON(http.StatusForbidden, gin.H{"error": ErrCrossBranchForbidden.Error()})
		return
	}

	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الفرع غير صالح"})
		return
	}

	if err := h.svc.Delete(c.Request.Context(), id); err != nil {
		log.Printf("[BranchHandler] Delete failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل حذف الفرع"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "تم حذف الفرع بنجاح"})
}

func (h *BranchHandler) GetByID(c *gin.Context) {
	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الفرع غير صالح"})
		return
	}

	if !scope.IsGlobal && !scope.AllowsBranch(&id) {
		c.JSON(http.StatusForbidden, gin.H{"error": ErrCrossBranchForbidden.Error()})
		return
	}

	b, err := h.svc.FindByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "الفرع غير موجود"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": b})
}

func (h *BranchHandler) GetAll(c *gin.Context) {
	branches, err := h.svc.FindAll(c.Request.Context())
	if err != nil {
		log.Printf("[BranchHandler] GetAll failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل جلب الفروع"})
		return
	}

	role := strings.ToUpper(strings.TrimSpace(c.GetString("admin_role")))
	isEmp, _ := c.Get("is_employee")
	if isEmp == true && (role == "" || role == "DRIVER" || role == "EMPLOYEE" || role == "DELEGATE") {
		for i := range branches {
			branches[i].EmployeesCount = 0
		}
	}

	c.JSON(http.StatusOK, gin.H{"data": branches})
}
