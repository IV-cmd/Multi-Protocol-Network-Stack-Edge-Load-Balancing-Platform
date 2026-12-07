package l7proxy

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func get(t *testing.T, url string, header ...string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	for i := 0; i < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestForwardsAndReplacesClientForwardedFor(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s %s xff=%s", r.Method, r.URL.Path, r.Header.Get("X-Forwarded-For"))
	}))
	defer up.Close()
	proxy := httptest.NewServer(Handler(up.Listener.Addr().String()))
	defer proxy.Close()

	// a client-supplied X-Forwarded-For is not trusted; the proxy states who it really saw
	code, body := get(t, proxy.URL+"/a/b", "X-Forwarded-For", "6.6.6.6")
	if code != 200 || body != "GET /a/b xff=127.0.0.1" {
		t.Errorf("got %d %q", code, body)
	}
}

func TestBadGatewayWhenBackendIsDown(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close()
	proxy := httptest.NewServer(Handler(addr))
	defer proxy.Close()
	if code, _ := get(t, proxy.URL); code != 502 {
		t.Errorf("got %d, want 502", code)
	}
}
