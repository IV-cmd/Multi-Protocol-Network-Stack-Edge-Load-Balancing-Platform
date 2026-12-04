// Command netstackd serves the line protocol over TCP, UDP and HTTP until interrupted.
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

	"netstack/internal/httpsrv"
	"netstack/internal/tcpsrv"
	"netstack/internal/udpsrv"
)

func main() {
	tcpAddr := flag.String("tcp", ":9000", "TCP listen address")
	udpAddr := flag.String("udp", ":9001", "UDP listen address")
	httpAddr := flag.String("http", ":9002", "HTTP listen address (HTTP/1.1 and h2c)")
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
	log.Printf("listening tcp=%s udp=%s http=%s", ln.Addr(), pc.LocalAddr(), hln.Addr())

	httpDone := make(chan error, 1)
	go func() { httpDone <- httpsrv.Serve(ctx, hln, httpsrv.Handler(), 10*time.Second); stop() }()

	udpDone := make(chan error, 1)
	go func() { udpDone <- udpsrv.Serve(pc, 1500); stop() }() // a dead UDP server stops the whole process

	tcp := &tcpsrv.Server{Idle: 30 * time.Second, MaxLine: 4096, MaxConns: *maxConns, Drain: 10 * time.Second}
	err = tcp.Serve(ctx, ln)
	pc.Close()
	if err := errors.Join(err, <-udpDone, <-httpDone); err != nil {
		log.Fatal(err)
	}
}
