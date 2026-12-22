package handler

import (
	"sync"
	"time"

	"github.com/google/uuid"
)

// A new token is shown once, on the page that the form which made it leads to.
// Until then it is here, in the program's memory, and nowhere else: not in a
// cookie, an address, a log or the data file.

const (
	// shownWithin is how long a new token waits to be shown.
	shownWithin = time.Minute
	// mostWaiting is how many wait at once; the oldest makes room.
	mostWaiting = 32
)

type madeToken struct {
	session, raw, name string
	until              time.Time
}

// madeTokens holds the tokens that wait to be shown. Its zero value is ready.
type madeTokens struct {
	mu      sync.Mutex
	waiting map[string]madeToken
}

// keep holds a token for the session that made it, and gives what names it in
// the address of its page. That name says nothing about the token.
func (m *madeTokens) keep(session, raw, name string) string {
	id := uuid.NewString()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.waiting == nil {
		m.waiting = map[string]madeToken{}
	}
	if len(m.waiting) >= mostWaiting {
		oldest := ""
		for one, t := range m.waiting {
			if oldest == "" || t.until.Before(m.waiting[oldest].until) {
				oldest = one
			}
		}
		delete(m.waiting, oldest)
	}
	m.waiting[id] = madeToken{session: session, raw: raw, name: name, until: time.Now().Add(shownWithin)}
	time.AfterFunc(shownWithin, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		delete(m.waiting, id)
	})
	return id
}

// take gives a waiting token one time, and only to the session that made it.
// Anyone else who asks takes nothing from that session.
func (m *madeTokens) take(id, session string) (madeToken, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.waiting[id]
	if !ok || t.session != session || time.Now().After(t.until) {
		return madeToken{}, false
	}
	delete(m.waiting, id)
	return t, true
}
