// Command netstackd serves the line protocol over TCP, UDP, HTTP and gRPC, and optionally a TCP proxy, until interrupted.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"netstack/internal/grpcsrv"
	"netstack/internal/httpsrv"
	"netstack/internal/metrics"
	"netstack/internal/mtls"
	"netstack/internal/tcpsrv"
	"netstack/internal/udpsrv"
)

func main() {
	tcpAddr := flag.String("tcp", ":9000", "TCP listen address")
	udpAddr := flag.String("udp", ":9001", "UDP listen address")
	httpAddr := flag.String("http", ":9002", "HTTP listen address (HTTP/1.1 and h2c)")
	grpcAddr := flag.String("grpc", ":9003", "gRPC listen address")
	proxyAddr := flag.String("proxy", "", "TCP proxy listen address (off when empty)")
	backends := flag.String("backends", "", "proxy backends, comma-separated host:port")
	lb := flag.String("lb", "round-robin", "proxy balancing: round-robin or least-conn")
	l7Addr := flag.String("l7", "", "HTTP reverse proxy listen address (off when empty)")
	l7Backends := flag.String("l7-backends", "", "reverse proxy backends, comma-separated host:port")
	adminAddr := flag.String("admin", "127.0.0.1:9090", "metrics and health listen address (off when empty)")
	certFile := flag.String("cert", "", "certificate for mutual TLS: the HTTP server requires client certificates, the L7 proxy uses it towards its backends")
	keyFile := flag.String("key", "", "private key for -cert")
	caFile := flag.String("ca", "", "CA that must have signed every peer certificate")
	maxConns := flag.Int("max-conns", 1024, "max concurrent TCP connections")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	ln, err := net.Listen("tcp", *tcpAddr)
	if err != nil {
		log.Fatal(err)
	}
	pc, err := net.ListenPacket("udp", *udpAddr)
	if err != nil {
		log.Fatal(err)
	}
	hln, err := net.Listen("tcp", *httpAddr)
	if err != nil {
		log.Fatal(err)
	}
	var tlsCfg *tls.Config
	if *certFile != "" {
		if tlsCfg, err = mtls.Config(*certFile, *keyFile, *caFile); err != nil {
			log.Fatal(err)
		}
		hln = tls.NewListener(hln, tlsCfg)
	}
	gln, err := net.Listen("tcp", *grpcAddr)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("listening tcp=%s udp=%s http=%s grpc=%s", ln.Addr(), pc.LocalAddr(), hln.Addr(), gln.Addr())

	reg := &metrics.Registry{}
	grpcDone := make(chan error, 1)
	go func() { grpcDone <- grpcsrv.Serve(ctx, gln, 10*time.Second); stop() }()

	proxyDone := make(chan error, 1)
	if *proxyAddr == "" {
		proxyDone <- nil
	} else {
		if *backends == "" || (*lb != "round-robin" && *lb != "least-conn") {
			log.Fatal("-proxy needs -backends and -lb round-robin|least-conn")
		}
		pln, err := net.Listen("tcp", *proxyAddr)
		if err != nil {
			log.Fatal(err)
		}
		log.Printf("proxying %s -> %s (%s)", pln.Addr(), *backends, *lb)
		go func() { proxyDone <- serveProxy(ctx, pln, *backends, *lb == "least-conn", *maxConns, reg); stop() }()
	}

	l7Done := startL7(ctx, stop, *l7Addr, *l7Backends, reg, tlsCfg)
	adminDone := startAdmin(ctx, stop, *adminAddr, reg)

	httpDone := make(chan error, 1)
	go func() { httpDone <- httpsrv.Serve(ctx, hln, httpsrv.Handler(), 10*time.Second); stop() }()

	udpDone := make(chan error, 1)
	go func() { udpDone <- udpsrv.Serve(pc, 1500); stop() }() // a dead UDP server stops the whole process

	tcp := &tcpsrv.Server{Idle: 30 * time.Second, MaxLine: 4096, MaxConns: *maxConns, Drain: 10 * time.Second}
	err = tcp.Serve(ctx, ln)
	pc.Close()
	if err := errors.Join(err, <-udpDone, <-httpDone, <-grpcDone, <-proxyDone, <-l7Done, <-adminDone); err != nil {
		log.Fatal(err)
	}
}
