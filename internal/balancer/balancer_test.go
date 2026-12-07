package balancer

import "testing"

func TestCandidatesRotate(t *testing.T) {
	p := NewPool([]string{"a", "b", "c"})
	var first []string
	for range 6 {
		c := p.Candidates()
		if len(c) != 3 {
			t.Fatalf("every backend must stay a fallback, got %d", len(c))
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
