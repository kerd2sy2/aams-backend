package middleware

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"

	"delivery-backend/pkg/cache"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

// maxRateLimiterEntries bounds the in-memory visitor map size so IP spray
// attacks cannot exhaust RAM between periodic cleanup sweeps.
const maxRateLimiterEntries = 50000

const redisRateLimitTimeout = 300 * time.Millisecond

var rateLimitLuaScript = redis.NewScript(`
local c = redis.call('INCR', KEYS[1])
if c == 1 then
	redis.call('PEXPIRE', KEYS[1], ARGV[1])
end
local pttl = redis.call('PTTL', KEYS[1])
if pttl < 0 then
	redis.call('PEXPIRE', KEYS[1], ARGV[1])
	pttl = tonumber(ARGV[1])
end
return {c, pttl}
`)

type visitor struct {
	count       int
	windowStart time.Time
	lastSeen    time.Time
}

func retryAfterSeconds(d time.Duration) string {
	secs := int(math.Ceil(d.Seconds()))
	if secs < 1 {
		secs = 1
	}
	return strconv.Itoa(secs)
}

func allowRedis(reqCtx context.Context, redisKey string, maxReq int, window time.Duration) (allowed bool, retryAfter time.Duration, ok bool) {
	if !cache.IsRedisEnabled() {
		return false, 0, false
	}
	client := cache.RedisClient()
	if client == nil {
		return false, 0, false
	}

	if reqCtx == nil {
		reqCtx = context.Background()
	}
	ctx, cancel := context.WithTimeout(reqCtx, redisRateLimitTimeout)
	defer cancel()

	windowMs := window.Milliseconds()
	if windowMs < 1 {
		windowMs = 1
	}

	res, err := rateLimitLuaScript.Run(ctx, client, []string{redisKey}, windowMs).Int64Slice()
	if err != nil || len(res) < 2 {
		return false, 0, false
	}

	count := res[0]
	pttlMs := res[1]
	if count <= int64(maxReq) {
		return true, 0, true
	}

	remaining := time.Duration(pttlMs) * time.Millisecond
	if remaining < time.Second {
		remaining = time.Second
	}
	return false, remaining, true
}

func allowRequest(reqCtx context.Context, redisKey string, mu *sync.Mutex, store map[string]*visitor, memKey string, maxReq int, window time.Duration) (bool, time.Duration) {
	if allowed, retryAfter, ok := allowRedis(reqCtx, redisKey, maxReq, window); ok {
		return allowed, retryAfter
	}
	return allowVisitor(mu, store, memKey, maxReq, window)
}

func requestContext(c *gin.Context) context.Context {
	if c != nil && c.Request != nil {
		return c.Request.Context()
	}
	return context.Background()
}

func allowVisitor(mu *sync.Mutex, store map[string]*visitor, ip string, maxReq int, window time.Duration) (bool, time.Duration) {
	now := time.Now()
	mu.Lock()
	defer mu.Unlock()

	v, exists := store[ip]
	if !exists {
		if len(store) >= maxRateLimiterEntries {
			// Opportunistically evict expired entries before rejecting overflow keys.
			for k, entry := range store {
				if now.Sub(entry.windowStart) > window || now.Sub(entry.lastSeen) > window {
					delete(store, k)
				}
			}
			if len(store) >= maxRateLimiterEntries {
				return false, window
			}
		}
		store[ip] = &visitor{count: 1, windowStart: now, lastSeen: now}
		return true, 0
	}

	// Reset counter strictly when the fixed window starting at windowStart expires.
	if now.Sub(v.windowStart) > window {
		v.count = 1
		v.windowStart = now
		v.lastSeen = now
		return true, 0
	}

	v.count++
	v.lastSeen = now
	if v.count <= maxReq {
		return true, 0
	}

	remaining := window - now.Sub(v.windowStart)
	if remaining < time.Second {
		remaining = time.Second
	}
	return false, remaining
}

// RateLimiter returns a Gin middleware that limits requests per IP address.
// maxRequests: maximum number of requests allowed within the window duration.
// window: the fixed time window before counters reset.
func RateLimiter(maxRequests int, window time.Duration) gin.HandlerFunc {
	var (
		mu       sync.Mutex
		visitors = make(map[string]*visitor)
	)

	// Clean up expired visitors every minute
	go func() {
		for {
			time.Sleep(time.Minute)
			mu.Lock()
			for ip, v := range visitors {
				if time.Since(v.lastSeen) > window {
					delete(visitors, ip)
				}
			}
			mu.Unlock()
		}
	}()

	return func(c *gin.Context) {
		ip := c.ClientIP()
		if ip == "" {
			ip = "unknown"
		}

		redisKey := fmt.Sprintf("rl:ip:%d:%d:%s", maxRequests, window.Milliseconds(), ip)
		if allowed, retryAfter := allowRequest(requestContext(c), redisKey, &mu, visitors, ip, maxRequests, window); !allowed {
			c.Header("Retry-After", retryAfterSeconds(retryAfter))
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"error": "تم تجاوز الحد المسموح من الطلبات. حاول مرة أخرى لاحقاً",
			})
			return
		}

		c.Next()
	}
}

// StrictLoginLimiter is a rate limiter for the login endpoint.
// Tuned for shared carrier CGNAT / branch Wi-Fi across high-concurrency rollouts.
func StrictLoginLimiter() gin.HandlerFunc {
	var (
		mu       sync.Mutex
		attempts = make(map[string]*visitor)
	)
	const window = 5 * time.Minute
	const maxAttempts = 30

	go func() {
		for {
			time.Sleep(5 * time.Minute)
			mu.Lock()
			for ip, v := range attempts {
				if time.Since(v.lastSeen) > window {
					delete(attempts, ip)
				}
			}
			mu.Unlock()
		}
	}()

	return func(c *gin.Context) {
		ip := c.ClientIP()
		if ip == "" {
			ip = "unknown"
		}

		redisKey := fmt.Sprintf("rl:login:%s", ip)
		if allowed, retryAfter := allowRequest(requestContext(c), redisKey, &mu, attempts, ip, maxAttempts, window); !allowed {
			c.Header("Retry-After", retryAfterSeconds(retryAfter))
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"error": "تم تجاوز عدد محاولات تسجيل الدخول المسموحة. يرجى الانتظار قليلاً والمحاولة لاحقاً.",
			})
			return
		}

		c.Next()
	}
}

// RefreshTokenLimiter limits token refresh & OAuth token requests per IP.
func RefreshTokenLimiter() gin.HandlerFunc {
	return RateLimiter(60, 5*time.Minute)
}

// UserRateLimiter limits expensive per-user endpoints (e.g., Gemini Vision OCR) by authenticated user ID (falling back to IP).
func UserRateLimiter(maxRequests int, window time.Duration) gin.HandlerFunc {
	var (
		mu       sync.Mutex
		visitors = make(map[string]*visitor)
	)
	go func() {
		for {
			time.Sleep(5 * time.Minute)
			mu.Lock()
			for k, v := range visitors {
				if time.Since(v.lastSeen) > window {
					delete(visitors, k)
				}
			}
			mu.Unlock()
		}
	}()
	return func(c *gin.Context) {
		key := c.ClientIP()
		if key == "" {
			key = "unknown"
		}
		if empID, ok := c.Get("employee_id"); ok && empID != nil {
			key = "emp:" + stringFromAny(empID)
		} else if adminID, ok := c.Get("admin_id"); ok && adminID != nil {
			key = "adm:" + stringFromAny(adminID)
		}
		redisKey := fmt.Sprintf("rl:user:%d:%d:%s", maxRequests, window.Milliseconds(), key)
		if allowed, retryAfter := allowRequest(requestContext(c), redisKey, &mu, visitors, key, maxRequests, window); !allowed {
			c.Header("Retry-After", retryAfterSeconds(retryAfter))
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"error": "تم تجاوز الحد المسموح لهذه العملية. يرجى المحاولة لاحقاً.",
			})
			return
		}
		c.Next()
	}
}

func stringFromAny(v interface{}) string {
	type stringer interface{ String() string }
	if s, ok := v.(stringer); ok {
		return s.String()
	}
	if s, ok := v.(string); ok {
		return s
	}
	return "unknown"
}
