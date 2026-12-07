package metrics

import (
	"net/http/httptest"
	"testing"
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
