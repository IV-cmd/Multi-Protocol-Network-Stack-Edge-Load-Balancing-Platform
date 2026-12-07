// Package fault breaks accepted connections on purpose, so tests can cut a backend mid-reply.
package fault

import (
	"io"
	"net"
)

// Listener wraps ln so each accepted connection is closed after cutAfter bytes are written to it.
// cutAfter 0 leaves connections alone.
func Listener(ln net.Listener, cutAfter int) net.Listener { return listener{ln, cutAfter} }

type listener struct {
	net.Listener
	cutAfter int
}

func (l listener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &conn{Conn: c, cutAfter: l.cutAfter}, nil
}

type conn struct {
	net.Conn
	cutAfter, written int
}

func (c *conn) Write(p []byte) (int, error) {
	if c.cutAfter > 0 && c.written+len(p) >= c.cutAfter {
		n, _ := c.Conn.Write(p[:c.cutAfter-c.written]) // the allowed part still goes out
		c.written += n
		c.Conn.Close()
		return n, io.ErrClosedPipe
	}
	n, err := c.Conn.Write(p)
	c.written += n
	return n, err
}
