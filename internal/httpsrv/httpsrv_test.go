package httpsrv

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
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

func TestShutdownFinishesInFlightRequest(t *testing.T) {
	started := make(chan struct{})
	slow := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		time.Sleep(200 * time.Millisecond)
		io.WriteString(w, "done")
	})
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- Serve(ctx, ln, slow, 5*time.Second) }()

	got := make(chan string, 1)
	go func() {
		resp, err := http.Post("http://"+ln.Addr().String(), "text/plain", nil)
		if err != nil {
			got <- err.Error()
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		got <- string(b)
	}()
	<-started
	cancel() // shutdown begins while the request is being handled

	if r := <-got; r != "done" {
		t.Fatalf("in-flight request got %q", r)
	}
	if err := <-served; err != nil {
		t.Fatal(err)
	}
}

func TestH2CAndHTTP11ShareAPort(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go Serve(ctx, ln, Handler(), time.Second)

	h2 := &http.Transport{Protocols: new(http.Protocols)}
	h2.Protocols.SetUnencryptedHTTP2(true)
	for _, c := range []struct {
		client *http.Client
		major  int
	}{{&http.Client{}, 1}, {&http.Client{Transport: h2}, 2}} {
		resp, err := c.client.Post("http://"+ln.Addr().String(), "text/plain", strings.NewReader("PING"))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.ProtoMajor != c.major {
			t.Errorf("got HTTP/%d, want HTTP/%d", resp.ProtoMajor, c.major)
		}
	}
}
