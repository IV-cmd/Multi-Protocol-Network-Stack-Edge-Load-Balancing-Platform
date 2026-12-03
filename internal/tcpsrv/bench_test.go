package tcpsrv

import (
	"io"
	"net"
	"testing"
	"time"
)

// One persistent connection: the cost of one request and reply.
func BenchmarkRoundTrip(b *testing.B) {
	addr := start(b, &Server{Idle: time.Minute, MaxLine: 64, MaxConns: 8})
	c, err := net.Dial("tcp", addr)
	if err != nil {
		b.Fatal(err)
	}
	defer c.Close()
	reply := make([]byte, 5)
	b.ResetTimer()
	for range b.N {
		io.WriteString(c, "PING\n")
		if _, err := io.ReadFull(c, reply); err != nil {
			b.Fatal(err)
		}
	}
}
