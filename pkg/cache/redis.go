package cache

import (
	"context"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	defaultRedisAddr        = "127.0.0.1:6379"
	defaultRedisPingTimeout = 500 * time.Millisecond
)

var (
	redisMu      sync.RWMutex
	redisClient  *redis.Client
	redisEnabled bool
)

func resolveRedisOptions(addr string) (*redis.Options, error) {
	target := strings.TrimSpace(addr)
	if target == "" {
		if envURL := strings.TrimSpace(os.Getenv("REDIS_URL")); envURL != "" {
			target = envURL
		} else if envAddr := strings.TrimSpace(os.Getenv("REDIS_ADDR")); envAddr != "" {
			target = envAddr
		} else {
			target = defaultRedisAddr
		}
	}

	var opts *redis.Options
	if strings.HasPrefix(target, "redis://") || strings.HasPrefix(target, "rediss://") || strings.HasPrefix(target, "unix://") {
		parsed, err := redis.ParseURL(target)
		if err != nil {
			return nil, err
		}
		opts = parsed
	} else {
		if !strings.Contains(target, ":") {
			target += ":6379"
		}
		opts = &redis.Options{
			Addr: target,
		}
	}

	if opts.DialTimeout <= 0 {
		opts.DialTimeout = defaultRedisPingTimeout
	}
	if opts.ReadTimeout <= 0 {
		opts.ReadTimeout = time.Second
	}
	if opts.WriteTimeout <= 0 {
		opts.WriteTimeout = time.Second
	}
	return opts, nil
}

// InitRedis initializes the optional process-wide go-redis client.
// If addr is empty, it checks REDIS_URL, then REDIS_ADDR, and finally falls back to 127.0.0.1:6379.
// Connectivity is verified with a 500ms ping timeout; if Redis is unavailable, the client stays
// disabled without failing startup so local dev and SQLite tests never break.
func InitRedis(addr string) {
	opts, err := resolveRedisOptions(addr)
	if err != nil {
		log.Printf("[CACHE] Invalid Redis configuration (%v); running with Redis disabled", err)
		_ = CloseRedis()
		return
	}

	client := redis.NewClient(opts)
	ctx, cancel := context.WithTimeout(context.Background(), defaultRedisPingTimeout)
	defer cancel()

	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		_ = CloseRedis()
		log.Printf("[CACHE] Redis unavailable at %s (%v); running with Redis disabled", opts.Addr, err)
		return
	}

	redisMu.Lock()
	old := redisClient
	redisClient = client
	redisEnabled = true
	redisMu.Unlock()

	if old != nil {
		_ = old.Close()
	}
	log.Printf("[CACHE] Redis connected at %s", opts.Addr)
}

// PingRedis checks the health of the optional go-redis client.
// Returns ("disabled", nil) if Redis was not connected at startup,
// ("ok", nil) if connected and reachable, or ("unreachable", err) if connected at startup and now failing.
func PingRedis(ctx context.Context) (string, error) {
	redisMu.RLock()
	client := redisClient
	enabled := redisEnabled
	redisMu.RUnlock()

	if !enabled || client == nil {
		return "disabled", nil
	}

	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Second)
		defer cancel()
	}

	if err := client.Ping(ctx).Err(); err != nil {
		return "unreachable", err
	}
	return "ok", nil
}

// RedisClient returns the active go-redis client, or nil if Redis is disabled.
func RedisClient() *redis.Client {
	redisMu.RLock()
	defer redisMu.RUnlock()
	if !redisEnabled {
		return nil
	}
	return redisClient
}

// IsRedisEnabled reports whether the go-redis client connected at startup.
func IsRedisEnabled() bool {
	redisMu.RLock()
	defer redisMu.RUnlock()
	return redisEnabled && redisClient != nil
}

// CloseRedis closes the active go-redis client (if any) and resets the disabled state.
func CloseRedis() error {
	redisMu.Lock()
	client := redisClient
	redisClient = nil
	redisEnabled = false
	redisMu.Unlock()

	if client != nil {
		return client.Close()
	}
	return nil
}
