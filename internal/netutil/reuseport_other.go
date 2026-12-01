//go:build !linux

package netutil

import (
	"errors"
	"syscall"
)

func ReusePortControl(network, address string, c syscall.RawConn) error {
	return errors.New("netutil: SO_REUSEPORT multi-socket mode is only supported on Linux")
}
