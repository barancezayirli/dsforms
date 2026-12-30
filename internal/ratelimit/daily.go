package ratelimit

import (
	"slices"
	"sync"
	"time"

	"github.com/barancezayirli/formward/internal/underway"
)

// Daily lets at most so many through for one key in any 24 hours: it keeps when each went.
type Daily struct {
	mu   sync.Mutex
	most int
	went map[string][]time.Time
	now  func() time.Time
}

// NewDaily is a Daily of most a key, on the clock now, that forgets who had none for a day.
func NewDaily(most int, now func() time.Time, work *underway.Work) *Daily {
	d := &Daily{most: most, went: map[string][]time.Time{}, now: now}
	work.Every("sweep", 10*time.Minute, d.forget)
	return d
}

// Try counts one for key, where there is room for it. back takes it out of the count again,
// for one that was not sent after all.
func (d *Daily) Try(key string) (back func(), ok bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	at := d.now()
	went := today(d.went[key], at)
	if len(went) >= d.most {
		d.went[key] = went
		return nil, false
	}
	d.went[key] = append(went, at)
	return func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		if i := slices.Index(d.went[key], at); i >= 0 {
			d.went[key] = slices.Delete(d.went[key], i, i+1)
		}
	}, true
}

// today is what of went is less than 24 hours old.
func today(went []time.Time, now time.Time) []time.Time {
	return slices.DeleteFunc(went, func(t time.Time) bool { return now.Sub(t) >= 24*time.Hour })
}

func (d *Daily) forget() {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.now()
	for key, went := range d.went {
		if went = today(went, now); len(went) == 0 {
			delete(d.went, key)
		} else {
			d.went[key] = went
		}
	}
}
