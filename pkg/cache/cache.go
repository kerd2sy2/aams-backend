package cache

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"strings"
	"sync"
	"time"
)

// Cache provides a unified L2 (Redis) or L1 (in-memory TTL) ephemeral cache and geo store.
type Cache interface {
	Get(ctx context.Context, key string) ([]byte, bool)
	Set(ctx context.Context, key string, val []byte, ttl time.Duration) error
	Delete(ctx context.Context, key string) error
	SetLocation(ctx context.Context, employeeID string, lat, lng float64, ts int64, ttl time.Duration) error
	Backend() string
}

type memEntry struct {
	val       []byte
	expiresAt time.Time
}

type memoryCache struct {
	mu      sync.RWMutex
	entries map[string]memEntry
	maxSize int
}

func NewMemoryCache(maxSize int) Cache {
	if maxSize <= 0 {
		maxSize = 2048
	}
	return &memoryCache{
		entries: make(map[string]memEntry, 128),
		maxSize: maxSize,
	}
}

func (m *memoryCache) Backend() string { return "memory" }

func (m *memoryCache) Get(_ context.Context, key string) ([]byte, bool) {
	m.mu.RLock()
	e, ok := m.entries[key]
	m.mu.RUnlock()
	if !ok {
		return nil, false
	}
	if time.Now().After(e.expiresAt) {
		m.mu.Lock()
		delete(m.entries, key)
		m.mu.Unlock()
		return nil, false
	}
	out := make([]byte, len(e.val))
	copy(out, e.val)
	return out, true
}

func (m *memoryCache) Set(_ context.Context, key string, val []byte, ttl time.Duration) error {
	if ttl <= 0 {
		ttl = 5 * time.Second
	}
	cp := make([]byte, len(val))
	copy(cp, val)

	m.mu.Lock()
	defer m.mu.Unlock()

	if len(m.entries) >= m.maxSize {
		now := time.Now()
		for k, v := range m.entries {
			if now.After(v.expiresAt) {
				delete(m.entries, k)
			}
		}
		if len(m.entries) >= m.maxSize {
			// Evict one arbitrary key to keep memory strictly bounded
			for k := range m.entries {
				delete(m.entries, k)
				break
			}
		}
	}
	m.entries[key] = memEntry{
		val:       cp,
		expiresAt: time.Now().Add(ttl),
	}
	return nil
}

func (m *memoryCache) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	delete(m.entries, key)
	m.mu.Unlock()
	return nil
}

func (m *memoryCache) SetLocation(ctx context.Context, employeeID string, lat, lng float64, ts int64, ttl time.Duration) error {
	payload, err := json.Marshal(map[string]interface{}{
		"employee_id": employeeID,
		"lat":         lat,
		"lng":         lng,
		"ts":          ts,
	})
	if err != nil {
		return err
	}
	return m.Set(ctx, "gps:emp:"+employeeID, payload, ttl)
}

var (
	defaultOnce  sync.Once
	defaultStore Cache
)

// Default returns the process-wide Cache instance.
// Uses Redis when REDIS_URL is configured and reachable; otherwise falls back to in-memory TTL cache.
func Default() Cache {
	defaultOnce.Do(func() {
		fallback := NewMemoryCache(2048)
		redisURL := strings.TrimSpace(os.Getenv("REDIS_URL"))
		if redisURL == "" {
			defaultStore = fallback
			return
		}
		rc, err := newRedisCache(redisURL, fallback)
		if err != nil {
			log.Printf("Cache: REDIS_URL configured but unreachable (%v); falling back to in-memory cache", err)
			defaultStore = fallback
			return
		}
		log.Printf("Cache: connected to Redis L2 store")
		defaultStore = rc
	})
	return defaultStore
}
