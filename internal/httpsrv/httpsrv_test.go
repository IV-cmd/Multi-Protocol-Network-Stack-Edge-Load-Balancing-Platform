package httpsrv

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandler(t *testing.T) {
	srv := httptest.NewServer(Handler())
	defer srv.Close()
	tests := []struct {
		name, method, body, want string
		code                     int
	}{
		{"command", "POST", "PING", "PONG\n", 200},
		{"wrong method", "GET", "", "", 405},
		{"body too large", "POST", strings.Repeat("a", 5000), "", 413},
	}
	for _, tc := range tests {
		req, _ := http.NewRequest(tc.method, srv.URL, strings.NewReader(tc.body))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != tc.code || (tc.want != "" && string(got) != tc.want) {
			t.Errorf("%s: got %d %q", tc.name, resp.StatusCode, got)
		}
	}
}
