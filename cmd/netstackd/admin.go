package main

import (
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"time"

	"netstack/internal/httpsrv"
	"netstack/internal/metrics"
)

// startAdmin serves /metrics and /healthz when addr is set. A dead admin server stops the whole process.
func startAdmin(ctx context.Context, stop func(), addr string, reg *metrics.Registry) <-chan error {
	done := make(chan error, 1)
	if addr == "" {
		done <- nil
		return done
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/metrics", reg)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok\n") })
	log.Printf("admin on %s", ln.Addr())
	go func() { done <- httpsrv.Serve(ctx, ln, mux, 5*time.Second); stop() }()
	return done
}
