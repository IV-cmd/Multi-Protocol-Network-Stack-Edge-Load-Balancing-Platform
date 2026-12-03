// Package tcpsrv serves the line protocol over TCP, one goroutine per connection.
package tcpsrv

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net"
	"sync"
	"time"

	"netstack/internal/lineproto"
)

type Server struct {
	Idle    time.Duration // longest wait for the next line, and for a reply to be delivered
	MaxLine int           // longest accepted line, bytes
	Drain   time.Duration // how long shutdown lets live connections finish before closing them

	mu    sync.Mutex
	conns map[net.Conn]struct{}
}

// Serve accepts connections on ln until ctx is cancelled, then lets live connections finish for up to Drain.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	defer context.AfterFunc(ctx, func() { ln.Close() })()
	var wg sync.WaitGroup
	defer s.drain(&wg)
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		wg.Add(1)
		go func() { defer wg.Done(); s.handle(conn) }()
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

func (s *Server) track(conn net.Conn, add bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !add {
		delete(s.conns, conn)
		return
	}
	if s.conns == nil {
		s.conns = map[net.Conn]struct{}{}
	}
	s.conns[conn] = struct{}{}
}

// drain waits for the handlers; after Drain it closes whatever is still open.
func (s *Server) drain(wg *sync.WaitGroup) {
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
		return
	case <-time.After(s.Drain):
	}
	s.mu.Lock()
	for c := range s.conns {
		c.Close()
	}
	s.mu.Unlock()
	<-done
}

// lines is bufio.ScanLines, except that a final line with no newline is dropped,
// so a command cut off by a timeout or a closed connection never runs.
func lines(data []byte, atEOF bool) (int, []byte, error) {
	if atEOF && bytes.IndexByte(data, '\n') < 0 {
		return 0, nil, nil
	}
	return bufio.ScanLines(data, atEOF)
}
