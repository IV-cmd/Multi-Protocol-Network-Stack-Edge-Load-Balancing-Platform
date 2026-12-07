// Package l4proxy forwards raw TCP connections to a backend.
package l4proxy

import (
	"io"
	"net"
	"time"
)

type Proxy struct {
	Addr        string
	DialTimeout time.Duration
}

// Handle relays one client connection to the backend. The caller closes client.
func (p *Proxy) Handle(client net.Conn) {
	backend, err := net.DialTimeout("tcp", p.Addr, p.DialTimeout)
	if err != nil {
		return // the client sees a closed connection
	}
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
