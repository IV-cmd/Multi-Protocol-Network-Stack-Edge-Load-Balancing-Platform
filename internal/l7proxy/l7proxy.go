// Package l7proxy forwards HTTP requests to the backends of a pool.
package l7proxy

import (
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/http/httputil"
	"time"

	"netstack/internal/balancer"
)

// Handler forwards to the pool over plain HTTP, or over HTTPS when tlsCfg is set.
func Handler(pool *balancer.Pool, tlsCfg *tls.Config) http.Handler {
	scheme := "http"
	if tlsCfg != nil {
		scheme = "https"
	}
	return &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.Out.URL.Scheme, r.Out.URL.Host, r.Out.Host = scheme, "backend", "" // host is chosen per attempt below
			r.SetXForwarded()                                                    // replaces any X-Forwarded-* the client sent
		},
		Transport: failover{pool, &http.Transport{
			TLSClientConfig:       tlsCfg,
			DialContext:           (&net.Dialer{Timeout: 2 * time.Second}).DialContext,
			ResponseHeaderTimeout: 10 * time.Second,
			MaxIdleConnsPerHost:   32,
			IdleConnTimeout:       90 * time.Second,
		}},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "bad gateway", http.StatusBadGateway)
		},
	}
}

// failover sends the request to the first backend that accepts a connection.
type failover struct {
	pool *balancer.Pool
	next http.RoundTripper
}

func (f failover) RoundTrip(r *http.Request) (*http.Response, error) {
	err := errors.New("no healthy backend")
	for _, b := range f.pool.Candidates() {
		out := r.Clone(r.Context())
		out.URL.Host = b.Addr
		resp, e := f.next.RoundTrip(out)
		if e == nil {
			return resp, nil
		}
		var op *net.OpError
		if !errors.As(e, &op) || op.Op != "dial" {
			return nil, e // the backend may have seen the request: never send it twice
		}
		err = e
	}
	return nil, err
}
