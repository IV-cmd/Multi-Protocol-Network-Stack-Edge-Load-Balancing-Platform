package udpsrv

import (
	"context"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

func testConfig() Config {
	return Config{
		Addr:        "127.0.0.1:0",
		Workers:     2,
		QueueSize:   16,
		MaxDatagram: 64,
		Logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func start(t *testing.T, cfg Config) *Server {
	t.Helper()
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Listen(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Serve: %v", err)
		}
	})
	return s
}

func dial(t *testing.T, s *Server) net.Conn {
	t.Helper()
	c, err := net.Dial("udp", s.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(3 * time.Second))
	return c
}

func roundTrip(t *testing.T, c net.Conn, req string) string {
	t.Helper()
	if _, err := c.Write([]byte(req)); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 128)
	n, err := c.Read(buf)
	if err != nil {
		t.Fatalf("no reply to %q: %v", req, err)
	}
	return string(buf[:n])
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatal("condition not met in 5s")
}

func TestPingPong(t *testing.T) {
	c := dial(t, start(t, testConfig()))
	if got := roundTrip(t, c, "PING"); got != "PONG\n" {
		t.Fatalf("got %q", got)
	}
}

func TestZeroLengthDatagram(t *testing.T) {
	c := dial(t, start(t, testConfig()))
	if got := roundTrip(t, c, ""); got != "ERR unknown command\n" {
		t.Fatalf("got %q", got)
	}
}

func TestMaxDatagramBoundary(t *testing.T) {
	s := start(t, testConfig())
	c := dial(t, s)
	exact := "ECHO " + strings.Repeat("a", 59) // 64 bytes
	if got := roundTrip(t, c, exact); got != exact[5:]+"\n" {
		t.Fatalf("64-byte datagram: got %q", got)
	}

	c.Write([]byte(exact + "a")) // 65 bytes
	waitFor(t, func() bool { return s.Stats().Oversize == 1 })
	c.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	if n, _ := c.Read(make([]byte, 128)); n != 0 {
		t.Fatal("oversize datagram was answered")
	}
}

func TestQueueFullDropsWithoutBlocking(t *testing.T) {
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	cfg := testConfig()
	cfg.Workers, cfg.QueueSize = 1, 1
	cfg.Handler = func(dst, req []byte) []byte { <-release; return append(dst, "ok\n"...) }
	s := start(t, cfg)
	t.Cleanup(unblock) // runs before the server stops, so workers can exit

	c := dial(t, s)
	for range 20 {
		c.Write([]byte("PING"))
	}
	waitFor(t, func() bool { return s.Stats().Received == 20 })
	if s.Stats().Dropped == 0 {
		t.Fatal("expected drops with a full queue")
	}

	unblock()
	waitFor(t, func() bool { return len(s.queue) == 0 }) // a still-full queue would drop the probe
	if got := roundTrip(t, dial(t, s), "PING"); got != "ok\n" {
		t.Fatalf("server did not recover: %q", got)
	}
}

func TestMultiSocketServesManyClients(t *testing.T) {
	cfg := testConfig()
	cfg.Sockets = 4
	s := start(t, cfg)
	if len(s.conns) != 4 {
		t.Fatalf("bound %d sockets, want 4", len(s.conns))
	}
	for range 64 {
		if got := roundTrip(t, dial(t, s), "PING"); got != "PONG\n" {
			t.Fatalf("got %q", got)
		}
	}
}

func TestNewRejectsNonPositiveSizes(t *testing.T) {
	cfg := testConfig()
	cfg.Workers = 0
	if _, err := New(cfg); err == nil {
		t.Fatal("expected error")
	}
}
