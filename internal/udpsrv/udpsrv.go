// Package udpsrv serves the line protocol over UDP, one datagram per command.
package udpsrv

import (
	"errors"
	"net"
	"strings"

	"netstack/internal/lineproto"
)

// Serve answers datagrams on pc until pc is closed. Datagrams over maxSize bytes are dropped.
func Serve(pc net.PacketConn, maxSize int) error {
	buf := make([]byte, maxSize+1) // the spare byte shows a datagram was cut off
	for {
		n, addr, err := pc.ReadFrom(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		if n > maxSize {
			continue
		}
		reply, _ := lineproto.Reply(strings.TrimRight(string(buf[:n]), "\r\n"))
		pc.WriteTo([]byte(reply), addr) // best effort: UDP gives no delivery guarantee anyway
	}
}
