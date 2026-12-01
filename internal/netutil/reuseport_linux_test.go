package netutil

import (
	"context"
	"net"
	"testing"
)

func TestReusePortAllowsSecondBindOnlyWhenRequested(t *testing.T) {
	ctx := context.Background()
	shared := net.ListenConfig{Control: ReusePortControl}
	a, err := shared.ListenPacket(ctx, "udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	addr := a.LocalAddr().String()

	b, err := shared.ListenPacket(ctx, "udp", addr)
	if err != nil {
		t.Fatalf("second bind with SO_REUSEPORT failed: %v", err)
	}
	b.Close()

	if c, err := (&net.ListenConfig{}).ListenPacket(ctx, "udp", addr); err == nil {
		c.Close()
		t.Fatal("bind without SO_REUSEPORT should fail")
	}
}
