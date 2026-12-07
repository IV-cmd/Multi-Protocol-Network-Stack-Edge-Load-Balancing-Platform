package l4proxy

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	"netstack/internal/tcpsrv"
)

// backend answers every connection with tag, then echoes what it reads until the client half-closes.
func backend(t *testing.T, tag string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); io.WriteString(c, tag); io.Copy(c, c) }()
		}
	}()
	return ln.Addr().String()
}

// serve runs p behind a tcpsrv.Server and returns the proxy's address.
func serve(t *testing.T, p *Proxy) string {
	t.Helper()
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	ctx, cancel := context.WithCancel(context.Background())
	srv := &tcpsrv.Server{MaxConns: 16, Drain: time.Second, Handle: p.Handle}
	done := make(chan struct{})
	go func() { srv.Serve(ctx, ln); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return ln.Addr().String()
}

// through sends msg via addr, half-closes, and returns everything the far side sent back.
func through(t *testing.T, addr, msg string) string {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(2 * time.Second))
	io.WriteString(c, msg)
	c.(*net.TCPConn).CloseWrite()
	got, err := io.ReadAll(c)
	if err != nil {
		t.Fatal(err)
	}
	return string(got)
}

func TestRelaysBothWaysAndKeepsHalfClose(t *testing.T) {
	addr := serve(t, &Proxy{Addr: backend(t, "A:"), DialTimeout: time.Second})
	// the reply must arrive in full even though the client already sent FIN
	if got := through(t, addr, "hello"); got != "A:hello" {
		t.Errorf("got %q", got)
	}
}
