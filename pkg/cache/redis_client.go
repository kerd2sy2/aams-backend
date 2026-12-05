package cache

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

type redisCache struct {
	addr     string
	password string
	db       int
	fallback Cache
	mu       sync.Mutex
	conn     net.Conn
	reader   *bufio.Reader
}

func newRedisCache(rawURL string, fallback Cache) (Cache, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	host := u.Host
	if host == "" {
		return nil, errors.New("empty redis host")
	}
	if !strings.Contains(host, ":") {
		host += ":6379"
	}
	pass, _ := u.User.Password()
	dbNum := 0
	if p := strings.TrimPrefix(u.Path, "/"); p != "" {
		if n, parseErr := strconv.Atoi(p); parseErr == nil && n >= 0 {
			dbNum = n
		}
	}

	rc := &redisCache{
		addr:     host,
		password: pass,
		db:       dbNum,
		fallback: fallback,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	if err := rc.ping(ctx); err != nil {
		return nil, err
	}
	return rc, nil
}

func (r *redisCache) Backend() string { return "redis" }

func (r *redisCache) dialLocked(ctx context.Context) error {
	if r.conn != nil {
		return nil
	}
	d := net.Dialer{Timeout: 1500 * time.Millisecond}
	c, err := d.DialContext(ctx, "tcp", r.addr)
	if err != nil {
		return err
	}
	r.conn = c
	r.reader = bufio.NewReader(c)

	if r.password != "" {
		if _, err := r.execLocked("AUTH", r.password); err != nil {
			r.closeLocked()
			return err
		}
	}
	if r.db > 0 {
		if _, err := r.execLocked("SELECT", strconv.Itoa(r.db)); err != nil {
			r.closeLocked()
			return err
		}
	}
	return nil
}

func (r *redisCache) closeLocked() {
	if r.conn != nil {
		_ = r.conn.Close()
		r.conn = nil
		r.reader = nil
	}
}

func (r *redisCache) execLocked(args ...string) ([]byte, error) {
	if r.conn == nil {
		return nil, errors.New("redis not connected")
	}
	_ = r.conn.SetDeadline(time.Now().Add(2 * time.Second))

	var b strings.Builder
	b.WriteString("*")
	b.WriteString(strconv.Itoa(len(args)))
	b.WriteString("\r\n")
	for _, a := range args {
		b.WriteString("$")
		b.WriteString(strconv.Itoa(len(a)))
		b.WriteString("\r\n")
		b.WriteString(a)
		b.WriteString("\r\n")
	}
	if _, err := io.WriteString(r.conn, b.String()); err != nil {
		r.closeLocked()
		return nil, err
	}

	line, err := r.reader.ReadString('\n')
	if err != nil {
		r.closeLocked()
		return nil, err
	}
	line = strings.TrimSuffix(line, "\r\n")
	if len(line) == 0 {
		return nil, errors.New("empty redis reply")
	}

	switch line[0] {
	case '+', ':':
		return []byte(line[1:]), nil
	case '-':
		return nil, errors.New(line[1:])
	case '$':
		n, err := strconv.Atoi(line[1:])
		if err != nil {
			return nil, err
		}
		if n < 0 {
			return nil, nil
		}
		buf := make([]byte, n+2)
		if _, err := io.ReadFull(r.reader, buf); err != nil {
			r.closeLocked()
			return nil, err
		}
		return buf[:n], nil
	default:
		return []byte(line), nil
	}
}

func (r *redisCache) do(ctx context.Context, args ...string) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.dialLocked(ctx); err != nil {
		return nil, err
	}
	return r.execLocked(args...)
}

func (r *redisCache) ping(ctx context.Context) error {
	_, err := r.do(ctx, "PING")
	return err
}

func (r *redisCache) Get(ctx context.Context, key string) ([]byte, bool) {
	val, err := r.do(ctx, "GET", key)
	if err != nil {
		return r.fallback.Get(ctx, key)
	}
	if val == nil {
		return nil, false
	}
	return val, true
}

func (r *redisCache) Set(ctx context.Context, key string, val []byte, ttl time.Duration) error {
	secs := int(ttl.Seconds())
	if secs <= 0 {
		secs = 5
	}
	if _, err := r.do(ctx, "SETEX", key, strconv.Itoa(secs), string(val)); err != nil {
		return r.fallback.Set(ctx, key, val, ttl)
	}
	return nil
}

func (r *redisCache) Delete(ctx context.Context, key string) error {
	if _, err := r.do(ctx, "DEL", key); err != nil {
		return r.fallback.Delete(ctx, key)
	}
	return nil
}

func (r *redisCache) SetLocation(ctx context.Context, employeeID string, lat, lng float64, ts int64, ttl time.Duration) error {
	_, geoErr := r.do(ctx, "GEOADD", "aams:gps:live",
		fmt.Sprintf("%.6f", lng), fmt.Sprintf("%.6f", lat), employeeID)
	payload, err := json.Marshal(map[string]interface{}{
		"employee_id": employeeID,
		"lat":         lat,
		"lng":         lng,
		"ts":          ts,
	})
	if err != nil {
		return err
	}
	if geoErr != nil {
		return r.fallback.Set(ctx, "gps:emp:"+employeeID, payload, ttl)
	}
	return r.Set(ctx, "gps:emp:"+employeeID, payload, ttl)
}
