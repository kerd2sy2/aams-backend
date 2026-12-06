package work

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type MyIdentifierDTO struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	AppName  string `json:"app_name"`
	ImageURL string `json:"image_url,omitempty"`
}

// GetMyIdentifiers returns the authenticated employee's own assigned identifier names & photos.
func (h *WorkHandler) GetMyIdentifiers(c *gin.Context) {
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
		c.JSON(http.StatusOK, gin.H{"data": []MyIdentifierDTO{}})
		return
	}

	rows, err := h.svc.GetMyIdentifiers(c.Request.Context(), empID)
	if err != nil || rows == nil {
		rows = []MyIdentifierDTO{}
	}
	c.JSON(http.StatusOK, gin.H{"data": rows})
}
