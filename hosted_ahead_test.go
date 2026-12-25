package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"
)

// TestWhatIsReadAheadReadsAsItWould: whoever answers gets every byte and the same end, also of
// what is too long to be kept, what breaks off and what comes when all that may be kept is, and
// what was kept is given back.
func TestWhatIsReadAheadReadsAsItWould(t *testing.T) { // ORG-AC30
	t.Parallel()
	const most = 10 << 10
	for what, tc := range map[string]struct {
		body   string
		ends   error // nil is the end of the body
		before int64 // kept already, of others
	}{
		"a short one":                 {body: "zz"},
		"one that is too long":        {body: strings.Repeat("z", 5*most)},
		"one that breaks off":         {body: "zz-half", ends: io.ErrUnexpectedEOF},
		"one when all that may be is": {body: strings.Repeat("z", 3*most), before: heldAhead},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			var body io.Reader = strings.NewReader(tc.body)
			if tc.ends != nil {
				body = io.MultiReader(body, iotest.ErrReader(tc.ends))
			}
			r := httptest.NewRequest(http.MethodPost, "/", body)
			r.ContentLength = -1
			var held atomic.Int64
			held.Store(tc.before)
			done := ahead(r, most, &held)
			if kept := held.Load() - tc.before; kept > most+4<<10 {
				t.Errorf("%d bytes are kept, want about %d at most", kept, most)
			}
			got, err := io.ReadAll(r.Body)
			if string(got) != tc.body || err != tc.ends {
				t.Errorf("%d bytes and %v are read, want %d and %v", len(got), err, len(tc.body), tc.ends)
			}
			done()
			if held.Load() != tc.before {
				t.Errorf("%d are still counted as kept", held.Load()-tc.before)
			}
		})
	}
}
