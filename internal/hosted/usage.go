package hosted

// What the service tells OpenPanel of what people do (internal/usage): the parts of it that the
// pages, the main database and the limits of an organization are given.

import (
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/internal/usage"
	"github.com/barancezayirli/formward/internal/weekly"
)

// PauseCookie is kept by a browser whose visits aren't to be counted.
const PauseCookie = usage.PauseCookie

// Counting tells OpenPanel. One that was made without its address tells nobody.
type Counting struct{ counter *usage.Counter }

// NewCounting is made of OpenPanel's three settings; without them nothing is counted. now is
// the clock by which a day of visitors is one.
func NewCounting(address, id, secret string, work *underway.Work, now func() time.Time) Counting {
	if address == "" {
		return Counting{}
	}
	return Counting{usage.New(usage.Options{Address: address, ID: id, Secret: secret, Work: work, Now: now})}
}

// visitorOf is who sent a request.
func visitorOf(r *http.Request) usage.Visitor {
	return usage.Visitor{Address: handler.ExtractIP(r), Browser: r.UserAgent()}
}

// refuses says that whoever sent a request is not to be counted.
func refuses(r *http.Request) bool {
	return usage.AsksNotToBeCounted(r) || usage.IsRobot(r.UserAgent())
}

// Visit is a page of the website that somebody opened. site is the address of the service, and
// nothing of the request but its path goes with it.
func (c Counting) Visit(r *http.Request, site string) {
	if !usage.AsksNotToBeCounted(r) { // the counter leaves a crawler out itself
		c.counter.Visit(visitorOf(r), site+r.URL.Path, r.Referer())
	}
}

// Account is what is known of whoever makes an account with this request.
func (c Counting) Account(r *http.Request) service.Counted {
	if refuses(r) {
		return service.Counted{Refused: true}
	}
	return service.Counted{Number: c.counter.NumberOf(visitorOf(r))}
}

var stepNames = map[service.UseStep]string{
	service.StepSignedUp: usage.SignedUp, service.StepFirstForm: usage.FirstForm, service.StepFirstMessage: usage.FirstMessage,
	service.StepPlanStarted: usage.PlanStarted, service.StepPlanChanged: usage.PlanChanged, service.StepPlanEnded: usage.PlanEnded,
}

// Stepped tells a step that the main database has noted (service.Main.Stepped).
func (c Counting) Stepped(step service.UseStep, number, plan string) {
	if name := stepNames[step]; name != "" {
		c.counter.Step(name, number, plan)
	}
}

// madeForm is Make for a form. What is noted for the count never keeps a form from being made.
func (l *Limits) madeForm(id string, write func() error) error {
	had, err := l.main.AddMadeAddress(l.id, id)
	if err != nil {
		return err
	}
	if had {
		l.counts(l.hadMessages(""))
	}
	if err := write(); err != nil {
		return err
	}
	l.counts(l.main.FirstFormMade(l.id))
	return nil
}

// hadMessages notes where messages were accepted before the one with this id.
func (l *Limits) hadMessages(before string) error {
	there, err := l.store.AcceptedBefore(before)
	if err != nil || !there {
		return err
	}
	return l.main.HadMessages(l.id)
}

// Arrived is told of a message that was let in (handler.FirstMessages).
func (l *Limits) Arrived(id string) {
	// Read with the plan, as the message was let in; it is asked for where the plan wasn't.
	known := l.first.Load()
	if known == nil {
		taken, noted, err := l.main.FirstMessage(l.id)
		if err != nil {
			l.counts(err)
			return
		}
		known = &firstNote{taken, noted}
	}
	taken, noted := known.taken, known.noted
	if taken {
		return
	}
	// A message that comes while another is being noted leaves it at that one. Noting it too, it
	// would take the other for one from before anything was counted, and neither would be told.
	if _, noting := l.main.Noting.LoadOrStore(l.id, true); noting {
		return
	}
	done := func() { l.main.Noting.Delete(l.id) }
	handedOn := false
	defer func() {
		if !handedOn { // also when reading the messages breaks
			done()
		}
	}()
	// Of an organization from before anything was counted, the messages say whether it had one.
	note := l.main.FirstMessageCame
	if !noted {
		there, err := l.store.AcceptedBefore(id)
		if err != nil {
			l.counts(err)
			return
		}
		if there {
			note = l.main.HadMessages
		}
	}
	// Behind the answer: the visitor waits for no count, however long another has the turn to write.
	handedOn = true
	l.notes.Go("", func() {
		defer done()
		l.counts(note(l.id))
	})
}

// counts says in the log where something of the count could not be noted.
func (l *Limits) counts(err error) {
	if err != nil {
		log.Printf("organization %s: count of use: %v", l.id, err)
	}
}

// TakeReport is where installs tell their usage data (internal/weekly), for anybody to send to: what is no report is
// refused, and nothing of whoever sent one is kept or passed on.
func (c Counting) TakeReport(w http.ResponseWriter, r *http.Request) {
	if !handler.SaysJSON(r) || r.Header.Get("Content-Encoding") != "" {
		http.Error(w, "a report is JSON, as it is", http.StatusUnsupportedMediaType)
		return
	}
	report, err := weekly.ReadFrom(w, r)
	var large *http.MaxBytesError
	switch {
	case errors.As(err, &large):
		http.Error(w, "the report is too long", http.StatusRequestEntityTooLarge)
		return
	case err != nil:
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if !c.counter.Install(report) {
		http.Error(w, "too many reports, send it later", http.StatusTooManyRequests)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
