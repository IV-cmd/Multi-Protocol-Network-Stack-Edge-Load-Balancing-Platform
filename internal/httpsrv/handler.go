// Package httpsrv serves the line protocol over HTTP.
package httpsrv

import (
	"io"
	"net/http"
	"strings"

	"netstack/internal/lineproto"
)

// Handler replies to a POST whose body is one command line.
func Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
		if err != nil { // over the limit, or the client went away
			http.Error(w, "request too large", http.StatusRequestEntityTooLarge)
			return
		}
		reply, _ := lineproto.Reply(strings.TrimRight(string(body), "\r\n"))
		io.WriteString(w, reply)
	})
}
