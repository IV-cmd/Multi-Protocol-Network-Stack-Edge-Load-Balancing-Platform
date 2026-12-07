package l4proxy

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	"netstack/internal/balancer"
	"netstack/internal/fault"
	"netstack/internal/tcpsrv"
)

// backend answers every connection with tag, then echoes what it reads until the client half-closes.
func backend(t *testing.T, tag string) string { return faulty(t, tag, 0) }

func faulty(t *testing.T, tag string, cutAfter int) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln = fault.Listener(ln, cutAfter)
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

func proxyFor(addrs ...string) *Proxy {
	return &Proxy{Pool: balancer.NewPool(addrs), DialTimeout: 200 * time.Millisecond}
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
	addr := serve(t, proxyFor(backend(t, "A:")))
	// the reply must arrive in full even though the client already sent FIN
	if got := through(t, addr, "hello"); got != "A:hello" {
		t.Errorf("got %q", got)
	}
}

func TestFailsOverPastDeadBackend(t *testing.T) {
	dead, _ := net.Listen("tcp", "127.0.0.1:0")
	deadAddr := dead.Addr().String()
	dead.Close()
	addr := serve(t, proxyFor(deadAddr, backend(t, "B:")))
	for range 3 { // whichever backend is tried first, the live one answers
		if got := through(t, addr, "x"); got != "B:x" {
			t.Errorf("got %q", got)
		}
	}
}

func TestBackendCutMidReplyEndsCleanlyAndFreesTheCount(t *testing.T) {
	p := proxyFor(faulty(t, "A:", 5))
	addr := serve(t, p)
	if got := through(t, addr, "hello world"); got != "A:hel" {
		t.Errorf("got %q, want only the 5 bytes sent before the cut", got)
	}
	for i := 0; p.Pool.Backends()[0].Active.Load() != 0; i++ {
		if i > 100 {
			t.Fatal("connection count never returned to 0: the relay leaked")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
