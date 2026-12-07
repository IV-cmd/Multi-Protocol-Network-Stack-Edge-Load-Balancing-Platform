// Package metrics writes counters and gauges in the Prometheus text format.
package metrics

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
)

type series struct {
	name, kind, help string // name may carry labels: `up{addr="a:1"}`
	value            func() float64
}

type Registry struct {
	mu  sync.Mutex
	all []series
}

// Add registers one series. Add the series of one metric one after another: Prometheus wants them grouped.
func (r *Registry) Add(name, kind, help string, value func() float64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.all = append(r.all, series{name, kind, help, value})
}

func (r *Registry) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	last := ""
	for _, s := range r.all {
		base, _, _ := strings.Cut(s.name, "{")
		if base != last {
			fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s %s\n", base, s.help, base, s.kind)
			last = base
		}
		fmt.Fprintf(w, "%s %g\n", s.name, s.value())
	}
}
