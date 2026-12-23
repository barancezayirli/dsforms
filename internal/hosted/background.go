package hosted

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/barancezayirli/formward/internal/broadcaster"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/safe"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
)

// Emails sends what an organization tells about its messages and sign-ups.
type Emails interface {
	handler.Notifier
	handler.ConfirmationMailer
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

	// Nightly is what the round does of each organization beside its own.
	Nightly []Nightly
	// AtOnce is how many emails to waitlists are under way at one moment, of all
	// organizations together. 0 is the usual number.
	AtOnce int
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
	usualAtOnce  = 10
)

// Background is what the service does when nobody asks: the round of every night, what
// waited and has room now, and the emails to waitlists of organizations nobody opens.
type Background struct {
	o     BackgroundOptions
	now   func() time.Time
	turns *broadcaster.Turns
	// freed is told when an organization has nothing left to send, so that the next
	// one that has can be opened.
	freed chan struct{}

	mu      sync.Mutex
	senders map[string]*broadcaster.Worker // of the organizations that are open
	sending map[string]bool                // that have emails to send now
	failed  map[string]string              // what the log said last of each that fails

	// notes is held while the note of an email is read, and while a call of Queue is
	// counted, so that no note is taken whose email is still on its way into the queue.
	notes    sync.Mutex
	queueing map[string]int // calls of Queue that are under way
}

// NewBackground begins nothing yet.
func NewBackground(o BackgroundOptions) *Background {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.AtOnce <= 0 {
		o.AtOnce = usualAtOnce
	}
	return &Background{o: o, now: func() time.Time { return o.Now().UTC() }, turns: broadcaster.NewTurns(o.AtOnce),
		freed: make(chan struct{}, 1), senders: map[string]*broadcaster.Worker{}, sending: map[string]bool{}, failed: map[string]string{},
		queueing: map[string]int{}}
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
	// Counted under no name: a stop waits for the piece that is under way, and what
	// goes out is counted by itself.
	work.At("", nextRound, func() { b.Round(ctx) })
	switch last, err := b.o.Main.LastRound(); {
	case err != nil:
		log.Printf("night: %v", err)
	case b.now().Sub(last) > roundAfter:
		work.Go("", func() { b.Round(ctx) })
	}
	work.Whenever("", often, nil, func() { b.LookAtChanges(ctx) })
	work.Whenever("", often, b.freed, func() { b.SendMail(ctx) })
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
// done, or as soon as ctx or the service ends.
func (b *Background) Round(ctx context.Context) {
	done, ok := b.o.Work.Round("")
	if !ok {
		return
	}
	defer done()
	ctx = untilStop{ctx, b.o.Work}
	began := b.now()
	var sum night
	err := b.o.Orgs.Each(ctx, func(o *orgs.Org) error {
		sum.organizations++
		// Said here, as it happens, and once.
		if err := safe.Error(func() error { return b.night(ctx, o, &sum) }); err != nil && ctx.Err() == nil {
			sum.failed++
			log.Printf("night: organization %s: %v", o.ID, err)
		}
		return nil
	})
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
	if ctx.Err() != nil {
		return // the next start goes on with it
	}
	if err := b.o.Main.RoundDone(began); err != nil {
		log.Printf("night: %v", err)
	}
	// Not "3 notices": a stop says so of what it leaves unfinished.
	log.Printf("night: organizations %d, failed %d, let in %d, deleted %d, sent %d, to be tried again %d, given up %d, unsure %d",
		sum.organizations, sum.failed, sum.letIn, sum.deleted, sum.notices.Sent.Load(),
		sum.notices.Failed.Load()-sum.notices.GivenUp.Load(), sum.notices.GivenUp.Load(), sum.notices.Unsure.Load())
}

// night is the round of one organization. The order matters: what has room is let in before
// anything is deleted.
func (b *Background) night(ctx context.Context, o *orgs.Org, sum *night) error {
	limits := NewLimits(b.o.Main, o.ID, o.Store, o.Work, b.o.Now)
	now := b.now()
	// This month and the last.
	for _, month := range []string{plan.Month(now.AddDate(0, 0, -now.Day())), plan.Month(now)} {
		if err := limits.copyTally(month); err != nil {
			return fmt.Errorf("copy the count of %s: %w", month, err)
		}
	}
	if err := b.takeBack(o); err != nil {
		return fmt.Errorf("addresses: %w", err)
	}
	// Where this can't be read nothing is let in and nothing is deleted.
	may, err := b.o.Main.InForce(o.ID)
	if err != nil {
		return err
	}
	n, err := b.letIn(ctx, limits, may)
	sum.letIn += n
	if err != nil {
		return fmt.Errorf("let in what waits: %w", err)
	}
	if err := b.tell(ctx, o, may, store.SendTries-1, &sum.notices); err != nil {
		return fmt.Errorf("notices: %w", err)
	}
	for _, drop := range []func() (int, error){
		func() (int, error) { return o.Store.DropWaiting(now) },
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
	for _, task := range b.o.Nightly {
		if ctx.Err() != nil {
			return nil
		}
		if err := safe.Error(func() error { return task.Do(ctx, o) }); err != nil {
			return fmt.Errorf("%s: %w", task.Name, err)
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
		if one.Of == service.AWaitlist {
			_, err = o.Store.GetWaitlist(one.ID)
		} else {
			_, err = o.Store.GetForm(one.ID)
		}
		if errors.Is(err, store.ErrNotFound) {
			err = b.o.Main.AddressGone(o.ID, one.ID)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// letIn lets in what has room, a piece at a time, copies the months it counted in, and says
// how many went in.
func (b *Background) letIn(ctx context.Context, limits *Limits, may plan.InForce) (n int, err error) {
	months := map[string]bool{}
	for ctx.Err() == nil {
		got, err := limits.store.ReleaseWaiting(limits.allows(may))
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
		if err := limits.copyTally(month); err != nil {
			return n, fmt.Errorf("copy the count of %s: %w", month, err)
		}
	}
	return n, nil
}

// tell sends what the messages and sign-ups of an organization are still owed, one after
// another, of those that failed no more than tried times. A plan without emails sends none,
// and what it leaves out is not sent later.
func (b *Background) tell(ctx context.Context, o *orgs.Org, may plan.InForce, tried int, count *handler.Count) error {
	var notices handler.Notifier
	var confirmations handler.ConfirmationMailer
	if mail := b.o.Emails(o.ID); mail != nil {
		if may.Notices {
			notices = mail
		}
		if may.WaitlistMail {
			confirmations = mail
		}
	}
	if err := each(ctx, o.Store.OwedMessages, func(id string) error {
		sub, mine, err := o.Store.ClaimMessage(id, b.now(), tried)
		if err != nil || !mine {
			return err
		}
		form, err := o.Store.GetForm(sub.FormID)
		if err != nil {
			return err
		}
		if err := handler.LeaveOut(notices, b.o.Webhook, form, sub, o.Store); err != nil {
			return err
		}
		for _, out := range handler.Owed(o.Work, "", notices, b.o.Webhook, form, sub, o.Store, count) {
			done := o.Work.Begin(out.Kind)
			out.Send()
			done()
		}
		return nil
	}); err != nil {
		return err
	}
	return each(ctx, o.Store.OwedEntries, func(id string) error {
		entry, mine, err := o.Store.ClaimEntry(id, b.now(), tried)
		if err != nil || !mine {
			return err
		}
		return b.confirm(o, confirmations, entry, count)
	})
}

// each does something with every id that page lists, a piece of them at a time, until ctx
// ends.
func each(ctx context.Context, page func(after int) ([]string, int, error), do func(id string) error) error {
	for after := 0; ; {
		ids, last, err := page(after)
		if err != nil || len(ids) == 0 {
			return err
		}
		after = last
		for _, id := range ids {
			if ctx.Err() != nil {
				return nil
			}
			if err := do(id); err != nil {
				return err
			}
		}
	}
}

// confirm sends the confirmation that a sign-up is owed, and notes what became of it.
func (b *Background) confirm(o *orgs.Org, mail handler.ConfirmationMailer, entry store.WaitlistEntry, count *handler.Count) error {
	list, err := o.Store.GetWaitlist(entry.WaitlistID)
	if err != nil {
		return err
	}
	if mail == nil || list.ConfirmSubject == "" {
		return o.Store.EntrySent(entry.ID)
	}
	done := o.Work.Begin("email")
	defer done()
	err = safe.Error(func() error {
		return handler.Confirm(mail, list, entry.Email, sender.NameTyped(entry.Data), entry.Position)
	})
	switch {
	case errors.Is(err, context.Canceled): // by a stop: it is neither sent nor failed
		o.Work.GiveUp("email")
		return nil
	case count.Note(err):
		return o.Store.EntrySent(entry.ID)
	}
	givenUp, err := o.Store.EntryFailed(entry.ID)
	count.GaveUp(givenUp)
	return err
}

// LookAtChanges lets in what waits in the organizations that may do more, or less, since
// they were last looked at.
func (b *Background) LookAtChanges(ctx context.Context) {
	done, ok := b.o.Work.Round("")
	if !ok {
		return
	}
	defer done()
	ctx = untilStop{ctx, b.o.Work}
	looks, err := b.o.Main.ToLookAt()
	if err != nil {
		log.Printf("changes: %v", err)
		return
	}
	// Everybody is let in first, so that no mail server holds that up.
	var in []service.Look
	for _, look := range looks {
		if b.open(ctx, "changes", look.Organization, func(o *orgs.Org, may plan.InForce) error {
			_, err := b.letIn(ctx, NewLimits(b.o.Main, o.ID, o.Store, o.Work, b.o.Now), may)
			return err
		}) {
			in = append(in, look)
		}
	}
	for _, look := range in {
		var count handler.Count
		if !b.open(ctx, "changes", look.Organization, func(o *orgs.Org, may plan.InForce) error {
			return b.tell(ctx, o, may, 0, &count)
		}) || ctx.Err() != nil {
			continue
		}
		// The note stays until here, so that a program that ends goes on with it.
		if err := b.o.Main.LookedAt(look); err != nil {
			log.Printf("changes: organization %s: %v", look.Organization, err)
		}
	}
}

// open does something with one organization and what is in force for it, unless ctx has
// ended, and says whether that went well. What fails is tried again at the next look, and
// the log says it once.
func (b *Background) open(ctx context.Context, what, organization string, do func(*orgs.Org, plan.InForce) error) bool {
	if ctx.Err() != nil {
		return false
	}
	err := b.o.Orgs.Use(ctx, organization, func(o *orgs.Org) error {
		return safe.Error(func() error {
			may, err := b.o.Main.InForce(organization)
			if err != nil {
				return err
			}
			return do(o, may)
		})
	})
	b.say(what, organization, err)
	return err == nil
}

// say logs what fails for an organization when it is not what was said last.
func (b *Background) say(what, organization string, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	key := what + " " + organization
	if err == nil {
		delete(b.failed, key)
		return
	}
	if said := err.Error(); b.failed[key] != said {
		b.failed[key] = said
		log.Printf("%s: organization %s: %s", what, organization, said)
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
	due, err := b.o.Main.MailToSend()
	if err != nil {
		log.Printf("emails that are due: %v", err)
		return
	}
	for _, note := range due {
		id := note.Organization
		if ctx.Err() != nil {
			return
		}
		b.mu.Lock()
		has, full := b.sending[id], len(b.sending) >= b.mostSending()
		if !has && !full {
			b.sending[id] = true
		}
		b.mu.Unlock()
		if full {
			return // the next is opened when one of these has sent all it has
		}
		if has {
			continue
		}
		err := b.o.Orgs.Use(ctx, id, func(*orgs.Org) error {
			b.wake(id)
			return nil
		})
		b.say("emails that are due", id, err)
		if err != nil {
			b.mu.Lock()
			delete(b.sending, id)
			b.mu.Unlock()
		}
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
	w.Turns, w.Store = b.turns, noting{w.Store, b, id, o.Work}
	b.mu.Lock()
	b.senders[id] = w
	b.mu.Unlock()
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

// noting is the store of a sender, which tells the main database when there is nothing
// left to send.
type noting struct {
	broadcaster.Store
	b            *Background
	organization string
	work         *underway.Work // of the organization, stopped when it is closed
}

func (n noting) NextPendingDeliveries(limit int) ([]store.Delivery, error) {
	// The note is read first: one that is made from here on is another, and stays. One
	// that was read while an email is being queued may be that email's, and stays too.
	n.b.notes.Lock()
	note, noted, noteErr := n.b.o.Main.MailNote(n.organization)
	noted = noted && n.b.queueing[n.organization] == 0
	n.b.notes.Unlock()
	if noteErr != nil {
		log.Printf("organization %s: %v", n.organization, noteErr)
	}
	all, err := n.Store.NextPendingDeliveries(limit)
	switch {
	case err != nil:
	case len(all) > 0:
		n.b.mu.Lock()
		// One whose organization is being closed sends nothing more, and is not
		// counted.
		if !n.work.Stopped() {
			n.b.sending[n.organization] = true
		}
		n.b.mu.Unlock()
	default:
		n.b.nothingLeft(n.organization, note, noted)
	}
	return all, err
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
	b.mu.Lock()
	had := b.sending[organization]
	delete(b.sending, organization)
	b.mu.Unlock()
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
	count := func(under int) {
		b.notes.Lock()
		defer b.notes.Unlock()
		b.queueing[organization] += under
	}
	count(1)
	defer count(-1)
	if err := b.o.Main.MailDue(organization, b.now()); err != nil {
		return err
	}
	if err := queue(); err != nil {
		return err
	}
	b.wake(organization)
	return nil
}

// Waitlists is the waitlists of an organization as its pages use them: an email that is
// written to one goes through Queue.
func (b *Background) Waitlists(organization string, s handler.WaitlistStore) handler.WaitlistStore {
	return queued{s, b, organization}
}

type queued struct {
	handler.WaitlistStore
	b            *Background
	organization string
}

func (q queued) BroadcastToWaitlist(one store.Broadcast, shown *int) (n int, err error) {
	err = q.b.Queue(q.organization, func() error {
		var err error
		n, err = q.WaitlistStore.BroadcastToWaitlist(one, shown)
		return err
	})
	return n, err
}
