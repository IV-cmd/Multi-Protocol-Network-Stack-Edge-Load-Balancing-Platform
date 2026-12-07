package grpcsrv

import (
	"context"
	"net"
	"time"
)

// Serve runs the gRPC server on ln until ctx ends, then lets in-flight calls finish for up to drain.
func Serve(ctx context.Context, ln net.Listener, drain time.Duration) error {
	s := New()
	failed := make(chan error, 1)
	go func() { failed <- s.Serve(ln) }()
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	stopped := make(chan struct{})
	go func() { s.GracefulStop(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(drain):
		s.Stop() // drain ran out: cut off what is left
	}
	return <-failed
}
