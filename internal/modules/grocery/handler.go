package grocery

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"delivery-backend/internal/domain"
	"delivery-backend/pkg/middleware"
)

type GroceryHandler struct {
	svc GroceryService
}

func NewGroceryHandler(svc GroceryService) *GroceryHandler {
	return &GroceryHandler{svc: svc}
}

func resolveGroceryBranchID(c *gin.Context) (*uuid.UUID, bool) {
	scope, err := middleware.ResolveBranchScope(c)
	if err == nil && scope != nil {
		if scope.BranchID != nil && *scope.BranchID != uuid.Nil {
			return scope.BranchID, true
		}
		if scope.IsGlobal {
			if s := c.GetHeader("X-Branch-ID"); s != "" {
				if id, err := uuid.Parse(s); err == nil && id != uuid.Nil {
					return &id, true
				}
			}
			if s := c.Query("branch_id"); s != "" {
				if id, err := uuid.Parse(s); err == nil && id != uuid.Nil {
					return &id, true
				}
			}
			return nil, true
		}
	}

	// Fallback to authenticated employee's own branch (for Mandobs / Drivers with grocery.access)
	if empVal, ok := c.Get("employee"); ok && empVal != nil {
		if emp, ok := empVal.(*domain.Employee); ok && emp != nil && emp.BranchID != nil && *emp.BranchID != uuid.Nil {
			return emp.BranchID, true
		}
	}

	c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح بالوصول بدون تحديد الفرع"})
	return nil, false
}

func extractCallerInfo(c *gin.Context) CallerInfo {
	if empVal, ok := c.Get("employee"); ok && empVal != nil {
		if emp, ok := empVal.(*domain.Employee); ok && emp != nil && emp.ID != uuid.Nil {
			id := emp.ID
			name := strings.TrimSpace(emp.Name)
			role := strings.TrimSpace(emp.RoleName)
			if role == "" {
				role = strings.TrimSpace(emp.JobRole)
			}
			if role == "" {
				role = "EMPLOYEE"
			}
			return CallerInfo{ID: &id, Name: name, Role: role}
		}
	}
	if adminVal, ok := c.Get("admin"); ok && adminVal != nil {
		if admin, ok := adminVal.(*domain.Admin); ok && admin != nil {
			var id uuid.UUID
			if admin.EmployeeID != nil && *admin.EmployeeID != uuid.Nil {
				id = *admin.EmployeeID
			} else if admin.ID != uuid.Nil {
				id = admin.ID
			}
			if id != uuid.Nil {
				return CallerInfo{ID: &id, Name: strings.TrimSpace(admin.Name), Role: strings.TrimSpace(admin.Role)}
			}
		}
	}
	return CallerInfo{}
}

func resolveCallerInfo(c *gin.Context) (CallerInfo, uuid.UUID, bool) {
	caller := extractCallerInfo(c)
	if caller.ID == nil || *caller.ID == uuid.Nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح بالوصول بدون تحديد هوية المستخدم"})
		return CallerInfo{}, uuid.Nil, false
	}
	return caller, *caller.ID, true
}

func (h *GroceryHandler) List(c *gin.Context) {
	branchID, ok := resolveGroceryBranchID(c)
	if !ok {
		return
	}
	_, ownerID, ok := resolveCallerInfo(c)
	if !ok {
		return
	}
	txType := c.Query("type")
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "100"))

	res, err := h.svc.List(c.Request.Context(), branchID, ownerID, txType, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في جلب كشف حساب البقالة"})
		return
	}
	c.JSON(http.StatusOK, res)
}

func (h *GroceryHandler) Create(c *gin.Context) {
	branchID, ok := resolveGroceryBranchID(c)
	if !ok {
		return
	}
	caller, _, ok := resolveCallerInfo(c)
	if !ok {
		return
	}
	var req CreateGroceryTransactionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات العملية غير صالحة"})
		return
	}

	item, err := h.svc.Create(c.Request.Context(), branchID, req, caller)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, item)
}

func (h *GroceryHandler) Update(c *gin.Context) {
	branchID, ok := resolveGroceryBranchID(c)
	if !ok {
		return
	}
	_, ownerID, ok := resolveCallerInfo(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرّف العملية غير صالح"})
		return
	}
	var req UpdateGroceryTransactionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات التعديل غير صالحة"})
		return
	}

	item, err := h.svc.Update(c.Request.Context(), id, branchID, ownerID, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, item)
}

func (h *GroceryHandler) Delete(c *gin.Context) {
	branchID, ok := resolveGroceryBranchID(c)
	if !ok {
		return
	}
	_, ownerID, ok := resolveCallerInfo(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرّف العملية غير صالح"})
		return
	}

	if err := h.svc.Delete(c.Request.Context(), id, branchID, ownerID); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}
