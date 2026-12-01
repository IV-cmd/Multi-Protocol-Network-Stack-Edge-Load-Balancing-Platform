package tcpsrv

import (
	"io"
	"net"
	"testing"
	"time"
)

func TestShutdownStopsAccepting(t *testing.T) {
	s := listen(t, testConfig())
	stop := serve(t, s)
	stop()
	if c, err := net.DialTimeout("tcp", s.Addr().String(), time.Second); err == nil {
		c.Close()
		t.Fatal("dial succeeded after shutdown")
	}
}

func TestShutdownWaitsForInflightConnection(t *testing.T) {
	cfg := testConfig()
	cfg.DrainTimeout = 5 * time.Second
	s := listen(t, cfg)
	stop := serve(t, s)
	c := dial(t, s)
	io.WriteString(c, "PING\n")
	buf := make([]byte, 8)
	c.Read(buf)

	stopped := make(chan struct{})
	go func() { stop(); close(stopped) }()
	select {
	case <-stopped:
		t.Fatal("Serve returned while a connection was still active")
	case <-time.After(100 * time.Millisecond):
	}

	io.WriteString(c, "ECHO x\nQUIT\n")
	if got, _ := io.ReadAll(c); string(got) != "x\nBYE\n" {
		t.Fatalf("got %q during drain", got)
	}
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("Serve did not return after the last connection closed")
	}
}

func TestShutdownForcesIdleConnectionsAfterDrainTimeout(t *testing.T) {
	s := listen(t, testConfig()) // DrainTimeout 200ms
	stop := serve(t, s)
	c := dial(t, s)
	waitFor(t, func() bool { return s.ActiveConns() == 1 })

	begin := time.Now()
	stop()
	if d := time.Since(begin); d < 150*time.Millisecond || d > 2*time.Second {
		t.Fatalf("Serve returned after %v, want about the drain timeout", d)
	}
	if got, err := io.ReadAll(c); err != nil || len(got) != 0 {
		t.Fatalf("got (%q, %v), want clean close", got, err)
	}
}
