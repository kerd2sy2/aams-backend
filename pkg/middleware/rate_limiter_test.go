package middleware

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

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
			retryAfter := rec.Header().Get("Retry-After")
			if secs, err := strconv.Atoi(retryAfter); err != nil || secs < 1 {
				t.Fatalf("expected valid Retry-After header >= 1 on 429, got %q", retryAfter)
			}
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
	r.GET("/limited", RateLimiter(3, 60*time.Second), func(c *gin.Context) {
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
			retryAfter := rec.Header().Get("Retry-After")
			secs, err := strconv.Atoi(retryAfter)
			if err != nil || secs < 1 || secs > 60 {
				t.Fatalf("expected Retry-After header in [1, 60] on 429, got %q", retryAfter)
			}
			break
		}
	}
	if !blocked {
		t.Fatalf("expected RateLimiter to enforce limits on loopback IP 127.0.0.1")
	}
}

func TestUserRateLimiter_EnforcesPerUserAndSetsRetryAfter(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if emp := c.GetHeader("X-Test-Emp"); emp != "" {
			c.Set("employee_id", emp)
		}
		c.Next()
	})
	r.POST("/ocr", UserRateLimiter(2, 30*time.Second), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	// First two requests for emp-1 succeed.
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/ocr", nil)
		req.RemoteAddr = "10.0.0.10:1111"
		req.Header.Set("X-Test-Emp", "emp-1")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected request %d for emp-1 to succeed, got %d", i+1, rec.Code)
		}
	}

	// Third request for emp-1 must be throttled with a valid Retry-After header.
	reqBlocked := httptest.NewRequest(http.MethodPost, "/ocr", nil)
	reqBlocked.RemoteAddr = "10.0.0.10:1111"
	reqBlocked.Header.Set("X-Test-Emp", "emp-1")
	recBlocked := httptest.NewRecorder()
	r.ServeHTTP(recBlocked, reqBlocked)
	if recBlocked.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 for emp-1 on 3rd request, got %d", recBlocked.Code)
	}
	retryAfter := recBlocked.Header().Get("Retry-After")
	secs, err := strconv.Atoi(retryAfter)
	if err != nil || secs < 1 || secs > 30 {
		t.Fatalf("expected Retry-After header in [1, 30] on 429, got %q", retryAfter)
	}

	// Different user from same IP must still be allowed.
	reqOther := httptest.NewRequest(http.MethodPost, "/ocr", nil)
	reqOther.RemoteAddr = "10.0.0.10:1111"
	reqOther.Header.Set("X-Test-Emp", "emp-2")
	recOther := httptest.NewRecorder()
	r.ServeHTTP(recOther, reqOther)
	if recOther.Code != http.StatusOK {
		t.Fatalf("expected emp-2 to remain allowed, got %d", recOther.Code)
	}
}
