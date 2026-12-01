// Package tcpsrv serves the line protocol over TCP, one goroutine per connection.
package tcpsrv

import (
	"bufio"
	"context"
	"errors"
	"log/slog"
	"net"
	"sync"
	"syscall"
	"time"

	"netstack/internal/lineproto"
)

type Config struct {
	Addr         string
	MaxConns     int           // concurrent connections served
	MaxLine      int           // longest accepted command line, bytes
	IdleTimeout  time.Duration // max wait for the next line
	WriteTimeout time.Duration // max time to deliver one reply
	DrainTimeout time.Duration // how long shutdown waits before closing live connections
	Logger       *slog.Logger
}

type Server struct {
	cfg   Config
	ln    net.Listener
	sem   chan struct{}
	wg    sync.WaitGroup
	mu    sync.Mutex
	conns map[net.Conn]struct{}
}

func New(cfg Config) (*Server, error) {
	if cfg.MaxConns <= 0 || cfg.MaxLine <= 0 || cfg.IdleTimeout <= 0 || cfg.WriteTimeout <= 0 || cfg.DrainTimeout <= 0 {
		return nil, errors.New("tcpsrv: limits and timeouts must be positive")
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	return &Server{cfg: cfg, sem: make(chan struct{}, cfg.MaxConns), conns: map[net.Conn]struct{}{}}, nil
}

func (s *Server) Listen() (err error) {
	s.ln, err = net.Listen("tcp", s.cfg.Addr)
	return err
}

func (s *Server) Addr() net.Addr { return s.ln.Addr() }

func (s *Server) ActiveConns() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.conns)
}

// Serve accepts connections until ctx is cancelled, then drains: live
// connections get DrainTimeout to finish before they are closed.
func (s *Server) Serve(ctx context.Context) error {
	defer context.AfterFunc(ctx, func() { s.ln.Close() })()
	err := s.acceptLoop(ctx)
	s.ln.Close()
	s.drain()
	return err
}

// acceptLoop takes a slot before Accept, so clients beyond MaxConns wait in
// the kernel backlog instead of being accepted and refused.
func (s *Server) acceptLoop(ctx context.Context) error {
	for {
		select {
		case s.sem <- struct{}{}:
		case <-ctx.Done():
			return nil
		}
		conn, err := s.accept(ctx)
		if err != nil {
			<-s.sem
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		s.wg.Add(1)
		go s.handle(conn)
	}
}

// accept retries transient errors (fd exhaustion, aborted handshakes) with backoff.
func (s *Server) accept(ctx context.Context) (net.Conn, error) {
	delay := 5 * time.Millisecond
	for {
		conn, err := s.ln.Accept()
		if err == nil || !transient(err) {
			return conn, err
		}
		s.cfg.Logger.Warn("accept failed, retrying", "err", err, "delay", delay)
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil, err
		}
		delay = min(delay*2, time.Second)
	}
}

func transient(err error) bool {
	var ne net.Error
	return (errors.As(err, &ne) && ne.Timeout()) ||
		errors.Is(err, syscall.EMFILE) || errors.Is(err, syscall.ENFILE) || errors.Is(err, syscall.ECONNABORTED)
}

func (s *Server) handle(conn net.Conn) {
	defer s.wg.Done()
	defer func() { <-s.sem }()
	s.track(conn, true)
	defer s.track(conn, false)
	defer conn.Close()

	r := bufio.NewReader(conn)
	var out []byte
	for {
		conn.SetReadDeadline(time.Now().Add(s.cfg.IdleTimeout))
		line, err := lineproto.ReadLine(r, s.cfg.MaxLine)
		if err != nil {
			s.cfg.Logger.Debug("connection closed", "remote", conn.RemoteAddr(), "err", err)
			return
		}
		var quit bool
		out, quit = lineproto.Respond(out[:0], line)
		conn.SetWriteDeadline(time.Now().Add(s.cfg.WriteTimeout))
		if _, err := conn.Write(out); err != nil || quit {
			return
		}
	}
}

func (s *Server) drain() {
	done := make(chan struct{})
	go func() { s.wg.Wait(); close(done) }()
	select {
	case <-done:
		return
	case <-time.After(s.cfg.DrainTimeout):
	}
	s.mu.Lock()
	for c := range s.conns {
		c.Close()
	}
	s.mu.Unlock()
	<-done
}

func (s *Server) track(c net.Conn, add bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if add {
		s.conns[c] = struct{}{}
	} else {
		delete(s.conns, c)
	}
}
