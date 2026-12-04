package httpsrv

import (
	"context"
	"io"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"
)

// 50 concurrent requests over ONE connection; each takes 10 ms to handle.
// HTTP/1.1 serves them one after another, h2c multiplexes them as streams.
func BenchmarkConcurrentRequests(b *testing.B) {
	slow := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(10 * time.Millisecond) })
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go Serve(ctx, ln, slow, time.Second)

	for _, h2c := range []bool{false, true} {
		name := map[bool]string{false: "http1", true: "h2c"}[h2c]
		b.Run(name, func(b *testing.B) {
			tr := &http.Transport{MaxConnsPerHost: 1, Protocols: new(http.Protocols)}
			tr.Protocols.SetHTTP1(!h2c)
			tr.Protocols.SetUnencryptedHTTP2(h2c)
			c := &http.Client{Transport: tr}
			for range b.N {
				var wg sync.WaitGroup
				for range 50 {
					wg.Add(1)
					go func() {
						defer wg.Done()
						resp, err := c.Get("http://" + ln.Addr().String())
						if err != nil {
							b.Error(err)
							return
						}
						io.Copy(io.Discard, resp.Body)
						resp.Body.Close()
					}()
				}
				wg.Wait()
			}
		})
	}
}
