// Package l4proxy forwards raw TCP connections to the backends of a pool.
package l4proxy

import (
	"io"
	"net"
	"time"

	"netstack/internal/balancer"
)

type Proxy struct {
	Pool        *balancer.Pool
	DialTimeout time.Duration
}

// Handle relays one client connection to the first backend that accepts it. The caller closes client.
func (p *Proxy) Handle(client net.Conn) {
	for _, b := range p.Pool.Candidates() {
		backend, err := net.DialTimeout("tcp", b.Addr, p.DialTimeout)
		if err == nil {
			b.Active.Add(1)
			defer b.Active.Add(-1)
			relay(client, backend)
			return
		}
	}
	// every backend refused: the client sees a closed connection
}

func relay(client, backend net.Conn) {
	defer backend.Close()
	done := make(chan struct{}, 2)
	go func() { copyThenClose(backend, client); done <- struct{}{} }()
	go func() { copyThenClose(client, backend); done <- struct{}{} }()
	<-done
	<-done
}

// copyThenClose passes bytes until src ends. A clean end becomes a FIN on dst so the other
// direction can finish; an error closes both sides so neither goroutine waits forever.
func copyThenClose(dst, src net.Conn) {
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		src.Close()
		return
	}
	dst.(*net.TCPConn).CloseWrite()
}
