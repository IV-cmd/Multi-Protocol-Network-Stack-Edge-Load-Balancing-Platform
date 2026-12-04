package httpsrv

import (
	"context"
	"net"
	"net/http"
	"time"
)

// Serve runs h on ln until ctx ends, then gives in-flight requests up to drain to finish.
func Serve(ctx context.Context, ln net.Listener, h http.Handler, drain time.Duration) error {
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second, // slow headers (slowloris)
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    8 << 10,
	}
	srv.Protocols = new(http.Protocols)
	srv.Protocols.SetHTTP1(true)
	srv.Protocols.SetUnencryptedHTTP2(true) // h2c: HTTP/2 without TLS, same port as HTTP/1.1
	srv.HTTP2 = &http.HTTP2Config{MaxConcurrentStreams: 100}
	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(ln) }()
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	dctx, cancel := context.WithTimeout(context.Background(), drain)
	defer cancel()
	if srv.Shutdown(dctx) != nil {
		srv.Close() // drain ran out: cut off what is left
	}
	<-failed
	return nil
}
