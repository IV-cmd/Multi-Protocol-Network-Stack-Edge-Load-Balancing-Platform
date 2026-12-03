package udpsrv

import "testing"

func BenchmarkRoundTrip(b *testing.B) {
	c := start(b, 64)
	buf := make([]byte, 16)
	b.ResetTimer()
	for range b.N {
		c.Write([]byte("PING"))
		if _, err := c.Read(buf); err != nil {
			b.Fatal(err)
		}
	}
}
