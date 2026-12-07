package cache

import (
	"bufio"
	"context"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// startMockRedisServer starts a lightweight RESP server on localhost that answers HELLO and PING.
func startMockRedisServer(t *testing.T) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen for mock redis: %v", err)
	}

	var (
		mu    sync.Mutex
		conns []net.Conn
	)

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, conn)
			mu.Unlock()
			go handleMockRedisConn(conn)
		}
	}()

	return ln.Addr().String(), func() {
		_ = ln.Close()
		mu.Lock()
		for _, c := range conns {
			_ = c.Close()
		}
		conns = nil
		mu.Unlock()
	}
}

func handleMockRedisConn(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	r := bufio.NewReader(conn)
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		if !strings.HasPrefix(line, "*") {
			continue
		}
		var cmd string
		// Read RESP array elements
		var count int
		for _, ch := range strings.TrimSpace(line[1:]) {
			if ch >= '0' && ch <= '9' {
				count = count*10 + int(ch-'0')
			}
		}
		for i := 0; i < count; i++ {
			lenLine, err := r.ReadString('\n')
			if err != nil {
				return
			}
			var argLen int
			for _, ch := range strings.TrimSpace(lenLine[1:]) {
				if ch >= '0' && ch <= '9' {
					argLen = argLen*10 + int(ch-'0')
				}
			}
			buf := make([]byte, argLen+2)
			if _, err := io.ReadFull(r, buf); err != nil {
				return
			}
			if i == 0 {
				cmd = strings.ToUpper(string(buf[:argLen]))
			}
		}

		switch cmd {
		case "HELLO":
			// Respond with RESP2-compatible error so go-redis falls back cleanly, or RESP3 map
			_, _ = conn.Write([]byte("-ERR unknown command 'HELLO'\r\n"))
		case "CLIENT":
			_, _ = conn.Write([]byte("+OK\r\n"))
		case "PING":
			_, _ = conn.Write([]byte("+PONG\r\n"))
		default:
			_, _ = conn.Write([]byte("+OK\r\n"))
		}
	}
}

func TestRedis_DisabledWhenUnreachable(t *testing.T) {
	t.Cleanup(func() { _ = CloseRedis() })

	// Bind and immediately close a port so connections are guaranteed refused.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to reserve ephemeral port: %v", err)
	}
	deadAddr := ln.Addr().String()
	_ = ln.Close()

	InitRedis(deadAddr)

	if IsRedisEnabled() {
		t.Fatalf("expected Redis to stay disabled when unreachable")
	}
	if RedisClient() != nil {
		t.Fatalf("expected RedisClient() to be nil when disabled")
	}

	status, err := PingRedis(context.Background())
	if err != nil {
		t.Fatalf("expected nil error when disabled, got %v", err)
	}
	if status != "disabled" {
		t.Fatalf("expected status 'disabled', got %q", status)
	}
}

func TestRedis_ConnectPingAndDetectOutage(t *testing.T) {
	t.Cleanup(func() { _ = CloseRedis() })

	addr, stop := startMockRedisServer(t)
	defer stop()

	InitRedis(addr)

	if !IsRedisEnabled() || RedisClient() == nil {
		t.Fatalf("expected Redis to be enabled after connecting to mock server at %s", addr)
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	status, err := PingRedis(ctx)
	if err != nil {
		t.Fatalf("expected PingRedis ok, got err: %v", err)
	}
	if status != "ok" {
		t.Fatalf("expected status 'ok', got %q", status)
	}

	// Simulate Redis going down after startup (listener + active connections closed)
	stop()

	outageCtx, outageCancel := context.WithTimeout(context.Background(), time.Second)
	defer outageCancel()

	status, err = PingRedis(outageCtx)
	if err == nil {
		t.Fatalf("expected PingRedis error after mock Redis stopped, got status=%q", status)
	}
	if status != "unreachable" {
		t.Fatalf("expected status 'unreachable' on ping error, got %q", status)
	}
}
