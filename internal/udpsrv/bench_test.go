package udpsrv

import (
	"fmt"
	"net"
	"testing"
	"time"
)

func BenchmarkUDPRoundTrip(b *testing.B) {
	c := dial(b, start(b, testConfig()))
	b.ResetTimer()
	for range b.N {
		roundTrip(b, c, "PING")
	}
}

// Parallel clients against 1 and 4 SO_REUSEPORT sockets.
func BenchmarkUDPSockets(b *testing.B) {
	for _, n := range []int{1, 4} {
		b.Run(fmt.Sprintf("sockets=%d", n), func(b *testing.B) {
			cfg := testConfig()
			cfg.Sockets, cfg.Workers, cfg.QueueSize = n, 4, 1024
			s := start(b, cfg)
			addr := s.Addr().String()
			b.RunParallel(func(pb *testing.PB) {
				c, err := net.Dial("udp", addr)
				if err != nil {
					b.Error(err)
					return
				}
				defer c.Close()
				buf := make([]byte, 16)
				for pb.Next() {
					c.SetDeadline(time.Now().Add(time.Second))
					c.Write([]byte("PING"))
					if _, err := c.Read(buf); err != nil {
						b.Error(err)
						return
					}
				}
			})
			b.ReportMetric(float64(s.Stats().Dropped), "dropped")
		})
	}
}
