package tcpsrv

import (
	"context"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func testConfig() Config {
	return Config{
		Addr:         "127.0.0.1:0",
		MaxConns:     8,
		MaxLine:      64,
		IdleTimeout:  2 * time.Second,
		WriteTimeout: 2 * time.Second,
		DrainTimeout: 200 * time.Millisecond,
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func listen(t *testing.T, cfg Config) *Server {
	t.Helper()
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Listen(); err != nil {
		t.Fatal(err)
	}
	return s
}

func start(t *testing.T, cfg Config) *Server {
	s := listen(t, cfg)
	serve(t, s)
	return s
}

// serve runs s and returns an idempotent stop that cancels it and waits for Serve to return.
func serve(t *testing.T, s *Server) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx) }()
	var once sync.Once
	stop = func() {
		once.Do(func() {
			cancel()
			if err := <-done; err != nil {
				t.Errorf("Serve: %v", err)
			}
		})
	}
	t.Cleanup(stop)
	return stop
}

func dial(t *testing.T, s *Server) *net.TCPConn {
	t.Helper()
	c, err := net.Dial("tcp", s.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(3 * time.Second))
	return c.(*net.TCPConn)
}

func TestCommands(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"ping", "PING\n", "PONG\n"},
		{"pipelined", "PING\nECHO a\n", "PONG\na\n"},
		{"quit stops reading", "QUIT\nPING\n", "BYE\n"},
		{"unterminated line at half-close gets no reply", "PING", ""},
	}
	s := start(t, testConfig())
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := dial(t, s)
			io.WriteString(c, tc.in)
			c.CloseWrite()
			got, err := io.ReadAll(c)
			if err != nil || string(got) != tc.want {
				t.Fatalf("got (%q, %v), want %q", got, err, tc.want)
			}
		})
	}
}

func TestIdleTimeoutClosesStalledPartialLine(t *testing.T) {
	cfg := testConfig()
	cfg.IdleTimeout = 100 * time.Millisecond
	s := start(t, cfg)
	c := dial(t, s)
	io.WriteString(c, "PIN")
	if got, err := io.ReadAll(c); err != nil || len(got) != 0 {
		t.Fatalf("got (%q, %v), want clean close", got, err)
	}
}

func TestLineTooLongClosesConnection(t *testing.T) {
	s := start(t, testConfig())
	c := dial(t, s)
	io.WriteString(c, strings.Repeat("a", 4*testConfig().MaxLine))
	if got, err := io.ReadAll(c); err != nil || len(got) != 0 {
		t.Fatalf("got (%q, %v), want close without reply", got, err)
	}
}

func TestSlowReaderIsDropped(t *testing.T) {
	cfg := testConfig()
	cfg.MaxLine = 1 << 16
	cfg.WriteTimeout = 100 * time.Millisecond
	s := start(t, cfg)
	c := dial(t, s)
	c.SetReadBuffer(4096)
	line := "ECHO " + strings.Repeat("x", 60000) + "\n"
	go func() {
		for {
			if _, err := io.WriteString(c, line); err != nil {
				return
			}
		}
	}()
	waitFor(t, func() bool { return s.ActiveConns() == 1 })
	waitFor(t, func() bool { return s.ActiveConns() == 0 })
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

func TestMaxConnsBackpressure(t *testing.T) {
	cfg := testConfig()
	cfg.MaxConns = 2
	s := start(t, cfg)
	a, b := dial(t, s), dial(t, s)
	waitFor(t, func() bool { return s.ActiveConns() == 2 })

	third := dial(t, s)
	io.WriteString(third, "PING\n")
	third.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	if n, _ := third.Read(make([]byte, 8)); n != 0 {
		t.Fatal("third client was served while the server was full")
	}

	a.Close()
	third.SetReadDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 8)
	if n, err := third.Read(buf); err != nil || string(buf[:n]) != "PONG\n" {
		t.Fatalf("got (%q, %v) after a slot freed", buf[:n], err)
	}
	b.Close()
}

type timeoutErr struct{}

func (timeoutErr) Error() string   { return "flaky accept" }
func (timeoutErr) Timeout() bool   { return true }
func (timeoutErr) Temporary() bool { return true }

type flakyListener struct {
	net.Listener
	fails atomic.Int32
}

func (l *flakyListener) Accept() (net.Conn, error) {
	if l.fails.Add(-1) >= 0 {
		return nil, timeoutErr{}
	}
	return l.Listener.Accept()
}

func TestAcceptRetriesTemporaryErrors(t *testing.T) {
	s := listen(t, testConfig())
	fl := &flakyListener{Listener: s.ln}
	fl.fails.Store(3)
	s.ln = fl
	serve(t, s)

	c := dial(t, s)
	io.WriteString(c, "PING\n")
	buf := make([]byte, 8)
	if n, err := c.Read(buf); err != nil || string(buf[:n]) != "PONG\n" {
		t.Fatalf("got (%q, %v)", buf[:n], err)
	}
}

func TestNewRejectsNonPositiveLimits(t *testing.T) {
	cfg := testConfig()
	cfg.MaxConns = 0
	if _, err := New(cfg); err == nil {
		t.Fatal("expected error")
	}
}
