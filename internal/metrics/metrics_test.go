package metrics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"netstack/internal/balancer"
)

func TestScrapeTextFormat(t *testing.T) {
	var r Registry
	n := 7.0
	r.Add("demo_total", "counter", "Things done.", func() float64 { return n })
	r.Add(`demo_up{addr="a:1"}`, "gauge", "Is it up.", func() float64 { return 1 })
	r.Add(`demo_up{addr="b:2"}`, "gauge", "Is it up.", func() float64 { return 0 })

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	want := `# HELP demo_total Things done.
# TYPE demo_total counter
demo_total 7
# HELP demo_up Is it up.
# TYPE demo_up gauge
demo_up{addr="a:1"} 1
demo_up{addr="b:2"} 0
`
	if rec.Body.String() != want {
		t.Errorf("got:\n%s", rec.Body)
	}
}

func TestTrackCountsRequestsAndServerErrors(t *testing.T) {
	var r Registry
	h := r.Track("demo", http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/bad" {
			http.Error(w, "x", http.StatusBadGateway)
		}
	}))
	for _, path := range []string{"/ok", "/bad", "/ok"} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", path, nil))
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	for _, want := range []string{"demo_requests_total 3\n", "demo_errors_total 1\n"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("missing %q in:\n%s", want, rec.Body)
		}
	}
}

func TestPoolGauges(t *testing.T) {
	var r Registry
	p := balancer.NewPool([]string{"a:1", "b:2"})
	p.Backends()[1].Active.Store(3)
	r.Up("l4", p)
	r.Active("l4", p)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	for _, want := range []string{`netstack_backend_up{proxy="l4",addr="a:1"} 1`, `netstack_backend_active_connections{proxy="l4",addr="b:2"} 3`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("missing %q in:\n%s", want, rec.Body)
		}
	}
}
