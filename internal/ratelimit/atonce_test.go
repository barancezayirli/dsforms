package ratelimit

import (
	"sync"
	"sync/atomic"
	"testing"
)

// TestSoManyOfOneKeyAreUnderWay, and no more: one that ended makes room for one, one that was
// refused takes none, and another key has room of its own.
func TestSoManyOfOneKeyAreUnderWay(t *testing.T) { // ORG-AC30
	t.Parallel()
	a := AtOnce{Most: 2}
	takes := func(when, key string, want bool) (done func()) {
		t.Helper()
		done, ok := a.Take(key)
		if ok != want || ok != (done != nil) {
			t.Fatalf("ORG-AC30 %s one more of %q is let in: %v, want %v, and with something to end it: %v", when, key, ok, want, done != nil)
		}
		return done
	}
	first := takes("at first", "a", true)
	second := takes("with one under way", "a", true)
	for range 3 {
		takes("with two under way", "a", false)
	}
	other := takes("with two of another", "b", true)
	first()
	third := takes("after one ended", "a", true)
	takes("with two again", "a", false)
	for _, done := range []func(){second, third, other} {
		done()
	}
	if len(a.under) != 0 {
		t.Errorf("ORG-AC30 with nothing under way it keeps %v, and nothing sweeps that", a.under)
	}
	takes("after all ended", "a", true)
	takes("after all ended", "a", true)
	takes("with two once more", "a", false)
}

// TestOfManyAtOnceNoMoreAreLetIn than may be, whoever comes first.
func TestOfManyAtOnceNoMoreAreLetIn(t *testing.T) { // ORG-AC30, ORG-AC7
	t.Parallel()
	const most, come = 5, 100
	a, g := AtOnce{Most: most}, guardAt(most)
	for what, take := range map[string]func() (func(), bool){
		"under way at once":       func() (func(), bool) { return a.Take("a") },
		"tries of one's password": func() (func(), bool) { return g.Try("a") },
	} {
		var in atomic.Int64
		var all sync.WaitGroup
		begin := make(chan struct{})
		for range come {
			all.Go(func() {
				<-begin
				if _, ok := take(); ok {
					in.Add(1)
				}
			})
		}
		close(begin)
		all.Wait()
		if got := in.Load(); got != most {
			t.Errorf("%s: of %d that come together %d are let in, want %d", what, come, got, most)
		}
	}
}
