package target

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestTargetReadRoutes_RejectDriverRole(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("admin_role", "DRIVER")
		c.Set("is_employee", true)
		c.Next()
	})

	mod := &Module{Handler: &TargetHandler{}}
	api := r.Group("/api/v1")
	mod.RegisterRoutes(api)

	for _, path := range []string{
		"/api/v1/target/dashboard",
		"/api/v1/target/identifiers",
		"/api/v1/target/drivers",
		"/api/v1/target/alerts",
		"/api/v1/target/batches",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden for DRIVER on %s, got %d", path, rec.Code)
		}
	}
}
