package hosted

// The emails that tell owners of what whoever runs the service did (suspended.go, asked.go), and how soon
// one that did not go is tried again.

import "time"

// mailGaps are for how long an email that did not go waits, by how often it was tried: soon at first, and
// four times a day in the end: whoever is told late, after a mail server was away for long, waits no more than that.
var mailGaps = []time.Duration{time.Minute, 2 * time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour, 6 * time.Hour}

// triedMail is what is kept in memory of an email that did not go: a start of the program tries it at once.
type triedMail struct {
	times int
	last  time.Time
}

// onceInGaps sends an email once under its name, however often it is asked to, and says whether it has gone.
// One that did not go waits longer each time, by itself: nobody else's waits with it.
func (b *Background) onceInGaps(name string, send func() bool) bool {
	if b.stillWaits(name) {
		return false
	}
	return b.once(name, func() bool {
		return b.claimed(name+"/sending", func() bool {
			sent := send()
			b.tried(name, sent)
			return sent
		})
	})
}

// stillWaits says whether the email under name failed too short a time ago. A clock that was put back ends
// the wait.
func (b *Background) stillWaits(name string) bool {
	now := b.now()
	b.mu.Lock()
	defer b.mu.Unlock()
	t, failed := b.unsent[name]
	since := now.Sub(t.last)
	return failed && since >= 0 && since < mailGaps[min(t.times, len(mailGaps))-1]
}

// tried notes how a try of the email under name ended.
func (b *Background) tried(name string, sent bool) {
	now := b.now()
	b.mu.Lock()
	defer b.mu.Unlock()
	if sent {
		delete(b.unsent, name)
		return
	}
	if b.unsent == nil {
		b.unsent = map[string]triedMail{}
	}
	b.unsent[name] = triedMail{times: b.unsent[name].times + 1, last: now}
}
