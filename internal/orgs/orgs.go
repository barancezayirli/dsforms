// Package orgs opens the database of an organization when it is asked for, keeps it while
// it is used, and closes it when nobody has asked for a while (decision records 0004 and
// 0005). It knows nothing of pages: what answers for an organization is made by whoever
// makes an Orgs, once for each time its database is opened.
package orgs

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
)

// ErrClosed is the answer to whoever asks after Close.
var ErrClosed = errors.New("the databases of the organizations are closed")

// Limits is how many databases are open, and how long.
type Limits struct {
	Open        int           // at most, but for those that are all in use
	Idle        time.Duration // how long one stays open that nobody uses
	Connections int           // to each
}

// Usual is what the service runs with (design, E12).
var Usual = Limits{Open: 500, Idle: 10 * time.Minute, Connections: 2}

// Org is one organization whose database is open.
type Org struct {
	ID    string
	Store *store.Store

	// Work is what goes on in its background. It counts as the service's too, and ends
	// before the database is closed.
	Work *underway.Work

	// Serves is what Ready made to answer for it.
	Serves http.Handler
}

// Options is what an Orgs is made of.
type Options struct {
	Dir    string           // the folder of the hosted service; the databases are orgs/<id>.db
	Limits Limits           // Usual, but in a test
	Now    func() time.Time // the clock; nil is time.Now
	Work   *underway.Work   // of the whole service

	// IDs is every organization there is, for Each.
	IDs func() ([]string, error)

	// Ready is called once for each time a database was opened, before anybody uses it.
	// Its error is that the organization can't be opened. Nil is nothing to do.
	Ready func(*Org) error
}

// Orgs is the databases of all organizations.
type Orgs struct{}

// New opens nothing yet. From then on what nobody uses is closed by itself.
func New(o Options) *Orgs { panic("todo") }

// Make makes the database of a new organization. One that is there stays as it is.
func (a *Orgs) Make(id string) error { panic("todo") }

// Use does something with an organization's database, which is open until do has returned.
// It is the only way to one. The error is do's own, or why the database can't be opened: it
// names the organization. A database that is not there is an error, and none is made. When
// ctx ends first nobody waits for a database that is still being opened.
func (a *Orgs) Use(ctx context.Context, id string, do func(*Org) error) error { panic("todo") }

// Each does something with every organization, one after another. One that fails keeps it
// from no other; the error names every one that did. It goes no further once ctx has ended.
func (a *Orgs) Each(ctx context.Context, do func(*Org) error) error { panic("todo") }

// CloseIdle closes what nobody has used for as long as Limits says, and of what is open
// beyond their number what nobody uses now. New has it done from time to time.
func (a *Orgs) CloseIdle() { panic("todo") }

// Close closes every database, at the end of the program.
func (a *Orgs) Close() error { panic("todo") }

// Count is how many databases are open now, and how many times one was opened.
func (a *Orgs) Count() (open, opened int) { panic("todo") }
