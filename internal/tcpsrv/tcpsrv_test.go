package tcpsrv

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

// serve runs s on a free port and reports Serve's result on done.
func serve(t *testing.T, ctx context.Context, s *Server) (addr string, done <-chan error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	res := make(chan error, 1)
	go func() { res <- s.Serve(ctx, ln) }()
	return ln.Addr().String(), res
}

// start serves s until the test ends, and returns its address.
func start(t *testing.T, s *Server) string {
	ctx, cancel := context.WithCancel(context.Background())
	addr, done := serve(t, ctx, s)
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return addr
}

// send writes msg and returns everything the server says before it closes (or resets) the connection.
func send(t *testing.T, addr, msg string) string {
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	io.WriteString(c, msg)
	got, err := io.ReadAll(c)
	if errors.Is(err, os.ErrDeadlineExceeded) { // the server never closed; a reset is fine
		t.Fatal("connection was not closed")
	}
	return string(got)
}

func TestServesCommandsUntilQuit(t *testing.T) {
	addr := start(t, &Server{Idle: time.Second, MaxLine: 64, MaxConns: 8})
	if got := send(t, addr, "PING\nECHO hi\nQUIT\n"); got != "PONG\nhi\nBYE\n" {
		t.Fatalf("got %q", got)
	}
}

func TestIdleConnectionIsClosed(t *testing.T) {
	addr := start(t, &Server{Idle: 50 * time.Millisecond, MaxLine: 64, MaxConns: 8})
	if got := send(t, addr, "PIN"); got != "" { // half a line, then silence
		t.Fatalf("got %q", got)
	}
}

func TestOversizeLineIsRejected(t *testing.T) {
	addr := start(t, &Server{Idle: time.Second, MaxLine: 16, MaxConns: 8})
	if got := send(t, addr, strings.Repeat("a", 64)); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestShutdownClosesIdleConnectionsAfterDrain(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	addr, done := serve(t, ctx, &Server{Idle: time.Minute, MaxLine: 64, MaxConns: 8, Drain: 100 * time.Millisecond})
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	io.WriteString(c, "PING\n")
	if n, _ := c.Read(make([]byte, 8)); n != 5 { // the connection is live and tracked
		t.Fatal("no reply")
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Serve did not return after the drain timeout")
	}
	if _, err := io.ReadAll(c); errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatal("idle connection was left open")
	}
}

func TestConnectionsBeyondTheLimitWait(t *testing.T) {
	addr := start(t, &Server{Idle: time.Second, MaxLine: 64, MaxConns: 1})
	ping := func() net.Conn {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		io.WriteString(c, "PING\n")
		return c
	}
	first, second := ping(), ping()
	buf := make([]byte, 8)
	first.SetReadDeadline(time.Now().Add(time.Second))
	if n, _ := first.Read(buf); n != 5 {
		t.Fatal("first client was not served")
	}

	second.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	if _, err := second.Read(buf); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("second client was served while the server was full: %v", err)
	}

	first.Close() // frees the slot
	second.SetReadDeadline(time.Now().Add(3 * time.Second))
	if n, _ := second.Read(buf); string(buf[:n]) != "PONG\n" {
		t.Fatalf("second client got %q after a slot freed", buf[:n])
	}
}
