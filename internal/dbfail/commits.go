package dbfail

import (
	"context"
	"sync"
	"testing"

	"modernc.org/sqlite"

	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Commits counts the writes to one data file, each at the moment in which it is to be kept. A write of
// one statement is one, and so is a transaction of many.
type Commits struct {
	t testing.TB

	asks    Turn       // is had while refuses is asked, and by whoever sets another
	mu      sync.Mutex // of all below, and nothing is called with it held
	n       int
	refuses func() bool
	waits   chan struct{} // the next one waits until it is closed, nil for none
	isAt    chan struct{} // is closed once that one is there
}

var counted sync.Map // the path of a data file → its *Commits

func init() {
	sqlite.RegisterConnectionHook(func(conn sqlite.ExecQuerierContext, dsn string) error {
		path, _, _ := sqlfile.Parse(dsn)
		if c, ok := counted.Load(asSQLiteNamesIt(path)); ok {
			conn.(sqlite.HookRegisterer).RegisterCommitHook(c.(*Commits).comes)
		}
		return nil
	})
}

// CommitsOf counts what is written on connections that are opened from now on.
func CommitsOf(t testing.TB, path string) *Commits {
	t.Helper()
	c := &Commits{t: t}
	path = asSQLiteNamesIt(path)
	counted.Store(path, c)
	t.Cleanup(func() { counted.Delete(path) })
	return c
}

// comes is asked by SQLite before each commit, and anything but 0 undoes the write.
func (c *Commits) comes() int32 {
	refused := c.isRefused()
	c.mu.Lock()
	waits, isAt := c.waits, c.isAt
	c.waits, c.isAt = nil, nil
	c.mu.Unlock()
	if waits != nil {
		close(isAt)
		<-waits
	}
	if refused {
		return 1
	}
	return 0
}

// isRefused counts a write, and asks about it.
func (c *Commits) isRefused() bool {
	defer c.asks.Take()()
	c.mu.Lock()
	c.n++
	refuses := c.refuses
	c.mu.Unlock()
	return refuses != nil && refuses()
}

// During does one thing and says how many writes were to be kept meanwhile, the refused ones too.
func (c *Commits) During(do func()) int {
	count := func() int {
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.n
	}
	had := count()
	do()
	return count() - had
}

// Refuse has each write from now on undone as it is to be kept where refuses says so, which is asked by
// one write at a time. nil refuses none.
func (c *Commits) Refuse(refuses func() bool) {
	defer c.asks.Take()()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.refuses = refuses
}

// HoldWith begins a write and returns once it is to be kept, which it is when letGo is called. Until
// then no other write has its turn.
func (c *Commits) HoldWith(begin func()) (letGo func()) {
	c.t.Helper()
	waits, isAt := make(chan struct{}), make(chan struct{})
	c.mu.Lock()
	c.waits, c.isAt = waits, isAt
	c.mu.Unlock()
	letGo = sync.OnceFunc(func() { close(waits) })
	c.t.Cleanup(letGo)
	begin()
	ctx, over := context.WithTimeout(context.Background(), support.Hangs)
	defer over()
	select {
	case <-isAt:
	case <-ctx.Done():
		c.t.Fatal("no write came to where it is kept")
	}
	return letGo
}
