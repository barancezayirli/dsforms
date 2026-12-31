package hosted

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/urlsafe"
)

// A suspended organization (design E6 to E9). A deed is done by another program, the command, so the
// server reads what follows from it off the log: what is to be done at Stripe, and whom to tell. What is
// done at Stripe is done by the look, in the organization's turn, and every step of it can be done twice.

// errSuspended is why an email to a waitlist, or about a late payment, may not go now.
var errSuspended = errors.New("the organization is suspended")

// IsSuspended is the one question of whether an organization is suspended. One that isn't here is not.
// Where it can't be read, whoever asked keeps closed what they ask for.
func IsSuspended(main *service.Main, organization string) (bool, error) {
	is, err := main.Suspended(organization)
	if errors.Is(err, service.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return !is.At.IsZero(), nil
}

// ShutPage answers for any page of a suspended organization (org.suspended, design E6): nothing of it is
// shown or done. An owner can write to us and take everything along, anybody else is told whom to ask, and
// the reason, which went by email, is on neither. Whoever may delete its forms can delete single ones, and
// whoever isn't its only owner can leave it.
func (a *Accounts) ShutPage(ctx context.Context, w http.ResponseWriter, organization, userID string) {
	of, err := a.Store.Organization(organization)
	if err != nil {
		a.broke(w, err)
		return
	}
	members, err := a.Store.Members(organization)
	if err != nil {
		a.broke(w, err)
		return
	}
	mine, err := a.Store.MembershipsOf(userID)
	if err != nil {
		a.broke(w, err)
		return
	}
	// "Change organization" leads to another of theirs that is open, or else to where one is begun.
	root, _ := urlsafe.Root(organization)
	other := root + "/admin/organizations/new"
	for _, one := range mine {
		is, err := a.Store.Suspended(one.Organization)
		if err != nil {
			a.broke(w, err)
			return
		}
		if one.Organization != organization && is.At.IsZero() {
			root, _ := urlsafe.Root(one.Organization)
			other = root + "/admin"
			break
		}
	}
	asking := handler.Asking{More: handler.More{Organization: of.Name, Contact: a.Contact, Owners: ownersOf(members)}}
	me := slices.IndexFunc(owners(members), func(m service.Membership) bool { return m.UserID == userID })
	asking.Changes = me >= 0
	d := handler.StateData{Root: root, Tab: "Suspended", Icon: "warning-circle", Title: of.Name + " is suspended",
		Words:    []handler.Piece{{Text: "Its forms do not accept messages for now. The suspension itself deletes nothing. "}},
		FootLink: other, FootLinkText: "Change organization", SignOut: true}
	if me < 0 {
		d.Words = append(d.Words, asking.Happened()...)
	} else {
		d.Words = append(d.Words, handler.Piece{Text: "We sent the reason to "},
			handler.Piece{Text: owners(members)[me].Email, Strong: true}, handler.Piece{Text: "."})
		d.Link, d.LinkText, d.LinkIcon = asking.Mail(), "Write to us", "envelope-simple"
		d.Also, d.AlsoText = root+"/admin/organization/data", "Export everything"
		d.Quiet, d.QuietText = root+"/admin/organization/delete", "Delete organization"
	}
	i := slices.IndexFunc(members, func(m service.Membership) bool { return m.UserID == userID })
	if i >= 0 && roles.As(roles.Role(members[i].Role)).Can(roles.Forms) {
		d.Fewer, d.FewerText = root+"/admin/organization/forms", "Delete a form"
	}
	if me < 0 || len(owners(members)) > 1 {
		names, err := a.telling(ctx, organization, userID)
		if err != nil {
			a.broke(w, err)
			return
		}
		d.Leave = &handler.LeaveBox{Name: of.Name, Ask: leaving(of.Name, names)}
	}
	a.state(w, http.StatusForbidden, d)
}

// telling names the forms of an organization that write to somebody.
func (a *Accounts) telling(ctx context.Context, organization, userID string) (names []string, err error) {
	emails, err := a.Store.AddressesOf(organization, userID)
	if err != nil {
		return nil, err
	}
	err = a.Open(ctx, organization, func(o *orgs.Org) (err error) {
		names, err = formsTelling(o.Store, emails)
		return err
	})
	return names, err
}

// suspendedNow is IsSuspended for what runs behind. Where it can't be read it counts as suspended: what is
// held back goes later, and nothing that went can be taken back.
func (b *Background) suspendedNow(organization string) bool {
	is, err := IsSuspended(b.o.Main, organization)
	b.say("whether it is suspended", organization, err)
	return is || err != nil
}

// span is a time for which an organization was suspended; to is zero while it still is. charged is when
// Stripe had taken that its months are charged again, zero until then.
type span struct{ from, to, charged time.Time }

// deeds is what the log says of one organization.
type deeds struct {
	spans []span
	// owes is what is still to be done at Stripe for the last deed, DidStopCharges or DidCharge, "" for
	// nothing.
	owes string
}

// suspended says that the last deed suspended it, and since when.
func (d deeds) suspended() (since time.Time, is bool) {
	if n := len(d.spans); n > 0 && d.spans[n-1].to.IsZero() {
		return d.spans[n-1].from, true
	}
	return time.Time{}, false
}

// shut says that it is suspended, or that Stripe hasn't taken yet that it is open again.
func (d deeds) shut() bool {
	_, is := d.suspended()
	return is || d.owes != ""
}

// takenMeanwhile says of a payment that it was taken while the organization was suspended.
func (d deeds) takenMeanwhile(p pay.Payment) bool {
	return slices.ContainsFunc(d.spans, func(s span) bool {
		return takenAfter(s.from)(p) && (s.to.IsZero() || p.At.Before(s.to))
	})
}

// freeAt says that the month that began then was not charged for one of these: its pause is over only once
// Stripe has taken that.
func (d deeds) freeAt(began time.Time) bool {
	return slices.ContainsFunc(d.spans, func(s span) bool {
		return s.from.Before(began.Add(billed)) && (s.charged.IsZero() || s.charged.After(began))
	})
}

// knows says that one of these began at this moment, which a pause of ours says that it is for.
func (d deeds) knows(since time.Time) bool {
	return slices.ContainsFunc(d.spans, func(s span) bool { return s.from.Equal(since) })
}

// readDeeds reads the lines of the log that are about each organization.
func readDeeds(lines []service.LogLine) map[string]deeds {
	all := map[string]deeds{}
	for _, l := range lines {
		if l.About == "" {
			continue
		}
		d := all[l.About]
		switch {
		case l.Did == service.DidSuspend && l.End == service.EndDone:
			d.spans, d.owes = append(d.spans, span{from: l.At}), service.DidStopCharges
		case l.Did == service.DidRestore && l.End == service.EndDone && len(d.spans) > 0:
			// A restore always owes it: a stop in the middle of pausing leaves no line that says so.
			d.spans[len(d.spans)-1].to, d.owes = l.At, service.DidCharge
		case l.Did == service.DidStopCharges && l.End == service.EndDone && d.owes == service.DidStopCharges:
			d.owes = ""
		case l.Did == service.DidCharge && l.End == service.EndDone && d.owes == service.DidCharge:
			d.owes = ""
			for n := range d.spans { // also one that was suspended again before Stripe took it
				if d.spans[n].charged.IsZero() {
					d.spans[n].charged = l.At
				}
			}
		}
		all[l.About] = d
	}
	return all
}

func (b *Background) deedsOf(organization string) (deeds, error) {
	lines, err := b.o.Main.ServiceLog(organization)
	if err != nil {
		return deeds{}, err
	}
	return readDeeds(lines)[organization], nil
}

// countsFrom is from when the days of a payment that is missing since then count: the days of a
// suspension are none of them. Where they can't be read nothing is decided by those days.
func (b *Background) countsFrom(organization string, since time.Time) (time.Time, error) {
	d, err := b.deedsOf(organization)
	if err != nil {
		return time.Time{}, fmt.Errorf("the days that a suspension lasted: %w", err)
	}
	return d.countsFrom(since, b.now()), nil
}

// endsUnpaid is when the two weeks of a payment that is missing are over, or of a dispute, which a
// suspension doesn't stop.
func (b *Background) endsUnpaid(organization string, since time.Time, disputed bool) (time.Time, error) {
	if !disputed {
		from, err := b.countsFrom(organization, since)
		if err != nil {
			return time.Time{}, err
		}
		since = from
	}
	return pay.EndsUnpaid(since), nil
}

func (d deeds) countsFrom(since, now time.Time) time.Time {
	out := since
	for _, s := range d.spans {
		from, to := s.from, s.to
		if from.Before(since) {
			from = since
		}
		if to.IsZero() {
			to = now
		}
		if to.After(from) {
			out = out.Add(to.Sub(from))
		}
	}
	return out
}

// lookAtDeeds looks at each organization for which something is still to be done at Stripe.
func (b *Background) lookAtDeeds(ctx context.Context) {
	lines, err := b.o.Main.ServiceLog()
	b.say("the log of what was done", "", err)
	for organization, d := range readDeeds(lines) {
		if d.owes == "" || ctx.Err() != nil || b.o.Work.Stopped() {
			continue
		}
		// Of one that Stripe never heard of there is nothing to ask.
		kept, err := b.o.Main.Standing(organization)
		if err != nil {
			if !errors.Is(err, service.ErrNotFound) {
				b.say("what is to be done at Stripe", organization, err)
			}
			continue
		}
		page, err := b.o.Main.Checkout(organization)
		if err == nil && kept.Customer == "" && page.Key == "" {
			continue
		}
		_ = b.look(ctx, organization, why{}) // said by the look
	}
}

// forDeed does what a deed has to be done at Stripe, after how the organization stands was read. held
// says that nothing else that was chosen is to be done at Stripe: of a suspended one, and of one that
// is not yet charged again.
// Whatever the log says, a pause of ours on an open one is ended: a request to pause can land after it was
// opened, and a database from a copy knows of no suspension. found are those that go on, as they were read.
func (b *Background) forDeed(ctx context.Context, organization string, d deeds, chosen pay.Subscription, found []pay.Subscription) (held bool, err error) {
	since, is := d.suspended()
	ours := false
	for _, s := range found {
		switch {
		case is || !s.Paused:
		case s.PausedByHand:
			log.Printf("organization %s: subscription %s has a pause that was set by hand at Stripe, and is left alone", organization, s.ID)
		default:
			ours = true
		}
	}
	if !is && d.owes != service.DidCharge && !ours {
		return false, nil
	}
	kept, err := b.o.Main.Standing(organization)
	if errors.Is(err, service.ErrNotFound) {
		return true, nil // it is being deleted, which ends what it has
	}
	if err != nil {
		return true, err
	}
	page, err := b.o.Main.Checkout(organization)
	if err != nil {
		return true, err
	}
	if kept.Customer == "" && page.Key == "" && chosen.ID == "" {
		return is, nil
	}
	did := service.DidStopCharges
	if !is {
		did = service.DidCharge
	}
	// A pause of ours on an open one that is of no suspension of the log is one to tell of.
	var noted error
	for _, s := range found {
		if !is && s.Paused && !s.PausedByHand && !d.knows(s.PausedFor) {
			noted = b.notePaused(organization, kept, s)
		}
	}
	if is {
		err = b.stopCharges(ctx, organization, since, d, kept, page, chosen)
	} else {
		err = b.chargeAgain(ctx, organization, d, kept, chosen)
	}
	if err == nil {
		// Read anew before it is said to be done, so that what stands is so.
		_, _, err = b.ask(ctx, organization, why{})
	}
	end := service.EndDone
	if err != nil {
		end = service.EndWaits
	}
	if !(errors.Is(err, context.Canceled) && b.o.Work.Stopped()) {
		err = errors.Join(err, b.o.Main.LogCharges(organization, did, end))
	}
	if errors.Is(err, pay.ErrNotYet) {
		return true, noted // the log says that it waits
	}
	return is || err != nil, errors.Join(noted, err)
}

// waitsForDeed notes that what a deed asks for can't be done now.
func (b *Background) waitsForDeed(organization string, d deeds) error {
	if d.owes == "" || b.o.Work.Stopped() {
		return nil
	}
	return b.o.Main.LogCharges(organization, d.owes, service.EndWaits)
}

// subscriptionsOf are all that Stripe has for an organization, the ended ones too.
func (b *Background) subscriptionsOf(ctx context.Context, organization string, customers ...string) ([]pay.Subscription, error) {
	var out []pay.Subscription
	for n, customer := range customers {
		if customer == "" || slices.Index(customers, customer) != n {
			continue
		}
		all, err := b.theirs(ctx, customer)
		if err != nil {
			return nil, err
		}
		for _, one := range all {
			if one.Organization == organization {
				out = append(out, one)
			}
		}
	}
	return out, nil
}

// stopCharges has nothing more be taken from a suspended organization: its payment page is ended, what
// waits for the bank is closed, every subscription of it is paused, and what was taken all the same goes
// back. Each is tried whatever another one fails at.
func (b *Background) stopCharges(ctx context.Context, organization string, since time.Time, d deeds,
	kept pay.Standing, page service.Checkout, chosen pay.Subscription) error {
	var failed []error
	if page.Key != "" {
		err := b.closePage(ctx, service.Deleted{ID: organization, Customer: kept.Customer})
		if err == nil {
			err = b.o.Main.CheckoutOver(organization, page.Key)
		}
		failed = append(failed, err)
	}
	all, err := b.subscriptionsOf(ctx, organization, kept.Customer, chosen.Customer)
	if err != nil {
		return errors.Join(append(failed, err)...)
	}
	for _, one := range all {
		// One that ended before is as it is: nothing was taken for it since.
		if one.State == pay.Ended && one.Began.Before(since) {
			continue
		}
		failed = append(failed, b.stopOne(ctx, organization, one, since, d))
	}
	return errors.Join(failed...)
}

// stopOne does so with one, listed as the list of its customer has it.
func (b *Background) stopOne(ctx context.Context, organization string, listed pay.Subscription, since time.Time, d deeds) error {
	id := listed.ID
	// pauses one that can't be read in full, or ended: a pause needs no more than its id, and what is left to
	// do is tried again.
	pauses := func(failed error) error {
		if !listed.Paused && listed.State != pay.Ended {
			failed = errors.Join(failed, b.o.Till.Pause(ctx, id, since))
		}
		return failed
	}
	s, err := b.o.Till.Subscription(ctx, id)
	if errors.Is(err, pay.ErrMissing) {
		return nil
	}
	if err != nil {
		return pauses(err)
	}
	// First: under a pause a change that waits for the bank can still be paid.
	if s.Waiting != nil {
		wish := s.Waiting.Wish
		if s, _, err = b.closeWaiting(ctx, s); err != nil {
			return err
		}
		if wish != "" {
			if err := errors.Join(b.o.Main.PaidChangeOver(organization, wish), b.o.Main.WatchOver(organization, wish)); err != nil {
				return err
			}
		}
	}
	switch {
	case s.State == pay.Ended:
	case !s.Began.Before(since):
		// It was bought after the deed, on a page that was open: none of it stays.
		if err := b.endSubscription(ctx, "suspended/"+id, organization, id); err != nil {
			return pauses(err)
		}
		s.State = pay.Ended
	case !s.Paused:
		if err := b.o.Till.Pause(ctx, id, since); err != nil {
			return err
		}
		s.Paused = true
	}
	return b.giveBackMeanwhile(ctx, organization, s, d)
}

// giveBackMeanwhile gives back what was taken for s while its organization was suspended. A month's
// bill that a balance paid under a pause is made void by Stripe, which returns it itself.
func (b *Background) giveBackMeanwhile(ctx context.Context, organization string, s pay.Subscription, d deeds) error {
	defer b.tellNoted()
	var failed []error
	for _, p := range s.Payments {
		if !d.takenMeanwhile(p) || p.Disputed || s.Paused && !p.Change && p.Sum.Amount == 0 {
			continue
		}
		_, err := b.giveBackBeyond(ctx, organization, s.ID, p, nil, s.State == pay.Ended)
		failed = append(failed, err)
	}
	return errors.Join(failed...)
}

// chargeAgain has the months of an organization that was restored be charged again. It is pay.ErrNotYet
// while Stripe would still charge the month in which it was suspended.
func (b *Background) chargeAgain(ctx context.Context, organization string, d deeds, kept pay.Standing, chosen pay.Subscription) error {
	all, err := b.subscriptionsOf(ctx, organization, kept.Customer, chosen.Customer)
	if err != nil {
		return err
	}
	var failed []error
	for _, one := range all {
		if one.State == pay.Ended {
			continue
		}
		s, err := b.o.Till.Subscription(ctx, one.ID)
		if errors.Is(err, pay.ErrMissing) {
			continue
		}
		if err == nil {
			// What was taken and couldn't go back while it was suspended goes now.
			err = b.giveBackMeanwhile(ctx, organization, s, d)
		}
		if err == nil && s.Paused && !s.PausedByHand {
			err = b.o.Till.GoOn(ctx, s.ID)
		}
		failed = append(failed, err)
	}
	return errors.Join(failed...)
}

// stale says that the last try of a waiting step was due in a suspension that is over, after which it is not
// done any more (design E7). Of what was never tried and goes to a visitor it is enough that one ended after
// that time, also one that began later still. Where that can't be read it is done: late, and not lost.
func (b *Background) stale(organization string, last time.Time, never bool) bool {
	d, err := b.deedsOf(organization)
	b.say("the steps of before a suspension", organization, err)
	return slices.ContainsFunc(d.spans, func(s span) bool { return !s.to.IsZero() && (never || s.from.Before(last)) && s.to.After(last) })
}

// ---- the email of each deed ----

// deedsTold is for how long after a deed its email is still to go out. It is shorter than the note of
// who has it is kept (service.RoundDone).
const deedsTold = 30 * 24 * time.Hour

// tellDeeds has each owner told of each deed, beside whoever asks: no mail server holds anything up. At
// most one such sending waits.
func (b *Background) tellDeeds() {
	if b.o.Accounts == nil {
		return
	}
	b.limitMail.Later(b.o.Work, "deeds", "", struct{}{}, func(take func() struct{}) {
		take()
		lines, err := b.o.Main.ServiceLog()
		b.say("the emails of a suspension", "", errors.Join(err, b.sendDeeds(lines)))
	})
}

// sendDeeds sends what is not yet sent, in the order of the deeds: an owner who could not be told of one
// is not told of the next one before it. Each goes once under a name of its line in the log.
func (b *Background) sendDeeds(lines []service.LogLine) error {
	behind := map[string]bool{}
	for _, l := range lines {
		if l.End != service.EndDone || l.Did != service.DidSuspend && l.Did != service.DidRestore ||
			b.now().Sub(l.At) > deedsTold || b.o.Work.Stopped() {
			continue
		}
		of, err := b.o.Main.Organization(l.About)
		if errors.Is(err, service.ErrNotFound) {
			continue // it is deleted
		}
		if err != nil {
			return err
		}
		is, err := b.o.Main.Suspended(l.About)
		if err != nil && !errors.Is(err, service.ErrNotFound) {
			return err
		}
		members, err := b.o.Main.Members(l.About)
		if err != nil {
			return err
		}
		e := b.o.Accounts.deedLetter(l.Did, l.About, of.Name, is.Why)
		// Those who owned it at the deed, and own it still.
		owed, err := b.o.Main.WarningsFrom(service.DeedOwed(l.ID))
		if err != nil {
			return err
		}
		for _, one := range owners(members) {
			if !slices.Contains(owed, service.DeedOwed(l.ID)+one.UserID) {
				continue
			}
			to := l.About + " " + one.UserID
			if behind[to] {
				continue
			}
			name := "suspension/" + strconv.FormatInt(l.ID, 10) + "/" + one.UserID
			if !b.onceInGaps(name, func() bool {
				return b.send("the email of a suspension", one.Email, e, "organization "+l.About+" person "+one.UserID)
			}) {
				behind[to] = true
			}
		}
	}
	return nil
}

// deedClaimed is for how long an email of a deed is one program's alone: longer than a mail server
// is given. A start beside a program that is still ending sends none of them a second time.
const deedClaimed = 10 * time.Minute

// claimed sends under a claim that is noted before. A claim that another program left is over after
// deedClaimed.
func (b *Background) claimed(claim string, send func() bool) bool {
	won, err := b.o.Main.ClaimNote(claim, b.now().Add(-deedClaimed))
	b.say("the claim of an email", "", err)
	if !won {
		return false
	}
	sent := send()
	if !sent {
		b.say("the claim of an email", "", b.o.Main.WarningOver(claim))
	}
	return sent
}

// deedLetter is planning/design/batch-10/email.service. why is "" where it is open again by now.
func (a *Accounts) deedLetter(did, organization, name, why string) email {
	name = letter.Apart(letter.NameInASentence(name))
	if did == service.DidRestore {
		root, _ := urlsafe.Root(organization)
		return written(name+" is open again", name+" is open again",
			"Its forms accept messages again. Everything is as it was before.", "Open "+name, a.at(root+"/admin"), "")
	}
	title := name + " is suspended"
	e := written(title, title, "Its forms don't accept messages for now. Nothing is deleted.", "", "",
		"You think this is a mistake? Answer this email. You can still sign in and export everything.")
	if why != "" {
		e.Body, e.Quoted = []letter.Span{{Text: sender.Visible(why)}}, true
	}
	return e
}
