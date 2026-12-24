package main

import (
	"bytes"
	"io"
	"net/http"
	"sync/atomic"
)

// The hosted service reads what somebody sends before it opens the organization it is for:
// whoever sends slowly, which they may for minutes, keeps none of the places. What is kept
// meanwhile is bounded, and visitors have a total of their own, so that nothing they send
// takes from members and agents. Beyond a bound a body is read as it comes, with its
// organization open.

const (
	// unfinishedFromOnePlace is how many posts of visitors one place may have under way, over
	// all organizations.
	unfinishedFromOnePlace = 20
	// keptForOne is how many bodies of the members and agents of one organization are kept at
	// once.
	keptForOne = 20
	// heldAhead is how much of what visitors send is kept at once, and as much again of what
	// members and agents send.
	heldAhead = 64 << 20
)

// hasBody says whether there is anything to read of a request.
func hasBody(r *http.Request) bool {
	return r.Body != nil && r.Body != http.NoBody && r.ContentLength != 0
}

// keep reads ahead what a member or an agent of an organization sends, where it has a place
// for one more. done is called once the request is answered.
func (h *hosting) keep(r *http.Request, organization string, most int64) (done func()) {
	if !hasBody(r) {
		return func() {}
	}
	free, ok := h.kept.Take(organization)
	if !ok {
		return func() {}
	}
	back := ahead(r, most, &h.held)
	return func() {
		back()
		free()
	}
}

// ahead reads the body of a request of at most most bytes into memory, and leaves it on the
// request to be read from there. What is longer, what breaks off and what comes when held
// has heldAhead already reads as it would have, so that whoever answers says the same.
// done gives what was kept back to held, and is called once the request is answered.
func ahead(r *http.Request, most int64, held *atomic.Int64) (done func()) {
	if !hasBody(r) {
		return func() {}
	}
	var kept bytes.Buffer
	rest := io.Reader(http.NoBody)
	chunk := make([]byte, 4<<10)
	for {
		n, err := r.Body.Read(chunk)
		kept.Write(chunk[:n])
		together := held.Add(int64(n))
		if err == io.EOF {
			break
		}
		if err != nil {
			rest = failing{err}
			break
		}
		if int64(kept.Len()) > most || together > heldAhead {
			rest = r.Body
			break
		}
	}
	size := int64(kept.Len())
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(&kept, rest), r.Body}
	return func() { held.Add(-size) }
}

// failing reads as a body that broke off did.
type failing struct{ err error }

func (f failing) Read([]byte) (int, error) { return 0, f.err }
