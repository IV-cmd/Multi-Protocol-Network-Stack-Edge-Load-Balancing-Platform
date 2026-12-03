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

// start serves s on a free port until the test ends, and returns its address.
func start(t *testing.T, s *Server) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, ln) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return ln.Addr().String()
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
	addr := start(t, &Server{Idle: time.Second, MaxLine: 64})
	if got := send(t, addr, "PING\nECHO hi\nQUIT\n"); got != "PONG\nhi\nBYE\n" {
		t.Fatalf("got %q", got)
	}
}

func TestIdleConnectionIsClosed(t *testing.T) {
	addr := start(t, &Server{Idle: 50 * time.Millisecond, MaxLine: 64})
	if got := send(t, addr, "PIN"); got != "" { // half a line, then silence
		t.Fatalf("got %q", got)
	}
}

func TestOversizeLineIsRejected(t *testing.T) {
	addr := start(t, &Server{Idle: time.Second, MaxLine: 16})
	if got := send(t, addr, strings.Repeat("a", 64)); got != "" {
		t.Fatalf("got %q", got)
	}
}
