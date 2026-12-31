package hosted

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/barancezayirli/formward/internal/broadcaster"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/legal"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/ratelimit"
	"github.com/barancezayirli/formward/internal/safe"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty"
	"github.com/barancezayirli/formward/internal/underway"
)

// Outbox sends what an organization tells about its messages and sign-ups.
type Outbox interface {
	handler.Notifier
	handler.ConfirmationMailer
}

// Emails is what such an email is put together and handed over by.
type Emails interface {
	Outbox
	// SendNotificationOutside is SendNotification to whoever is nobody in the organization, with
	// the whole address of the link that ends these emails.
	SendNotificationOutside(form store.Form, sub store.Submission, organization, ends string) error
}

// Nightly is something that is done of every organization once a night.
type Nightly struct {
	Name string // what the log calls it when it fails
	Do   func(context.Context, *orgs.Org) error
}

// BackgroundOptions is what a Background is made of.
type BackgroundOptions struct {
	Main *service.Main
	Orgs *orgs.Orgs
	Work *underway.Work   // of the whole service
	Now  func() time.Time // nil is time.Now

	// Emails is what sends the emails of an organization, and gives nil where no mail
	// server is set.
	Emails  func(organization string) Emails
	Webhook handler.WebhookSender
	// Turns is how the steps to Twenty call it. nil is one that reaches nobody.
	Turns *twenty.Turns
	// Until ends every step that is under way, as the program must end. nil never does.
	Until context.Context
	// Accounts sends the emails of the service itself, those about a limit too. Nil sends none.
	Accounts *Accounts
	Site     string // the service's own address, for the links to leave a waitlist and to end emails
	// Texts are the legal texts of now, the terms first, and Helpers the companies that help to run
	// the service: whoever is to hear of a new one is told by email. Nil tells nobody.
	Texts   []legal.Page
	Helpers []legal.Helper
	// Till is where plans and extras are paid, and nil where Stripe isn't set up.
	Till Till
	// ComparingFor is how long a night's comparison with Stripe may go on. 0 is a short time.
	ComparingFor time.Duration

	// Exports are the files with everything of an organization: a start takes up what was
	// cut off, and each night removes what is past its time. Nil is none.
	Exports *Exports

	// Nightly is what the round does of each organization beside its own, and beside the
	// look at its limits.
	Nightly []Nightly
	// AtOnce is how many emails to waitlists are under way at one moment, of all
	// organizations together. 0 is the usual number.
	AtOnce int
	// Uncounted is how many emails of one organization that wait to be counted are kept one by
	// one. 0 is the usual number.
	Uncounted int
}

const (
	// The round is done at this time of each day, in UTC, and soon after a start when
	// the last whole one is longer ago than roundAfter.
	roundHour, roundMinute = 3, 30
	roundAfter             = 24 * time.Hour
	// often is how long between two looks for what was changed, and for emails that
	// are due: something noted is taken up within a minute.
	often = 45 * time.Second
	// addressAfter is how old an address without a form or a waitlist is when it is
	// taken back: one that is being made keeps its own.
	addressAfter = time.Hour
	usualAtOnce  = orgs.Turns
	// talliesAtOnce is how many tallies a round reads before it writes them.
	talliesAtOnce = 100
	// A round deletes only when the one before it is at least this long ago and at most
	// that long, or there was none: otherwise the clock may have jumped, and everything
	// would look old.
	deleteAfter, deleteWithin = 12 * time.Hour, 8 * 24 * time.Hour
)

// Background is what the service does when nobody asks: the round of every night, what
// waited and has room now, and the emails to waitlists of organizations nobody opens.
type Background struct {
	o     BackgroundOptions
	now   func() time.Time
	turns *broadcaster.Turns
	// telling says that emails to many are being sent: a pass of each minute, and one of a
	// night, which tries again what was refused.
	telling [2]atomic.Bool
	// freed is told when an organization has nothing left to send, so that the next
	// one that has can be opened.
	freed chan struct{}
	// told is told when Stripe has something new, so that it is looked at at once.
	told chan struct{}

	// notices is how many organizations are being told of one message or sign-up at
	// one moment: they take turns, so that one with many holds up no other.
	notices *broadcaster.Turns

	// slowPlaces are the places of the runs of a slow kind (steps.Slow), few and apart from
	// notices. slow are the organizations whose such runs are being done, each with one of
	// the places at a time, under mu.
	slowPlaces *broadcaster.Turns
	slow       map[string]bool

	// leaving has the forms of deleted accounts seen to one account at a time (Left).
	leaving chan struct{}

	// turnedAway are the organizations whose list was left for a later look, under mu: it is
	// their turn that is looked for as soon as the place for what goes on long is free.
	turnedAway map[string]bool
	// freedSoFar counts how often the place came free, or its turn became another's: a list
	// that was turned away while it was being tried missed that, and is tried again.
	freedSoFar atomic.Int64
	// Under mu: a look at those is going on, and another was asked for since it began.
	lookGoes, lookAsked bool

	// limitMail has one sending of the emails of limits wait for its turn for each
	// organization.
	limitMail underway.Latest[struct{}]

	// counting is a place for each email that is being counted, and countLater has one
	// telling of an organization wait for such a place (oneEmail).
	counting   *broadcaster.Turns
	countLater underway.Latest[struct{}]
	uncounted  map[string]*unsent // by organization, under mu

	mu      sync.Mutex
	looking map[string]bool // that a look is telling now
	// stepping are those whose steps are being done by a round, each with one of
	// steppingPlaces. beginning says that a round is still at beginning them.
	stepping       map[string]bool
	steppingPlaces chan struct{}
	beginning      bool
	senders        map[string]*broadcaster.Worker // of the organizations that are open
	sending        map[string]bool                // that have emails to send now
	failed         map[string]string              // what the log said last of each that fails
	unsent         map[string]triedMail           // the emails that did not go (mail_again.go)

	// awaited is closed by the next look of an organization's sender, for whoever opened
	// it for that look.
	awaited map[string]chan struct{}
	// welcomes counts the confirmations that each address has got, and welcomesOfOne those
	// that it has got from one organization.
	welcomes, welcomesOfOne *ratelimit.Daily
	// notes is what is known of the note of each organization's emails to waitlists, and
	// stepNotes of that of its steps.
	notes, stepNotes map[string]*dueNote
	// till is what is known of Stripe (till.go).
	till atTill
	// deleting are the organizations whose deletion is being finished (removing.go).
	deleting map[string]bool
	// paying is what is known of those who choose a plan (pay.go).
	paying paying
}

// dueNote is what a Background knows of a note that the main database has of an organization:
// that of its emails to waitlists, or that of the steps of its messages.
type dueNote struct {
	// held is had while the note is read and while one that is coming is counted, so that
	// the two are seen as one: no note is taken whose email or message is still on its way,
	// and none is said to be missing while one is being made. Both are of one organization,
	// so none waits for another. It is a channel of one, and not a sync.Mutex: whoever
	// holds it reads the database, which can sleep, and a test's clock goes on only past
	// those who wait on a channel.
	held   chan struct{}
	coming int // those that are noted and may not be written yet
	// none says, of the emails, that the main database has no note: only Queue makes one, so
	// until the next of its calls there is nothing to ask. Of the steps it says that the last
	// look found nothing that waits, with nothing coming.
	none bool
	// writing counts the notes of steps that are being written.
	writing int
	// counted is how often something of the steps began or ended to be coming.
	counted int
	// came is how often of those it was one that is coming: its data is read anew after that.
	came int
}

// noteOf is the dueNote of an organization in notes, held: whoever asks for it lets go of it.
func (b *Background) noteOf(notes map[string]*dueNote, organization string) *dueNote {
	b.mu.Lock()
	of := notes[organization]
	if of == nil {
		of = &dueNote{held: make(chan struct{}, 1)}
		notes[organization] = of
	}
	b.mu.Unlock()
	of.held <- struct{}{}
	return of
}

func (n *dueNote) letGo() { <-n.held }

// NewBackground begins nothing yet.
func NewBackground(o BackgroundOptions) *Background {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Turns == nil {
		o.Turns = &twenty.Turns{}
	}
	if o.AtOnce <= 0 {
		o.AtOnce = usualAtOnce
	}
	if o.Uncounted <= 0 {
		o.Uncounted = usualUncounted
	}
	b := &Background{now: func() time.Time { return o.Now().UTC() }, turns: broadcaster.NewTurns(o.AtOnce),
		leaving: make(chan struct{}, 1), told: make(chan struct{}, 1),
		freed: make(chan struct{}, 1), senders: map[string]*broadcaster.Worker{}, turnedAway: map[string]bool{}, sending: map[string]bool{}, failed: map[string]string{},
		looking: map[string]bool{}, stepping: map[string]bool{}, deleting: map[string]bool{}, notes: map[string]*dueNote{}, stepNotes: map[string]*dueNote{}, awaited: map[string]chan struct{}{},
		notices:       broadcaster.NewTurns(min(o.AtOnce, max(1, o.Orgs.Limit()/2))),
		slow:          map[string]bool{},
		slowPlaces:    broadcaster.NewTurns(min(slowTurns, max(1, o.Orgs.Limit()/2))),
		welcomes:      ratelimit.NewDaily(welcomesToOne, o.Now, o.Work),
		welcomesOfOne: ratelimit.NewDaily(welcomesOfOne, o.Now, o.Work),
		counting:      broadcaster.NewTurns(o.Orgs.Limit() / 2)}
	// A list that stands aside is come to as soon as the place is free.
	o.Orgs.WhenPlaceToStayIsFree(func() {
		b.freedSoFar.Add(1)
		b.mu.Lock()
		going := b.lookGoes
		b.lookGoes, b.lookAsked = true, going
		b.mu.Unlock()
		if !going {
			o.Work.Go("", func() { b.lookAtTurnedAway(context.Background()) })
		}
	})
	b.till.turn, b.till.news, b.till.warning = make(chan struct{}, 1), make(chan struct{}, 1), make(chan struct{}, 1)
	b.till.nobody = make(chan struct{}, 1)
	b.till.looks, b.till.lostSince = map[string]*orgTurn{}, map[string]time.Time{}
	b.till.asking, b.till.pages = map[string]*orgTurn{}, ratelimit.Running(pageBurst, pagesEachMinute, o.Now, o.Work)
	b.uncounted = map[string]*unsent{}
	b.paying = paying{turns: map[string]*orgTurn{}, named: map[string]map[string]time.Time{}, awaited: map[string]bool{}}
	// Without a mail server a night does none of the work of it.
	if o.Accounts != nil {
		o.Nightly = append(slices.Clip(o.Nightly), Nightly{Name: "limits", Do: func(_ context.Context, one *orgs.Org) error {
			return b.noteLimits(one)
		}})
	}
	b.o = o
	b.steppingPlaces = make(chan struct{}, b.mostSending())
	return b
}

// nextRound is the first time of a round after a moment.
func nextRound(after time.Time) time.Time {
	after = after.UTC()
	next := time.Date(after.Year(), after.Month(), after.Day(), roundHour, roundMinute, 0, 0, time.UTC)
	if !next.After(after) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}

// Start has all of it done at its time, until a stop begins.
func (b *Background) Start() {
	work, ctx := b.o.Work, context.Background()
	// Before anything is asked, and before the first round.
	if b.o.Exports != nil {
		b.o.Exports.Recover()
	}
	// What a stop or a failure left of a deletion is not left for the night.
	work.Go("", func() { b.finishDeletions(untilStop{ctx, work}) })
	// Counted under no name: a stop waits for the piece that is under way, and what
	// goes out is counted by itself.
	work.At("", nextRound, func() { b.Round(ctx) })
	switch last, err := b.o.Main.LastRound(); {
	case err != nil:
		log.Printf("night: %v", err)
	case b.now().Sub(last) > roundAfter || last.After(b.now()):
		work.Go("", func() { b.Round(ctx) })
	}
	work.Whenever("", often, nil, func() { b.LookAtChanges(ctx) })
	work.Whenever("", often, b.freed, func() { b.SendMail(ctx) })
	// At once, for what was changed while the program was stopped.
	if b.o.Till != nil {
		work.Whenever("", often, b.told, func() { b.LookAtStripe(ctx) })
	}
}

// untilStop is a context that has ended once a stop has begun.
type untilStop struct {
	context.Context
	work *underway.Work
}

func (c untilStop) Err() error {
	if c.work.Stopped() {
		return context.Canceled
	}
	return c.Context.Err()
}

// night is what one round did, for its line of the log. It holds numbers alone.
type night struct {
	organizations, failed, letIn, deleted int
	notices                               handler.Count
}

// Round does the work of a night, of one organization after another. It returns when that is
// done, or as soon as ctx or the service ends. What it has to tell goes out beside the
// nights, and holds up none of them: the round waits for it at the end.
func (b *Background) Round(ctx context.Context) {
	done, ok := b.o.Work.Round("")
	if !ok {
		return
	}
	defer done()
	ctx = untilStop{ctx, b.o.Work}
	// What the privacy page gives a time goes by it, whatever else the night does, and holds up nothing
	// of it while another writes.
	b.o.Work.Go("", func() {
		if err := errors.Join(b.o.Main.LetGoOfDays(), b.o.Main.LetGoOfQuestions()); err != nil {
			log.Printf("night: %v", err)
		}
	})
	// First, so that what waits is let in by the limits that are sold now. What Stripe says of
	// each customer goes on beside the night, which lets in by the limits that are known then: a
	// Stripe that hangs holds up nothing but the deleting of what a payment could have kept.
	b.soldAtStripe(ctx, true)
	b.tellMany(ctx, store.SendTries-1)
	stripe := make(chan struct{})
	defer func() { <-stripe }()
	var found compared
	b.o.Work.Go("", func() {
		defer close(stripe)
		// A deletion that was cut off asks Stripe too.
		b.finishDeletions(ctx)
		b.newsAtStripe(ctx)
		found = b.compare(ctx)
	})
	var putOff []string // whose waiting is deleted only once it is known how they stand
	began := b.now()
	last, err := b.o.Main.LastRound()
	if err != nil {
		log.Printf("night: %v", err)
	}
	deletes := err == nil && (last.IsZero() || began.Sub(last) >= deleteAfter && began.Sub(last) <= deleteWithin)
	if b.o.Exports != nil && deletes {
		b.o.Exports.Sweep(began)
	}
	sum := new(night)
	var told sync.WaitGroup
	// The tallies of many organizations are written at once: visitors wait for the same turn
	// to write, and two of each organization would hold up the round behind them.
	read, failed := map[service.MonthOf]service.Tally{}, map[string]bool{} // each that failed is one, however often
	copies := func() {
		for id, err := range b.o.Main.CopyTallies(read) {
			failed[id] = true
			log.Printf("night: organization %s: %v", id, err)
		}
		clear(read)
	}
	one := func(o *orgs.Org, a *ahead) {
		sum.organizations++
		later := deletes && b.o.Till != nil
		if later && (a == nil || a.err == nil) {
			putOff = append(putOff, o.ID)
		}
		tells, err := b.night(ctx, o, deletes, later, sum, read, a)
		if len(read) >= talliesAtOnce {
			copies()
		}
		// Said here, as it happens, and once.
		if err != nil && ctx.Err() == nil {
			failed[o.ID] = true
			log.Printf("night: organization %s: %v", o.ID, err)
		}
		id := o.ID
		beside := func(what string, do func() error) {
			told.Add(1)
			b.o.Work.Go("", func() {
				defer told.Done()
				if err := do(); err != nil && ctx.Err() == nil {
					log.Printf("night: %s of organization %s: %v", what, id, err)
				}
			})
		}
		if tells {
			beside("notices", func() error { return b.tell(ctx, id, store.SendTries-1, &sum.notices) })
		}
		switch due, err := b.o.Main.LimitsDue(id, store.SendTries-1); {
		case err != nil:
			log.Printf("night: organization %s: %v", id, err)
		case len(due) > 0 && b.o.Accounts != nil:
			beside("emails of limits", func() error { return b.tellLimits(ctx, id, store.SendTries-1) })
		}
	}
	// Those with somebody to let in are done once their notes are written, many at once.
	var waiting []string
	err = b.o.Orgs.Each(ctx, func(o *orgs.Org) error {
		if b.toLetIn(o) {
			waiting = append(waiting, o.ID)
		} else {
			one(o, nil)
		}
		return nil
	})
	b.noted(ctx, waiting, func(o *orgs.Org, a *ahead) error {
		one(o, a)
		return nil
	}, func(id string, err error) {
		if err != nil && ctx.Err() == nil {
			sum.organizations++
			failed[id] = true
			log.Printf("night: %v", err)
		}
	})
	copies() // also what was read before a stop
	sum.failed += len(failed)
	// What is left are those that could not be opened, each named by its id.
	if unopened, each := err.(interface{ Unwrap() []error }); each {
		for _, one := range unopened.Unwrap() {
			if !errors.Is(one, context.Canceled) {
				sum.organizations++
				sum.failed++
				log.Printf("night: %v", one)
			}
		}
	} else if err != nil {
		log.Printf("night: %v", err)
		return
	}
	// After Stripe was asked: no email says what was paid meanwhile.
	if ctx.Err() == nil && b.o.Till != nil && b.o.Accounts != nil {
		<-stripe
		owed, err := b.o.Main.PaymentsOwed(store.SendTries - 1)
		if err != nil {
			log.Printf("night: %v", err)
		}
		for _, id := range owed {
			told.Add(1)
			b.o.Work.Go("", func() {
				defer told.Done()
				if err := b.tellPayments(ctx, id, store.SendTries-1); err != nil && ctx.Err() == nil {
					log.Printf("night: emails of a payment of organization %s: %v", id, err)
				}
			})
		}
	}
	if ctx.Err() == nil && deletes && b.o.Till != nil {
		<-stripe
		b.dropPutOff(ctx, began, found, putOff, sum)
	}
	if ctx.Err() != nil {
		return // the next start goes on with it
	}
	if err := b.o.Main.RoundDone(began); err != nil {
		log.Printf("night: %v", err)
	}
	kept := ""
	if !deletes {
		kept = ", nothing deleted"
	}
	told.Wait()
	// Not "3 notices": a stop says so of what it leaves unfinished.
	log.Printf("night: organizations %d, failed %d, let in %d, deleted %d, sent %d, to be tried again %d, given up %d, unsure %d%s",
		sum.organizations, sum.failed, sum.letIn, sum.deleted, sum.notices.Sent.Load(),
		sum.notices.Failed.Load()-sum.notices.GivenUp.Load(), sum.notices.GivenUp.Load(), sum.notices.Unsure.Load(), kept)
}

// failures is what went wrong in the night of one organization: a line of what, and below
// it where each panic was. Of a panic it says the type alone, whose words can be a
// visitor's.
type failures struct{ said, stacks []string }

// try calls do and notes what it failed with, under name where it has one.
func (f *failures) try(name string, do func() error) (ok bool) {
	return f.add(name, safe.Error(do))
}

// add notes err, which may be a *safe.Panic, and says whether there was none.
func (f *failures) add(name string, err error) (ok bool) {
	if err == nil {
		return true
	}
	said := err.Error()
	var broke *safe.Panic
	if errors.As(err, &broke) {
		said = "panic: " + broke.Words(true)
		f.stacks = append(f.stacks, "\n"+string(broke.Stack))
	}
	if name != "" {
		said = name + ": " + said
	}
	f.said = append(f.said, said)
	return false
}

func (f *failures) err() error {
	if len(f.said) == 0 {
		return nil
	}
	return errors.New(strings.Join(f.said, "; ") + strings.Join(f.stacks, ""))
}

// night is the round of one organization, but for what it has to tell, and says whether it
// got so far that this may be told. The order matters: what has room is let in right before
// anything is deleted. later says that what waits is not for now (dropPutOff).
func (b *Background) night(ctx context.Context, o *orgs.Org, deletes, later bool, sum *night, read map[service.MonthOf]service.Tally, a *ahead) (tells bool, err error) {
	limits := NewLimits(b.o.Main, o.ID, o.Store, o.Work, b.o.Now)
	now := b.now()
	var f failures
	if !f.try("", func() error {
		// This month and the last.
		for _, month := range []string{plan.Month(now.AddDate(0, 0, -now.Day())), plan.Month(now)} {
			if err := limits.readInto(read, month); err != nil {
				return fmt.Errorf("copy the count of %s: %w", month, err)
			}
		}
		if err := errors.Join(b.bringBack(o), b.takeBack(o)); err != nil {
			return fmt.Errorf("addresses: %w", err)
		}
		// Without its note nobody is let in; the rest of the night needs none.
		if a != nil && a.err != nil {
			f.add("let in what waits", a.err)
			later = true // what waits may have room: none of it is deleted
			return nil
		}
		// Where the plan can't be read nothing is let in and nothing is deleted.
		n, err := b.letIn(ctx, limits, func(month string) error { return limits.readInto(read, month) }, a)
		sum.letIn += n
		if err != nil {
			return fmt.Errorf("let in what waits: %w", err)
		}
		return nil
	}) {
		return false, f.err()
	}
	if deletes {
		f.try("", func() error {
			// A held message has the days that were written down when it came, and no plan makes
			// them more: only what waits is what a payment could keep.
			for _, drop := range []func() (int, error){
				func() (int, error) {
					if later {
						return 0, nil
					}
					return o.Store.DropWaiting(now)
				},
				func() (int, error) { return o.Store.DropHeld(now) },
				func() (int, error) { return o.Store.PurgeHeldOlderThan(now.Add(-store.HeldWithoutDays)) },
			} {
				if ctx.Err() != nil {
					return nil
				}
				n, err := drop()
				sum.deleted += n
				if err != nil {
					return err
				}
			}
			return nil
		})
	}
	for _, task := range b.o.Nightly {
		if ctx.Err() != nil {
			break
		}
		f.try(task.Name, func() error { return task.Do(ctx, o) })
	}
	// Only one that has something to tell is opened for that once more.
	f.try("", func() (err error) {
		tells, err = owes(o.Store, now)
		return err
	})
	return tells && ctx.Err() == nil, f.err()
}

// owes says whether any message or sign-up is still to be told of.
func owes(s *store.Store, now time.Time) (bool, error) {
	if runs, _, err := s.DueRuns(now, 0); err != nil || len(runs) > 0 {
		return err == nil, err
	}
	ids, _, err := s.OwedEntries(0)
	return err == nil && len(ids) > 0, err
}

// bringBack gives a form or a waitlist that is there its address again, where that counts as
// gone, as long as it is still the organization's.
func (b *Background) bringBack(o *orgs.Org) error {
	gone, err := b.o.Main.GoneAddresses(o.ID)
	if err != nil {
		return err
	}
	for _, id := range gone {
		missing := func() (bool, error) { return lost(o.Store, id) }
		// Asked first without the turn to write, which most need not have.
		is, err := missing()
		if err != nil {
			return err
		}
		if is {
			continue
		}
		if err := b.o.Main.AddressFound(o.ID, id); err != nil {
			return err
		}
		// It may have been deleted meanwhile, and that has the last word.
		if is, err = missing(); err == nil && is {
			err = b.o.Main.AddressLost(o.ID, id, missing)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// takeBack takes back the addresses that have no form and no waitlist: a program ended
// between noting one and making it. Where that can't be read none is taken for missing.
func (b *Background) takeBack(o *orgs.Org) error {
	all, err := b.o.Main.Addresses(o.ID)
	if err != nil {
		return err
	}
	for _, one := range all {
		if b.now().Sub(one.Since) <= addressAfter {
			continue
		}
		missing := func() (bool, error) { return lost(o.Store, one.ID) }
		// Asked first without the turn to write, which most need not have.
		gone, err := missing()
		if err == nil && gone {
			err = b.o.Main.AddressLost(o.ID, one.ID, missing)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// letIn lets in what has room, a piece at a time, has counted copy the months it counted in,
// and says how many went in. Each piece goes by what is in force right before it. a says that
// a round has seen to the note of steps already (noted); nil, as for a page, has it made here.
func (b *Background) letIn(ctx context.Context, limits *Limits, counted func(month string) error, a *ahead) (n int, err error) {
	if b.suspendedNow(limits.id) {
		return 0, nil // what waits stays, until it is restored
	}
	b.notesSteps(limits) // whatever lets in notes it, as a page does
	months := map[string]bool{}
	at := limits.now() // of all the pieces, which are one release
	// The note of steps is held as a page holds it around a message.
	around := func() (over func()) { return steps.Coming(limits, limits.now) }
	if a != nil {
		if a.err != nil {
			return 0, a.err // nobody is let in of whom nobody could know
		}
		around = func() (over func()) { return func() {} }
	}
	for ctx.Err() == nil {
		may, err := b.o.Main.InForce(limits.id)
		if err != nil {
			return n, err
		}
		// Nobody tells of what is let in after a stop unless it is noted. Where nothing can be
		// let in there is nothing to note.
		got, err := limits.store.ReleaseWaiting(limits.allows(at, may).Around(around))
		if err != nil {
			return n, err
		}
		for _, month := range got.Months {
			months[month] = true
		}
		piece := len(got.Messages) + len(got.Entries)
		n += piece
		if piece < store.Piece {
			break
		}
	}
	for month := range months {
		if err := counted(month); err != nil {
			return n, fmt.Errorf("copy the count of %s: %w", month, err)
		}
	}
	return n, nil
}

// tell does the runs that are due and sends what the sign-ups of an organization are still
// owed, in turn with the others. It runs beside all else: the claim of each keeps it from
// whoever else sends. tried is how often a confirmation may have failed.
func (b *Background) tell(ctx context.Context, id string, tried int, count *handler.Count) error {
	if b.suspendedNow(id) {
		return nil
	}
	var broken error // of one, which keeps no other from being told of
	note := func(err error) {
		if broken == nil {
			broken = err
		}
	}
	in := func(do func(*orgs.Org) error) error { return b.inTurn(ctx, id, do) }
	// What finds no place to be counted is told by this look, as itself, once there is one; of
	// no more than are held in memory (hand).
	var left []handler.Waiting
	mail := func() Outbox {
		return b.noting(id, func(one handler.Waiting) {
			if b.hand(id) {
				left = append(left, one)
			}
		})
	}
	slow, err := b.doSteps(ctx, in, mail, count, note, tried > 0, false)
	if slow {
		b.slowBeside(ctx, id, tried > 0)
	}
	if err == nil {
		err = b.welcome(in, mail, tried, count, note)
	}
	// Whatever ended the look, those that wait are told.
	return errors.Join(err, b.tellWaiting(ctx, id, left, count), broken)
}

// welcome sends each confirmation of a sign-up that is owed and failed no more than tried
// times. note hears what becomes of one that goes wrong.
func (b *Background) welcome(in func(func(*orgs.Org) error) error, mail func() Outbox, tried int, count *handler.Count, note func(error)) error {
	welcomed := false
	err := each(in, (*store.Store).OwedEntries, func(o *orgs.Org, entry string) error {
		welcomed = true
		note(b.confirm(o, mail(), entry, tried, count))
		return nil
	})
	if err != nil || !welcomed {
		return err
	}
	// The note that was kept for them goes, once what became of each is written.
	return in(func(o *orgs.Org) error {
		b.stepsOver(o.ID, o.Store)
		return nil
	})
}

// notesSteps has l hold the note of steps of its organization for what is coming, a message,
// and for what is being written, the note itself. It has l take the note away once nothing
// waits there.
func (b *Background) notesSteps(l *Limits) {
	id, data := l.id, l.store
	// Counted by the whole service: a note of a try that waits for another's write holds no
	// organization open.
	l.notes = b.o.Work
	holds := func(of func(*dueNote) *int) func() (over func()) {
		return func() (over func()) { return b.holdNote(id, of) }
	}
	l.coming = holds(func(n *dueNote) *int { return &n.coming })
	l.writing = holds(func(n *dueNote) *int { return &n.writing })
	l.ran = func() { b.stepsOver(id, data) }
	l.deleted = func() bool { return b.o.Orgs.Removing(id) }
}

// holdNote counts, by of, something that keeps the note of steps of an organization there,
// until over is called.
func (b *Background) holdNote(organization string, of func(*dueNote) *int) (over func()) {
	note := b.noteOf(b.stepNotes, organization)
	defer note.letGo()
	n := of(note)
	*n++
	note.counted++
	if n == &note.coming {
		note.came++
	}
	note.none = false
	return func() {
		note := b.noteOf(b.stepNotes, organization)
		defer note.letGo()
		*of(note)--
		// A look that read before this was stored is worth nothing either.
		note.counted++
		if of(note) == &note.coming {
			note.came++
		}
		b.takeStepsNote(organization, note)
	}
}

// onItsWay says that something of the steps is coming or being written: what was read of the
// data may be from before it, so the note is neither taken away nor moved later. Earlier is
// fine. of is held.
func (of *dueNote) onItsWay() bool { return of.coming > 0 || of.writing > 0 }

// stepsSeen is how often something of the steps of an organization has begun or ended to be
// coming, for whoever looks at its data next.
func (b *Background) stepsSeen(organization string) int {
	of := b.noteOf(b.stepNotes, organization)
	defer of.letGo()
	return of.counted
}

// noteNext has the note that a look read say when the next step is due, as next says, and takes
// it away for the zero time. seen is stepsSeen of before the look: where something was on its
// way since, or is, it is moved only earlier (onItsWay).
func (b *Background) noteNext(due service.DueNote, next time.Time, seen int) error {
	of := b.noteOf(b.stepNotes, due.Organization)
	stays := of.onItsWay() || of.counted != seen
	of.letGo()
	// One that is written after this has a number of its own, and keeps the earlier moment.
	if stays && (next.IsZero() || next.After(due.Due)) {
		return nil
	}
	return b.o.Main.StepsNext(due, next)
}

// stepsOver looks whether anything of the messages of an organization waits, and takes the
// note of its steps away where nothing does, so that nobody opens it for nothing. It opens
// none: the caller has it open. Where something was counted while it looked, the look is
// worth nothing. Where one came or was coming, that one looks after. Where a note alone was
// written it looks again, as nobody else does: the end of that write looks at nothing.
func (b *Background) stepsOver(organization string, s *store.Store) {
	for {
		of := b.noteOf(b.stepNotes, organization)
		counted, came := of.counted, of.came
		of.letGo()
		_, waits, err := s.NextRun()
		if err != nil {
			log.Printf("organization %s: %v", organization, err)
			return
		}
		of = b.noteOf(b.stepNotes, organization)
		same, another := of.counted == counted, of.came != came || of.coming > 0
		if same {
			// One that is coming may be stored after this look.
			of.none = !waits && !another
			b.takeStepsNote(organization, of)
		}
		of.letGo()
		if same || another {
			return
		}
	}
}

// takeStepsNote takes the note away where the last look found nothing that waits and nothing
// is coming. of is held, so a message that comes from then on makes another note, which stays.
// The taking is done beside the caller, who may wait for no other's write.
func (b *Background) takeStepsNote(organization string, of *dueNote) {
	if !of.none || of.onItsWay() {
		return
	}
	note, found, err := b.o.Main.StepsNote(organization)
	if err != nil {
		log.Printf("organization %s: %v", organization, err)
	}
	if found {
		b.o.Work.Go("", func() {
			if err := b.o.Main.StepsNext(note, time.Time{}); err != nil {
				log.Printf("organization %s: %v", organization, err)
			}
		})
	}
}

// runner is what does the steps of one message of an organization behind. Once ctx has ended
// it begins no other. note hears what fails in its data.
func (b *Background) runner(ctx context.Context, o *orgs.Org, mail Outbox, note func(error)) *steps.Runner {
	// Counted by the whole service: a note of a try that waits for another's write holds no
	// organization open.
	limits := NewLimits(b.o.Main, o.ID, o.Store, b.o.Work, b.o.Now)
	var notifier handler.Notifier
	var confirms handler.ConfirmationMailer
	if mail != nil {
		notifier, confirms = mail, handler.Signed(mail, b.MadeWith(o).Sign)
	}
	var mu sync.Mutex // steps of one message can be under way beside each other
	b.notesSteps(limits)
	r := handler.NewStepRunner(notifier, b.o.Webhook, handler.Doing{
		Waitlists: handler.WaitlistDoer{Store: o.Store, Mail: confirms, Site: b.o.Site, Foot: b.foot(o)},
		Twenty:    handler.TwentyDoer{Of: o.Store, Turns: b.o.Turns}}, o.Store, limits, o.Work, true)
	handler.SendsFreebies(r, confirms, o.Store, b.o.Site, true)
	r.Now, r.Until, r.Quiet, r.OneByOne = b.now, b.o.Until, true, true
	r.Halted = func() bool { return ctx.Err() != nil || limits.Halted() }
	r.Stale = func(lastDue time.Time, never bool) bool { return b.stale(o.ID, lastDue, never) }
	r.Trouble = func(err error) {
		mu.Lock()
		defer mu.Unlock()
		note(err)
	}
	return r
}

// slowTurns is how many organizations have their slow runs done at one moment.
const slowTurns = 4

// slowBeside does the slow runs of an organization that are due, beside whoever asks.
func (b *Background) slowBeside(ctx context.Context, id string, failed bool) {
	b.o.Work.Go("", func() {
		b.say("slow steps that are due", id, b.slowSteps(ctx, id, failed))
	})
}

// slowSteps does them one message at a time, each in a place of its own (slowPlaces), and does
// nothing where that is being done already. What it does not come to waits, and the note of the
// steps has it looked at again.
func (b *Background) slowSteps(ctx context.Context, id string, failed bool) error {
	b.mu.Lock()
	at := b.slow[id]
	b.slow[id] = true
	b.mu.Unlock()
	if at {
		return nil
	}
	defer func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		delete(b.slow, id)
	}()
	var broken error
	// They go on long, so of the places of the work behind they have one between them, with
	// whatever else stays (orgs.UseToStay): where it is another's, they wait in the line for their turn.
	open := func(ctx context.Context, id string, do func(*orgs.Org) error) error {
		return b.o.Orgs.UseToStay(ctx, id, func(o *orgs.Org) error {
			if !o.WaitToStay(ctx) {
				return nil
			}
			return do(o)
		})
	}
	in := func(do func(*orgs.Org) error) error { return b.inPlace(ctx, b.slowPlaces, open, id, do) }
	_, err := b.doSteps(ctx, in, func() Outbox { return nil }, new(handler.Count),
		func(err error) { broken = errors.Join(broken, err) }, failed, true)
	return errors.Join(err, broken)
}

// doSteps does what is due of an organization of the runs that are slow, or of those that are
// not, one message in each call of in, as each does: with the others' turns between them. others
// says that runs of the other sort are due too. Where failed is false, a step that failed before
// is left to its own time, which the note of the steps and the night see to.
func (b *Background) doSteps(ctx context.Context, in func(func(*orgs.Org) error) error, mail func() Outbox,
	count *handler.Count, note func(error), failed, slow bool) (others bool, err error) {
	due := func(s *store.Store, after int) (ids []string, last int, err error) {
		// A piece of which none is for now is followed by the next, or each would end at it.
		for last = after; len(ids) == 0; {
			runs, to, err := s.DueRuns(b.now(), last)
			if err != nil || len(runs) == 0 {
				return nil, last, err
			}
			last = to
			for _, one := range runs {
				// One whose claim ran out was cut off, and did not fail.
				if !failed && one.Tries > 0 && one.ClaimedUntil.IsZero() {
					continue
				}
				if steps.Slow(one.Kind) != slow {
					others = true
					continue
				}
				if !slices.Contains(ids, one.SubmissionID) {
					ids = append(ids, one.SubmissionID)
				}
			}
		}
		return ids, last, nil
	}
	err = each(in, due, func(o *orgs.Org, message string) error {
		r := b.runner(ctx, o, mail(), note)
		r.Takes = func(k store.StepKind) bool { return steps.Slow(k) == slow }
		if slow {
			r.Hurry() // it holds a place that others wait for
		}
		r.Run(message, counting(count))
		return nil
	})
	return others, err
}

// counting counts what came of each run for the line of a night.
func counting(count *handler.Count) steps.Noted {
	return func(out steps.Outcome, gaveUp bool) {
		switch {
		case out.Is == steps.Done && out.Unsure:
			count.Unsure.Add(1)
		case out.Is == steps.Done && !out.Nothing:
			count.Sent.Add(1)
		case out.Is == steps.Failed || out.Is == steps.Refused:
			count.Failed.Add(1)
			if gaveUp {
				count.GivenUp.Add(1)
			}
		}
	}
}

// stepsToDo opens each organization that has a note of a step whose time has come, and does
// what is due there, each beside the others. It returns at once. There can be thousands of
// notes: no more are begun than may be open for work like this, the longest due first.
func (b *Background) stepsToDo(ctx context.Context) {
	due, err := b.o.Main.StepsToDo()
	if err != nil {
		log.Printf("steps that are due: %v", err)
		return
	}
	if len(due) == 0 {
		return
	}
	b.mu.Lock()
	at := b.beginning
	b.beginning = true
	b.mu.Unlock()
	if at {
		return // the next look takes what this one does not come to
	}
	b.o.Work.Go("", func() {
		defer func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			b.beginning = false
		}()
		b.beginSteps(ctx, due)
	})
}

// beginSteps begins the steps of each note as there is a place for it.
func (b *Background) beginSteps(ctx context.Context, due []service.DueNote) {
	for _, note := range due {
		id := note.Organization
		select {
		case b.steppingPlaces <- struct{}{}:
		case <-b.o.Work.Stopping():
		}
		if ctx.Err() != nil {
			return
		}
		b.mu.Lock()
		at := b.stepping[id]
		b.stepping[id] = true
		b.mu.Unlock()
		if at {
			<-b.steppingPlaces
			continue
		}
		if b.suspendedNow(id) { // not opened: its note stays for when it is restored
			b.mu.Lock()
			delete(b.stepping, id)
			b.mu.Unlock()
			<-b.steppingPlaces
			continue
		}
		b.o.Work.Go("", func() {
			defer func() {
				<-b.steppingPlaces
				b.mu.Lock()
				defer b.mu.Unlock()
				delete(b.stepping, id)
			}()
			b.say("steps that are due", id, b.stepsOf(ctx, note))
		})
	}
}

// stepsOf does what is due of one organization, and notes when it is to be opened next.
func (b *Background) stepsOf(ctx context.Context, due service.DueNote) error {
	var broken error
	var next time.Time
	asked, seen := false, 0
	in := func(do func(*orgs.Org) error) error { return b.inTurn(ctx, due.Organization, do) }
	mail := func() Outbox {
		return b.noting(due.Organization, func(one handler.Waiting) { b.tellCounted(due.Organization, one) })
	}
	note := func(err error) { broken = errors.Join(broken, err) }
	slow, err := b.doSteps(ctx, in, mail, new(handler.Count), note, true, false)
	if slow {
		b.slowBeside(ctx, due.Organization, true)
	}
	// A sign-up that was let in and not yet welcomed is noted as a step is. Only those that
	// never failed: the others are the night's.
	if err == nil {
		err = b.welcome(in, mail, 0, new(handler.Count), note)
	}
	if err == nil {
		err = in(func(o *orgs.Org) error {
			seen = b.stepsSeen(due.Organization)
			at, waits, err := o.Store.NextRun()
			if err == nil && !waits {
				b.stepsOver(o.ID, o.Store)
			}
			// One that is due at once is for the next round, not for never.
			if waits && at.Before(b.now()) {
				at = b.now()
			}
			next, asked = at, err == nil
			return err
		})
	}
	// Where nothing waits the note is gone, or is kept for a message that is coming.
	if err != nil || !asked || ctx.Err() != nil || next.IsZero() {
		return errors.Join(err, broken)
	}
	return errors.Join(broken, b.noteNext(due, next, seen))
}

// noting is Mail for a look, which hears itself of what found no place to be counted.
func (b *Background) noting(id string, noted func(handler.Waiting)) Outbox {
	mail := b.Mail(id, b.o.Emails(id))
	if p, is := mail.(planned); is {
		p.noted = noted
		return p
	}
	return mail
}

// tellWaiting tells each email that found no place to be counted, once there is one and with
// nothing open meanwhile: the email alone, whatever else its message is owed by was tried or
// is somebody else's to try. The oldest goes first, so that it is the one to have what is left
// of the month. One that fails keeps no other, and a stop ends it. The caller has them in hand
// (hand), and here each is given up.
func (b *Background) tellWaiting(ctx context.Context, id string, waiting []handler.Waiting, count *handler.Count) error {
	var failed error // the first
	note := func(err error) {
		if failed == nil {
			failed = err
		}
	}
	slices.SortStableFunc(waiting, func(x, y handler.Waiting) int { return x.Came.Compare(y.Came) })
	defer func() { b.done(id, len(waiting)) }() // what a stop left
	for len(waiting) > 0 && b.counting.Take(b.o.Work.Stopping()) {
		b.counting.Give()
		one := waiting[0]
		waiting = waiting[1:]
		again := false
		note(b.inTurn(ctx, id, func(o *orgs.Org) error {
			// One that finds no place again is still the oldest, and the next.
			mail := b.noting(id, func(next handler.Waiting) {
				waiting, again = append([]handler.Waiting{next}, waiting...), true
			})
			if one.Entry {
				note(b.confirm(o, mail, one.ID, one.Tried, count))
			} else {
				r := b.runner(ctx, o, mail, note)
				r.Takes = func(k store.StepKind) bool { return k == store.StepEmail }
				r.Run(one.ID, counting(count))
			}
			return nil
		}))
		if !again {
			b.done(id, 1)
		}
	}
	return failed
}

// inTurn waits for a turn and then does do with the organization. It does nothing once ctx
// has ended, and nothing while the plan can't be read: what is owed stays. Whoever waits
// for a turn has nothing open: there are as many places for the work behind as there are
// turns (orgs.Limits.Behind).
func (b *Background) inTurn(ctx context.Context, id string, do func(*orgs.Org) error) error {
	return b.inPlace(ctx, b.notices, b.o.Orgs.UseBehind, id, do)
}

// inPlace is inTurn with these places, which has the organization opened by open.
func (b *Background) inPlace(ctx context.Context, places *broadcaster.Turns,
	open func(context.Context, string, func(*orgs.Org) error) error, id string, do func(*orgs.Org) error) error {
	if !places.Take(b.o.Work.Stopping()) {
		return nil
	}
	defer places.Give()
	return open(ctx, id, func(o *orgs.Org) error {
		if ctx.Err() != nil {
			return nil
		}
		if _, err := b.o.Main.InForce(id); err != nil {
			return err
		}
		return do(o)
	})
}

// readInTurn reads of the main database in a turn, and gives the turn back: what is done with
// it, such as an email, is done after. Each reading that goes on has a connection of its own,
// with memory of its own, and hundreds may have waited for theirs (design E12). Nothing is read
// once the work is told to stop.
func readInTurn[T any](b *Background, read func() (T, error)) (what T, err error) {
	if !b.notices.Take(b.o.Work.Stopping()) {
		return what, nil
	}
	defer b.notices.Give()
	return read()
}

// each does something with every id that page lists of an organization, one in each call of
// in, which opens it and may wait first. The list is read a piece at a time, in such a call
// too. It ends when in does not call, as at a stop.
func each(in func(func(*orgs.Org) error) error, page func(*store.Store, int) ([]string, int, error),
	do func(*orgs.Org, string) error) error {
	var ids []string
	after := 0
	for {
		more := false
		err := in(func(o *orgs.Org) (err error) {
			list := func() error {
				ids, after, err = page(o.Store, after)
				return err
			}
			if len(ids) == 0 {
				if err := list(); err != nil || len(ids) == 0 {
					return err
				}
			}
			next := ids[0]
			ids = ids[1:]
			if err := do(o, next); err != nil {
				return err
			}
			// Asked now, while it is open, whether there is another.
			if len(ids) == 0 {
				if err := list(); err != nil {
					return err
				}
			}
			more = len(ids) > 0
			return nil
		})
		if err != nil || !more {
			return err
		}
	}
}

// confirm claims the confirmation that a sign-up is owed, sends it and notes what became of
// it.
func (b *Background) confirm(o *orgs.Org, mail Outbox, id string, tried int, count *handler.Count) error {
	owed := handler.Confirmations{Store: o.Store, Mail: handler.Signed(mail, b.MadeWith(o).Sign), Work: o.Work, Site: b.o.Site, Foot: b.foot(o), Until: b.o.Until,
		Halted: func() bool { return b.o.Orgs.Removing(o.ID) || b.suspendedNow(o.ID) },
		Stale:  func(came time.Time) bool { return b.stale(o.ID, came.Add(steps.LastAfter()), true) },
		Failed: NewLimits(b.o.Main, o.ID, o.Store, o.Work, b.o.Now).SendFailed}
	return owed.Send(id, b.now, tried, count)
}

// LookAtChanges lets in what waits in the organizations that may do more, or less, since
// they were last looked at, and has each told beside it: no mail server holds up what is let
// in.
func (b *Background) LookAtChanges(ctx context.Context) {
	done, ok := b.o.Work.Round("")
	if !ok {
		return
	}
	defer done()
	ctx = untilStop{ctx, b.o.Work}
	b.tellDeeds()
	b.tellDeletions()
	b.tellMany(ctx, 0)
	looks, err := b.o.Main.ToLookAt()
	if err != nil {
		log.Printf("changes: %v", err)
		return
	}
	// Those with somebody to let in are done once their notes are written, many at once.
	var waiting []string
	of := map[string]service.Look{}
	for _, look := range looks {
		if ctx.Err() != nil {
			return
		}
		asked := false
		err := b.o.Orgs.UseBehind(ctx, look.Organization, func(o *orgs.Org) error {
			return safe.Error(func() error {
				if asked = b.toLetIn(o); asked {
					return nil
				}
				return b.letInAt(ctx, o, nil)
			})
		})
		if asked && err == nil {
			waiting, of[look.Organization] = append(waiting, look.Organization), look
			continue
		}
		b.looked(ctx, look, err)
	}
	b.noted(ctx, waiting, func(o *orgs.Org, a *ahead) error {
		return safe.Error(func() error { return b.letInAt(ctx, o, a) })
	}, func(id string, err error) { b.looked(ctx, of[id], err) })
}

// letInAt lets in what has room in an organization that is open.
func (b *Background) letInAt(ctx context.Context, o *orgs.Org, a *ahead) error {
	limits := NewLimits(b.o.Main, o.ID, o.Store, o.Work, b.o.Now)
	_, err := b.letIn(ctx, limits, limits.copyTally, a)
	return err
}

// lookAtChange lets in what waits in one organization that may do more, or less.
func (b *Background) lookAtChange(ctx context.Context, look service.Look) {
	err := b.o.Orgs.UseBehind(ctx, look.Organization, func(o *orgs.Org) error {
		return safe.Error(func() error { return b.letInAt(ctx, o, nil) })
	})
	b.looked(ctx, look, err)
}

// looked says how letting in went for one that was looked at, and has it told.
func (b *Background) looked(ctx context.Context, look service.Look, err error) {
	var f failures
	f.add("", err)
	b.say("changes", look.Organization, f.err())
	if err == nil {
		b.tellLook(ctx, look)
	}
}

// letInNow is LookAtChanges for one organization, beside whoever asks: what a look at Stripe
// gave room for is let in at once, and not at the next turn.
func (b *Background) letInNow(organization string) {
	looks, err := b.o.Main.ToLookAt()
	if err != nil {
		log.Printf("changes: %v", err)
		return
	}
	i := slices.IndexFunc(looks, func(l service.Look) bool { return l.Organization == organization })
	if i < 0 {
		return
	}
	// A few at a time, however many there are: opening a database can have to wait.
	b.mu.Lock()
	defer b.mu.Unlock()
	if slices.ContainsFunc(b.till.letting, func(l service.Look) bool { return l.Organization == organization }) {
		return
	}
	b.till.letting = append(b.till.letting, looks[i])
	if b.till.lettingIn < lettingAtOnce {
		b.till.lettingIn++
		b.o.Work.Go("", b.letThemIn)
	}
}

// lettingAtOnce is how many organizations are let in at once after a look at Stripe.
const lettingAtOnce = 4

func (b *Background) letThemIn() {
	for {
		b.mu.Lock()
		if len(b.till.letting) == 0 {
			b.till.lettingIn--
			b.mu.Unlock()
			return
		}
		look := b.till.letting[0]
		b.till.letting = b.till.letting[1:]
		b.mu.Unlock()
		// Not between two of a program that ends: what is left is for the next turn after it.
		done, ok := b.o.Work.Round("")
		if !ok {
			continue
		}
		b.lookAtChange(untilStop{context.Background(), b.o.Work}, look)
		done()
	}
}

// tellLook tells, beside all else, what a change let in, unless a look is at it already. The
// note of the change stays until nothing is left that was not tried, so that a program that
// ends goes on with it.
func (b *Background) tellLook(ctx context.Context, look service.Look) {
	id := look.Organization
	b.mu.Lock()
	at := b.looking[id]
	b.looking[id] = true
	b.mu.Unlock()
	if at {
		return
	}
	b.o.Work.Go("", func() {
		defer func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			delete(b.looking, id)
		}()
		err := b.tell(ctx, id, 0, new(handler.Count))
		claimed := false
		if err == nil && ctx.Err() == nil {
			err = b.inTurn(ctx, id, func(o *orgs.Org) (err error) {
				claimed, err = o.Store.Claimed(b.now())
				return err
			})
		}
		b.say("notices", id, err)
		if err != nil || claimed || ctx.Err() != nil {
			return
		}
		if err := b.o.Main.LookedAt(look); err != nil {
			log.Printf("changes: organization %s: %v", id, err)
		}
	})
}

// say logs what fails for an organization, or with "" for the service, when it is not what
// was said last.
func (b *Background) say(what, organization string, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	key := what + " " + organization
	if err == nil {
		delete(b.failed, key)
		return
	}
	// Where it broke is below the first line, and differs each time.
	said := err.Error()
	if first, _, _ := strings.Cut(said, "\n"); b.failed[key] != first {
		b.failed[key] = first
		if organization != "" {
			what += ": organization " + organization
		}
		log.Printf("%s: %s", what, said)
	}
}

// mostSending is how many organizations are open for their emails at one moment: half of
// those that may be open, so that there is room for whoever visits.
func (b *Background) mostSending() int { return max(2, b.o.Orgs.Limit()/2) }

// SendMail opens the organizations that have an email to a waitlist to send by now. What
// StartSender began in each sends it.
func (b *Background) SendMail(ctx context.Context) {
	done, ok := b.o.Work.Round("")
	if !ok {
		return
	}
	defer done()
	ctx = untilStop{ctx, b.o.Work}
	b.stepsToDo(ctx)
	b.sendDue(ctx, func(string) bool { return true })
}

// sendTurnedAway is SendMail for the lists that were left for a later look, and no other: one
// whose sender had its chance and did nothing with it waits for SendMail.
func (b *Background) sendTurnedAway(ctx context.Context) {
	done, ok := b.o.Work.Round("")
	if !ok {
		return
	}
	defer done()
	b.mu.Lock()
	of := maps.Clone(b.turnedAway)
	b.mu.Unlock()
	if len(of) > 0 {
		b.sendDue(untilStop{ctx, b.o.Work}, func(id string) bool { return of[id] })
	}
}

// lookAtTurnedAway is sendTurnedAway until nobody has asked since it began: what is asked
// for while a look goes on is one look after it, however often that is.
func (b *Background) lookAtTurnedAway(ctx context.Context) {
	over := false
	defer func() {
		if !over { // it broke: the next to ask begins anew
			b.mu.Lock()
			b.lookGoes = false
			b.mu.Unlock()
		}
	}()
	for !over {
		b.sendTurnedAway(ctx)
		b.mu.Lock()
		over = !b.lookAsked
		b.lookAsked, b.lookGoes = false, !over
		b.mu.Unlock()
	}
}

// later keeps that the list of an organization was left for a later look.
func (b *Background) later(organization string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.turnedAway[organization] = true
	delete(b.sending, organization)
}

// noLongerDue takes out of the line for a place those that were turned away and have no
// email to send by now.
func (b *Background) noLongerDue(due []service.DueMail) {
	is := map[string]bool{}
	for _, note := range due {
		is[note.Organization] = true
	}
	b.mu.Lock()
	var gone []string
	for id := range b.turnedAway {
		if !is[id] {
			gone = append(gone, id)
			delete(b.turnedAway, id)
		}
	}
	b.mu.Unlock()
	for _, id := range gone {
		b.o.Orgs.LeaveLine(id)
	}
}

func (b *Background) sendDue(ctx context.Context, of func(string) bool) {
	due, err := b.o.Main.MailToSend()
	if err != nil {
		log.Printf("emails that are due: %v", err)
		return
	}
	b.noLongerDue(due)
	for _, note := range due {
		id := note.Organization
		if ctx.Err() != nil {
			return
		}
		if !of(id) {
			continue
		}
		// One that may not send now is not opened: it would keep others from their place.
		room, err := roomOf(b.o.Main, id, plan.Emails)
		b.say("may an email go out", id, err)
		if err != nil || room.Full() || b.suspendedNow(id) {
			b.o.Orgs.LeaveLine(id) // it will not ask for the place
			continue
		}
		// A place that came free while the list was being tried was not said to it: then it
		// is tried once more.
		for again := true; again; {
			freed := b.freedSoFar.Load()
			b.mu.Lock()
			has, full := b.sending[id], len(b.sending) >= b.mostSending()
			if !has && !full {
				b.sending[id] = true
				delete(b.turnedAway, id)
			}
			b.mu.Unlock()
			if full {
				return // the next is opened when one of these has sent all it has
			}
			if has {
				break
			}
			b.try(ctx, id)
			b.mu.Lock()
			again = b.turnedAway[id] && b.freedSoFar.Load() != freed
			b.mu.Unlock()
		}
	}
}

// try has the sender of an organization look. It waits for no place: the round has
// everybody's due steps to come back to, and a list that finds none has its turn kept for a
// later look.
func (b *Background) try(ctx context.Context, id string) {
	err := b.o.Orgs.TryToStay(ctx, id, func(o *orgs.Org) error {
		b.haveLook(o)
		return nil
	})
	if errors.Is(err, orgs.ErrNoPlace) {
		b.later(id)
		return
	}
	b.say("emails that are due", id, err)
	if err != nil {
		b.mu.Lock()
		delete(b.sending, id)
		b.mu.Unlock()
	}
}

// lookWithin is how long an organization is held open for the look of its sender, which
// takes no time: one that can't look is closed again, and opened another time.
const lookWithin = 10 * time.Second

// haveLook has the sender of an organization look, and returns when it has: from then on
// what it sends keeps the organization open. Before that nothing does, and one in a place of
// the work behind is closed as soon as it is let go.
func (b *Background) haveLook(o *orgs.Org) {
	looked := make(chan struct{})
	b.mu.Lock()
	w := b.senders[o.ID]
	if w != nil {
		b.awaited[o.ID] = looked
	}
	b.mu.Unlock()
	if w == nil {
		return
	}
	w.Notify()
	select {
	case <-looked:
	case <-o.Work.Stopping():
	case <-time.After(lookWithin):
	}
}

// wake has the sender of an organization look now, where it is open.
func (b *Background) wake(organization string) {
	b.mu.Lock()
	w := b.senders[organization]
	b.mu.Unlock()
	if w != nil {
		w.Notify()
	}
}

// StartSender starts w as the one sender of the emails to waitlists of an organization that
// was just opened: it takes turns with those of the others, and what the main database noted
// of it goes once it has nothing left to send.
func (b *Background) StartSender(o *orgs.Org, w *broadcaster.Worker) {
	id := o.ID
	w.Turns, w.Store, w.Now = b.turns, noting{w.Store, b, o}, b.now
	w.Mailer = handler.Signed(w.Mailer, b.MadeWith(o).Sign)
	w.Failed = NewLimits(b.o.Main, id, o.Store, o.Work, b.o.Now).SendFailed
	o.WhenUsual(w.Notify)
	// Of the one email that May let through: one goroutine sends, one after another.
	var went func(handed bool)
	w.May = func() (bool, error) {
		emails, err := b.mayMail(id)
		var one func(bool)
		if err == nil && b.suspendedNow(id) {
			err = errSuspended
		}
		if err == nil {
			one, err = b.oneEmail(id, emails)
		}
		if err != nil {
			// Its place is another's while it may not send. What it noted stays.
			b.release(id)
		}
		// The log has it already where the plan can't be read.
		went = one
		return err == nil, nil
	}
	w.Sent = func(handed bool) { went(handed) }
	b.mu.Lock()
	b.senders[id] = w
	b.mu.Unlock()
	// A newly started one asks once, whatever was known before.
	of := b.noteOf(b.notes, id)
	of.none = false
	of.letGo()
	o.Work.AtStop("", func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.senders[id] == w {
			delete(b.senders, id)
			delete(b.sending, id)
		}
	})
	w.Start()
}

// From gives the name of an organization as it is now, which stands in each email to its waitlists.
func (b *Background) From(id string) func() (string, error) {
	return func() (string, error) {
		of, err := b.o.Main.Organization(id)
		return of.Name, err
	}
}

// foot is the foot of an email to a waitlist of o.
func (b *Background) foot(o *orgs.Org) func(*letter.Letter) error {
	return letter.Foot(b.From(o.ID), o.Store.Postal)
}

// MadeWith is whether the visitors of o see our name: by its switch, and by its plan, which
// says who may switch it off.
func (b *Background) MadeWith(o *orgs.Org) handler.MadeWith {
	return handler.MadeWith{Kept: o.Store,
		InForce: func() (plan.InForce, error) { return b.o.Main.InForce(o.ID) },
		Of: func() (string, error) {
			of, err := b.o.Main.Organization(o.ID)
			return of.Name, err
		}}
}

// noting is the store of a sender, which tells the main database when there is nothing
// left to send.
type noting struct {
	broadcaster.Store
	b   *Background
	org *orgs.Org
}

func (n noting) NextPendingDeliveries(limit int) ([]store.Delivery, error) {
	// The note is read before the organization's own rows: one that is made from here
	// on is another, and stays. One that was read while an email is being queued may be
	// that email's, and stays too.
	id := n.org.ID
	n.b.mu.Lock()
	looked := n.b.awaited[id]
	delete(n.b.awaited, id)
	n.b.mu.Unlock()
	if looked != nil {
		defer close(looked)
	}
	// A list takes long to send, and a place of the work behind is for what is soon done:
	// where it may not stay there is nothing to send, and the note stays for SendMail. Whoever
	// waits for a place among those sending is not told: SendMail would come right back.
	if !n.org.Stays() {
		n.b.later(id)
		return nil, nil
	}
	// In the one place of the work behind, a list has a piece and then lets whoever else
	// wants the place have it. The note stays, and SendMail comes to it again.
	one, aside := n.org.Piece()
	if aside {
		n.b.later(id)
		return nil, nil
	}
	if one {
		limit = 1
	}
	note, noted := n.b.readNote(id)
	all, err := n.Store.NextPendingDeliveries(limit)
	switch {
	case err != nil:
	case len(all) > 0 && all[0].Waits(n.b.now()):
		// All that is left waits for its next try: nothing is to be done with the organization
		// before the first of them is due, which the note says from here on.
		if noted && !note.Due.Equal(all[0].WaitsUntil) {
			if err := n.b.o.Main.MailNext(note, all[0].WaitsUntil); err != nil {
				// The note stays due, and SendMail comes to it again. Whoever waits for a place
				// is not told: SendMail would come right back, without end.
				log.Printf("organization %s: %v", id, err)
				n.b.later(id)
				n.org.Leave()
				return nil, nil
			}
		}
		n.b.release(id)
		n.org.Leave()
		return nil, nil
	case len(all) > 0:
		n.b.mu.Lock()
		// One whose organization is being closed sends nothing more, and is not
		// counted.
		if !n.org.Work.Stopped() {
			n.b.sending[id] = true
		}
		n.b.mu.Unlock()
	default:
		n.b.nothingLeft(id, note, noted)
		n.org.Leave()
	}
	return all, err
}

// readNote is the note of an organization, where there is one that may be taken. The main
// database is not asked where it is known to have none.
func (b *Background) readNote(organization string) (note service.DueMail, mayTake bool) {
	of := b.noteOf(b.notes, organization)
	defer of.letGo()
	if of.none {
		return note, false
	}
	note, found, err := b.o.Main.MailNote(organization)
	if err != nil {
		log.Printf("organization %s: %v", organization, err)
		return note, false
	}
	of.none = !found && of.coming == 0
	return note, found && of.coming == 0
}

// nothingLeft takes the note of an organization that has sent all it had, where there is
// one to take, and makes room for the next.
func (b *Background) nothingLeft(organization string, note service.DueMail, noted bool) {
	if noted {
		if err := b.o.Main.MailSent(note); err != nil {
			log.Printf("organization %s: %v", organization, err)
			return
		}
	}
	b.release(organization)
}

// release gives the place of an organization that has no email to send now to the next.
func (b *Background) release(organization string) {
	b.mu.Lock()
	had := b.sending[organization]
	delete(b.sending, organization)
	delete(b.turnedAway, organization)
	b.mu.Unlock()
	b.o.Orgs.LeaveLine(organization)
	if had {
		select {
		case b.freed <- struct{}{}:
		default:
		}
	}
}

// Queue has queue put an email to a waitlist into an organization's database, once the main
// database has noted that this organization has one to send, and wakes its sender where it is
// open. Without the note nothing is put there. The error is why it is not queued.
func (b *Background) Queue(organization string, queue func() error) error {
	return b.write(organization, true, queue)
}

// Ending has remove take somebody off a waitlist of s, by the owner or by their own leaving.
// Where an email is on its way, that may end it, so the main database notes first that there is
// something to look at: the sender then finds that nothing is left, also after a restart. A note
// that can't be written holds up nobody who goes.
func (b *Background) Ending(organization string, s any, remove func() error) error {
	if one, can := s.(interface{ ListSendingBroadcasts() ([]string, error) }); can {
		// One that can't be asked counts as sending.
		if sending, err := one.ListSendingBroadcasts(); err == nil && len(sending) == 0 {
			return remove()
		}
	}
	return b.write(organization, false, remove)
}

// write has write change what an organization has to send, with the main database told first and
// the sender woken after. needed says that nothing is written without the note.
func (b *Background) write(organization string, needed bool, write func() error) error {
	count := func(under int) {
		of := b.noteOf(b.notes, organization)
		defer of.letGo()
		of.coming += under
		of.none = false
	}
	// Under way until it is written, so that no sender takes the note meanwhile.
	err := func() error {
		count(1)
		defer count(-1)
		if err := b.o.Main.MailDue(organization, b.now()); err != nil {
			if needed {
				return err
			}
			log.Printf("organization %s: %v", organization, err)
		}
		return write()
	}()
	if err != nil {
		return err
	}
	b.wake(organization)
	return nil
}

// Leaving is what the address to leave by uses of an organization: leaving goes through Ending.
func (b *Background) Leaving(organization string, s handler.LeaveStore) handler.LeaveStore {
	return left{s, b, organization}
}

type left struct {
	handler.LeaveStore
	b            *Background
	organization string
}

func (l left) Leave(waitlistID, key string, now time.Time) error {
	return l.b.Ending(l.organization, l.LeaveStore, func() error { return l.LeaveStore.Leave(waitlistID, key, now) })
}

// Waitlists is the waitlists of an organization as its pages use them: an email that is
// written to one goes through Queue, and none is written where no postal address is kept.
func (b *Background) Waitlists(organization string, s handler.WaitlistStore) handler.WaitlistStore {
	return queued{s, b, organization}
}

type queued struct {
	handler.WaitlistStore
	b            *Background
	organization string
}

func (q queued) DeleteEntry(waitlistID, id string) error {
	return q.b.Ending(q.organization, q.WaitlistStore, func() error { return q.WaitlistStore.DeleteEntry(waitlistID, id) })
}

func (q queued) BroadcastToWaitlist(one store.Broadcast, shown *int) (n int, err error) {
	one.NeedsPostal = true
	err = q.b.Queue(q.organization, func() error {
		var err error
		n, err = q.WaitlistStore.BroadcastToWaitlist(one, shown)
		return err
	})
	return n, err
}

// Left takes the addresses of those who just left off the forms of these organizations,
// behind the request that had them leave. However many leave at once, one organization is
// opened for it at a time. What fails or a stop cuts off is done at night.
func (b *Background) Left(organizations []string) {
	b.o.Work.Go("who left", func() {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		takeBack := b.o.Work.AtStop("who left", cancel)
		defer takeBack()
		select {
		case b.leaving <- struct{}{}:
			defer func() { <-b.leaving }()
		case <-ctx.Done():
			return
		}
		for _, id := range organizations {
			if ctx.Err() != nil || b.o.Work.Stopped() {
				return
			}
			if err := b.o.Orgs.UseBehind(ctx, id, func(o *orgs.Org) error {
				return SettleLeavers(b.o.Main, o.ID, o.Store)
			}); err != nil {
				log.Printf("who left organization %s: %s", id, withoutPaths(err))
			}
		}
	})
}
