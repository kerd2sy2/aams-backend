package target

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func (r *gormTargetRepository) FindIdentifierByID(ctx context.Context, id uuid.UUID) (*Identifier, error) {
	var ident Identifier
	if err := r.db.WithContext(ctx).Preload("Drivers").First(&ident, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &ident, nil
}

func (r *gormTargetRepository) FindIdentifierByNameAndApp(ctx context.Context, name, appName string) (*Identifier, error) {
	var ident Identifier
	name = strings.TrimSpace(name)
	appName = strings.TrimSpace(appName)
	q := r.db.WithContext(ctx).Where("TRIM(LOWER(name)) = TRIM(LOWER(?))", name)
	if appName != "" {
		q = q.Where("TRIM(LOWER(COALESCE(app_name, ''))) = TRIM(LOWER(?))", appName)
	} else {
		q = q.Where("app_name = '' OR app_name IS NULL")
	}
	if err := q.First(&ident).Error; err != nil {
		return nil, err
	}
	return &ident, nil
}

func (r *gormTargetRepository) FindOrCreateIdentifier(ctx context.Context, name, appName string) (*Identifier, error) {
	name = strings.TrimSpace(name)
	appName = strings.TrimSpace(appName)
	ident, err := r.FindIdentifierByNameAndApp(ctx, name, appName)
	if err == nil && ident != nil {
		return ident, nil
	}

	newIdent := Identifier{
		Name:          name,
		AppName:       appName,
		MonthlyTarget: 460,
		DailyTarget:   18,
		IsActive:      true,
	}
	if err := r.db.WithContext(ctx).Create(&newIdent).Error; err != nil {
		return r.FindIdentifierByNameAndApp(ctx, name, appName)
	}
	return &newIdent, nil
}

func (r *gormTargetRepository) FindIdentifierByIDOrCode(ctx context.Context, idOrCode string) (*Identifier, error) {
	clean := strings.TrimSpace(idOrCode)
	if clean == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var ident Identifier
	if parsed, err := uuid.Parse(clean); err == nil {
		if err := r.db.WithContext(ctx).Preload("Drivers").First(&ident, "id = ?", parsed).Error; err == nil {
			return &ident, nil
		}
	}

	lowerClean := strings.ToLower(clean)
	stripped := strings.TrimPrefix(
		strings.TrimPrefix(
			strings.TrimPrefix(
				strings.TrimPrefix(lowerClean, "ninja_"),
				"keeta_",
			),
			"hungerstation_",
		),
		"hunger_",
	)
	err := r.db.WithContext(ctx).Preload("Drivers").
		Where("LOWER(TRIM(code)) = ? OR LOWER(TRIM(code)) = ? OR LOWER(TRIM(name)) = ? OR LOWER(TRIM(name)) = ?", lowerClean, stripped, lowerClean, stripped).
		First(&ident).Error
	if err == nil {
		return &ident, nil
	}

	appName := "NINJA"
	if strings.Contains(lowerClean, "keeta") || strings.Contains(lowerClean, "كيتا") {
		appName = "KEETA"
	} else if strings.Contains(lowerClean, "hunger") || strings.Contains(lowerClean, "هنقر") || strings.Contains(lowerClean, "هنجر") {
		appName = "HUNGER"
	}
	newIdent := Identifier{
		ID:            uuid.New(),
		Name:          clean,
		AppName:       appName,
		Code:          stripped,
		MonthlyTarget: 460,
		DailyTarget:   18,
		IsActive:      true,
		AccountStatus: "ACTIVE",
	}
	if err := r.db.WithContext(ctx).Create(&newIdent).Error; err != nil {
		return nil, err
	}
	return &newIdent, nil
}

func normalizeTargetAppKey(raw string) string {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.Contains(v, "ninja") || strings.Contains(v, "نينجا"):
		return "NINJA"
	case strings.Contains(v, "keeta") || strings.Contains(v, "كيتا"):
		return "KEETA"
	case strings.Contains(v, "hunger") || strings.Contains(v, "هنجر") || strings.Contains(v, "هنقر"):
		return "HUNGER"
	default:
		return strings.ToUpper(strings.TrimSpace(raw))
	}
}

func (r *gormTargetRepository) LinkEmployeeToIdentifierCode(ctx context.Context, idOrCode string, employeeID *string) error {
	return r.LinkEmployeeToIdentifierCodeWithMode(ctx, idOrCode, employeeID, "replace")
}

func (r *gormTargetRepository) LinkEmployeeToIdentifierCodeWithMode(ctx context.Context, idOrCode string, employeeID *string, mode string) error {
	ident, err := r.FindIdentifierByIDOrCode(ctx, idOrCode)
	if err != nil || ident == nil {
		return err
	}

	normMode := strings.ToLower(strings.TrimSpace(mode))
	if normMode == "" {
		normMode = "replace"
	}

	codeToSet := strings.TrimSpace(ident.Code)
	if codeToSet == "" {
		codeToSet = strings.TrimSpace(ident.Name)
	}
	normApp := normalizeTargetAppKey(ident.AppName)
	now := time.Now().UTC()

	type empRow struct {
		ID              uuid.UUID `gorm:"column:id"`
		Name            string    `gorm:"column:name"`
		AssignedApps    string    `gorm:"column:assigned_apps"`
		ApplicationID   string    `gorm:"column:application_id"`
		ApplicationType string    `gorm:"column:application_type"`
	}

	unlinkHolder := func(h empRow) {
		appsMap := map[string]string{}
		if strings.HasPrefix(strings.TrimSpace(h.AssignedApps), "{") {
			_ = json.Unmarshal([]byte(h.AssignedApps), &appsMap)
		}
		changed := false
		for k, v := range appsMap {
			if strings.TrimSpace(v) == codeToSet {
				delete(appsMap, k)
				changed = true
			}
		}
		newAppID := strings.TrimSpace(h.ApplicationID)
		newAppType := strings.TrimSpace(h.ApplicationType)
		if newAppID == codeToSet {
			newAppID = ""
			newAppType = ""
			for k, v := range appsMap {
				if strings.TrimSpace(v) != "" {
					newAppType = k
					newAppID = strings.TrimSpace(v)
					break
				}
			}
			changed = true
		}
		if changed {
			jsonBytes, _ := json.Marshal(appsMap)
			newAssignedJSON := ""
			if len(appsMap) > 0 {
				newAssignedJSON = string(jsonBytes)
			}
			_ = r.db.WithContext(ctx).Table("employees").
				Where("id = ?", h.ID).
				Updates(map[string]interface{}{
					"assigned_apps":    newAssignedJSON,
					"application_id":   newAppID,
					"application_type": newAppType,
				}).Error
		}
	}

	var targetEmpUUID uuid.UUID
	if employeeID != nil && strings.TrimSpace(*employeeID) != "" {
		if parsed, err := uuid.Parse(strings.TrimSpace(*employeeID)); err == nil {
			targetEmpUUID = parsed
		}
	}

	// Mode "remove": unlink ONLY this specific employee from this identifier
	if normMode == "remove" {
		if targetEmpUUID == uuid.Nil {
			return nil
		}
		var target empRow
		if err := r.db.WithContext(ctx).Table("employees").
			Select("id, name, assigned_apps, application_id, application_type").
			Where("id = ? AND deleted_at IS NULL", targetEmpUUID).
			First(&target).Error; err == nil {
			unlinkHolder(target)
		}
		_ = r.db.WithContext(ctx).Exec(
			`UPDATE identifier_assignments SET ended_at = ? WHERE employee_id = ? AND identifier_code = ? AND ended_at IS NULL`,
			now, targetEmpUUID.String(), codeToSet,
		).Error
		return nil
	}

	// Step 1 (only in "replace" mode): Unlink any OTHER employee(s) currently holding this identifier code
	if normMode != "add" {
		var holders []empRow
		_ = r.db.WithContext(ctx).Table("employees").
			Select("id, name, assigned_apps, application_id, application_type").
			Where("deleted_at IS NULL AND (TRIM(application_id) = ? OR assigned_apps LIKE ?)", codeToSet, "%"+codeToSet+"%").
			Find(&holders).Error

		for _, h := range holders {
			if targetEmpUUID != uuid.Nil && h.ID == targetEmpUUID {
				continue
			}
			unlinkHolder(h)
		}

		// Close any open handover record for this identifier code
		_ = r.db.WithContext(ctx).Exec(
			`UPDATE identifier_assignments SET ended_at = ? WHERE identifier_code = ? AND ended_at IS NULL`,
			now, codeToSet,
		).Error
	}

	// If unlinking (empty/nil employee_id), we are done
	if employeeID == nil || strings.TrimSpace(*employeeID) == "" {
		return nil
	}

	empUUID, err := uuid.Parse(strings.TrimSpace(*employeeID))
	if err != nil {
		return nil
	}

	// Step 2: Assign this identifier to the target employee
	var target empRow
	if err := r.db.WithContext(ctx).Table("employees").
		Select("id, name, assigned_apps, application_id, application_type").
		Where("id = ? AND deleted_at IS NULL", empUUID).
		First(&target).Error; err != nil {
		return err
	}

	appsMap := map[string]string{}
	if strings.HasPrefix(strings.TrimSpace(target.AssignedApps), "{") {
		_ = json.Unmarshal([]byte(target.AssignedApps), &appsMap)
	}
	if oldApp := normalizeTargetAppKey(target.ApplicationType); oldApp != "" && strings.TrimSpace(target.ApplicationID) != "" {
		if _, ok := appsMap[oldApp]; !ok {
			appsMap[oldApp] = strings.TrimSpace(target.ApplicationID)
		}
	}
	// If target employee already held a different code on this platform, close its open assignment record
	if prevCode, exists := appsMap[normApp]; exists && strings.TrimSpace(prevCode) != "" && strings.TrimSpace(prevCode) != codeToSet {
		_ = r.db.WithContext(ctx).Exec(
			`UPDATE identifier_assignments SET ended_at = ? WHERE employee_id = ? AND identifier_code = ? AND ended_at IS NULL`,
			now, empUUID.String(), strings.TrimSpace(prevCode),
		).Error
	}
	appsMap[normApp] = codeToSet
	jsonBytes, _ := json.Marshal(appsMap)

	// Explicitly linked identifier becomes the employee's active primary identifier
	newAppID := codeToSet
	newAppType := normApp

	_ = r.db.WithContext(ctx).Table("employees").
		Where("id = ? AND deleted_at IS NULL", empUUID).
		Updates(map[string]interface{}{
			"assigned_apps":    string(jsonBytes),
			"application_id":   newAppID,
			"application_type": newAppType,
		}).Error

	// Record handover assignment in identifier_assignments
	_ = r.db.WithContext(ctx).Exec(
		`INSERT INTO identifier_assignments (id, identifier_code, app_name, employee_id, employee_name, started_at, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		uuid.New().String(), codeToSet, normApp, empUUID.String(), target.Name, now, now,
	).Error

	if target.Name != "" {
		driver, _ := r.FindOrCreateDriver(ctx, target.Name)
		if driver != nil {
			driver.EmployeeID = &empUUID
			_ = r.db.WithContext(ctx).Save(driver).Error
			_ = r.LinkDriverToIdentifier(ctx, ident.ID, driver.ID, time.Now().Format("2006-01-02"))
		}
	}

	return nil
}

func (r *gormTargetRepository) ListIdentifiers(ctx context.Context, search string, isActive *bool) ([]Identifier, error) {
	var list []Identifier
	q := r.db.WithContext(ctx).Model(&Identifier{}).Preload("Drivers")
	if search != "" {
		like := "%" + search + "%"
		q = q.Where("name ILIKE ? OR code ILIKE ? OR app_name ILIKE ?", like, like, like)
	}
	if isActive != nil {
		q = q.Where("is_active = ?", *isActive)
	}
	if err := q.Order("name ASC, app_name ASC").Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (r *gormTargetRepository) CreateIdentifier(ctx context.Context, ident *Identifier) error {
	return r.db.WithContext(ctx).Omit("Drivers", "DailyOrders").Create(ident).Error
}

func (r *gormTargetRepository) UpdateIdentifier(ctx context.Context, ident *Identifier) error {
	return r.db.WithContext(ctx).Model(&Identifier{}).
		Where("id = ?", ident.ID).
		Updates(map[string]interface{}{
			"name":           ident.Name,
			"app_name":       ident.AppName,
			"code":           ident.Code,
			"image_url":      ident.ImageURL,
			"monthly_target": ident.MonthlyTarget,
			"daily_target":   ident.DailyTarget,
			"is_active":      ident.IsActive,
			"account_status": ident.AccountStatus,
			"updated_at":     time.Now(),
		}).Error
}

func (r *gormTargetRepository) DeleteIdentifier(ctx context.Context, id uuid.UUID) error {
	return r.db.WithContext(ctx).Delete(&Identifier{}, "id = ?", id).Error
}

func (r *gormTargetRepository) DeleteAllIdentifiers(ctx context.Context) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		_ = tx.Exec("DELETE FROM target_alerts").Error
		_ = tx.Exec("DELETE FROM daily_orders").Error
		_ = tx.Exec("DELETE FROM identifier_drivers").Error
		_ = tx.Exec("DELETE FROM import_batches").Error
		_ = tx.Unscoped().Where("1 = 1").Delete(&Identifier{}).Error
		return tx.Unscoped().Where("1 = 1").Delete(&Driver{}).Error
	})
}

