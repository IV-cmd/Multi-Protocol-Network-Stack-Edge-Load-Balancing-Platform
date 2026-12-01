// Command netstackd serves the line protocol over TCP and UDP.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"netstack/internal/tcpsrv"
	"netstack/internal/udpsrv"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := run(ctx, os.Args[1:], os.Stderr, nil)
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "netstackd:", err)
		os.Exit(1)
	}
}

// run starts both servers and blocks until ctx ends or one of them fails.
// ready, if set, receives the bound addresses once both are listening.
func run(ctx context.Context, args []string, stderr io.Writer, ready func(tcp, udp string)) error {
	fs := flag.NewFlagSet("netstackd", flag.ContinueOnError)
	fs.SetOutput(stderr)
	tcpAddr := fs.String("tcp", ":9000", "TCP listen address")
	udpAddr := fs.String("udp", ":9001", "UDP listen address")
	maxConns := fs.Int("max-conns", 1024, "max concurrent TCP connections")
	idle := fs.Duration("idle", 30*time.Second, "TCP idle timeout")
	drain := fs.Duration("drain", 10*time.Second, "TCP shutdown drain timeout")
	workers := fs.Int("udp-workers", 4, "UDP worker goroutines")
	sockets := fs.Int("udp-sockets", 1, "UDP sockets sharing the port (SO_REUSEPORT)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(stderr, nil))

	tcp, err := tcpsrv.New(tcpsrv.Config{Addr: *tcpAddr, MaxConns: *maxConns, MaxLine: 4096,
		IdleTimeout: *idle, WriteTimeout: 10 * time.Second, DrainTimeout: *drain, Logger: log})
	if err != nil {
		return err
	}
	udp, err := udpsrv.New(udpsrv.Config{Addr: *udpAddr, Workers: *workers, QueueSize: 1024,
		MaxDatagram: 1500, Sockets: *sockets, Logger: log})
	if err != nil {
		return err
	}
	if err := errors.Join(tcp.Listen(), udp.Listen()); err != nil {
		return err
	}
	log.Info("listening", "tcp", tcp.Addr().String(), "udp", udp.Addr().String())
	if ready != nil {
		ready(tcp.Addr().String(), udp.Addr().String())
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	errs := make(chan error, 2)
	for _, serve := range []func(context.Context) error{tcp.Serve, udp.Serve} {
		go func() { err := serve(ctx); cancel(); errs <- err }() // one failing stops the other
	}
	return errors.Join(<-errs, <-errs)
}
