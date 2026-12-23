package screen

import "time"

// Repeats is who sends again and again to each of many organizations.
type Repeats struct{}

// NewRepeats knows at most maxTrackedIPs pairs of a form and an IP for each organization,
// as New does for an install, and forgets an organization to which nobody has written for
// a day.
func NewRepeats(maxTrackedIPs int, now func() time.Time) *Repeats { return &Repeats{} }

// For is the Screener of an organization.
func (r *Repeats) For(organization string) *Screener { panic("todo") }
