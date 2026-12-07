package metrics

import (
	"net/http"
	"sync/atomic"
	"time"
)

// Track wraps h and registers <prefix>_requests_total, _errors_total (status 500 and up)
// and _request_seconds_sum. Average latency is rate(sum) / rate(requests_total).
func (r *Registry) Track(prefix string, h http.Handler) http.Handler {
	var reqs, errs, nanos atomic.Int64
	r.Add(prefix+"_requests_total", "counter", "Requests served.", func() float64 { return float64(reqs.Load()) })
	r.Add(prefix+"_errors_total", "counter", "Responses with status 500 or above.", func() float64 { return float64(errs.Load()) })
	r.Add(prefix+"_request_seconds_sum", "counter", "Total seconds spent serving requests.", func() float64 { return float64(nanos.Load()) / 1e9 })
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, code: http.StatusOK}
		h.ServeHTTP(sw, req)
		reqs.Add(1)
		nanos.Add(int64(time.Since(start)))
		if sw.code >= 500 {
			errs.Add(1)
		}
	})
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (s *statusWriter) WriteHeader(code int) {
	s.code = code
	s.ResponseWriter.WriteHeader(code)
}

// Unwrap keeps Flush and Hijack working for streaming and upgrades.
func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }
