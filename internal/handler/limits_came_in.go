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
	return r.Method == http.MethodGet && (dest == "" || dest == "document") &&
		r.Header.Get("Sec-Purpose") == "" && r.Header.Get("Purpose") != "prefetch"
}

// cameIn is the box of what came in since whoever sent r was last told, nil for nothing,
// and whether it could be read. Asking for it tells them, so it is asked last. missed says
// that the emails which were held back go out to them.
func (b *Base) cameIn(r *http.Request, formID, waitlistID string, missed bool,
	tell func(userID string, now time.Time) (store.CameIn, error)) (map[string]any, bool) {
	if b.Plan == nil || !lookedAt(r) {
		return nil, true
	}
	user, _ := auth.UserFromContext(r.Context())
	came, err := tell(user.ID, b.Plan.Now())
	if logged("what came in to "+formID+waitlistID, err) {
		return nil, false
	}
	many := came.Many
	if many < 1 {
		return nil, true
	}
	text := howMany(many, 0) + " moved to your inbox."
	switch {
	case waitlistID != "":
		text = howMany(0, many) + " moved to your waitlist."
	case missed && many == 1:
		text += " The email you missed is on its way."
	case missed:
		text += " The emails you missed are on their way."
	}
	return map[string]any{"Kind": "info", "Text": text}, true
}
