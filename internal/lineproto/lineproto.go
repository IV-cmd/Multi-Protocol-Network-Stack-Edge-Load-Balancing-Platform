// Package lineproto frames and answers the newline-terminated text protocol
// shared by the TCP and UDP servers.
package lineproto

import (
	"bufio"
	"bytes"
	"errors"
	"io"
)

var ErrLineTooLong = errors.New("line too long")

// ReadLine returns the next line without its terminator. The slice is only
// valid until the next read. Memory use is bounded by max plus the reader's buffer.
func ReadLine(r *bufio.Reader, max int) ([]byte, error) {
	var line []byte
	for {
		chunk, err := r.ReadSlice('\n')
		if len(line)+len(chunk) > max+2 { // +2 for \r\n
			return nil, ErrLineTooLong
		}
		if err == nil && line == nil {
			return trimEOL(chunk, max)
		}
		line = append(line, chunk...)
		switch err {
		case nil:
			return trimEOL(line, max)
		case bufio.ErrBufferFull: // line continues in the next chunk
		case io.EOF:
			if len(line) == 0 {
				return nil, io.EOF
			}
			return nil, io.ErrUnexpectedEOF
		default:
			return nil, err
		}
	}
}

func trimEOL(b []byte, max int) ([]byte, error) {
	b = bytes.TrimSuffix(b, []byte("\n"))
	b = bytes.TrimSuffix(b, []byte("\r"))
	if len(b) > max {
		return nil, ErrLineTooLong
	}
	return b, nil
}

// Respond appends the reply for one command line to dst. quit is true when
// the client asked to close the session.
func Respond(dst, line []byte) (out []byte, quit bool) {
	cmd, arg, _ := bytes.Cut(line, []byte(" "))
	switch string(cmd) {
	case "PING":
		return append(dst, "PONG\n"...), false
	case "ECHO":
		return append(append(dst, arg...), '\n'), false
	case "QUIT":
		return append(dst, "BYE\n"...), true
	}
	return append(dst, "ERR unknown command\n"...), false
}
