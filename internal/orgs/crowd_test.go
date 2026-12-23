package orgs_test

import (
	"context"
	"testing"

	"github.com/barancezayirli/formward/internal/orgs"
)

// The number that may be open is kept against what nobody uses, and not against visitors.

// TestNoVisitorIsKeptOutByOthersThatAreSlow: all that may be open are held by visitors who
// send their post slowly, and three times as many ask for others. Each gets its own while
// all the others are still held. The work behind waits, and once nobody uses them no more
// are open than may be.
func TestNoVisitorIsKeptOutByOthersThatAreSlow(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	ids := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"}
	w := newWorld(t, func(o *orgs.Options) { o.Limits.Open = 2 }, ids...)
	in, goes := make(chan string, len(ids)), make(chan struct{})
	var visitors []<-chan error
	arrive := func(id string) {
		visitors = append(visitors, begin(func() error {
			return w.use(id, func(o *orgs.Org) error {
				in <- id
				<-goes
				return mark(o, id)
			})
		}))
	}
	gets := func(n int) {
		t.Helper()
		ctx, done := context.WithTimeout(context.Background(), soon)
		defer done()
		for range n {
			select {
			case <-in:
			case <-ctx.Done():
				close(goes)
				t.Fatalf("ORG-AC30 with %d held by slow visitors another is kept waiting", w.madeReadyOf(ids))
			}
		}
	}
	for _, id := range ids[:2] {
		arrive(id)
	}
	gets(2)
	for _, id := range ids[2:8] {
		arrive(id)
	}
	gets(6)
	behind := begin(func() error {
		return w.UseBehind(context.Background(), "i", func(o *orgs.Org) error { return mark(o, "round") })
	})
	ctx, done := context.WithTimeout(context.Background(), soon/100)
	defer done()
	if err := w.UseBehind(ctx, "i", func(*orgs.Org) error { return nil }); err == nil || w.madeReady("i") != 0 {
		t.Errorf("E12 with more open than may be, the work behind has one opened: %v", err)
	}
	close(goes)
	for _, one := range visitors {
		w.must(ends(t, "a visitor", one))
	}
	w.must(ends(t, "the work behind", behind))
	w.comesDownTo("when nobody uses them", 2)
}

// madeReadyOf is how many of these were opened.
func (w *world) madeReadyOf(ids []string) (n int) {
	for _, id := range ids {
		n += w.madeReady(id)
	}
	return n
}
