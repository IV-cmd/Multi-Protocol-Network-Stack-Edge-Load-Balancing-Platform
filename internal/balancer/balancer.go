// Package balancer chooses which backend gets the next connection.
package balancer

import "sync/atomic"

type Backend struct {
	Addr string
}

type Pool struct {
	backends []*Backend
	next     atomic.Uint64
}

func NewPool(addrs []string) *Pool {
	p := &Pool{}
	for _, a := range addrs {
		p.backends = append(p.backends, &Backend{Addr: a})
	}
	return p
}

// Candidates lists every backend in the order to try them: round-robin, so the
// first choice moves on by one each call and the rest are the fallbacks.
func (p *Pool) Candidates() []*Backend {
	n := len(p.backends)
	start := int(p.next.Add(1) % uint64(n))
	out := make([]*Backend, 0, n)
	for i := range n {
		out = append(out, p.backends[(start+i)%n])
	}
	return out
}
