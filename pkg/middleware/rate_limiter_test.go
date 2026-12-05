package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestStrictLoginLimiter_EnforcesOnLoopbackIP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/login", StrictLoginLimiter(), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	blocked := false
	for i := 0; i < 130; i++ {
		req := httptest.NewRequest(http.MethodPost, "/login", nil)
		req.RemoteAddr = "127.0.0.1:12345"
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code == http.StatusTooManyRequests {
			blocked = true
			break
		}
	}
	if !blocked {
		t.Fatalf("expected StrictLoginLimiter to throttle repeated requests even from 127.0.0.1")
	}
}

func TestRateLimiter_EnforcesOnLoopbackIP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/limited", RateLimiter(3, 60_000_000_000), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	blocked := false
	for i := 0; i < 5; i++ {
		req := httptest.NewRequest(http.MethodGet, "/limited", nil)
		req.RemoteAddr = "127.0.0.1:54321"
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code == http.StatusTooManyRequests {
			blocked = true
			break
		}
	}
	if !blocked {
		t.Fatalf("expected RateLimiter to enforce limits on loopback IP 127.0.0.1")
	}
}
