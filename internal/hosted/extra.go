package hosted

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/urlsafe"
)

// An extra beside any plan: its row on the pages of the plan, the page that adds it, and
// stopping and keeping it. What is paid and what is noted for the 1st is terms (change.go), and
// whatever is chosen is written down and finished as a change of the plan is.

const (
	noEmailsAfter = "no emails go out about new messages or to your waitlists. Messages still arrive in the inbox."
	emailIsOn     = "Email is on. New messages are sent to the address of each form."
)

// extraPath is the page of an extra.
func (o *Organization) extraPath(id string) string { return o.Root + "/admin/plan/extras/" + id }

// word is what an extra is called in a sentence: "email" where one extra gives emails alone, of
// those that are sold or theirs, and else its name as it is sold, in quotes.
func (o *Organization) word(x service.Extra) string {
	named := "“" + handler.Unmarked(x.Name) + "”"
	if !offerOf(x).Emails {
		return named
	}
	all, err := o.Main.Extras()
	var standing pay.Standing
	if err == nil {
		standing, err = o.Main.Standing(o.ID)
	}
	if err != nil {
		log.Printf("organization %s: what an extra is called: %v", o.ID, err)
		return named
	}
	for _, one := range all {
		theirs := slices.ContainsFunc(standing.Prices, func(p pay.Price) bool { return p.Product == one.Product })
		if one.ID != x.ID && offerOf(one).Emails && (one.OnSale || theirs) {
			return named
		}
	}
	return "email"
}

// isOn says that an extra has been added.
func isOn(x service.Extra) string {
	if offerOf(x).Emails {
		return emailIsOn
	}
	return handler.Isolate(x.Name) + " is on."
}

// theirs is the extra with this id among those that are paid.
func (t terms) theirs(id string) (bought, bool) {
	i := slices.IndexFunc(t.extras, func(one bought) bool { return one.extra.ID == id })
	if i < 0 {
		return bought{}, false
	}
	return t.extras[i], true
}

// ends says that an extra that is paid stops with the month.
func (t terms) ends(one bought) bool {
	return t.note != nil && !slices.ContainsFunc(t.note, func(p pay.Price) bool { return p.Product == one.price.Product })
}

// stops says that an extra that is paid stops with the month whatever is chosen for the plan:
// it is not one of those that a choice has go on.
func (t terms) stops(one bought) bool {
	return !slices.ContainsFunc(t.staying(), func(b bought) bool { return b.extra.ID == one.extra.ID })
}

// planEnds says that a plan that is paid ends with the month: it is kept before anything is added.
func (t terms) planEnds() bool { return t.price != nil && t.note != nil && len(t.note) == 0 }

// unfinished says that something bigger was chosen and isn't finished.
func (t terms) unfinished() bool { return pending(t.change) && t.change.Kind == service.ChangeMore }

// wanted is what is wanted from the 1st on, as prices: what is noted, or else what is paid.
func (t terms) wanted() []pay.Price {
	if t.note != nil {
		return t.note
	}
	return t.current()
}

// lastDay is the last day of the month that is paid for.
func (o *Organization) lastDay(t terms) string {
	return handler.Day(t.standing.Turn(o.Behind.now()).Add(-24 * time.Hour))
}

// extraRows are the extras that are sold, and those that are theirs.
func (o *Organization) extraRows(t terms) ([]handler.ExtraOffer, error) {
	all, err := o.Main.Extras()
	if err != nil {
		return nil, err
	}
	var rows []handler.ExtraOffer
	for _, x := range all {
		one, has := t.theirs(x.ID)
		if !has && !x.OnSale {
			continue
		}
		row := offerOf(x)
		row.Theirs = has
		if has {
			row.Price = one.price.Sum.Shown()
		}
		// While a month is unpaid, or something bigger isn't finished, nothing else is chosen.
		open := !t.unfinished() && (!subscribed(t.standing, o.Behind.now()) || t.standing.State == pay.Active)
		switch {
		case has && t.ends(one):
			row.Until = o.lastDay(t)
			if open {
				row.Keep = o.extraPath(x.ID) + "/keep"
			}
		case has:
			row.On = true
			if open {
				ask, err := o.stopQuestion(t, one)
				if err != nil {
					return nil, err
				}
				row.Stop = &handler.ExtraStop{Action: o.extraPath(x.ID) + "/stop", Ask: ask}
			}
		case open && !t.planEnds():
			row.Add = o.extraPath(x.ID)
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// fewer is what there is of each thing of which there is less after a change.
func fewer(now, then plan.InForce) (less []string) {
	for _, n := range []struct {
		was, is   int
		one, many string
	}{
		{now.Forms, then.Forms, "form", "forms"},
		{now.Users, then.Users, "user", "users"},
		{now.Messages, then.Messages, "submission a month", "submissions a month"},
		{now.Emails, then.Emails, "email a month", "emails a month"},
	} {
		if n.is < n.was && (n.is > 0 || n.one != "email a month") {
			less = append(less, handler.Counted(n.is, n.one, n.many))
		}
	}
	return less
}

// stopsAfter is the text of the question whether an extra is to stop: the first sentence, and
// what there is after it, each sentence led by the words of when.
func stopsAfter(first, lead string, now, then plan.InForce) string {
	var after []string
	if less := fewer(now, then); len(less) > 0 {
		after = append(after, lead+"you have "+sqlfile.List(less)+".")
	}
	if then.Emails == 0 && now.Emails > 0 {
		after = append(after, lead+noEmailsAfter)
	}
	return strings.TrimSpace(first + strings.Join(after, " "))
}

// whenItStops is the first sentence of that question, what leads the others, and the yes. In the
// first hours of a month Stripe has not taken the new one: nothing of it is charged.
func (o *Organization) whenItStops(t terms) (at time.Time, first, lead, yes string) {
	now := o.Behind.now()
	turn := t.standing.Turn(now)
	if pay.Turning(turn, now) {
		return now, "Your new month has not been charged yet, so it stops now and nothing is paid for it. ", "From now on ", "Stop now"
	}
	day := o.lastDay(t)
	return pay.MonthBegins(turn), "It works until " + day + ", which is paid. ", "After that ", "Stop on " + day
}

// stopQuestion is what is asked before an extra is stopped: until when it works, and what there
// is after it.
func (o *Organization) stopQuestion(t terms, one bought) (ask handler.Question, err error) {
	now, err := o.Main.InForce(o.ID)
	if err != nil {
		return ask, err
	}
	at, first, lead, yes := o.whenItStops(t)
	staying := slices.DeleteFunc(t.staying(), func(b bought) bool { return b.extra.ID == one.extra.ID })
	then, err := o.then(t.planOf(t.wanted()), staying, at)
	if err != nil {
		return ask, err
	}
	name := o.word(one.extra)
	ask = handler.Question{Title: "Stop " + name + "?", Text: stopsAfter(first, lead, now, then), Yes: yes, No: "Keep " + name}
	return ask, nil
}

// extraOfAddress is the extra that the address names, sold or not.
func (o *Organization) extraOfAddress(r *http.Request) (x service.Extra, is bool, err error) {
	all, err := o.Main.Extras()
	if err != nil {
		return x, false, err
	}
	i := slices.IndexFunc(all, func(one service.Extra) bool { return one.ID == chi.URLParam(r, "extra") })
	if i < 0 {
		return x, false, nil
	}
	return all[i], true, nil
}

func (o *Organization) toPlan(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, o.Root+"/admin/plan", http.StatusSeeOther)
}

// extraData is the page of an extra before anything is said on it.
func (o *Organization) extraData(w http.ResponseWriter, r *http.Request, x service.Extra) handler.ExtraData {
	title := "Add " + o.word(x)
	return handler.ExtraData{PageData: o.Shell(w, r, title, "plan"), Action: o.extraPath(x.ID),
		Cancel: o.Root + "/admin/plan", CardAction: o.extraPath(x.ID) + "/card"}
}

// named puts the extra and its sum on the page.
func named(d *handler.ExtraData, x service.Extra) {
	offer := offerOf(x)
	d.Extra = offer.Name + ", " + offer.Each
	d.Every = x.Sum.Shown()
}

// Extra is the page on which an extra is added, and what its button sends. For whoever pays
// nothing yet it leads to the payment page; for whoever pays, it is paid at once.
func (o *Organization) Extra(w http.ResponseWriter, r *http.Request) {
	x, is, err := o.extraOfAddress(r)
	if err != nil {
		o.Broke(w, err)
		return
	}
	standing, err := o.Main.Standing(o.ID)
	if err != nil {
		o.Broke(w, err)
		return
	}
	if !is {
		o.toPlan(w, r)
		return
	}
	ctx, done := o.forStripe(r, payTime)
	defer done()
	switch {
	// Whoever's plan has ended has none from midnight on, and buys as whoever never had one.
	case !subscribed(standing, o.Behind.now()) && !x.OnSale:
		o.toPlan(w, r)
	case !subscribed(standing, o.Behind.now()):
		o.firstExtra(w, r, x)
	case o.justBeginning(ctx, standing):
		r, ok := o.anew(w, r, roles.ChangePlan) // Stripe was asked
		if !ok {
			return
		}
		d := o.extraData(w, r, x)
		d.Said = beginning
		o.Render(w, "plan_extra.html", d)
	case !paid(standing, o.Behind.now()):
		o.toPlan(w, r)
	default:
		o.moreExtra(ctx, w, r, x)
	}
}

// firstExtra is the page of an extra for whoever pays nothing: the payment page follows it.
func (o *Organization) firstExtra(w http.ResponseWriter, r *http.Request, x service.Extra) {
	c := choice{offered: []service.Extra{x}, ticked: []string{x.ID}}
	var err error
	if c.organization, err = o.Main.Organization(o.ID); err != nil {
		o.Broke(w, err)
		return
	}
	show := func(c choice, closed, wasOpen bool) {
		r, ok := o.anew(w, r, roles.ChangePlan) // the payment page may just have been asked for
		if !ok {
			return
		}
		now := o.Behind.now()
		d := o.extraData(w, r, c.offered[0])
		named(&d, c.offered[0])
		d.New, d.Pay, d.Closed, d.WasOpen = true, "Go on to payment", closed, wasOpen
		if closed {
			d.Pay = "Try again"
		} else {
			sum := pay.DaysLeft(c.offered[0].Sum, now)
			d.Today, d.Next = handler.TodaySays(sum.Shown(), sum.MaybeLater()), handler.FullDay(pay.NextPayment(now))
			o.name(r, c, pay.NextPayment(now))
		}
		o.Render(w, "plan_extra.html", d)
	}
	if r.Method != http.MethodPost || !o.wasNamed(r, c) {
		show(c, false, false)
		return
	}
	o.toPaymentPage(w, r, c, show, func() {
		now, is, err := o.extraOfAddress(r)
		switch {
		case err != nil:
			o.Broke(w, err)
		case !is || !now.OnSale:
			o.toPlan(w, r)
		default:
			show(choice{offered: []service.Extra{now}, ticked: c.ticked}, false, false)
		}
	})
}

// moreExtra answers the page of an extra for whoever pays already.
func (o *Organization) moreExtra(ctx context.Context, w http.ResponseWriter, r *http.Request, x service.Extra) {
	release, away, err := o.looked(ctx, r)
	defer release()
	post, noTurn := r.Method == http.MethodPost, errors.Is(err, errNoTurn)
	switch {
	case err != nil && !noTurn:
		o.failed(w, r, err)
		return
	case post && noTurn:
		o.notDone(w, r)
		return
	}
	away = away || noTurn
	t, err := o.terms()
	if err != nil {
		o.Broke(w, err)
		return
	}
	if t.nothingPaid(o.Behind.now()) {
		o.Extra(w, r) // the page of whoever buys
		return
	}
	if o.putting(w, r, t) {
		return
	}
	one, has := t.theirs(x.ID)
	switch {
	case has && !t.ends(one):
		o.toPlan(w, r)
		return
	case !has && !x.OnSale:
		o.toPlan(w, r)
		return
	case has && post: // to add one that ends is to keep it
		o.stopOrKeep(ctx, w, r, t, x.ID, false)
		return
	}
	d := o.extraData(w, r, x)
	switch {
	case t.standing.State != pay.Active:
		d.Said = paymentMissing
	case has:
		d.Said = handler.Isolate(x.Name) + " works until " + o.lastDay(t) + ". Keep it, and it goes on as before."
		d.Keep = o.extraPath(x.ID) + "/keep"
	case t.planEnds():
		d.Said = "Your plan ends on " + o.lastDay(t) + ". Keep the plan first, then you can add this."
		d.KeepPlan = o.Root + "/admin/plan/keep"
	case t.unfinished() && !(forBank(t.change) && t.change.Plan == x.ID):
		o.toPlan(w, r)
		return
	default:
		o.addAtOnce(ctx, w, r, t, x, away)
		return
	}
	o.Render(w, "plan_extra.html", d)
}

// addAtOnce shows what one more extra costs, or takes what was named.
func (o *Organization) addAtOnce(ctx context.Context, w http.ResponseWriter, r *http.Request, t terms, x service.Extra, away bool) {
	var price pay.Price
	var prices, then []pay.Price
	offers := func(t terms, now service.Extra) {
		x, price = now, pay.Price{ID: now.Price, Product: now.Product, Sum: now.Sum}
		prices = append(t.current(), price)
		then = append(slices.Clone(t.wanted()), price)
	}
	offers(t, x)
	confirm := forBank(t.change) && t.change.Plan == x.ID
	// shown is false where whoever sent r didn't get the page.
	var show func(t terms, says changeShows) (shown bool)
	show = func(t terms, says changeShows) (shown bool) {
		confirms := forBank(t.change) && t.change.Plan == x.ID
		var preview pay.Preview
		var unsaid error
		if !says.away && !confirms {
			if preview, unsaid = o.till().Preview(ctx, t.standing.Subscription, pay.IDs(prices)); unsaid != nil {
				log.Printf("organization %s: what an extra costs: %v", o.ID, unsaid)
			}
			if o.readsAgain(ctx, unsaid, &says) {
				now, is, err := o.extraOfAddress(r)
				again, failed := o.terms()
				switch err = errors.Join(err, failed); {
				case err != nil:
					o.Broke(w, err)
				case !is || !now.OnSale:
					o.toPlan(w, r)
				default:
					offers(again, now)
					return show(again, says)
				}
				return false
			}
		}
		r, ok := o.anew(w, r, roles.ChangePlan) // Stripe was asked
		if !ok {
			return false
		}
		d := o.extraData(w, r, x)
		named(&d, x)
		if says.away || unsaid != nil {
			d.Closed, d.Today = true, ""
			o.Render(w, "plan_extra.html", d)
			return !says.refused // which this page doesn't say
		}
		turn := t.standing.Turn(o.Behind.now())
		sum := pay.Money{Amount: pay.Sum("", then).Amount, Currency: x.Sum.Currency}
		d.Next = handler.FullDay(turn) + ", " + sum.Shown() + " in all"
		d.Card = handler.CardName(t.standing.Card.Kind, t.standing.Card.Brand, t.standing.Card.Last4)
		d.Confirm = confirms
		if d.Confirm {
			d.ConfirmBy = confirmBy(t.change)
		}
		if says.refused {
			d.Said, d.Declined = bankSaidNo(t), true
		}
		if !d.Confirm {
			d.Today = handler.TodaySays(preview.Today.Shown(), preview.MaybeLater)
			d.Pay = "Add and pay " + preview.Today.Shown()
			d.Offer = o.sealOffer(t, x.ID, &price, uuid.NewString(), preview.At)
		}
		o.Render(w, "plan_extra.html", d)
		return true
	}
	if r.Method != http.MethodPost || away {
		show(t, changeShows{away: away})
		return
	}
	if confirm {
		o.toStripe(w, r, t.change.Page)
		return
	}
	made, holds := o.offerHolds(r.PostFormValue("offer"), t, x.ID, &price)
	if !holds {
		show(t, changeShows{})
		return
	}
	// One that is added is not stopped.
	t.stopped = slices.DeleteFunc(t.stopped, func(product string) bool { return product == x.Product })
	now := o.Behind.now()
	turn := t.standing.Turn(now)
	change := service.PaidChange{Key: made.Key, Kind: service.ChangeMore, Plan: x.ID, Turn: turn, Until: confirmableUntil(now, turn), Before: t.note,
		Prices: prices, Held: t.current()}
	if !samePrices(then, prices) {
		change.After = then
	}
	o.buy(ctx, w, r, t, change, time.Unix(made.At, 0).UTC(), []service.Extra{x}, func(says changeShows) bool {
		now, err := o.terms()
		if err != nil {
			o.Broke(w, err)
			return false
		}
		return show(now, says)
	})
}

// ExtraCard leads to Stripe's page of the card, which leads back to the page of the extra.
func (o *Organization) ExtraCard(w http.ResponseWriter, r *http.Request) {
	x, is, err := o.extraOfAddress(r)
	switch {
	case err != nil:
		o.Broke(w, err)
	case !is:
		o.toPlan(w, r)
	default:
		o.toCard(w, r, o.extraPath(x.ID))
	}
}

// StopExtra asks, and after a yes notes that an extra stops with the month.
func (o *Organization) StopExtra(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "extra")
	if !handler.Unasked(r) {
		o.extraPress(w, r, id, true)
		return
	}
	t, err := o.terms()
	if err != nil {
		o.Broke(w, err)
		return
	}
	one, has := t.theirs(id)
	if !t.over && t.standing.State == pay.Late { // whatever became of the extra
		o.back(w, r, o.Root+"/admin/plan", "error", paymentMissing)
		return
	}
	if !has || t.ends(one) || t.standing.State != pay.Active {
		o.toPlan(w, r)
		return
	}
	ask, err := o.stopQuestion(t, one)
	if err != nil {
		o.Broke(w, err)
		return
	}
	o.Render(w, "ask.html", handler.AskData{PageData: o.Shell(w, r, handler.Unmarked(ask.Title), "plan"), Question: ask,
		Below: "plan/extras/" + one.extra.ID + "/stop", Back: "plan"})
}

// KeepExtra takes back that an extra stops, while its month runs.
func (o *Organization) KeepExtra(w http.ResponseWriter, r *http.Request) {
	o.extraPress(w, r, chi.URLParam(r, "extra"), false)
}

func (o *Organization) extraPress(w http.ResponseWriter, r *http.Request, id string, stop bool) {
	ctx, done := o.forStripe(r, payTime)
	defer done()
	// Where Stripe doesn't answer, what was chosen is written down all the same.
	release, _, err := o.looked(ctx, r)
	defer release()
	switch {
	case errors.Is(err, errNoTurn):
		o.notDone(w, r)
		return
	case err != nil:
		o.failed(w, r, err)
		return
	}
	t, err := o.terms()
	if err != nil {
		o.Broke(w, err)
		return
	}
	o.stopOrKeep(ctx, w, r, t, id, stop)
}

// stopOrKeep notes, in the organization's turn, that the extra with this id stops with the
// month, or goes on after all.
func (o *Organization) stopOrKeep(ctx context.Context, w http.ResponseWriter, r *http.Request, t terms, id string, stop bool) {
	one, has := t.theirs(id)
	if !t.over && t.standing.State == pay.Late { // whatever became of the extra
		o.back(w, r, o.Root+"/admin/plan", "error", paymentMissing)
		return
	}
	if !has || t.ends(one) == stop || t.standing.State != pay.Active || t.unfinished() {
		o.toPlan(w, r)
		return
	}
	after := []pay.Price{}
	switch {
	case stop:
		for _, p := range t.wanted() {
			if p.Product != one.price.Product {
				after = append(after, p)
			}
		}
	default:
		after = append(append(after, t.note...), one.price)
	}
	if samePrices(after, t.current()) {
		after = nil
	}
	change := service.PaidChange{Key: uuid.NewString(), Kind: service.ChangeLess, Plan: one.extra.ID, Turn: t.standing.Turn(o.Behind.now()),
		Before: t.note, After: after, Held: t.current()}
	t.stopped = slices.DeleteFunc(t.stopped, func(product string) bool { return product == one.price.Product })
	if stop {
		t.stopped = append(t.stopped, one.price.Product)
	}
	o.later(ctx, w, r, t, change, o.Root+"/admin/plan")
}

// usedEmails is the row of the emails of the month on the page of the plan, where Stripe is set up
// and there are any, and the notice of a month that is full.
func (o *Organization) usedEmails(d *handler.PlanData, may plan.InForce, now time.Time) {
	if o.till() == nil || may.Emails == 0 {
		return
	}
	row := handler.PlanRow{Label: "Emails this month", Says: unread}
	n, err := o.Main.EmailsUsed(o.ID)
	if err != nil {
		log.Printf("organization %s: the plan's page: the emails of the month: %v", o.ID, err)
		d.Degraded = true
	} else {
		room := may.Room(plan.Emails, plan.Usage{Emails: n})
		fill(&row, room, room.Full())
		if room.Full() {
			d.Boxes = append(d.Boxes, handler.MoreBox("envelope", "", handler.EmailsAllUsed(room.Of, now)+
				". New messages still arrive in the inbox. Emails start again on "+handler.Day(plan.NextMonth(now))+".", ""))
		}
	}
	d.Rows = append(d.Rows, row)
}

// addsEmail is where an owner of the organization id adds emails to what they have: the page of
// the one extra that would give more, or the page of the plan where several would. It is "" where
// none would, and where they pay for one that gives some.
func addsEmail(main *service.Main, id string, now time.Time) (string, error) {
	root, ok := urlsafe.Root(id)
	if !ok {
		return "", service.ErrNotFound
	}
	_, sold, err := main.OnSale()
	if err != nil {
		return "", err
	}
	all, err := main.Extras()
	if err != nil {
		return "", err
	}
	standing, err := main.Standing(id)
	if err != nil {
		return "", err
	}
	standing = standing.At(now)
	for _, x := range all {
		if x.Emails > 0 && slices.ContainsFunc(standing.Prices, func(p pay.Price) bool { return p.Product == x.Product }) {
			return "", nil
		}
	}
	of, err := main.Organization(id)
	if err != nil {
		return "", err
	}
	has, err := main.InForce(id)
	if err != nil {
		return "", err
	}
	var would []string
	for _, x := range sold {
		may, err := main.ThenInForce(id, of.Plan, []string{x.ID}, now)
		if err != nil {
			return "", err
		}
		if x.Emails > 0 && may.Emails > has.Emails {
			would = append(would, x.ID)
		}
	}
	switch len(would) {
	case 0:
		return "", nil
	case 1:
		return root + "/admin/plan/extras/" + would[0], nil
	}
	return root + "/admin/plan", nil
}

func goneRunnerEmail(organization, name, extras string, missed time.Time) email {
	e := written("An extra was not kept in time", "An extra was not kept in time",
		"Stripe could not be reached before the month turned there. The extra that an owner had chosen to keep has ended, and nothing is charged for it.",
		"", "", "The organization, the extra, and the day:")
	e.Body = []letter.Span{{Text: organization + "\n" + sender.OneLine(name, sender.BreaksOrTurns) + "\n" + extras + "\n" + handler.Day(missed)}}
	return e
}
