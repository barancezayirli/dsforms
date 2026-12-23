package dbconn

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
)

// SQLite lets one connection write at a time, and the others try again and again:
// who gets the turn is luck, and in a rush some have none until they give up. So
// the writers of one pool stand in a queue, and only the first asks SQLite. A
// restore stands in it like any write. A command beside the server is a writer from
// outside: it meets the first of the queue. Readers never wait in it.

var errBusy = errors.New("The database is busy with another write. Wait and try again.")

// turns is the queue of one pool.
type turns struct {
	mu    sync.Mutex
	taken bool // somebody is first
	line  []chan struct{}
}

// join returns when the caller is first. It gives up, and leaves the line, after
// limit or when ctx is done.
func (t *turns) join(ctx context.Context, limit time.Duration) error {
	t.mu.Lock()
	if !t.taken {
		t.taken = true
		t.mu.Unlock()
		return nil
	}
	first := make(chan struct{})
	t.line = append(t.line, first)
	t.mu.Unlock()

	over := time.NewTimer(limit)
	defer over.Stop()
	err := errBusy
	select {
	case <-first:
		return nil
	case <-ctx.Done():
		err = ctx.Err()
	case <-over.C:
	}
	t.mu.Lock()
	at := slices.Index(t.line, first)
	if at >= 0 {
		t.line = slices.Delete(t.line, at, at+1)
	}
	t.mu.Unlock()
	if at < 0 { // it became first as it gave up
		t.leave()
	}
	return err
}

// leave makes the next in line the first.
func (t *turns) leave() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.line) == 0 {
		t.taken = false
		return
	}
	close(t.line[0])
	t.line = t.line[1:]
}

// writes says whether a statement that stands alone asks for the turn to write,
// by its first word. A write that begins with WITH, or gives rows back, is made in
// a transaction: TestNoWriteAsksForItsRowOutsideATransaction holds the store to
// that. What begins and ends a transaction by hand is left to SQLite.
func writes(query string) bool {
	for {
		query = strings.TrimSpace(query)
		var end string
		switch {
		case strings.HasPrefix(query, "--"):
			end = "\n"
		case strings.HasPrefix(query, "/*"):
			end = "*/"
		default:
			word, _, _ := strings.Cut(strings.Join(strings.Fields(query[:min(len(query), 8)]), " "), " ")
			switch strings.ToUpper(word) {
			case "INSERT", "UPDATE", "DELETE", "REPLACE", "CREATE", "DROP", "ALTER":
				return true
			}
			return false
		}
		_, query, _ = strings.Cut(query, end)
	}
}

// InLine is how many writes have a place in the queue of this pool, the first included.
func (c *Connector) InLine() int {
	turns := &c.turns
	turns.mu.Lock()
	defer turns.mu.Unlock()
	if turns.taken {
		return len(turns.line) + 1
	}
	return len(turns.line)
}
