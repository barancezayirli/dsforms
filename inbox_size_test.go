package main

import (
	"runtime"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
)

// TestALargeInboxAsksAndReadsNoMoreThanASmallOne is about 10,000 messages (T9).
// It is not parallel: it counts what the whole program allocates, and nothing
// else runs beside it then.
func TestALargeInboxAsksAndReadsNoMoreThanASmallOne(t *testing.T) { // GRD-AC20, GRD-AC22
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	r, s := testRouter(t)
	aForm(t, s, "f1", "Small")
	aForm(t, s, "f2", "Large")
	many(t, s, "f1", 200)
	allHave(t, s, "f1", "sales lead")
	v := admin(t, r)
	paths := map[string]string{
		"the inbox":     "/admin/forms/%?page=2",
		"100 rows":      "/admin/forms/%?size=100",
		"a message":     "/admin/forms/%/submissions/%-60",
		"search":        "/admin/search?q=boxes",
		"another query": "/admin/search?q=nowhere",
		"one tag":       "/admin/forms/%?tag=sales+lead&page=2",
		"of that tag":   "/admin/forms/%/submissions/%-60?tag=sales+lead",
	}
	q := watchQueries(t, s)
	type cost struct {
		queries int
		allocs  uint64
	}
	of := func(form string) map[string]cost {
		out := map[string]cost{}
		for what, path := range paths {
			for i := len(path) - 1; i >= 0; i-- {
				if path[i] == '%' {
					path = path[:i] + form + path[i+1:]
				}
			}
			must(t, v.get(path), 200) // the first time marks as read
			var before, after runtime.MemStats
			from := time.Now()
			runtime.ReadMemStats(&before)
			n := q.During(nil, func() { v.get(path) })
			runtime.ReadMemStats(&after)
			out[what] = cost{n, after.Mallocs - before.Mallocs}
			t.Logf("%s of %s: %d queries, %d allocations, %v", what, form, n, out[what].allocs, time.Since(from).Round(time.Millisecond))
		}
		return out
	}
	small := of("f1")
	many(t, s, "f2", 10_000)
	allHave(t, s, "f2", "sales lead")
	for what, large := range of("f2") {
		if large.queries != small[what].queries || large.queries < 3 || large.queries > 15 {
			t.Errorf("GRD-AC20 %s: %d queries with 200 messages, %d with 10,000", what, small[what].queries, large.queries)
		}
		if large.allocs > small[what].allocs*3/2+2000 {
			t.Errorf("GRD-AC20 %s: %d allocations with 200 messages and %d with 10,000: it reads more than it shows", what, small[what].allocs, large.allocs)
		}
	}
}
