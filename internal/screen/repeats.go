package screen

import (
	"sync"
	"time"

	"github.com/barancezayirli/formward/internal/screen/internal/repeat"
)

// Repeats is who sends again and again to each of many organizations. It is kept for as
// long as the program runs, so that it stays while an organization's database is closed.
type Repeats struct {
	mu    sync.Mutex
	of    map[string]*sendersTo
	max   int
	now   func() time.Time
	swept time.Time // when the forgotten were last taken out
}

type sendersTo struct {
	tracker *repeat.Tracker
	written time.Time // the last message
}

// forgottenAfter is how long an organization to which nobody writes is kept.
const forgottenAfter = 24 * time.Hour

// NewRepeats knows at most maxTrackedIPs pairs of a form and an IP for each organization,
// as New does for an install, and forgets an organization to which nobody has written for
// a day. A nil now is time.Now.
func NewRepeats(maxTrackedIPs int, now func() time.Time) *Repeats {
	if now == nil {
		now = time.Now
	}
	return &Repeats{of: map[string]*sendersTo{}, max: maxTrackedIPs, now: now}
}

// For is the Screener of an organization.
func (r *Repeats) For(organization string) *Screener {
	return &Screener{repeats: ofOne{r, organization}}
}

type ofOne struct {
	all          *Repeats
	organization string
}

// SeenTry is repeat.Tracker's, for one organization.
func (o ofOne) SeenTry(formID, ip, try string) (bool, bool) {
	r := o.all
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	// Not at every message: it looks at every organization there is.
	if now.Sub(r.swept) >= time.Hour {
		r.swept = now
		for one, s := range r.of {
			if now.Sub(s.written) >= forgottenAfter {
				delete(r.of, one)
			}
		}
	}
	s := r.of[o.organization]
	if s == nil || now.Sub(s.written) >= forgottenAfter {
		s = &sendersTo{tracker: repeat.NewTracker(r.max)}
		r.of[o.organization] = s
	}
	s.written = now
	return s.tracker.SeenTry(formID, ip, try)
}

// Settle is repeat.Tracker's, for one organization. One that was forgotten has nothing to settle.
func (o ofOne) Settle(formID, ip, try string, again, repeated, counted bool) {
	o.all.mu.Lock()
	defer o.all.mu.Unlock()
	if s := o.all.of[o.organization]; s != nil {
		s.tracker.Settle(formID, ip, try, again, repeated, counted)
	}
}
