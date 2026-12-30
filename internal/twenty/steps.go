package twenty

// The step "Save the person in Twenty", as the runner of what follows a submit does it.

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/reach"
	"github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
)

// Why a connection does not do its runs, in the words of the pages and of each run.
const (
	KeyLost      = "Twenty no longer accepts the API key"
	NotConnected = "Not connected"
)

// Connections is what a step to Twenty reads and notes of a data file.
type Connections interface {
	Connection(kind store.StepKind) (store.Connection, bool, error)
	LoseConnection(kind store.StepKind, key, why string, now time.Time) (lost bool, err error)
	ConnectionHolds(kind store.StepKind, key string) error
	Steps(formID string) ([]store.Step, error)
}

// Doer does the steps to Twenty of one data file.
type Doer struct {
	Of    Connections
	Turns *Turns
	Now   func() time.Time // nil is time.Now
	// Stopping is closed when a stop begins: a run then waits for nothing, and is done after
	// the start. nil is never.
	Stopping <-chan struct{}
	// Plan says whether the plan has Twenty, and known is false where that can't be read. nil is
	// an install, which has it.
	Plan func() (has, known bool)

	hurried bool // a run whose line is taken waits in the data at once (Hurried)
}

// Hurried is d for whoever holds a place that others wait for (steps.Waiter).
func (d *Doer) Hurried() steps.Doer {
	one := *d
	one.hurried = true
	return &one
}

// patience is how long a run waits for the one before it of the same connection, which leaves
// most of its own time for itself. After it the run waits in the data, and no try is used.
const patience = 30 * time.Second

// backOff is the least that nobody asks after Twenty said that it was asked too often, also
// where it names a second: its budget is one of a minute, which others use up too.
const backOff = time.Minute + time.Second

func (d *Doer) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// askedToWait is why a run that Twenty put off for a whole day has failed.
const askedToWait = "Twenty kept asking to slow down, for a whole day"

// tookTooLong is why a try has failed whose time was up before all was asked.
const tookTooLong = "Saving in Twenty took too long"

// putOff is a run that waits because Twenty asked for a pause, until then. It does not wait so
// for ever (steps.Outcome.PutOff).
func putOff(until time.Time) steps.Outcome {
	out := waits(until)
	out.PutOff, out.Said = true, askedToWait
	return out
}

// waits is a run that is to be done later, at until or else when somebody looks again.
func waits(until time.Time) steps.Outcome {
	return steps.Outcome{Is: steps.NotYet, NotBefore: until}
}

// Do saves who wrote a message, as the step of the run says what goes where.
func (d *Doer) Do(ctx context.Context, run store.Run, m steps.Message) steps.Outcome {
	if d.Plan != nil {
		switch has, known := d.Plan(); {
		case !known:
			return waits(time.Time{})
		case !has:
			// steps.Reason says it in words, by the why.
			return steps.Outcome{Is: steps.LeftOut, Why: store.WhyPlan}
		}
	}
	conn, out, ok := d.connection(run)
	if !ok {
		return out
	}
	line := d.Turns.take(named(conn.Address, conn.Key))
	defer d.Turns.done(line)
	select {
	case line.one <- struct{}{}:
	default:
		if d.hurried {
			return waits(time.Time{})
		}
		select {
		case line.one <- struct{}{}:
		case <-time.After(patience):
			return waits(time.Time{})
		case <-d.Stopping:
			return waits(time.Time{})
		case <-ctx.Done():
			return steps.Outcome{Is: steps.NotYet, Err: ctx.Err()}
		}
	}
	defer func() { <-line.one }()
	// The wait can have been long.
	held, out, ok := d.connection(run)
	switch {
	case !ok:
		return out
	case held.Address != conn.Address || held.Key != conn.Key:
		return waits(time.Time{})
	}
	if until := line.heldUntil(); d.now().Before(until) {
		return putOff(until)
	}
	return d.save(ctx, line, held, run, m)
}

// connection is the one that the run is done with. ok is false where there is nothing to ask,
// and out says what becomes of the run.
func (d *Doer) connection(run store.Run) (conn store.Connection, out steps.Outcome, ok bool) {
	var there bool
	var err error
	if d.Of != nil {
		conn, there, err = d.Of.Connection(store.StepTwenty)
	}
	switch {
	case err != nil:
		return conn, steps.Outcome{Is: steps.NotYet, Err: err}, false
	case !there:
		return conn, steps.Outcome{Is: steps.Refused, Said: NotConnected, Untried: true}, false
	// A lost one is asked for whoever presses "Try again" alone, which has a run tried
	// beyond those that it has by itself.
	case !conn.LostAt.IsZero() && run.Tries <= store.RunTries:
		return conn, steps.Outcome{Is: steps.Refused, Said: KeyLost, Untried: true}, false
	}
	return conn, out, true
}

// rows is what goes where of the step of a run.
func (d *Doer) rows(form, step string) ([]store.Mapped, error) {
	all, err := d.Of.Steps(form)
	if err != nil {
		return nil, err
	}
	for _, one := range all {
		if one.ID == step {
			return one.Fields.Rows(), nil
		}
	}
	return nil, nil
}

func (d *Doer) save(ctx context.Context, line *line, conn store.Connection, run store.Run, m steps.Message) steps.Outcome {
	rows, err := d.rows(m.Form.ID, run.StepID)
	if err != nil {
		return steps.Outcome{Is: steps.NotYet, Err: err}
	}
	client := d.Turns.client(conn.Address, conn.Key, d.now, d.Stopping)
	// Whether a call of this run was let out, which came goes by.
	asked, pace := false, client.before
	client.before = func(ctx context.Context) error {
		err := pace(ctx)
		asked = asked || err == nil
		return err
	}
	who := person(m, rows)
	if len(who.More) > 0 {
		// A field that is gone is found before anything is written (design E63).
		fields, err := client.Fields(ctx)
		if err != nil {
			return d.came(line, conn, asked, err)
		}
		if gone := asTheyAre(fields, who.More); gone != "" {
			return steps.Outcome{Is: steps.Refused, Said: "The field “" + gone + "” is gone from Twenty. Choose another place under What goes where"}
		}
	}
	saved, err := client.Save(ctx, who)
	if err != nil {
		return d.came(line, conn, asked, err)
	}
	if !conn.LostAt.IsZero() {
		if err := d.Of.ConnectionHolds(store.StepTwenty, conn.Key); err != nil {
			log.Printf("twenty: %v", err)
		}
	}
	left := saved.Refused
	if saved.NoCompany {
		left = append([]string{who.CompanyLabel}, left...)
	}
	said := steps.SaidSent // of which the line of the page says no more than that it is done
	if len(left) > 0 {
		said = "Saved. Twenty could not take " + strings.Join(left, ", ") + ", which stands in the note"
	}
	return steps.Outcome{Is: steps.Done, Said: said}
}

// Said is why a call failed, as a sentence without its full stop: what a run keeps, and what a
// page says of the same failure.
func Said(err error) string {
	if errors.Is(err, reach.ErrRefused) {
		err = reach.ErrRefused // without where it was going
	}
	said := err.Error()
	first, n := utf8.DecodeRuneInString(said)
	return string(unicode.ToUpper(first)) + said[n:]
}

// came is what a call that failed makes of its run.
func (d *Doer) came(line *line, conn store.Connection, asked bool, err error) steps.Outcome {
	said := Said(err)
	var slow SlowDown
	switch {
	// What it asked took its time, and the next call would not fit: that was a try, or it
	// would begin anew for ever. A stop cancels, and is none.
	case errors.Is(err, errWaiting) && asked && errors.Is(err, context.DeadlineExceeded):
		return steps.Outcome{Is: steps.Failed, Said: tookTooLong, Err: err}
	case errors.Is(err, errWaiting):
		return steps.Outcome{Is: steps.NotYet, Err: err}
	case errors.Is(err, ErrNobody):
		return steps.Outcome{Is: steps.Refused, Said: "Nobody to save: the message has no name and no email address"}
	case errors.As(err, &slow): // the client has the line held already
		return putOff(line.heldUntil())
	case errors.Is(err, ErrLost):
		lost, noted := d.Of.LoseConnection(store.StepTwenty, conn.Key, KeyLost, d.now())
		switch {
		case noted != nil:
			return steps.Outcome{Is: steps.NotYet, Err: noted}
		case !lost: // a late no to a key that is not the one any more
			return waits(time.Time{})
		}
		return steps.Outcome{Is: steps.Refused, Said: KeyLost, Err: err}
	case errors.Is(err, ErrMayNot):
		return steps.Outcome{Is: steps.Refused, Said: said, Err: err}
	case errors.Is(err, reach.ErrRefused):
		return steps.Outcome{Is: steps.Refused, Said: reach.ErrRefused.Error(), Err: err}
	}
	return steps.Outcome{Is: steps.Failed, Said: said, Err: err}
}

// person is who wrote a message, as the rows say where its fields go. Fields that share the
// name, or the note, are joined in the order of the rows.
func person(m steps.Message, rows []store.Mapped) Person {
	p := Person{Message: m.ID, Title: m.Form.Name}
	var name, note []string
	for _, row := range rows {
		typed := m.Data[row.From]
		some := strings.TrimSpace(typed)
		switch {
		case row.Type != "":
			p.More = append(p.More, More{Field: Field{Name: row.To, Label: row.Label, Type: row.Type}, Typed: Typed{Label: row.From, Text: typed}})
		case row.To == store.ToName && some != "":
			name = append(name, some)
		case row.To == store.ToEmail:
			p.Email = Typed{Label: row.From, Text: typed}
		case row.To == store.ToCompany:
			p.Company, p.CompanyLabel = some, row.From
		case row.To == store.ToNote && some != "":
			note = append(note, typed)
		}
	}
	p.Name, p.Note = strings.Join(name, " "), strings.Join(note, "\n\n")
	return p
}

// TakesText says whether a field of Twenty takes what a visitor typed.
func TakesText(f Field) bool { return f.Type == textType || f.Type == phoneType }

// asTheyAre gives each of more the field as Twenty has it now. gone is the label of the first
// that it has no more, or has as something that takes no text.
func asTheyAre(fields []Field, more []More) (gone string) {
	for i, one := range more {
		at := -1
		for j, field := range fields {
			if field.Name == one.Field.Name && TakesText(field) {
				at = j
			}
		}
		if at < 0 {
			return one.Field.Label
		}
		more[i].Field = fields[at]
	}
	return ""
}
