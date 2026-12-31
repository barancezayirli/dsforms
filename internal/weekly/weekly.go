// Package weekly is the usage data of an install: what one tells the hosted service once a week, where its owner
// turned that on, and nothing else (planning/designs/phase-6-ready-to-launch.md, E18). Both ends have it from here:
// an install, which sends it, and the hosted service, which takes it.
package weekly

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptrace"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/reach"
	"github.com/barancezayirli/formward/internal/underway"
)

// Path is where the hosted service takes a report.
const Path = "/usage/weekly"

// Address is where an install sends its report: the one place that names the domain of the service. The owner has not
// said yet which that is, and nothing is found under this name.
const Address = "https://formward.invalid" + Path

// MostBytes is how long a report may be.
const MostBytes = 4 << 10

// Most is the highest number that a report has. An install with more says this one.
const Most = 1_000_000_000

// Feature is something that an install has on, by the name that a report has for it.
type Feature string

const (
	Waitlists Feature = "waitlists" // there is one
	Freebies  Feature = "freebies"  // a form gives one
	Fields    Feature = "fields"    // a form takes only the fields that its owner chose
	Tags      Feature = "tags"      // a message has one
	Rules     Feature = "rules"     // there is a filter rule
	Chats     Feature = "chats"     // a step to Slack or Discord is on
	Webhooks  Feature = "webhooks"  // a step to a webhook is on
	Twenty    Feature = "twenty"    // it is connected
	Email     Feature = "email"     // a mail server is set
	Digest    Feature = "digest"    // the daily email about the quarantine is sent
	Agents    Feature = "agents"    // agents may come in
)

// Features is every feature there is, in the order in which a report has them.
var Features = []Feature{Waitlists, Freebies, Fields, Tags, Rules, Chats, Webhooks, Twenty, Email, Digest, Agents}

// Report is what is sent.
type Report struct {
	Version  string
	Forms    int64
	Messages int64 // that were let in
	Features []Feature
}

// version is how one of a release is written, and of a build of one's own "dev".
var version = regexp.MustCompile(`^(dev|[0-9]{1,4}\.[0-9]{1,4}\.[0-9]{1,4}(-rc\.[0-9]{1,4})?)$`)

// Body is the report as it goes out and as the page shows it. Whatever r holds, Read takes it: a version of no plain
// shape, which a build of one's own can have, is "dev", a number is within 0 and Most, and each feature that there is
// stands there once, in the order of Features.
func (r Report) Body() string {
	v := r.Version
	if !version.MatchString(v) {
		v = "dev"
	}
	var on []string
	for _, one := range Features {
		if slices.Contains(r.Features, one) {
			on = append(on, strconv.Quote(string(one)))
		}
	}
	within := func(n int64) int64 { return min(max(n, 0), Most) }
	// Written by hand, so that a person reads it well: nothing that stands in quotes here needs more than that.
	return fmt.Sprintf("{\n  \"version\": %q,\n  \"forms\": %d,\n  \"messages\": %d,\n  \"features\": [%s]\n}",
		v, within(r.Forms), within(r.Messages), strings.Join(on, ", "))
}

var (
	errLong = errors.New("the report is too long")
	errRead = errors.New("this is not a report")
)

// ReadFrom is Read of what a request holds, of which no more than MostBytes is read. For a longer one the error
// is an *http.MaxBytesError.
func ReadFrom(w http.ResponseWriter, r *http.Request) (Report, error) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MostBytes))
	var large *http.MaxBytesError
	switch {
	case errors.As(err, &large):
		return Report{}, large
	case err != nil: // whose words can name the other side
		return Report{}, errRead
	}
	return Read(body)
}

// Read is the report in body. Its error says what is wrong in words of ours and repeats nothing of body.
func Read(body []byte) (Report, error) {
	if len(body) > MostBytes {
		return Report{}, errLong
	}
	if !utf8.Valid(body) {
		return Report{}, errRead
	}
	// By tokens, since a struct takes a field twice, or in capitals.
	in := json.NewDecoder(bytes.NewReader(body))
	in.UseNumber()
	if !opens(in, '{') {
		return Report{}, errRead
	}
	var r Report
	seen := map[string]bool{}
	for in.More() {
		token, err := in.Token()
		name, isName := token.(string)
		if err != nil || !isName || seen[name] {
			return Report{}, errRead
		}
		seen[name] = true
		ok := false
		switch name {
		case "version":
			token, err = in.Token()
			r.Version, ok = token.(string)
			ok = ok && err == nil && version.MatchString(r.Version)
		case "forms":
			r.Forms, ok = count(in)
		case "messages":
			r.Messages, ok = count(in)
		case "features":
			r.Features, ok = features(in)
		}
		if !ok {
			return Report{}, errRead
		}
	}
	if !opens(in, '}') || len(seen) != 4 {
		return Report{}, errRead
	}
	if _, err := in.Token(); !errors.Is(err, io.EOF) {
		return Report{}, errRead
	}
	return r, nil
}

// opens says whether the next token is this bracket.
func opens(in *json.Decoder, bracket rune) bool {
	token, err := in.Token()
	return err == nil && token == json.Delim(bracket)
}

// count is a whole number from 0 to Most, written as one.
func count(in *json.Decoder) (int64, bool) {
	token, err := in.Token()
	number, is := token.(json.Number)
	if err != nil || !is {
		return 0, false
	}
	n, err := strconv.ParseInt(number.String(), 10, 64)
	return n, err == nil && n >= 0 && n <= Most
}

// features is a list of features that there are, each once.
func features(in *json.Decoder) (all []Feature, ok bool) {
	if !opens(in, '[') {
		return nil, false
	}
	for in.More() {
		token, err := in.Token()
		name, is := token.(string)
		one := Feature(name)
		if err != nil || !is || !slices.Contains(Features, one) || slices.Contains(all, one) {
			return nil, false
		}
		all = append(all, one)
	}
	return all, opens(in, ']')
}

// State is how the usage data of an install stands.
type State struct {
	On     bool
	Sent   string    // the last report that left since it was turned on, or may have, byte for byte
	SentAt time.Time // when that one had its turn
	Tried  time.Time // when the last one had its turn, whatever became of it
	Last   Outcome   // what became of the last one
}

// Outcome is what became of the last report. Of one that the program was ended at it says so by itself: the turn is noted
// before anything else, and the report before it goes.
type Outcome string

const (
	NoneYet Outcome = ""          // none had its turn since it was turned on
	Arrived Outcome = "arrived"   // the service took it
	NotGone Outcome = "not gone"  // no connection came about, so nothing left. Sent is the one before it
	Unknown Outcome = "not known" // it left, or may have, and nobody knows whether it arrived. Sent is that one
)

// How long it is until the next one: after one that was taken, and after any other. The looks are an hour apart, so
// afterOther is an hour short of the day within which the next try comes. ahead is how far in the future the last one
// may seem to be, the clock set back since, before the next goes all the same.
const (
	afterTaken = 7 * 24 * time.Hour
	afterOther = 23 * time.Hour
	ahead      = 14 * 24 * time.Hour
)

// released is a day before there was a release that sends. A clock that says an earlier one is wrong: many a small
// computer begins in 1970 until the network tells it the time.
var released = time.Date(2026, time.December, 10, 0, 0, 0, 0, time.UTC)

// Due says whether a report is to go now: at once where none went since it was turned on, a week after one that was
// taken, and a day after any other. A clock that was set back doesn't keep one away for longer than two weeks, and
// by one that is from before this release none goes.
func (s State) Due(now time.Time) bool {
	switch {
	case !s.On || now.Before(released):
		return false
	case s.Tried.IsZero():
		return true
	}
	wait := afterOther
	// One that began and never ended has nothing as late as it that was taken.
	if s.Last == Arrived && !s.SentAt.IsZero() && !s.SentAt.Before(s.Tried) {
		wait = afterTaken
	}
	since := now.Sub(s.Tried)
	return since >= wait || since < wait-ahead
}

// Data is the data of an install (internal/store).
type Data interface {
	UsageData() (State, error)
	// TakeWeekly takes the turn to send, where State.Due says so. turn is one that nobody had before, and "" where it is
	// not due, or somebody else had it.
	TakeWeekly(now time.Time) (turn string, err error)
	// InUse is the report of today, but for its version and for what the settings turn on.
	InUse() (Report, error)
	// GoesWeekly keeps the report of this turn before it goes. goes is false where the turn is over: it was turned off since,
	// also where it is on again. It may be asked again, up to the moment in which the connection begins.
	GoesWeekly(turn, body string) (goes bool, err error)
	// KeepWeekly notes that the report of this turn arrived, FailWeekly that it never left. Where the turn is over, neither
	// changes anything. Of one that left, and of which nobody knows whether it arrived, nothing has to be noted.
	KeepWeekly(turn string) error
	FailWeekly(turn string) error
}

// Options is what a Sender is made of.
type Options struct {
	Address string // Address, but in tests
	Version string
	Also    []Feature // what the settings turn on
	Data    Data
	Work    *underway.Work
	Now     func() time.Time
	Guard   reach.Guard // how the address is found and reached; its zero value is the system's way
}

// atMost is how long one report has, from the lookup of the name to the answer.
const atMost = 10 * time.Second

// Sender sends the report of an install.
type Sender struct {
	o      Options
	client *http.Client
}

// New is one that has not begun.
func New(o Options) *Sender {
	client := reach.Client(o.Guard)
	client.Timeout = atMost
	// Where it leads elsewhere, the report doesn't go there.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Sender{o: o, client: client}
}

// Start looks at once, and then once an hour until the program ends, whether a report is to go.
func (s *Sender) Start() { s.o.Work.Whenever("usage data", time.Hour, nil, s.Look) }

// Look is one such look. It sends a report where one is due, and is over once that was answered.
func (s *Sender) Look() {
	now := s.o.Now()
	is, err := s.o.Data.UsageData()
	if err != nil {
		log.Printf("usage data: %v", err)
		return
	}
	if !is.Due(now) {
		return
	}
	// The turn is noted before anything else, so that two programs don't both send one.
	turn, err := s.o.Data.TakeWeekly(now)
	if err != nil {
		log.Printf("usage data: %v", err)
	}
	if turn == "" {
		return
	}
	r, err := s.o.Data.InUse()
	if err != nil {
		log.Printf("usage data: not sent: %v", err)
		s.failed(turn)
		return
	}
	r.Version, r.Features = s.o.Version, append(r.Features, s.o.Also...)
	body := r.Body()
	// The report is kept before it goes: one that may have arrived is then there to be shown, whatever happens next.
	goes, err := s.o.Data.GoesWeekly(turn, body)
	if err != nil {
		log.Printf("usage data: not sent: %v", err)
		s.failed(turn)
		return
	}
	if !goes {
		return
	}
	left, why := s.post(turn, body)
	switch {
	case why == nil:
		if err := s.o.Data.KeepWeekly(turn); err != nil {
			log.Printf("usage data: sent, and not noted: %v", err)
		}
	case !left:
		log.Printf("usage data: not sent: %v", why)
		s.failed(turn)
	default: // nothing is noted: what was kept says that nobody knows whether it arrived
		log.Printf("usage data: not known to have arrived: %v", why)
	}
}

func (s *Sender) failed(turn string) {
	if err := s.o.Data.FailWeekly(turn); err != nil {
		log.Printf("usage data: %v", err)
	}
}

// post sends the report of a turn. Only the answer 204 says that it was taken. left is false where no connection came
// about, so that nothing of it left. The error is in words of ours alone, or is that of our own data.
func (s *Sender) post(turn, body string) (left bool, why error) {
	ctx, done := context.WithTimeout(context.Background(), atMost)
	defer done()
	defer s.o.Work.AtStop("usage data", done)() // a stop ends the request

	// A connection can still be on its way when the request is over. It asks nothing any more, and notes nothing.
	var held sync.Mutex
	var over bool
	var refused error
	ctx = reach.Before(ctx, func() error {
		held.Lock()
		defer held.Unlock()
		if over || ctx.Err() != nil {
			return context.Canceled
		}
		goes, err := s.o.Data.GoesWeekly(turn, body)
		if err != nil {
			refused = err
			return err
		}
		if !goes {
			refused = errors.New("it was turned off")
			return refused
		}
		return nil
	})
	var connected atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { connected.Store(true) }})

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.o.Address, strings.NewReader(body))
	if err != nil {
		return false, errors.New(reach.Reason(err))
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Formward") // the usual one says what the install was built with
	res, err := s.client.Do(req)             // whose words name the address: none of them are passed on
	held.Lock()
	defer held.Unlock()
	over = true
	if err != nil {
		if refused != nil {
			return connected.Load(), refused // another address may have been reached before
		}
		return connected.Load(), errors.New(reach.Reason(err))
	}
	// Nothing of an answer is read.
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		return true, fmt.Errorf("the service answered %d", res.StatusCode)
	}
	return true, nil
}
