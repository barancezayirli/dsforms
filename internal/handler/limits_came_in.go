package handler

import (
	"net/http"
	"time"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/store"
)

// What waited and was let in, said on the page of its form or its waitlist.

// lookedAt says that somebody will see this answer: not one that a script reads behind the
// page that is open, and not one that a browser fetches ahead.
func lookedAt(r *http.Request) bool {
	dest := r.Header.Get("Sec-Fetch-Dest")
	return (dest == "" || dest == "document") &&
		r.Header.Get("Sec-Purpose") == "" && r.Header.Get("Purpose") != "prefetch"
}

// onTheirWay is for how long after they came in the missed emails are said to be on their
// way: after that they are there, or were given up.
const onTheirWay = 24 * time.Hour

// cameIn is the box of what came in since whoever sent r was last told, nil for nothing,
// and whether it could be read. Asking for it tells them, so it is asked last. missed says
// that the emails which were held back go out to them, and is nil where none are named; it
// is asked only where something came in.
func (b *Base) cameIn(r *http.Request, formID, waitlistID string, missed func() bool,
	tell func(userID string, since func() (time.Time, error), now time.Time) (store.CameIn, error)) (map[string]any, bool) {
	if isNil(b.Plan) || !lookedAt(r) {
		return nil, true
	}
	user, _ := auth.UserFromContext(r.Context())
	now := b.Plan.Now()
	came, err := tell(user.ID, func() (time.Time, error) { return b.Plan.Joined(user.ID) }, now)
	if logged("what came in to "+formID+waitlistID, err) {
		return nil, false
	}
	if came.Many < 1 {
		return nil, true
	}
	text := howMany(came.Many, 0) + " moved to your inbox."
	switch {
	case waitlistID != "":
		text = howMany(0, came.Many) + " moved to your waitlist."
	case now.Sub(came.Last) < onTheirWay && missed != nil && missed():
		text += " The " + noun(came.Many, "email you missed is on its way", "emails you missed are on their way") + "."
	}
	return map[string]any{"Kind": "info", "Text": text}, true
}
