package twenty_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/reach"
	"github.com/barancezayirli/formward/internal/twenty"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
)

// The driver of these tests: our client, a Twenty of one version or the other, and a clock.

type record = twentytest.Record

const (
	people, companies, notes, links = twentytest.People, twentytest.Companies, twentytest.Notes, twentytest.NoteTargets
)

// clock is the time in these tests. Nothing waits for a real one.
var clock = time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

type driver struct {
	t *testing.T
	*twentytest.Twenty
	guard reach.Guard
	now   func() time.Time
	ctx   context.Context
}

func drive(t *testing.T, version twentytest.Version) *driver {
	tw := twentytest.New(t, version)
	return &driver{t, tw, tw.Guard(), func() time.Time { return clock }, context.Background()}
}

// both runs a test on today's Twenty and on 1.17.
func both(t *testing.T, does func(t *testing.T, d *driver)) {
	t.Helper()
	t.Parallel()
	for name, version := range twentytest.Versions {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			does(t, drive(t, version))
		})
	}
}

// each is both, with a Twenty of its own for each row of a table.
func each[T any](t *testing.T, table map[string]T, does func(t *testing.T, d *driver, row T)) {
	t.Helper()
	t.Parallel()
	for name, version := range twentytest.Versions {
		for what, row := range table {
			t.Run(what+", "+name, func(t *testing.T) {
				t.Parallel()
				does(t, drive(t, version), row)
			})
		}
	}
}

func (d *driver) client() *twenty.Client {
	return twenty.New(d.guard, twentytest.Address, d.Key, d.now)
}

// save saves a person. Whatever it says, neither the key nor who wrote is in it.
func (d *driver) save(p twenty.Person) (twenty.Saved, error) {
	d.t.Helper()
	saved, err := d.client().Save(d.ctx, p)
	d.tellsNothing(err)
	return saved, err
}

func (d *driver) tellsNothing(err error) {
	d.t.Helper()
	said := fmt.Sprintf("%v %+v %#v", err, err, err)
	if strings.Contains(said, d.Key) {
		d.t.Errorf("ACT-AC18 the key stands in the error: %s", said)
	}
	// An address that is asked for stands in the address of the request.
	if strings.Contains(strings.ToLower(said), "grace") {
		d.t.Errorf("ACT-AC18 who wrote stands in the error: %s", said)
	}
}

// saves is a person who has to be saved.
func (d *driver) saves(p twenty.Person) twenty.Saved {
	d.t.Helper()
	saved, err := d.save(p)
	if err != nil {
		d.t.Fatalf("ACT-R8 the message %s is not saved: %v", p.Message, err)
	}
	return saved
}

// outcome is what a run is told by an error: one word for each that the runs tell apart.
func outcome(err error) string {
	var slow twenty.SlowDown
	is := map[string]bool{
		"lost": errors.Is(err, twenty.ErrLost), "may not": errors.Is(err, twenty.ErrMayNot), "away": errors.Is(err, twenty.ErrAway),
		"nobody": errors.Is(err, twenty.ErrNobody), "slow": errors.As(err, &slow), "refused address": errors.Is(err, reach.ErrRefused),
	}
	var all []string
	for name, yes := range is {
		if yes {
			all = append(all, name)
		}
	}
	slices.Sort(all)
	switch {
	case err == nil:
		return "saved"
	case len(all) == 0:
		return "failed"
	}
	return strings.Join(all, " and ")
}

// ends holds an error to its outcome.
func (d *driver) ends(what string, err error, want string) {
	d.t.Helper()
	if got := outcome(err); got != want {
		d.t.Errorf("ACT-AC18 %s: it ends as %q (%v), want %q", what, got, err, want)
	}
}

// grace is a whole message of somebody new: message is its id.
func grace(message string) twenty.Person {
	return twenty.Person{
		Message: message, Title: "Contact", Name: "Grace Hopper", Email: twenty.Typed{Label: "Your email", Text: "grace@example.com"},
		Company: "Acme", Note: "Hello from " + message, More: []twenty.More{{Field: jobTitle, Typed: twenty.Typed{Label: "Role", Text: "Admiral"}}},
	}
}

var (
	jobTitle = twenty.Field{Name: "jobTitle", Label: "Job Title", Type: "TEXT"}
	phones   = twenty.Field{Name: "phones", Label: "Phones", Type: "PHONES"}
	whatsapp = twenty.Field{Name: "whatsapp", Label: "WhatsApp", Type: "PHONES"}
)

func more(field twenty.Field, label, text string) twenty.More {
	return twenty.More{Field: field, Typed: twenty.Typed{Label: label, Text: text}}
}

// the is the one live record of a kind.
func (d *driver) the(kind string) record {
	d.t.Helper()
	all := d.Live(kind)
	if len(all) != 1 {
		d.t.Fatalf("ACT-R8 there are %d %s, want one: %v", len(all), kind, all)
	}
	return all[0]
}

// count holds how many live records there are.
func (d *driver) count(what, kind string, want int) {
	d.t.Helper()
	if all := d.Live(kind); len(all) != want {
		d.t.Errorf("ACT-R8 %s: there are %d %s, want %d: %v", what, len(all), kind, want, all)
	}
}

// texts holds what stands in a record.
func (d *driver) texts(what string, r record, want map[string]string) {
	d.t.Helper()
	for path, text := range want {
		if got := r.Text(path); got != text {
			d.t.Errorf("ACT-AC17 %s: %s is %q, want %q", what, path, got, text)
		}
	}
}

// noted holds the notes of a person to their texts, whatever their order: one for each, linked
// once.
func (d *driver) noted(what, person string, want ...string) {
	d.t.Helper()
	texts := map[string]string{}
	for _, n := range d.Live(notes) {
		texts[n.ID()] = d.NoteText(n)
	}
	var got []string
	for _, link := range d.Live(links) {
		if link.Text("targetPersonId") == person {
			got = append(got, texts[link.Text("noteId")])
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		d.t.Errorf("ACT-AC18 %s: the notes of the person are %q, want %q", what, got, want)
	}
	if len(texts) != len(want) {
		d.t.Errorf("ACT-AC18 %s: there are %d notes in all, want %d", what, len(texts), len(want))
	}
}

// at has something happen at the n-th request from now, before Twenty does what it asks.
func (d *driver) at(n int, does func() http.HandlerFunc) {
	d.Forget()
	d.Before = func(r twentytest.Request) http.HandlerFunc {
		if r.N != n {
			return nil
		}
		return does()
	}
}

// calm ends whatever at and the like have set up, and forgets the requests.
func (d *driver) calm() {
	d.Before, d.After = nil, nil
	d.Forget()
}

// steps is how many requests one save takes, counted on a Twenty of its own that is made ready
// in the same way.
func (d *driver) steps(ready func(*driver), p twenty.Person) int {
	d.t.Helper()
	other := drive(d.t, d.Version())
	if ready != nil {
		ready(other)
	}
	other.Forget()
	other.saves(p)
	n := len(other.Requests())
	if n < 3 {
		d.t.Fatalf("ACT-AC18 a save is %d requests, so nothing can be cut", n)
	}
	return n
}

// sent are the bodies of all that was written since the last Forget, one under the other.
func (d *driver) sent() string {
	var all strings.Builder
	for _, r := range d.Requests() {
		if r.Writes() {
			fmt.Fprintf(&all, "%s %s?%s %s\n", r.Method, r.Path, r.Query.Encode(), r.Body)
		}
	}
	return all.String()
}

func decoded(t *testing.T, body string) (r record) {
	t.Helper()
	if err := json.Unmarshal([]byte(body), &r); err != nil {
		t.Fatal(err)
	}
	return r
}
