package work

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type myIdentifierDTO struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	AppName  string `json:"app_name"`
	ImageURL string `json:"image_url,omitempty"`
}

// GetMyIdentifiers returns the authenticated employee's own assigned identifier names & photos.
func (m *Module) GetMyIdentifiers(c *gin.Context) {
	if m.db == nil {
		c.JSON(http.StatusOK, gin.H{"data": []myIdentifierDTO{}})
		return
	}

	var empID uuid.UUID
	for _, key := range []string{"employee_id", "user_id"} {
		if v, ok := c.Get(key); ok && v != nil {
			switch id := v.(type) {
			case uuid.UUID:
				if id != uuid.Nil {
					empID = id
				}
			case string:
				if parsed, err := uuid.Parse(strings.TrimSpace(id)); err == nil && parsed != uuid.Nil {
					empID = parsed
				}
			}
			if empID != uuid.Nil {
				break
			}
		}
	}

	if empID == uuid.Nil {
		c.JSON(http.StatusOK, gin.H{"data": []myIdentifierDTO{}})
		return
	}

	var emp struct {
		AssignedApps    string `gorm:"column:assigned_apps"`
		ApplicationID   string `gorm:"column:application_id"`
		ApplicationType string `gorm:"column:application_type"`
	}
	if err := m.db.WithContext(c.Request.Context()).
		Table("employees").
		Select("assigned_apps, application_id, application_type").
		Where("id = ?", empID.String()).
		Scan(&emp).Error; err != nil {
		c.JSON(http.StatusOK, gin.H{"data": []myIdentifierDTO{}})
		return
	}

	codeSet := make(map[string]struct{})
	addCode := func(raw string) {
		clean := strings.TrimSpace(raw)
		if clean != "" {
			codeSet[clean] = struct{}{}
		}
	}

	rawAssigned := strings.TrimSpace(emp.AssignedApps)
	if strings.HasPrefix(rawAssigned, "{") {
		var obj map[string]interface{}
		if err := json.Unmarshal([]byte(rawAssigned), &obj); err == nil {
			for _, v := range obj {
				switch val := v.(type) {
				case string:
					addCode(val)
				case map[string]interface{}:
					if s, ok := val["app_id"].(string); ok {
						addCode(s)
					} else if s, ok := val["id"].(string); ok {
						addCode(s)
					}
				}
			}
		}
	} else if strings.HasPrefix(rawAssigned, "[") {
		var arr []map[string]interface{}
		if err := json.Unmarshal([]byte(rawAssigned), &arr); err == nil {
			for _, item := range arr {
				if s, ok := item["app_id"].(string); ok {
					addCode(s)
				} else if s, ok := item["id"].(string); ok {
					addCode(s)
				}
			}
		}
	}
	addCode(emp.ApplicationID)

	if len(codeSet) == 0 {
		c.JSON(http.StatusOK, gin.H{"data": []myIdentifierDTO{}})
		return
	}

	codes := make([]string, 0, len(codeSet))
	for code := range codeSet {
		codes = append(codes, code)
	}

	var rows []myIdentifierDTO
	_ = m.db.WithContext(c.Request.Context()).
		Table("identifiers").
		Select("code, name, app_name, image_url").
		Where("deleted_at IS NULL AND (code IN ? OR name IN ?)", codes, codes).
		Find(&rows).Error

	if rows == nil {
		rows = []myIdentifierDTO{}
	}
	c.JSON(http.StatusOK, gin.H{"data": rows})
}
