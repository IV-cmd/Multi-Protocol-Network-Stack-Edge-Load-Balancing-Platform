//go:build linux

// Package netutil holds small socket helpers.
package netutil

import (
	"syscall"

	"golang.org/x/sys/unix"
)

// ReusePortControl is a net.ListenConfig.Control hook that sets SO_REUSEPORT,
// letting several sockets share one port with the kernel spreading flows across them.
func ReusePortControl(network, address string, c syscall.RawConn) error {
	var sockErr error
	if err := c.Control(func(fd uintptr) {
		sockErr = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_REUSEPORT, 1)
	}); err != nil {
		return err
	}
	return sockErr
}
