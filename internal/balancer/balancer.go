// Package balancer chooses which backend gets the next connection.
package balancer

import (
	"slices"
	"sync/atomic"
)

type Backend struct {
	Addr   string
	Active atomic.Int64 // connections being relayed right now
}

type Pool struct {
	LeastConn bool // order by fewest active connections instead of plain rotation
	backends  []*Backend
	next      atomic.Uint64
}

func NewPool(addrs []string) *Pool {
	p := &Pool{}
	for _, a := range addrs {
		p.backends = append(p.backends, &Backend{Addr: a})
	}
	return p
}

// Candidates lists every backend in the order to try them. Round-robin rotates the first
// choice by one each call; with LeastConn that rotation only breaks ties between equal counts.
func (p *Pool) Candidates() []*Backend {
	n := len(p.backends)
	start := int(p.next.Add(1) % uint64(n))
	out := make([]*Backend, 0, n)
	for i := range n {
		out = append(out, p.backends[(start+i)%n])
	}
	if p.LeastConn { // counts may shift while sorting; the order is a hint, not a lock
		slices.SortStableFunc(out, func(a, b *Backend) int { return int(a.Active.Load() - b.Active.Load()) })
	}
	return out
}
