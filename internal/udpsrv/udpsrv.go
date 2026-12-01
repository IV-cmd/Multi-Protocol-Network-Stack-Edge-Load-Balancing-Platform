// Package udpsrv serves the line protocol over UDP: reader goroutines feed a
// bounded queue drained by a fixed worker pool.
package udpsrv

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"netstack/internal/lineproto"
	"netstack/internal/netutil"
)

// Handler appends the reply for req to dst. It must not keep req after returning.
type Handler func(dst, req []byte) []byte

type Config struct {
	Addr        string
	Workers     int
	QueueSize   int // datagrams waiting for a worker; beyond this they are dropped
	MaxDatagram int // largest datagram served, bytes
	Sockets     int // sockets sharing the port via SO_REUSEPORT; below 1 means 1
	Handler     Handler
	Logger      *slog.Logger
}

// Stats counts datagrams read (Received, including oversize), dropped on a full
// queue (Dropped) and discarded for exceeding MaxDatagram (Oversize).
type Stats struct{ Received, Dropped, Oversize uint64 }

type packet struct {
	buf  *[]byte
	n    int
	addr netip.AddrPort
	conn *net.UDPConn
}

type Server struct {
	cfg                         Config
	conns                       []*net.UDPConn
	queue                       chan packet
	pool                        sync.Pool
	received, dropped, oversize atomic.Uint64
}

func New(cfg Config) (*Server, error) {
	if cfg.Workers <= 0 || cfg.QueueSize <= 0 || cfg.MaxDatagram <= 0 {
		return nil, errors.New("udpsrv: Workers, QueueSize and MaxDatagram must be positive")
	}
	cfg.Sockets = max(cfg.Sockets, 1)
	if cfg.Handler == nil {
		cfg.Handler = respond
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	s := &Server{cfg: cfg, queue: make(chan packet, cfg.QueueSize)}
	s.pool.New = func() any { b := make([]byte, cfg.MaxDatagram+1); return &b } // +1 detects oversize
	return s, nil
}

func respond(dst, req []byte) []byte {
	out, _ := lineproto.Respond(dst, bytes.TrimRight(req, "\r\n"))
	return out
}

// Listen binds Sockets sockets; later ones reuse the port the first resolved.
func (s *Server) Listen() error {
	addr := s.cfg.Addr
	for range s.cfg.Sockets {
		c, err := s.listenOne(addr)
		if err != nil {
			s.closeSockets()
			return err
		}
		s.conns = append(s.conns, c)
		addr = c.LocalAddr().String()
	}
	return nil
}

// SO_REUSEPORT is set only for multi-socket mode, so a single-socket server
// still refuses a port someone else holds.
func (s *Server) listenOne(addr string) (*net.UDPConn, error) {
	lc := net.ListenConfig{}
	if s.cfg.Sockets > 1 {
		lc.Control = netutil.ReusePortControl
	}
	pc, err := lc.ListenPacket(context.Background(), "udp", addr)
	if err != nil {
		return nil, err
	}
	return pc.(*net.UDPConn), nil
}

func (s *Server) Addr() netip.AddrPort { return s.conns[0].LocalAddr().(*net.UDPAddr).AddrPort() }

func (s *Server) Stats() Stats {
	return Stats{s.received.Load(), s.dropped.Load(), s.oversize.Load()}
}

// Serve runs until ctx is cancelled, then finishes the queued datagrams.
func (s *Server) Serve(ctx context.Context) error {
	defer context.AfterFunc(ctx, s.closeSockets)()
	var readers, workers sync.WaitGroup
	for _, c := range s.conns {
		run(&readers, func() { s.readLoop(c) })
	}
	for range s.cfg.Workers {
		run(&workers, s.work)
	}
	readers.Wait()
	close(s.queue)
	workers.Wait()
	return nil
}

func run(wg *sync.WaitGroup, f func()) {
	wg.Add(1)
	go func() { defer wg.Done(); f() }()
}

func (s *Server) closeSockets() {
	for _, c := range s.conns {
		c.Close()
	}
}

func (s *Server) readLoop(c *net.UDPConn) {
	for {
		buf := s.pool.Get().(*[]byte)
		n, addr, err := c.ReadFromUDPAddrPort(*buf)
		if err != nil {
			s.pool.Put(buf)
			if errors.Is(err, net.ErrClosed) {
				return
			}
			s.cfg.Logger.Warn("udp read failed", "err", err)
			time.Sleep(10 * time.Millisecond) // bound the spin if the error persists
			continue
		}
		s.received.Add(1)
		s.enqueue(packet{buf, n, addr, c})
	}
}

// enqueue never blocks: under overload the datagram is dropped and counted.
func (s *Server) enqueue(p packet) {
	switch {
	case p.n > s.cfg.MaxDatagram:
		s.oversize.Add(1)
	default:
		select {
		case s.queue <- p:
			return
		default:
			s.dropped.Add(1)
		}
	}
	s.pool.Put(p.buf)
}

func (s *Server) work() {
	var out []byte
	for p := range s.queue {
		out = s.cfg.Handler(out[:0], (*p.buf)[:p.n])
		if len(out) > 0 {
			if _, err := p.conn.WriteToUDPAddrPort(out, p.addr); err != nil {
				s.cfg.Logger.Debug("udp write failed", "err", err)
			}
		}
		s.pool.Put(p.buf)
	}
}
