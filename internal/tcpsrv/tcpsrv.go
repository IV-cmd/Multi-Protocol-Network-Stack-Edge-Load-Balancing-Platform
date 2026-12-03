// Package tcpsrv serves the line protocol over TCP, one goroutine per connection.
package tcpsrv

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"netstack/internal/lineproto"
)

type Server struct {
	Idle     time.Duration // longest wait for the next line, and for a reply to be delivered
	MaxLine  int           // longest accepted line, bytes
	MaxConns int           // concurrent connections served; must be positive
	Drain    time.Duration // how long shutdown lets live connections finish before closing them

	mu    sync.Mutex
	conns map[net.Conn]struct{}
}

// Serve accepts connections on ln until ctx is cancelled, then lets live connections finish for up to Drain.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	if s.MaxConns < 1 {
		return errors.New("tcpsrv: MaxConns must be positive")
	}
	defer context.AfterFunc(ctx, func() { ln.Close() })()
	var wg sync.WaitGroup
	defer s.drain(&wg)
	slots := make(chan struct{}, s.MaxConns)
	for {
		select { // take a slot before Accept: extra clients wait in the kernel backlog
		case slots <- struct{}{}:
		case <-ctx.Done():
			return nil
		}
		conn, err := ln.Accept()
		if err != nil {
			<-slots
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		wg.Add(1)
		go func() { defer wg.Done(); defer func() { <-slots }(); s.handle(conn) }()
	}
}

func (s *Server) handle(conn net.Conn) {
	s.track(conn, true)
	defer s.track(conn, false)
	defer conn.Close()
	sc := bufio.NewScanner(conn)
	sc.Buffer(nil, s.MaxLine)
	sc.Split(lines)
	for {
		conn.SetReadDeadline(time.Now().Add(s.Idle))
		if !sc.Scan() { // EOF, idle timeout and oversize line all end the connection
			return
		}
		reply, quit := lineproto.Reply(sc.Text())
		conn.SetWriteDeadline(time.Now().Add(s.Idle))
		if _, err := io.WriteString(conn, reply); err != nil || quit {
			return
		}
	}
}

// lines is bufio.ScanLines, except that a final line with no newline is dropped,
// so a command cut off by a timeout or a closed connection never runs.
func lines(data []byte, atEOF bool) (int, []byte, error) {
	if atEOF && bytes.IndexByte(data, '\n') < 0 {
		return 0, nil, nil
	}
	return bufio.ScanLines(data, atEOF)
}
