package main

import (
	"context"
	"io"
	"net"
	"testing"
	"time"
)

func exchange(t *testing.T, network, addr string) string {
	t.Helper()
	c, err := net.Dial(network, addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	io.WriteString(c, "PING\n")
	buf := make([]byte, 16)
	n, err := c.Read(buf)
	if err != nil {
		t.Fatalf("%s: %v", network, err)
	}
	return string(buf[:n])
}

func TestRunServesBothProtocolsAndShutsDown(t *testing.T) {
	type addrs struct{ tcp, udp string }
	ready := make(chan addrs, 1)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	args := []string{"-tcp", "127.0.0.1:0", "-udp", "127.0.0.1:0"}
	go func() { done <- run(ctx, args, io.Discard, func(tcp, udp string) { ready <- addrs{tcp, udp} }) }()

	var a addrs
	select {
	case a = <-ready:
	case err := <-done:
		t.Fatalf("run exited early: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("server not ready")
	}
	for network, addr := range map[string]string{"tcp": a.tcp, "udp": a.udp} {
		if got := exchange(t, network, addr); got != "PONG\n" {
			t.Fatalf("%s: got %q", network, got)
		}
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run did not return after cancel")
	}
}

func TestRunRejectsBadFlag(t *testing.T) {
	if err := run(context.Background(), []string{"-max-conns", "0"}, io.Discard, nil); err == nil {
		t.Fatal("expected error for -max-conns 0")
	}
}
