package hosted

// How much the loading of pages may ask Stripe (forStripe, pay.go). One organization's pages
// can't use up what Stripe allows the whole service. A press that pays, cancels or keeps, the
// news and the look of the night ask beside it and never wait for it.

import (
	"context"
	"net/http"
)

const (
	// So many loads of one organization at once, and after them one each second: enough for
	// several owners and tabs and for the pages that look again every five seconds.
	pageBurst, pagesEachMinute = 30, 60
	// So many of them ask at one moment; the others wait for their turn.
	pagesAtOnce = 3
)

// pageAsks is what one load of a page has of the limit: it is counted once and holds one turn,
// however often it passes forStripe. refused says that it got none, so that it asked nothing.
type pageAsks struct{ counted, over, holds, refused bool }

type pageAsksKey struct{}

// pageTurn lets the load of a page ask Stripe: ok is false where the organization's pages have
// asked too much, or ctx ended before a turn came. release is called when the asking is done.
func (b *Background) pageTurn(ctx context.Context, r *http.Request, organization string) (release func(), ok bool) {
	none := func() {}
	if r.Method != http.MethodGet {
		return none, true
	}
	load, _ := r.Context().Value(pageAsksKey{}).(*pageAsks)
	if load == nil {
		// Kept in the request itself, so that what it passes on to finds it.
		load = &pageAsks{}
		*r = *r.WithContext(context.WithValue(r.Context(), pageAsksKey{}, load))
	}
	if load.holds {
		return none, true
	}
	if !load.counted {
		load.counted, load.over = true, !b.till.pages.Allow(organization)
	}
	if load.over {
		load.refused = true
		return none, false
	}
	give, ok := b.turnsIn(ctx, b.till.asking, organization, pagesAtOnce)
	if !ok {
		load.refused = true
		return none, false
	}
	load.holds = true
	return func() { load.holds = false; give() }, true
}

// turnedAway says that this load of a page got no turn to ask Stripe. Nothing is known from it,
// and nothing is begun behind it for what it didn't ask: the page looks again.
func turnedAway(r *http.Request) bool {
	load, _ := r.Context().Value(pageAsksKey{}).(*pageAsks)
	return load != nil && load.refused
}
