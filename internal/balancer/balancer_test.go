package balancer

import (
	"context"
	"net"
	"testing"
	"time"
)

func TestCandidatesRotate(t *testing.T) {
	p := NewPool([]string{"a", "b", "c"})
	var first []string
	for range 6 {
		c := p.Candidates()
		if len(c) != 3 {
			t.Fatalf("every healthy backend must stay a fallback, got %d", len(c))
		}
		first = append(first, c[0].Addr)
	}
	for i, want := range []string{"b", "c", "a", "b", "c", "a"} {
		if first[i] != want {
			t.Fatalf("first choices %v", first)
		}
	}
}

func TestLeastConnPrefersTheIdleBackend(t *testing.T) {
	p := NewPool([]string{"busy", "idle"})
	p.LeastConn = true
	p.backends[0].Active.Store(5)
	for range 4 { // rotation alone would alternate; counts must win
		if got := p.Candidates()[0].Addr; got != "idle" {
			t.Fatalf("first choice %q", got)
		}
	}
}

func TestCheckEjectsDeadBackendAndTakesItBack(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	p := NewPool([]string{addr})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go p.Check(ctx, 10*time.Millisecond, 100*time.Millisecond)

	wait := func(n int) {
		t.Helper()
		for i := 0; len(p.Candidates()) != n; i++ {
			if i > 200 {
				t.Fatalf("want %d candidates, have %d", n, len(p.Candidates()))
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	wait(1)
	ln.Close()
	wait(0) // down: no candidates
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	wait(1) // back up
}
