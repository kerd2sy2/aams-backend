package fleet

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"delivery-backend/pkg/middleware"
)

type VehicleHandler struct {
	vehicleService VehicleService
	auditService   IAuditContract
}

func NewVehicleHandler(vehicleService VehicleService, auditService IAuditContract) *VehicleHandler {
	return &VehicleHandler{
		vehicleService: vehicleService,
		auditService:   auditService,
	}
}

func (h *VehicleHandler) Create(c *gin.Context) {
	var req CreateVehicleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة: " + err.Error()})
		return
	}

	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	if !scope.IsGlobal {
		req.BranchID = scope.BranchID
	} else if req.BranchID == nil && scope.BranchID != nil {
		req.BranchID = scope.BranchID
	}

	vehicle, err := h.vehicleService.Create(c.Request.Context(), req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if h.auditService != nil {
		adminName, _ := c.Get("admin_name")
		adminStr := "System"
		if adminName != nil {
			adminStr = adminName.(string)
		}
		_ = h.auditService.LogAction(c.Request.Context(), adminStr, "إضافة دباب/مركبة", fmt.Sprintf("تمت إضافة الدباب رقم اللوحة %s", vehicle.PlateNumber), c.ClientIP(), vehicle.BranchID)
	}

	c.JSON(http.StatusCreated, vehicle)
}

func (h *VehicleHandler) Update(c *gin.Context) {
	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف المركبة غير صالح"})
		return
	}

	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	existingVehicle, err := h.vehicleService.GetByID(c.Request.Context(), id)
	if err != nil || !scope.AllowsBranch(existingVehicle.Vehicle.BranchID) {
		c.JSON(http.StatusNotFound, gin.H{"error": "المركبة غير موجودة"})
		return
	}

	var req UpdateVehicleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات المركبة غير صالحة"})
		return
	}

	if !scope.IsGlobal && req.BranchID != nil && !scope.AllowsBranch(req.BranchID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "غير مصرح بنقل المركبة إلى فرع آخر"})
		return
	}

	vehicle, err := h.vehicleService.Update(c.Request.Context(), id, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if h.auditService != nil {
		adminName, _ := c.Get("admin_name")
		adminStr := "System"
		if adminName != nil {
			adminStr = adminName.(string)
		}
		_ = h.auditService.LogAction(c.Request.Context(), adminStr, "تعديل دباب/مركبة", fmt.Sprintf("تم تعديل بيانات الدباب رقم اللوحة %s", vehicle.PlateNumber), c.ClientIP(), vehicle.BranchID)
	}

	c.JSON(http.StatusOK, vehicle)
}

func (h *VehicleHandler) Delete(c *gin.Context) {
	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف المركبة غير صالح"})
		return
	}

	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	existingVehicle, err := h.vehicleService.GetByID(c.Request.Context(), id)
	if err != nil || !scope.AllowsBranch(existingVehicle.Vehicle.BranchID) {
		c.JSON(http.StatusNotFound, gin.H{"error": "المركبة غير موجودة"})
		return
	}

	if err := h.vehicleService.Delete(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في حذف المركبة"})
		return
	}

	if h.auditService != nil {
		adminName, _ := c.Get("admin_name")
		adminStr := "System"
		if adminName != nil {
			adminStr = adminName.(string)
		}
		_ = h.auditService.LogAction(c.Request.Context(), adminStr, "حذف دباب/مركبة", fmt.Sprintf("تم حذف المركبة معرف %s", idStr), c.ClientIP(), nil)
	}

	c.JSON(http.StatusOK, gin.H{"message": "تم حذف المركبة بنجاح"})
}

func (h *VehicleHandler) GetByID(c *gin.Context) {
	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف المركبة غير صالح"})
		return
	}

	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	vehicle, err := h.vehicleService.GetByID(c.Request.Context(), id)
	if err != nil || !scope.AllowsBranch(vehicle.Vehicle.BranchID) {
		c.JSON(http.StatusNotFound, gin.H{"error": "المركبة غير موجودة"})
		return
	}

	c.JSON(http.StatusOK, vehicle)
}

func (h *VehicleHandler) GetAll(c *gin.Context) {
	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	var filter VehicleFilter
	if err := c.ShouldBindQuery(&filter); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معاملات بحث غير صالحة"})
		return
	}

	if filter.BranchIDStr != "" {
		if parsedID, err := uuid.Parse(strings.TrimSpace(filter.BranchIDStr)); err == nil {
			filter.BranchID = &parsedID
		}
	}

	if !scope.IsGlobal {
		filter.BranchID = scope.BranchID
	}

	vehicles, total, err := h.vehicleService.GetAll(c.Request.Context(), filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل في جلب قائمة المركبات"})
		return
	}

	limit := filter.Limit
	if limit <= 0 && filter.PageSize > 0 {
		limit = filter.PageSize
	}
	if limit <= 0 {
		limit = 50
	}

	c.JSON(http.StatusOK, gin.H{
		"data":  vehicles,
		"total": total,
		"page":  filter.Page,
		"limit": limit,
	})
}

// SearchByPlate searches vehicles within caller's branch scope by 3+ plate digits for supervisor bike selection.
func (h *VehicleHandler) SearchByPlate(c *gin.Context) {
	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	raw := strings.TrimSpace(c.Query("q"))
	var digits strings.Builder
	for _, r := range raw {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		} else if r >= '٠' && r <= '٩' {
			digits.WriteRune('0' + (r - '٠'))
		}
	}
	d := digits.String()
	if len(d) < 3 {
		c.JSON(http.StatusOK, gin.H{"data": []VehicleResponse{}})
		return
	}

	var branchFilter *uuid.UUID
	if !scope.IsGlobal {
		branchFilter = scope.BranchID
	}

	vehicles, err := h.vehicleService.SearchByPlateDigits(c.Request.Context(), d, branchFilter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "فشل البحث عن الدباب"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": vehicles})
}

func (h *VehicleHandler) CheckKM(c *gin.Context) {
	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	plate := strings.TrimSpace(c.Query("plate"))
	if plate == "" {
		plate = strings.TrimSpace(c.Query("motorcycle_number"))
	}
	if plate == "" {
		plate = strings.TrimSpace(c.Query("plate_number"))
	}
	if plate == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "رقم اللوحة مطلوب"})
		return
	}

	vehicle, err := h.vehicleService.GetByPlateNumber(c.Request.Context(), plate)
	if err == nil && vehicle != nil && scope.AllowsBranch(vehicle.BranchID) {
		c.JSON(http.StatusOK, gin.H{
			"plate_number":       plate,
			"current_km":         vehicle.CurrentKM,
			"is_odometer_broken": vehicle.IsOdometerBroken,
			"vehicle_type":       vehicle.VehicleType,
			"status":             vehicle.Status,
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"plate_number":       plate,
		"current_km":         0,
		"is_odometer_broken": false,
		"vehicle_type":       "motorcycle",
		"status":             VehicleStatusAvailable,
	})
}

func (h *VehicleHandler) RecordOilChange(c *gin.Context) {
	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "معرف المركبة غير صالح"})
		return
	}

	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	existingVehicle, err := h.vehicleService.GetByID(c.Request.Context(), id)
	if err != nil || !scope.AllowsBranch(existingVehicle.Vehicle.BranchID) {
		c.JSON(http.StatusNotFound, gin.H{"error": "المركبة غير موجودة"})
		return
	}

	adminName := c.GetString("admin_name")
	if adminName == "" {
		adminName = c.GetString("user_name")
	}
	if adminName == "" {
		adminName = "المشرف"
	}

	if err := h.vehicleService.RecordOilChange(c.Request.Context(), id, adminName); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if h.auditService != nil {
		_ = h.auditService.LogAction(c.Request.Context(), adminName, "تغيير زيت للمركبة", fmt.Sprintf("تم تسجيل تغيير زيت للمركبة %s وخصمه من المخزن", existingVehicle.Vehicle.PlateNumber), c.ClientIP(), existingVehicle.Vehicle.BranchID)
	}

	c.JSON(http.StatusOK, gin.H{"message": "تم تسجيل تغيير الزيت وخصمه من المخزن بنجاح"})
}
