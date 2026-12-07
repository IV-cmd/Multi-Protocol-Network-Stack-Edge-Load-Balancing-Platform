// Package balancer chooses which backend gets the next connection.
package balancer

import (
	"context"
	"net"
	"slices"
	"sync/atomic"
	"time"
)

type Backend struct {
	Addr   string
	Active atomic.Int64 // connections being relayed right now
	down   atomic.Bool  // failed its last health probe
}

type Pool struct {
	LeastConn bool // order by fewest active connections instead of plain rotation
	backends  []*Backend
	next      atomic.Uint64
}

func (b *Backend) Up() bool { return !b.down.Load() }

func (p *Pool) Backends() []*Backend { return p.backends }

func NewPool(addrs []string) *Pool {
	p := &Pool{}
	for _, a := range addrs {
		p.backends = append(p.backends, &Backend{Addr: a})
	}
	return p
}

// Candidates lists the healthy backends in the order to try them. Round-robin rotates the first
// choice by one each call; with LeastConn that rotation only breaks ties between equal counts.
func (p *Pool) Candidates() []*Backend {
	n := len(p.backends)
	start := int(p.next.Add(1) % uint64(n))
	out := make([]*Backend, 0, n)
	for i := range n {
		if b := p.backends[(start+i)%n]; !b.down.Load() {
			out = append(out, b)
		}
	}
	if p.LeastConn { // counts may shift while sorting; the order is a hint, not a lock
		slices.SortStableFunc(out, func(a, b *Backend) int { return int(a.Active.Load() - b.Active.Load()) })
	}
	return out
}

// Check probes every backend with a TCP connect each interval until ctx ends.
// shortcut: one failed probe ejects and one success restores; add rise/fall counts if probes flap.
func (p *Pool) Check(ctx context.Context, interval, timeout time.Duration) {
	for {
		for _, b := range p.backends {
			c, err := net.DialTimeout("tcp", b.Addr, timeout)
			if err == nil {
				c.Close()
			}
			b.down.Store(err != nil)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}
