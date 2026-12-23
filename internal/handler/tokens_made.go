package handler

import (
	"net/http"
	"sync"
	"time"

	"github.com/barancezayirli/formward/internal/auth"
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
	// eachHisOwn counts what waits for each on their own, so that what others make costs
	// nobody theirs.
	eachHisOwn bool
}

// MadeTokens are the new tokens of the whole hosted service that wait to be shown.
type MadeTokens = madeTokens

// NewMadeTokens holds, for each person and organization, as many as an install holds.
func NewMadeTokens() *MadeTokens { return &madeTokens{eachHisOwn: true} }

// waiting is where this handler's new tokens wait.
func (h *TokensHandler) waiting() *madeTokens {
	if h.Made != nil {
		return h.Made
	}
	return &h.made
}

// shownTo is who a new token is shown to: the session that made it, in the organization it
// was made in.
func (h *TokensHandler) shownTo(r *http.Request) string {
	session, _ := auth.GetSessionToken(r)
	return h.Root + " " + session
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
	counted, oldest := 0, ""
	for one, t := range m.waiting {
		if m.eachHisOwn && t.session != session {
			continue
		}
		counted++
		if oldest == "" || t.until.Before(m.waiting[oldest].until) {
			oldest = one
		}
	}
	if counted >= mostWaiting {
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
