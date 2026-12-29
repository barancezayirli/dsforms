// Package twenty is the one place that knows Twenty, the CRM: it saves who wrote as a contact
// there, once, with a note for each message, and writes over nothing. What it relies on was
// tried on both ends of what we support, 1.17 and 2.75.3: planning/progress/phase-4/T33-source.md.
package twenty

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/reach"
)

var (
	// ErrLost is Twenty saying that the key ended, was withdrawn or is unknown.
	ErrLost = errors.New("Twenty does not take the key any more")
	// ErrMayNot is Twenty saying that the key lacks a right. The error that wraps it names the
	// right as Twenty's own pages do: See or Edit, and People, Companies, Notes or Note Targets.
	ErrMayNot = errors.New("the key may not do this in Twenty")
	// ErrAway is no answer, or one that is not Twenty's: to be tried later.
	ErrAway = errors.New("Twenty did not answer")
	// ErrNobody is a message with neither a name nor an address.
	ErrNobody = errors.New("Nobody to save")
)

// SlowDown is Twenty asking us to slow down. Until is the time it named, an hour away at most,
// and zero when it named none that makes sense.
type SlowDown struct{ Until time.Time }

func (SlowDown) Error() string { return "Twenty asks to slow down" }

// limit is how long Twenty has to answer one request.
const limit = 10 * time.Second

// Client calls one Twenty with one key.
type Client struct {
	address string
	key     func() string // a function, so that whatever prints a Client does not print the key
	open    bool          // an install's
	now     func() time.Time
	http    *http.Client
	before  func(context.Context) error // waits for the turn of a call (Turns); nil is at once
	slowed  func(SlowDown)              // is told of each answer that asks to slow down; may be nil
}

// New is a client for the Twenty at address, "https://crm.example.com", which calls nothing
// that g does not let through. now is the clock.
func New(g reach.Guard, address, key string, now func() time.Time) *Client {
	h := reach.Client(g)
	h.Timeout = limit
	// A key that was pasted often brings blanks or a line break.
	key = strings.TrimSpace(key)
	// The key is for the address that was typed, and no other one.
	h.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{address: address, key: func() string { return key }, open: g.Open, now: now, http: h}
}

// Rights is what a look at Twenty says of itself and of the key.
type Rights struct {
	Version string   // as Twenty says it, "v2.75.3"
	Unread  []string // what the key may not see: People, Companies, Notes, Note Targets
}

// Check asks Twenty whether the key holds and what it may see. It writes nothing, so a missing
// right to edit shows at the first message.
func (c *Client) Check(ctx context.Context) (Rights, error) {
	version, err := c.version(ctx)
	if err != nil {
		return Rights{}, err
	}
	rights := Rights{Version: version}
	for _, kind := range []kind{people, companies, notes, noteTargets} {
		_, _, err := c.page(ctx, kind, url.Values{"limit": {"1"}}, 1)
		switch {
		case errors.Is(err, ErrMayNot):
			rights.Unread = append(rights.Unread, kind.label)
		case err != nil:
			return Rights{}, shown(err)
		}
	}
	return rights, nil
}

// Field is a field of a person in Twenty.
type Field struct {
	Name  string // what Twenty calls it in a request: "jobTitle"
	Label string // what its pages call it: "Job Title"
	Type  string // "TEXT", "PHONES"
}

// phoneType is the Type of a field that takes a phone number; any other is taken as a text.
// The types of a field that takes what a visitor typed.
const textType, phoneType = "TEXT", "PHONES"

// Fields are the fields of a person that are in use.
func (c *Client) Fields(ctx context.Context) ([]Field, error) {
	fields, err := c.fields(ctx)
	return fields, shown(err)
}

// Typed is what a visitor typed into one field of a form.
type Typed struct {
	Label string // what the form calls the field
	Text  string
}

// More is what goes into another field of the person, a text or a phone.
type More struct {
	Field Field
	Typed
}

// Person is who wrote one message.
type Person struct {
	Message string // the message's id: the ids of all that is made come from it
	Title   string // of the note
	Name    string
	Email   Typed
	Company string
	// CompanyLabel is what the form calls the company's field, for the note to name it when the
	// company can't be settled. "" is "Company".
	CompanyLabel string
	Note         string
	More         []More
}

// Saved is what became of a person.
type Saved struct {
	Refused []string // the labels of the fields that Twenty can't take, which stand in the note

	// NoCompany says that the company they typed could not be settled, since too many there look
	// like it: none is made or linked.
	NoCompany bool
}
