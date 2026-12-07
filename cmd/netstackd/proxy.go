package main

import (
	"context"
	"net"
	"strings"
	"time"

	"netstack/internal/balancer"
	"netstack/internal/l4proxy"
	"netstack/internal/tcpsrv"
)

// serveProxy forwards TCP from ln to the comma-separated backends until ctx ends.
func serveProxy(ctx context.Context, ln net.Listener, backends string, leastConn bool, maxConns int) error {
	pool := balancer.NewPool(strings.Split(backends, ","))
	pool.LeastConn = leastConn
	go pool.Check(ctx, 2*time.Second, time.Second)
	p := &l4proxy.Proxy{Pool: pool, DialTimeout: 2 * time.Second}
	return (&tcpsrv.Server{MaxConns: maxConns, Drain: 10 * time.Second, Handle: p.Handle}).Serve(ctx, ln)
}
