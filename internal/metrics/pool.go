package metrics

import (
	"fmt"

	"netstack/internal/balancer"
)

// Up registers a 1/0 gauge per backend: 0 once its health probe fails.
func (r *Registry) Up(proxy string, p *balancer.Pool) {
	for _, b := range p.Backends() {
		r.Add(fmt.Sprintf("netstack_backend_up{proxy=%q,addr=%q}", proxy, b.Addr), "gauge", "1 if the backend passes its health probe.",
			func() float64 {
				if b.Up() {
					return 1
				}
				return 0
			})
	}
}

// Active registers connections being relayed per backend. Only the L4 proxy keeps this count.
func (r *Registry) Active(proxy string, p *balancer.Pool) {
	for _, b := range p.Backends() {
		r.Add(fmt.Sprintf("netstack_backend_active_connections{proxy=%q,addr=%q}", proxy, b.Addr), "gauge", "Connections being relayed to the backend.",
			func() float64 { return float64(b.Active.Load()) })
	}
}
