package main

import (
	"context"
	"crypto/tls"
	"log"
	"net"
	"strings"
	"time"

	"netstack/internal/balancer"
	"netstack/internal/httpsrv"
	"netstack/internal/l4proxy"
	"netstack/internal/l7proxy"
	"netstack/internal/metrics"
	"netstack/internal/tcpsrv"
)

// serveProxy forwards TCP from ln to the comma-separated backends until ctx ends.
func serveProxy(ctx context.Context, ln net.Listener, backends string, leastConn bool, maxConns int, reg *metrics.Registry) error {
	pool := newPool(ctx, backends)
	pool.LeastConn = leastConn
	reg.Up("l4", pool)
	reg.Active("l4", pool)
	p := &l4proxy.Proxy{Pool: pool, DialTimeout: 2 * time.Second}
	return (&tcpsrv.Server{MaxConns: maxConns, Drain: 10 * time.Second, Handle: p.Handle}).Serve(ctx, ln)
}

// newPool probes the comma-separated backends in the background until ctx ends.
func newPool(ctx context.Context, backends string) *balancer.Pool {
	pool := balancer.NewPool(strings.Split(backends, ","))
	go pool.Check(ctx, 2*time.Second, time.Second)
	return pool
}

// startL7 serves the HTTP reverse proxy when addr is set. A dead proxy stops the whole process.
func startL7(ctx context.Context, stop func(), addr, backends string, reg *metrics.Registry, tlsCfg *tls.Config) <-chan error {
	done := make(chan error, 1)
	if addr == "" {
		done <- nil
		return done
	}
	if backends == "" {
		log.Fatal("-l7 needs -l7-backends")
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("l7 proxying %s -> %s", ln.Addr(), backends)
	pool := newPool(ctx, backends)
	reg.Up("l7", pool)
	h := reg.Track("netstack_l7", l7proxy.Handler(pool, tlsCfg))
	go func() { done <- httpsrv.Serve(ctx, ln, h, 10*time.Second); stop() }()
	return done
}
