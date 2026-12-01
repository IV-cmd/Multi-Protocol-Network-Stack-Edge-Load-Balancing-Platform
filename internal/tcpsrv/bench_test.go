package tcpsrv

import (
	"io"
	"net"
	"testing"
)

func benchServer(b *testing.B) *Server {
	cfg := testConfig()
	cfg.MaxConns = 4096
	return start(b, cfg)
}

// One persistent connection: cost of a request/reply through the handler.
func BenchmarkTCPRoundTrip(b *testing.B) {
	s := benchServer(b)
	c := dial(b, s)
	reply := make([]byte, 5)
	b.ResetTimer()
	for range b.N {
		io.WriteString(c, "PING\n")
		if _, err := io.ReadFull(c, reply); err != nil {
			b.Fatal(err)
		}
	}
}

// A new connection per iteration: accept, goroutine start and teardown.
func BenchmarkTCPConnect(b *testing.B) {
	s := benchServer(b)
	addr := s.Addr().String()
	reply := make([]byte, 5)
	b.ResetTimer()
	for range b.N {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			b.Fatal(err)
		}
		io.WriteString(c, "PING\n")
		if _, err := io.ReadFull(c, reply); err != nil {
			b.Fatal(err)
		}
		c.Close()
	}
}
