package employee

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func parseAssignedAppsForSync(assignedAppsJSON, legacyAppType, legacyAppID string) map[string]string {
	out := make(map[string]string)
	raw := strings.TrimSpace(assignedAppsJSON)
	if strings.HasPrefix(raw, "{") {
		var parsed map[string]string
		if err := json.Unmarshal([]byte(raw), &parsed); err == nil {
			for k, v := range parsed {
				app := normalizeAppKeyForSync(k)
				code := strings.TrimSpace(v)
				if app != "" && code != "" {
					out[app] = code
				}
			}
		}
	}
	if app := normalizeAppKeyForSync(legacyAppType); app != "" {
		if code := strings.TrimSpace(legacyAppID); code != "" {
			if _, exists := out[app]; !exists {
				out[app] = code
			}
		}
	}
	return out
}

func normalizeAppKeyForSync(raw string) string {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.Contains(v, "ninja") || strings.Contains(v, "نينجا"):
		return "NINJA"
	case strings.Contains(v, "keeta") || strings.Contains(v, "كيتا"):
		return "KEETA"
	case strings.Contains(v, "hunger") || strings.Contains(v, "هنجر") || strings.Contains(v, "هنقر"):
		return "HUNGER"
	default:
		return ""
	}
}

// syncIdentifierAssignmentsTx records exact timestamped handover logs in identifier_assignments.
func syncIdentifierAssignmentsTx(
	ctx context.Context,
	db *gorm.DB,
	empID uuid.UUID,
	empName string,
	oldAssigned, oldType, oldID string,
	newAssigned, newType, newID string,
) {
	oldMap := parseAssignedAppsForSync(oldAssigned, oldType, oldID)
	newMap := parseAssignedAppsForSync(newAssigned, newType, newID)
	now := time.Now().UTC()

	// 1. Close any removed or replaced assignments for this employee
	for app, oldCode := range oldMap {
		if newCode, stillHas := newMap[app]; !stillHas || newCode != oldCode {
			_ = db.WithContext(ctx).Exec(
				`UPDATE identifier_assignments SET ended_at = ? WHERE employee_id = ? AND identifier_code = ? AND ended_at IS NULL`,
				now, empID.String(), oldCode,
			).Error
		}
	}

	// 2. Open new assignments (closing any previous holder on that code)
	for app, newCode := range newMap {
		if oldCode, hadSame := oldMap[app]; hadSame && oldCode == newCode {
			// Ensure an open record exists even if linked before tracking started
			var cnt int64
			_ = db.WithContext(ctx).Table("identifier_assignments").
				Where("employee_id = ? AND identifier_code = ? AND ended_at IS NULL", empID.String(), newCode).
				Count(&cnt).Error
			if cnt > 0 {
				continue
			}
		}
		// Close previous holder of this identifier code
		_ = db.WithContext(ctx).Exec(
			`UPDATE identifier_assignments SET ended_at = ? WHERE identifier_code = ? AND ended_at IS NULL`,
			now, newCode,
		).Error
		// Insert new handover record
		_ = db.WithContext(ctx).Exec(
			`INSERT INTO identifier_assignments (id, identifier_code, app_name, employee_id, employee_name, started_at, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?)`,
			uuid.New().String(), newCode, app, empID.String(), empName, now, now,
		).Error
	}
}
