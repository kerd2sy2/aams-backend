package employee

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"delivery-backend/pkg/cache"
	"delivery-backend/pkg/middleware"
)

func (h *EmployeeHandler) SetWorkStatus(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الموظف غير صالح"})
		return
	}
	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}
	existingEmp, err := h.svc.FindByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "الموظف غير موجود"})
		return
	}
	if !scope.AllowsBranch(existingEmp.BranchID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "لا تملك صلاحية تعديل موظف في فرع آخر"})
		return
	}
	var req struct {
		WorkStatus string `json:"work_status" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "يرجى تحديد حالة الموظف"})
		return
	}
	if err := h.svc.SetWorkStatus(c.Request.Context(), id, req.WorkStatus); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"message":     "تم تحديث حالة الموظف بنجاح",
		"work_status": strings.ToUpper(strings.TrimSpace(req.WorkStatus)),
	})
}

func (h *EmployeeHandler) BatchSetOilChange(c *gin.Context) {
	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	if isEmpVal, ok := c.Get("is_employee"); ok {
		if b, okBool := isEmpVal.(bool); okBool && b {
			c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح للموظفين بإجراء هذا التعديل"})
			return
		}
	}
	if strings.EqualFold(scope.Role, "DRIVER") || strings.EqualFold(scope.Role, "EMPLOYEE") {
		c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح للسائقين بإجراء هذا التعديل"})
		return
	}

	var req BatchOilSetupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}

	if len(req.Entries) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "قائمة الموظفين لا يمكن أن تكون فارغة"})
		return
	}

	seenIDs := make(map[uuid.UUID]bool, len(req.Entries))
	for _, entry := range req.Entries {
		id, err := uuid.Parse(entry.EmployeeID)
		if err != nil || id == uuid.Nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "معرف الموظف غير صالح في القائمة"})
			return
		}
		if math.IsNaN(entry.LastOilChangeDistance) || math.IsInf(entry.LastOilChangeDistance, 0) || entry.LastOilChangeDistance < 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "مسافة غيار الزيت غير صالحة"})
			return
		}
		if seenIDs[id] {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("تكرار معرف الموظف %s في نفس الطلب غير مسموح به", entry.EmployeeID)})
			return
		}
		seenIDs[id] = true

		emp, err := h.svc.FindByID(c.Request.Context(), id)
		if err != nil || !scope.AllowsBranch(emp.BranchID) {
			c.JSON(http.StatusNotFound, gin.H{"error": "أحد الموظفين في القائمة غير موجود"})
			return
		}
	}

	count, err := h.svc.BatchSetOilChange(c.Request.Context(), req)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في تحديث مسافات غيار الزيت"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": fmt.Sprintf("تم تحديث مسافات غيار الزيت لـ %d موظف بنجاح", count),
		"count":   count,
	})
}

func (h *EmployeeHandler) ChangeMyPassword(c *gin.Context) {
	empIDVal, exists := c.Get("employee_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "غير مصرح"})
		return
	}
	empID, _ := empIDVal.(uuid.UUID)

	var req ChangePasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}

	if err := h.svc.ChangePassword(c.Request.Context(), empID, req.OldPassword, req.NewPassword); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	middleware.InvalidateAuthCache(empID)
	c.JSON(http.StatusOK, gin.H{"message": "تم تغيير كلمة المرور بنجاح"})
}

func (h *EmployeeHandler) SetMyPhone(c *gin.Context) {
	empIDVal, exists := c.Get("employee_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "غير مصرح"})
		return
	}
	empID, _ := empIDVal.(uuid.UUID)

	var req SetPhoneRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "رقم الهاتف مطلوب"})
		return
	}

	if err := h.svc.SetPhone(c.Request.Context(), empID, req.Phone); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "تم تحديث رقم الهاتف بنجاح"})
}

func (h *EmployeeHandler) SetMyLocalizedName(c *gin.Context) {
	empIDVal, exists := c.Get("employee_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "غير مصرح"})
		return
	}
	empID, _ := empIDVal.(uuid.UUID)

	var req SetLocalizedNameRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "الاسم واللغة مطلوبان"})
		return
	}

	updatedJSON, err := h.svc.SetLocalizedName(c.Request.Context(), empID, req.Language, req.Name)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":         "تم حفظ الاسم بنجاح",
		"localized_names": updatedJSON,
	})
}

func (h *EmployeeHandler) UpdateMyProfile(c *gin.Context) {
	empIDVal, exists := c.Get("employee_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "غير مصرح"})
		return
	}
	empID, _ := empIDVal.(uuid.UUID)

	var req UpdateMyProfileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}

	emp, err := h.svc.UpdateMyProfile(c.Request.Context(), empID, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	middleware.InvalidateAuthCache(empID)
	c.JSON(http.StatusOK, gin.H{
		"message":  "تم تحديث البيانات بنجاح",
		"employee": emp,
	})
}

func (h *EmployeeHandler) SetMyLocation(c *gin.Context) {
	empIDVal, exists := c.Get("employee_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "غير مصرح"})
		return
	}
	empID, _ := empIDVal.(uuid.UUID)

	var req UpdateLocationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "إحداثيات الموقع مطلوبة"})
		return
	}
	req.ClientIP = extractRealClientIP(c)

	if err := h.svc.UpdateLocation(c.Request.Context(), empID, req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "تم تحديث الموقع بنجاح"})
}

// SetMyLocationBatch ingests batched GPS route points directly into NoSQL (zero PostgreSQL writes).
func (h *EmployeeHandler) SetMyLocationBatch(c *gin.Context) {
	empIDVal, exists := c.Get("employee_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "غير مصرح"})
		return
	}
	empID, _ := empIDVal.(uuid.UUID)

	var req BatchLocationRequest
	if err := c.ShouldBindJSON(&req); err != nil || len(req.Points) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "نقاط الموقع مطلوبة"})
		return
	}
	req.ClientIP = extractRealClientIP(c)
	distKm, accepted, err := h.svc.AppendLocationBatch(c.Request.Context(), empID, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "تعذر حفظ نقاط خط السير"})
		return
	}
	if last := req.Points[len(req.Points)-1]; !math.IsNaN(last.Lat) && !math.IsNaN(last.Lng) {
		ts := last.TS
		if ts <= 0 {
			ts = time.Now().Unix()
		}
		_ = cache.Default().SetLocation(c.Request.Context(), empID.String(), last.Lat, last.Lng, ts, 30*time.Minute)
	}
	c.JSON(http.StatusOK, gin.H{
		"gps_distance_km": distKm,
		"accepted_points": accepted,
	})
}

func (h *EmployeeHandler) GetGatherings(c *gin.Context) {
	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}
	var branchFilter *uuid.UUID
	if !scope.IsGlobal || scope.BranchID != nil {
		branchFilter = scope.BranchID
	}
	zones, err := h.svc.GetGatherings(c.Request.Context(), branchFilter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في تحليل التجمعات"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": zones})
}

func (h *EmployeeHandler) GetEmployeeRoute(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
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
	if err != nil || emp == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "الموظف غير موجود"})
		return
	}
	if !scope.AllowsBranch(emp.BranchID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح بعرض خط سير موظف في فرع آخر"})
		return
	}
	sessionID := strings.TrimSpace(c.Query("session_id"))
	route, err := h.svc.GetEmployeeRoute(c.Request.Context(), id, sessionID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في جلب خط السير"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": route})
}

func extractRealClientIP(c *gin.Context) string {
	return strings.TrimSpace(c.ClientIP())
}

func (h *EmployeeHandler) GetLocations(c *gin.Context) {
	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}
	var branchFilter *uuid.UUID
	if !scope.IsGlobal || scope.BranchID != nil {
		branchFilter = scope.BranchID
	}
	locations, err := h.svc.GetLocations(c.Request.Context(), branchFilter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في جلب مواقع الموظفين"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": locations})
}

func (h *EmployeeHandler) SetPhone(c *gin.Context) {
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

	existingEmp, err := h.svc.FindByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "الموظف غير موجود"})
		return
	}
	if !scope.AllowsBranch(existingEmp.BranchID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "لا تملك صلاحية تعديل موظف في فرع آخر"})
		return
	}

	var req SetPhoneRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "رقم الهاتف مطلوب"})
		return
	}

	if err := h.svc.SetPhone(c.Request.Context(), id, req.Phone); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "تم تحديث رقم الهاتف بنجاح"})
}

func (h *EmployeeHandler) ResetPassword(c *gin.Context) {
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

	existingEmp, err := h.svc.FindByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "الموظف غير موجود"})
		return
	}
	if !scope.AllowsBranch(existingEmp.BranchID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "لا تملك صلاحية تعديل موظف في فرع آخر"})
		return
	}

	callerRole := strings.TrimSpace(c.GetString("admin_role"))
	if callerRole == "" {
		callerRole = scope.Role
	}
	if err := h.svc.CheckPasswordResetAllowed(c.Request.Context(), id, callerRole); err != nil {
		if errors.Is(err, ErrResetPasswordForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
			return
		}
		if errors.Is(err, ErrEmployeeNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	var req struct {
		Password    string `json:"password"`
		NewPassword string `json:"new_password"`
	}
	_ = c.ShouldBindJSON(&req)
	pwd := req.Password
	if pwd == "" {
		pwd = req.NewPassword
	}

	if err := h.svc.ResetPassword(c.Request.Context(), id, pwd); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Immediately invalidate cached auth session so the employee is logged out on next request
	middleware.InvalidateAuthCache(id)

	c.JSON(http.StatusOK, gin.H{"message": "تم إعادة تعيين كلمة المرور بنجاح"})
}
