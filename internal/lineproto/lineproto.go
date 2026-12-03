// Package lineproto answers the one-line text commands both servers speak.
package lineproto

import "strings"

// Reply returns the response to one command line, and whether the client asked to disconnect.
func Reply(line string) (reply string, quit bool) {
	cmd, arg, _ := strings.Cut(line, " ")
	switch cmd {
	case "PING":
		return "PONG\n", false
	case "ECHO":
		return arg + "\n", false
	case "QUIT":
		return "BYE\n", true
	}
	return "ERR unknown command\n", false
}
