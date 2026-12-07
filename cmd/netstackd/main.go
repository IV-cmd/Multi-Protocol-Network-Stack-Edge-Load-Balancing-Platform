// Command netstackd serves the line protocol over TCP, UDP, HTTP and gRPC until interrupted.
package main

import (
	"context"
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
	"netstack/internal/tcpsrv"
	"netstack/internal/udpsrv"
)

func main() {
	tcpAddr := flag.String("tcp", ":9000", "TCP listen address")
	udpAddr := flag.String("udp", ":9001", "UDP listen address")
	httpAddr := flag.String("http", ":9002", "HTTP listen address (HTTP/1.1 and h2c)")
	grpcAddr := flag.String("grpc", ":9003", "gRPC listen address")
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
	gln, err := net.Listen("tcp", *grpcAddr)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("listening tcp=%s udp=%s http=%s grpc=%s", ln.Addr(), pc.LocalAddr(), hln.Addr(), gln.Addr())

	grpcDone := make(chan error, 1)
	go func() { grpcDone <- grpcsrv.Serve(ctx, gln, 10*time.Second); stop() }()

	httpDone := make(chan error, 1)
	go func() { httpDone <- httpsrv.Serve(ctx, hln, httpsrv.Handler(), 10*time.Second); stop() }()

	udpDone := make(chan error, 1)
	go func() { udpDone <- udpsrv.Serve(pc, 1500); stop() }() // a dead UDP server stops the whole process

	tcp := &tcpsrv.Server{Idle: 30 * time.Second, MaxLine: 4096, MaxConns: *maxConns, Drain: 10 * time.Second}
	err = tcp.Serve(ctx, ln)
	pc.Close()
	if err := errors.Join(err, <-udpDone, <-httpDone, <-grpcDone); err != nil {
		log.Fatal(err)
	}
}
