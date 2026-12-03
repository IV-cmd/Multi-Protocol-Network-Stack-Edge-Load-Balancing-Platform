// Command netstackd serves the line protocol over TCP and UDP until interrupted.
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

	"netstack/internal/tcpsrv"
	"netstack/internal/udpsrv"
)

func main() {
	tcpAddr := flag.String("tcp", ":9000", "TCP listen address")
	udpAddr := flag.String("udp", ":9001", "UDP listen address")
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
	log.Printf("listening tcp=%s udp=%s", ln.Addr(), pc.LocalAddr())

	udpDone := make(chan error, 1)
	go func() { udpDone <- udpsrv.Serve(pc, 1500); stop() }() // a dead UDP server stops the whole process

	tcp := &tcpsrv.Server{Idle: 30 * time.Second, MaxLine: 4096, MaxConns: *maxConns, Drain: 10 * time.Second}
	err = tcp.Serve(ctx, ln)
	pc.Close()
	if err := errors.Join(err, <-udpDone); err != nil {
		log.Fatal(err)
	}
}
