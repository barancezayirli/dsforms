package hosted

import (
	"cmp"
	"context"
	"crypto/hmac"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
)

// What is paid, what is noted for the next 1st, and finishing what an owner chose. A change is
// written down before Stripe is asked, and every look finishes what is left of it: after a stop
// or a lost answer the same is done, once. The pages are in change_show.go,
// change_press.go and keep.go.

// bought is an extra that is paid for, at the price that is paid.
type bought struct {
	extra service.Extra
	price pay.Price
}

// terms is what an organization pays for, and what is noted for the next 1st.
type terms struct {
	standing pay.Standing // as it is now
	at       time.Time    // the moment of that now
	change   service.PaidChange
	plan     service.Plan // the one that is paid for, or the first one
	price    *pay.Price   // what is paid for it, nil on the first plan
	extras   []bought
	// note is what is wanted from the 1st on: nil where nothing changes, empty where nothing is
	// paid from then on. What waits to be asked of Stripe counts as noted, so that each choice
	// builds on the last. stripes is what Stripe has noted, by the last look.
	note, stripes []pay.Price
	plans         []service.Plan
	// over says that the plan has ended here, and begun that what was noted has come here, though
	// Stripe turns the month only later.
	over, begun bool
	// stopped are the products of the extras that an owner stopped. A stop is a fact of its own:
	// no empty note says that all goes on.
	stopped []string
}

// nothingPaid says that nothing is paid for any more, as where Stripe has just said that the
// subscription has ended: whoever is so buys anew, and no payment of theirs is missing.
func (t terms) nothingPaid(now time.Time) bool { return t.over || !subscribed(t.standing, now) }

// forBank says that the bank wants the owner to confirm the payment of the change.
func forBank(c service.PaidChange) bool { return c.Kind == service.ChangeMore && c.Page != "" }

func (o *Organization) terms() (t terms, err error) {
	if t.standing, err = o.Main.Standing(o.ID); err != nil {
		return t, err
	}
	t.at = o.Behind.now()
	kept := t.standing
	t.over, t.standing = kept.Over(t.at), kept.At(t.at)
	if t.change, err = o.Main.PaidChange(o.ID); err != nil {
		return t, err
	}
	t.change = current(t.change, kept.Subscription)
	// Once the 1st of a wish has passed, what is chosen is for the next one, also while the month
	// before is still being put back.
	if c, turn := t.change, kept.Turn(t.at); c.Kind == service.ChangeBack && !c.NextFrom.IsZero() && pay.MonthBegins(turn).After(c.NextFrom) {
		t.change = movedOn(c, monthShould(c, turn), nil, turn)
	}
	t.begun = begun(t.change, kept, t.at)
	if t.plans, err = o.Main.Plans(); err != nil {
		return t, err
	}
	extras, err := o.Main.Extras()
	if err != nil {
		return t, err
	}
	first := slices.IndexFunc(t.plans, func(p service.Plan) bool { return p.First })
	if first < 0 {
		return t, service.ErrNotOpen
	}
	t.plan = t.plans[first]
	for _, one := range t.standing.Prices {
		if p, is := t.planFor(one); is {
			t.plan, t.price = p, &one
			continue
		}
		if i := slices.IndexFunc(extras, func(x service.Extra) bool { return x.Product == one.Product }); i >= 0 {
			t.extras = append(t.extras, bought{extras[i], one})
		}
	}
	// An end that was noted by hand for a later month isn't this one's.
	if later := len(t.standing.Next) == 0 && t.standing.NextAt.After(t.standing.PaidUntil); !later && !t.standing.NextAt.IsZero() {
		t.stripes = append([]pay.Price{}, t.standing.Next...)
	}
	t.note = wished(t.change, t.stripes)
	if isIn(t.change, t.standing.Prices) { // bought: no page says what it has done away with
		t.note = t.change.After
	}
	// One that was stopped is over from midnight of its last day, also while Stripe is away.
	if pending(t.change) && !t.at.Before(pay.MonthBegins(t.change.Turn)) {
		t.extras = slices.DeleteFunc(t.extras, t.ends)
	}
	stopped, err := o.Main.StoppedExtras(o.ID)
	// What a note with a plan does without was stopped, also where that was done at Stripe.
	if slices.ContainsFunc(t.note, func(p pay.Price) bool { _, is := t.planFor(p); return is }) {
		for _, one := range t.extras {
			if !hasProduct(t.note, one.price.Product) {
				stopped = append(stopped, one.price.Product)
			}
		}
	}
	// One that is noted to go on was kept by another way since, or Stripe did not take the stop.
	t.stopped = slices.DeleteFunc(stopped, func(product string) bool {
		return t.note == nil || len(t.note) > 0 && hasProduct(t.note, product)
	})
	return t, err
}

func (t terms) planFor(price pay.Price) (service.Plan, bool) {
	i := slices.IndexFunc(t.plans, func(p service.Plan) bool { return p.Product == price.Product })
	if i < 0 {
		return service.Plan{}, false
	}
	return t.plans[i], true
}

// planOf is the plan among these prices, the first one where there is none.
func (t terms) planOf(prices []pay.Price) service.Plan {
	for _, one := range prices {
		if p, is := t.planFor(one); is {
			return p
		}
	}
	i := slices.IndexFunc(t.plans, func(p service.Plan) bool { return p.First })
	return t.plans[i]
}

// noted is the plan that is noted for the 1st, where that is another one.
func (t terms) noted() (service.Plan, bool) {
	if t.note == nil || t.begun {
		return service.Plan{}, false
	}
	then := t.planOf(t.note)
	return then, then.ID != t.plan.ID
}

// current are the prices that are paid.
func (t terms) current() (all []pay.Price) {
	if t.price != nil {
		all = append(all, *t.price)
	}
	for _, one := range t.extras {
		all = append(all, one.price)
	}
	return all
}

// staying are the extras that go on after the 1st: a stop that was chosen stays. Where all was
// to end, choosing something has those go on that were not stopped by themselves.
func (t terms) staying() (out []bought) {
	for _, one := range t.extras {
		if len(t.note) == 0 && !slices.Contains(t.stopped, one.price.Product) || hasProduct(t.note, one.price.Product) {
			out = append(out, one)
		}
	}
	return out
}

// then are the prices from the 1st on with this plan, nil for the first one. It is never nil:
// empty says that nothing is paid then.
func (t terms) then(plan *pay.Price) []pay.Price {
	all := []pay.Price{}
	if plan != nil {
		all = append(all, *plan)
	}
	for _, one := range t.staying() {
		all = append(all, one.price)
	}
	return all
}

func hasProduct(all []pay.Price, product string) bool {
	return slices.ContainsFunc(all, func(p pay.Price) bool { return p.Product == product })
}

// writeDown writes down what was chosen, before Stripe is asked, and with it which extras stay
// stopped from then on. While a month is put back, what takes effect on the 1st is noted beside
// that, which goes on.
func (o *Organization) writeDown(t terms, change service.PaidChange) error {
	// While a bigger plan may still be on its way to Stripe nothing else is chosen: Stripe would
	// refuse it, take its sum a second time, or note it over the plan. An end is always possible.
	ends := change.Kind == service.ChangeLess && (change.EndsAll() || change.Plan == t.planOf(nil).ID)
	if was := t.change; was.Kind == service.ChangeMore && was.Page == "" && was.Key != change.Key && !ends {
		chosen, _, _, err := o.Main.ChangeTried(o.ID, was.Key)
		if err != nil {
			return err
		}
		if o.Behind.now().Sub(chosen) < stillOnItsWay {
			return errOnItsWay
		}
	}
	change.Subscription = t.standing.Subscription
	if back := t.change; back.Kind == service.ChangeBack && !back.NextFrom.IsZero() && change.Kind != service.ChangeMore {
		back.Later = change.After
		change = back
	}
	if err := o.Main.KeepStoppedExtras(o.ID, t.stopped); err != nil {
		return err
	}
	return o.Main.KeepPaidChange(o.ID, change)
}

// priceOf is what a plan costs whoever takes it now, nil for one that is free.
func priceOf(p service.Plan) *pay.Price {
	if p.Sum.Amount <= 0 {
		return nil
	}
	return &pay.Price{ID: p.Price, Product: p.Product, Sum: p.Sum}
}

// offer is what a page that named something sends back, signed: which plan it was, when, and
// the key it is chosen with. Mark stands for all that the page named.
type offer struct {
	Organization, Plan, Key, Mark string
	At                            int64
}

// offerMark stands for what a page named: what is paid, what is noted, and what was chosen.
func (o *Organization) offerMark(t terms, chosen *pay.Price) string {
	noted, _ := json.Marshal(t.note == nil)
	all := []string{"offer", o.ID, strings.Join(sorted(pay.IDs(t.current())), " "), string(noted), strings.Join(sorted(pay.IDs(t.note)), " "),
		t.standing.PaidUntil.UTC().Format(time.RFC3339)}
	if chosen != nil {
		all = append(all, chosen.ID)
	}
	return flash.Mark(o.SecretKey, strings.Join(all, "\n"))
}

func sorted(all []string) []string {
	slices.Sort(all)
	return all
}

func (o *Organization) sealOffer(t terms, id string, price *pay.Price, key string, at time.Time) string {
	text, err := json.Marshal(offer{Organization: o.ID, Plan: id, Key: key, Mark: o.offerMark(t, price), At: at.Unix()})
	if err != nil {
		log.Printf("organization %s: %v", o.ID, err)
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(text) + "." + o.signed(text)
}

// signed is the signature of an offer. It is no cookie, and stands for nothing but this.
func (o *Organization) signed(offer []byte) string {
	return flash.Mark(o.SecretKey, "change\n"+string(offer))
}

// offerHolds says whether what was sent back is of a page of this plan or extra that names what
// holds now: an hour at most old, and of the month that runs.
func (o *Organization) offerHolds(sent string, t terms, id string, price *pay.Price) (offer, bool) {
	var made offer
	payload, signature, _ := strings.Cut(sent, ".")
	text, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil || !hmac.Equal([]byte(signature), []byte(o.signed(text))) || json.Unmarshal(text, &made) != nil {
		return made, false
	}
	now, at := o.Behind.now(), time.Unix(made.At, 0)
	return made, made.Organization == o.ID && made.Plan == id && made.Mark == o.offerMark(t, price) &&
		now.Sub(at) <= time.Hour && pay.NextPayment(at).Equal(pay.NextPayment(now))
}

// finish does what is left of a change that was chosen, after how the organization stands was
// read, in its turn. It says whether it asked Stripe to change something. taken gets the key of
// a change that Stripe has just taken: it stays noted until a look after that has succeeded, and
// the page says meanwhile that it is being confirmed.
func (b *Background) finish(ctx context.Context, organization string, night bool, taken *[]string) (wrote bool, err error) {
	// One that turns out to be made has its row again, and is finished below.
	found := b.findWatched(ctx, organization)
	read, err := b.o.Main.PaidChange(organization)
	if err != nil || read.Key == "" {
		return false, errors.Join(found, err)
	}
	kept, err := b.o.Main.Standing(organization)
	if err != nil {
		return false, err
	}
	// Each goes by itself: what one of them is refused keeps no other from its turn.
	failed := []error{found}
	for _, change := range append([]service.PaidChange{read}, read.Left...) {
		if change.Subscription != "" && change.Subscription != kept.Subscription && leftBehind(change) {
			failed = append(failed, b.o.Main.PaidChangeOver(organization, change.Key))
			continue
		}
		if change.Kind == service.ChangeUnread || change.Kind == service.ChangeDenied {
			continue
		}
		// The night looks at some of them also without that, and tries nothing that was put off: a
		// round has just tried what is due.
		if night {
			switch _, _, due, err := b.o.Main.ChangeTried(organization, change.Key); {
			case err != nil:
				failed = append(failed, err)
				continue
			case due.After(b.now()):
				continue
			}
		}
		did, err := b.finishOne(ctx, organization, kept, change, taken)
		forGood := refused(err) || errors.Is(err, errForGood)
		if errors.Is(err, errForGood) || errors.Is(err, errWaits) {
			err = nil
		}
		if ctx.Err() == nil {
			tried, off := b.putOffChange(organization, change, forGood)
			if !forGood { // what is refused for good waits for its night, with its news
				err = seldom(tried, err)
			}
			err = errors.Join(err, off)
		}
		wrote, failed = wrote || did, append(failed, err)
	}
	return wrote, errors.Join(failed...)
}

var (
	// errWaits is of a change of which nothing can be done until something happens at Stripe.
	errWaits = errors.New("it waits for Stripe")
	// errForGood is of one of which Stripe refuses what is left.
	errForGood = errors.New("refused by Stripe for good")
)

// finishOne is finish for one of them.
func (b *Background) finishOne(ctx context.Context, organization string, kept pay.Standing, change service.PaidChange, taken *[]string) (wrote bool, err error) {
	over := func() (bool, error) { return wrote, b.o.Main.PaidChangeOver(organization, change.Key) }
	// A choice is done at its own subscription, also where another one stands by now.
	of := cmp.Or(change.Subscription, kept.Subscription)
	if of == "" {
		return over()
	}
	sub, err := b.o.Till.Subscription(ctx, of)
	if errors.Is(err, pay.ErrMissing) {
		return over()
	}
	if err != nil {
		return false, err
	}
	if moved, err := b.another(organization, sub); err != nil || moved {
		return false, err
	}
	// When it was chosen, which what is noted for it says to Stripe.
	chosen, err := b.o.Main.ChangeAsked(organization, change.Key)
	if err != nil {
		return false, err
	}
	plans, err := b.o.Main.Plans()
	if err != nil {
		return false, err
	}
	// What was paid last counts: a choice that was made before a purchase gives way to it.
	if (change.Kind == service.ChangeLess || change.Kind == service.ChangeKeep) && b.now().Before(change.Turn) {
		// One that was to be noted while a bigger plan waited, which Prices says, had not taken
		// effect: that plan counts once it is paid, however long ago it was chosen.
		since := chosen
		if change.Prices != nil && !mending(change) {
			since = time.Time{}
		}
		if paid, is := boughtSince(sub, change, since); is {
			paid.Subscription = change.Subscription
			if paid.After, err = b.carried(paid.Prices, change.Before, change.Held); err != nil {
				return false, err
			}
			// Noted over what could not be closed, and paid after that.
			if change.Prices != nil && !mending(change) {
				givesWay(&paid, sub, chosen)
			}
			if err := b.o.Main.KeepPaidChange(organization, paid); err != nil {
				return false, err
			}
			change, wrote = paid, true
		}
	}
	// What Stripe says was bought by this wish is bought, whatever else has happened since and
	// wherever the row comes from.
	asked, made, paidAt := chosen, false, time.Time{}
	if change.Kind == service.ChangeMore {
		for _, p := range sub.Payments {
			if p.Change && p.Wish == change.Key && !pay.Gone(p) {
				made, paidAt = true, p.At
				if newer(p.Asked, asked) || newer(sub.NotedAsked, asked) {
					asked = p.Asked
				}
			}
		}
	}
	// What puts something back is over once Stripe has it as before and nothing of it is left to go
	// (putBack), however long that takes. One out of a copy has the prices and the note of then,
	// and is never done: undoPaidBack makes it anew from what there is now.
	if ofCopy := mending(change) && !change.CopiedAt.IsZero(); ofCopy || !made && !mending(change) && b.outdated(change, sub) {
		log.Printf("organization %s: a change of the plan out of a copy is dropped, since something newer may hold", organization)
		return over()
	}
	// One that was being put back and had its note still to write is the same after the turn: what
	// it wished is what the new month should have been.
	if change.Kind == service.ChangeLess && strings.HasPrefix(change.Key, undone) && sub.PaidUntil.Truncate(time.Second).After(change.Turn) {
		change.Kind = service.ChangeBack
	}
	switch change.Kind {
	case service.ChangeHeld:
		if b.now().Before(change.Turn) && sub.State != pay.Ended {
			return false, nil
		}
		return over()
	case service.ChangeBack:
		if sub.Waiting != nil {
			if sub, _, err = b.closeWaiting(ctx, sub); err != nil {
				return false, err
			}
			wrote = true
		}
		// What was bought since this was written down counts, and putting back by it would take that
		// away. The purchase takes the row's place, and what is noted gives way to it. What is still
		// to be put back after that, a later look writes down anew (undoPaidBack).
		since := sub
		since.Payments = slices.DeleteFunc(slices.Clone(sub.Payments), func(p pay.Payment) bool {
			return p.At.Before(chosen.Truncate(time.Second)) // Stripe tells the second alone
		})
		if paid, is := boughtSince(since, change, time.Time{}); is {
			paid.Subscription, paid.Before = change.Subscription, notedAt(sub)
			if paid.After, err = b.carried(paid.Prices, paid.Before, paid.Held); err != nil {
				return wrote, err
			}
			if err := b.o.Main.KeepPaidChange(organization, paid); err != nil {
				return wrote, err
			}
			// This ends: what takes the row's place is a purchase, which doesn't come back here.
			_, err := b.finishOne(ctx, organization, kept, paid, taken)
			return true, err
		}
		change, sub, err = b.putBack(ctx, organization, change, sub)
		if errors.Is(err, errWaits) {
			return false, err
		}
		if err != nil || change.Kind != service.ChangeLess {
			return err == nil, err
		}
		wrote = true
	}
	if change.Kind == service.ChangeLate {
		// Once what was noted for the next 1st has begun there is nothing left to tell.
		if change.After != nil && pay.SamePrices(sub.Prices, change.After) {
			return over()
		}
		return b.tellAndForget(change, organization, sub)
	}
	// The month of the choice has turned at Stripe: what is there is held against what was wanted.
	turned := !b.now().Before(change.Turn) && (sub.State == pay.Ended || sub.PaidUntil.After(change.Turn))
	// An end that is noted counts here from midnight, ten hours before Stripe ends anything: until
	// then it can still be asked to go on.
	if !turned && sub.State != pay.Active && sub.State != pay.Late {
		return over()
	}
	// What is asked from here on is of that moment: for a purchase, its own.
	ctx = pay.AskedAt(ctx, asked)
	has := notedAt(sub)
	want := change.After
	// A stop of an extra is of the extra alone: a bigger plan that was bought holds beside it.
	if change.Kind == service.ChangeLess && !mending(change) {
		if _, is := boughtSince(sub, change, time.Time{}); is {
			if moved, ok := (terms{plans: plans}).onPlan(want, change.Held, sub.Prices); ok {
				want = moved
			}
		}
	}
	if change.Kind == service.ChangeKeep && !turned { // of what Stripe has, never of an older copy here
		stopped, err := b.o.Main.StoppedExtras(organization)
		if err != nil {
			return false, err
		}
		want = keeping(terms{plans: plans, stopped: stopped}, sub.Prices, change.Before)
	}
	// never says that a bigger plan was not taken, and that nobody was asked to confirm it.
	never := false
	// Whether what is left is to note again what a bigger plan took away.
	back := change.Kind == service.ChangeOwed || change.Kind == service.ChangeRefused
	if change.Kind == service.ChangeRefused {
		want = change.Before
	}
	// What was bought is there also where what was noted beside it has begun since.
	bought := pay.SamePrices(sub.Prices, change.Prices) || change.After != nil && pay.SamePrices(sub.Prices, change.After)
	bought = bought || made
	// Nothing but what the row knows is ever taken away for a purchase: anything else that is
	// noted stays, by hand at Stripe or out of a copy, and so does the same noted since it was paid.
	// The prices of before the purchase, on a schedule from before it, are no choice: a refusal
	// leaves such a one, of which only this month moves with a purchase. It goes with that.
	leftOver := pay.SamePrices(has, change.Held) && !newer(sub.NotedAsked, asked)
	if change.Kind == service.ChangeMore && bought && !turned && has != nil && !sameNote(has, want) && !leftOver &&
		(!sameNote(has, change.Before) || newer(sub.NotedAsked, asked)) {
		// What is newer stays. One that was chosen before the purchase was there, and keeps the
		// plan of before it, is of its extras alone: it stays on the bigger plan.
		moved, ok := (terms{plans: plans}).onPlan(has, change.Held, sub.Prices)
		if !ok || !newer(sub.NotedAsked, asked) || !newer(paidAt, sub.NotedAsked) {
			return over()
		}
		want, ctx = moved, pay.AskedAt(ctx, sub.NotedAsked)
	}
	if change.Kind == service.ChangeMore && !bought {
		if sub.Waiting != nil && pay.SamePrices(sub.Waiting.Prices, change.Prices) {
			if until := endsBy(sub.Waiting.Until, change.Until); b.now().Before(until) {
				if change.Page == "" {
					change.Page, change.Until = sub.Waiting.Page, until
					return false, b.o.Main.KeepPaidChange(organization, change)
				}
				return false, nil
			}
		}
		// Of one that was just pressed, and that the bank was not asked about, nothing says yet
		// that Stripe won't have it: what was noted before is not noted over it.
		if change.Page == "" && sub.Waiting == nil && b.now().Before(change.Turn) {
			chosen, _, _, err := b.o.Main.ChangeTried(organization, change.Key)
			if err != nil || b.now().Sub(chosen) < stillOnItsWay {
				return false, err
			}
		}
		// Nothing is taken away at Stripe to buy something, so what was noted before is there still.
		// It is noted again only where it isn't: after a change that the former build asked for,
		// which took it away first, or one out of a backup.
		want, back = change.Before, true // refused, run out, or never asked
		never = change.Page == "" && sub.Waiting == nil
	}
	// A month that has turned at Stripe since makes it too late to note anything for that 1st:
	// what takes something away is noted for the next one, and nothing is brought back, so that
	// nothing costs more that nobody confirmed.
	var missed service.PaidChange // what to tell of, once what can be done is done
	if turned {
		wish, has := want, sub.Prices
		switch {
		case change.Kind == service.ChangeMore && bought && wish == nil:
			wish = change.Prices
		case wish == nil:
			wish = change.Held
		}
		if sub.State == pay.Ended {
			has = nil
		}
		if pay.SamePrices(wish, has) {
			return over()
		}
		want = less(terms{plans: plans}, has, wish)
		if pay.SamePrices(want, has) {
			want = nil
		}
		back = false
		missed = change
		missed.Kind, missed.Page, missed.Before, missed.Held, missed.After, missed.CopiedAt = service.ChangeLate, "", wish, has, want, time.Time{}
		if sub.State == pay.Ended || want == nil {
			if err := b.o.Main.KeepPaidChange(organization, missed); err != nil {
				return false, err
			}
			return b.tellAndForget(missed, organization, sub)
		}
	}
	// Something else than what waits for the bank is wanted. That is closed before anything is
	// noted: a note sends the prices of this month, and would take away what was paid meanwhile.
	// Where it can't be closed and the month turns soon, noting it is what drops it.
	unclosed := false
	if w := sub.Waiting; w != nil {
		chosenHere := (change.Kind == service.ChangeLess || change.Kind == service.ChangeKeep) && !mending(change)
		// Written first: the closing may get no answer, and the plan may be paid before the next look.
		if chosenHere {
			change.Prices = w.Prices
			if err := b.o.Main.KeepPaidChange(organization, change); err != nil {
				return wrote, err
			}
		}
		now, paid, err := b.closeWaiting(ctx, sub)
		switch {
		case err != nil && !b.turnsSoon(sub):
			return wrote, err
		case err != nil:
			log.Printf("organization %s: what waits for the bank is not closed, and what was chosen is noted: %v", organization, err)
			unclosed = true
		case paid: // what was paid last counts: it is all looked at again, as things stand now
			// This ends: it is done only where what waited turned out to be paid for, and nothing of
			// that waits again.
			_, err := b.finishOne(ctx, organization, kept, change, taken)
			return true, err
		default:
			// One that began to wait since is newer than this choice and takes its place: noting
			// this would go over it.
			if next := now.Waiting; chosenHere && next != nil && next.Wish != "" && next.Wish != w.Wish {
				after, err := b.carried(next.Prices, change.Before, change.Held)
				if err != nil {
					return true, err
				}
				return true, b.o.Main.KeepPaidChange(organization, service.PaidChange{Key: next.Wish, Kind: service.ChangeMore, Prices: next.Prices,
					After: after, Before: change.Before, Held: change.Held, Turn: change.Turn, Until: next.Until, Page: next.Page, Subscription: change.Subscription})
			}
			sub, wrote = now, true
		}
	}
	// What is noted already and was chosen again since is noted once more, so that it counts
	// from then: a purchase that was asked for before it and is taken late doesn't undo it.
	again := change.Kind != service.ChangeMore && !mending(change) && has != nil && newer(asked, sub.NotedAsked)
	switch {
	case want == nil:
		if unclosed || has != nil {
			wrote, err = true, b.o.Till.KeepAsIs(ctx, change.Key, sub.ID)
		}
	case len(want) == 0:
		if unclosed || again || has == nil || len(has) > 0 {
			wrote, err = true, b.o.Till.CancelAtEnd(ctx, change.Key, sub.ID)
		}
	case unclosed || again || has == nil || !pay.SamePrices(has, want):
		wrote, err = true, b.o.Till.ChangeLater(ctx, change.Key, sub.ID, pay.IDs(want))
	}
	// What Stripe won't do is not asked for again, but what was noted before a bigger plan is.
	refused := errors.Is(err, pay.ErrRequest) || errors.Is(err, pay.ErrNotActive) || errors.Is(err, pay.ErrChanged) || errors.Is(err, pay.ErrMissing)
	if err != nil && !refused {
		return wrote, err
	}
	if refused {
		log.Printf("organization %s: the change that was chosen: %v", organization, err)
	}
	// What was paid last counts: something may have been bought as this choice was refused, or
	// noted over what could not be closed. Then it is a purchase, and not a choice that failed.
	if (refused || wrote && unclosed) && !turned && (change.Kind == service.ChangeLess || change.Kind == service.ChangeKeep) {
		now, err := b.o.Till.Subscription(ctx, sub.ID)
		if err != nil {
			return wrote, err
		}
		// What was refused never took effect, so any purchase since the choice counts; but what puts
		// something back gives way only to one that was chosen after it.
		since := time.Time{}
		if mending(change) {
			since = chosen
		}
		if paid, is := boughtSince(now, change, since); is {
			paid.Subscription = change.Subscription
			if paid.After, err = b.carried(paid.Prices, change.Before, change.Held); err != nil {
				return wrote, err
			}
			switch {
			case !mending(change):
				givesWay(&paid, now, chosen)
			case !refused: // what was just noted is what the row knows, and gives way to it
				paid.Before = want
			}
			if err := b.o.Main.KeepPaidChange(organization, paid); err != nil {
				return wrote, err
			}
			// This ends: a purchase does not come back here. The standing is asked for again.
			_, err = b.finishOne(ctx, organization, kept, paid, taken)
			return true, err
		}
	}
	// What was bought stands. A note that should have gone with it and is still there is tried
	// again up to the turn, and whoever runs the service is told once.
	if change.Kind == service.ChangeMore && bought && !turned && (refused || wrote) {
		gone := !refused
		if gone {
			now, err := b.o.Till.Subscription(ctx, sub.ID)
			if err != nil {
				return wrote, err
			}
			gone = sameNote(notedAt(now), want)
		}
		if !gone {
			b.once("formward.unreplaced/"+organization+"/"+change.Key, func() bool {
				return b.toRunner("the email about what was noted and stays", stillNotedEmail(organization))
			})
			if refused {
				return wrote, errForGood
			}
			return wrote, nil
		}
	}
	// What Stripe doesn't sell isn't waited for. The owner reads that it couldn't be done: at
	// once where they pressed just now, and else when one comes. Only a note that would have
	// something new hold sells: what only takes away is told as any refusal is.
	if errors.Is(err, pay.ErrNotSold) && change.Kind == service.ChangeLess && !turned && sells(want, slices.Concat(sub.Prices, sub.Next)) {
		b.notSold(ctx, slices.Concat(sub.Prices, sub.Next), want)
		// What Stripe had noted stands: a refusal takes nothing away. What was chosen before
		// and Stripe hasn't got yet is still to be noted.
		if before := change.Before; before != nil && !sameNote(notedAt(sub), before) {
			if len(before) == 0 {
				err = b.o.Till.CancelAtEnd(ctx, change.Key, sub.ID)
			} else {
				err = b.o.Till.ChangeLater(ctx, change.Key+"/before", sub.ID, pay.IDs(before))
			}
			// Where that is refused too, what was chosen comes to nothing with it: nothing is
			// waited for, the owner reads so, and whoever runs the service is told.
			if errors.Is(err, pay.ErrRequest) {
				return wrote, b.deny(organization, change)
			}
			if err != nil {
				return wrote, err
			}
		}
		return wrote, b.denied(organization, change)
	}
	if back && want != nil && (refused || wrote) {
		taken := !refused
		if taken {
			now, err := b.o.Till.Subscription(ctx, sub.ID)
			if err != nil {
				return wrote, err
			}
			taken = sameNote(notedAt(now), want)
		}
		if !taken {
			if err := b.owe(organization, change, want); err != nil || !refused {
				return wrote, err
			}
			return wrote, errForGood
		}
	}
	if refused && change.Kind != service.ChangeRefused && !(change.Kind == service.ChangeMore && bought) {
		return wrote, b.deny(organization, change)
	}
	if change.Kind == service.ChangeRefused && !turned { // until an owner has read it
		change.Kind, change.Page, change.CopiedAt = service.ChangeUnread, "", time.Time{}
		return wrote, b.o.Main.KeepPaidChange(organization, change)
	}
	if !turned {
		if never { // until an owner has read it, which the press that is still there does at once
			return wrote, b.denied(organization, change)
		}
		if wrote {
			*taken = append(*taken, change.Key)
			return wrote, nil
		}
		return over()
	}
	if err := b.o.Main.KeepPaidChange(organization, missed); err != nil {
		return wrote, err
	}
	did, err := b.tellAndForget(missed, organization, sub)
	return wrote || did, err
}

// closeWaiting closes what waits for the bank, and gives how the subscription stands once that
// can't be paid any more, and whether it was paid all the same.
func (b *Background) closeWaiting(ctx context.Context, sub pay.Subscription) (now pay.Subscription, paid bool, err error) {
	w := sub.Waiting
	if err := b.o.Till.DropWaiting(ctx, sub.ID, w.Wish); err != nil {
		return sub, false, err
	}
	if now, err = b.o.Till.Subscription(ctx, sub.ID); err != nil {
		return sub, false, err
	}
	paid = pay.SamePrices(now.Prices, w.Prices) || w.Wish != "" &&
		slices.ContainsFunc(now.Payments, func(p pay.Payment) bool { return p.Change && p.Wish == w.Wish && !pay.Gone(p) })
	return now, paid, nil
}

// givesWay has what is noted give way to this purchase, where this choice noted it, or tried to:
// it is no newer than the choice. The purchase then counts from the choice's moment.
func givesWay(paid *service.PaidChange, sub pay.Subscription, chosen time.Time) {
	if !newer(sub.NotedAsked, chosen) {
		paid.Asked, paid.Before = chosen, notedAt(sub)
	}
}

// turnsSoon says that the month turns at Stripe within unclosedHours.
func (b *Background) turnsSoon(sub pay.Subscription) bool {
	return sub.PaidUntil.Sub(b.now()) < unclosedHours
}

// tellAndForget sends what is left to tell of a change that came too late, and forgets it.
func (b *Background) tellAndForget(change service.PaidChange, organization string, sub pay.Subscription) (wrote bool, err error) {
	done, err := b.tellMissed(change, organization, sub)
	if err != nil || !done {
		return false, err
	}
	return false, b.o.Main.PaidChangeOver(organization, change.Key)
}

// sells says whether want has a price that isn't in has, which is what is paid and what is noted.
func sells(want, has []pay.Price) bool {
	ids := pay.IDs(has)
	return slices.ContainsFunc(want, func(one pay.Price) bool { return !slices.Contains(ids, one.ID) })
}

// less is what can still be noted of a wish once what it was to take the place of has begun: of
// what there is, nothing that the wish does without, and the cheaper plan of the two. Empty says
// that nothing is paid from the next 1st on.
func less(t terms, has, wish []pay.Price) []pay.Price {
	out := []pay.Price{}
	for _, one := range has {
		if _, is := t.planFor(one); !is {
			if hasProduct(wish, one.Product) {
				out = append(out, one)
			}
			continue
		}
		for _, wanted := range wish {
			if _, is := t.planFor(wanted); !is {
				continue
			}
			if wanted.Sum.Amount < one.Sum.Amount {
				out = append(out, wanted)
			} else {
				out = append(out, one)
			}
		}
	}
	return out
}

// isIn says that the bigger plan or the extra of a change is what is there.
func isIn(c service.PaidChange, has []pay.Price) bool {
	return c.Kind == service.ChangeMore && pay.SamePrices(has, c.Prices)
}

// boughtSince is the purchase that was chosen after a choice, and paid: more is paid than what was
// there then, and a paid change brought it. It is as the row of that purchase was, with which the
// note from before it goes.
func boughtSince(sub pay.Subscription, c service.PaidChange, chosen time.Time) (service.PaidChange, bool) {
	held := pay.IDs(c.Held)
	for _, p := range sub.Payments {
		if p.Change && p.Wish != "" && !pay.Gone(p) && newer(p.Asked, chosen) && p.Until.Truncate(time.Second).Equal(c.Turn) &&
			slices.ContainsFunc(pay.IDs(p.Prices), func(id string) bool { return !slices.Contains(held, id) && slices.Contains(pay.IDs(sub.Prices), id) }) {
			return service.PaidChange{Key: p.Wish, Asked: p.Asked, Kind: service.ChangeMore, Prices: sub.Prices, Before: c.Before, Held: c.Held, Turn: c.Turn, Until: c.Until}, true
		}
	}
	return service.PaidChange{}, false
}

// carried is what stays noted beside a purchase of these prices, where this was noted before it
// while these were paid: an extra that was to stop still does. Nil where nothing is.
func (b *Background) carried(prices, before, held []pay.Price) ([]pay.Price, error) {
	if len(before) == 0 {
		return nil, nil
	}
	plans, err := b.o.Main.Plans()
	if err != nil {
		return nil, err
	}
	t := terms{plans: plans}
	isPlan := func(p pay.Price) bool { _, is := t.planFor(p); return is }
	stays, plan := slices.Clone(before), false
	for _, one := range prices {
		if !hasProduct(held, one.Product) {
			plan = plan || isPlan(one)
			if !hasProduct(stays, one.Product) { // what was noted may have it already
				stays = append(stays, one)
			}
		}
	}
	// An extra that is bought beside a smaller plan leaves that one noted.
	if !plan && slices.ContainsFunc(before, isPlan) {
		if pay.SamePrices(stays, prices) {
			return nil, nil
		}
		return stays, nil
	}
	return keeping(t, prices, stays), nil
}

// onPlan is this note on the plan of now, where the plan that it keeps is the one that was held
// before something bigger was bought: what it does is stop extras, which holds beside that.
func (t terms) onPlan(note, held, now []pay.Price) ([]pay.Price, bool) {
	planIn := func(all []pay.Price) int {
		return slices.IndexFunc(all, func(p pay.Price) bool { _, is := t.planFor(p); return is })
	}
	was, keeps, is := planIn(held), planIn(note), planIn(now)
	if was < 0 || keeps < 0 || is < 0 || note[keeps].Product != held[was].Product || now[is].Product == held[was].Product {
		return nil, false
	}
	out := slices.Clone(note)
	out[keeps] = now[is]
	return out, true
}

// notedAt is what Stripe has noted: nil for nothing, empty for an end. An end that was noted by
// hand for after the paid month is none of this month's.
func notedAt(sub pay.Subscription) []pay.Price {
	switch {
	case !sub.EndsAt.IsZero() && !sub.EndsAt.After(sub.PaidUntil):
		return []pay.Price{}
	case !sub.NextAt.IsZero():
		return append([]pay.Price{}, sub.Next...)
	}
	return nil
}

// wished is what is wanted from the 1st on: what a change that waits says, and Stripe's note
// only where none does.
func wished(c service.PaidChange, stripes []pay.Price) []pay.Price {
	switch {
	case c.Key == "" || c.Kind == service.ChangeDenied:
		return stripes
	// While the bank waits, and after its no, what was chosen before still counts.
	case forBank(c) || c.Kind == service.ChangeRefused || c.Kind == service.ChangeUnread:
		return c.Before
	case c.Kind == service.ChangeBack && !c.NextFrom.IsZero():
		return c.Later
	}
	return c.After
}

// begun says that what was noted has come at now: by what Stripe had noted, unless what waits
// is of a later month, or by what waits, between midnight and Stripe's turn.
func begun(c service.PaidChange, kept pay.Standing, now time.Time) bool {
	waits := c.Key != ""
	if waits && pay.Turning(c.Turn, now) {
		return true
	}
	return !kept.NextAt.IsZero() && !now.Before(kept.NextAt) && !(waits && pay.MonthBegins(c.Turn).After(kept.NextAt))
}

// done says that Stripe has noted what was wanted, or has it already where its month is just
// beginning.
func (t terms) done(want []pay.Price) bool {
	return sameNote(t.stripes, want) || want != nil && t.stripes == nil && pay.SamePrices(t.current(), want)
}

// putBack has Stripe take what was there before a change that was paid back, and gives back the
// change as it is to be gone on with: a ChangeLess where something is to be noted for the 1st,
// ChangeHeld where Stripe takes the former price only for the 1st, and else the zero one, with
// which all is done. It was noted before it began, so that a stop at any step goes on.
func (b *Background) putBack(ctx context.Context, organization string, change service.PaidChange, sub pay.Subscription) (service.PaidChange, pay.Subscription, error) {
	done := func() (service.PaidChange, pay.Subscription, error) {
		return service.PaidChange{}, sub, b.o.Main.PaidChangeOver(organization, change.Key)
	}
	if sub.PaidUntil.Truncate(time.Second).After(change.Turn) {
		return b.putBackTurned(ctx, organization, change, sub)
	}
	if sub.State != pay.Active {
		return done()
	}
	prices, err := b.beside(sub.Prices, change, change.Prices)
	if err != nil {
		return change, sub, err
	}
	err = b.linesStay(ctx, organization, sub, prices, b.o.Till.PutBack(ctx, change.Key, sub.ID, pay.IDs(prices)))
	if refused(err) {
		log.Printf("organization %s: the former plan is noted for the 1st: %v", organization, err)
		return change, sub, b.hold(ctx, organization, forThe1st(change), sub)
	}
	if err != nil {
		return change, sub, err
	}
	if change = forThe1st(change); change.After == nil {
		return done()
	}
	change.Kind = service.ChangeLess
	if err := b.o.Main.KeepPaidChange(organization, change); err != nil {
		return change, sub, err
	}
	sub, err = b.o.Till.Subscription(ctx, sub.ID)
	return change, sub, err
}

// current is the one of this subscription among c and what is left beside it, and the zero one
// where there is none: what is kept of another has no part in what stands.
func current(c service.PaidChange, subscription string) service.PaidChange {
	for _, one := range append([]service.PaidChange{c}, c.Left...) {
		if one.Subscription == "" || one.Subscription == subscription {
			return one
		}
	}
	return service.PaidChange{}
}

// mending says that months may still owe something by this row.
func mending(c service.PaidChange) bool {
	return c.Kind == service.ChangeBack || c.Kind == service.ChangeLess && strings.HasPrefix(c.Key, undone)
}

// leftBehind says of a choice for a subscription that another one has taken the place of that
// nothing of it is to be done any more. What is owed still is, what there is to tell of, and an
// end that Stripe has yet to hear of.
func leftBehind(c service.PaidChange) bool {
	return !mending(c) && c.Kind != service.ChangeLate && !(pending(c) && c.EndsAll())
}

// monthShould is what the month that ends then should be for by a change that is put back.
func monthShould(c service.PaidChange, until time.Time) []pay.Price {
	switch {
	case c.Later != nil && until.Truncate(time.Second).After(c.NextFrom):
		return c.Later
	case c.After != nil:
		return c.After
	}
	return c.Prices
}

// movedOn is c with next wished for the 1st to. The month that was wished for before has then
// come: should is what it should be for, and what is older is before it.
func movedOn(c service.PaidChange, should, next []pay.Price, to time.Time) service.PaidChange {
	if !c.NextFrom.IsZero() {
		c.After, c.Turn = should, c.NextFrom
	}
	c.Later, c.NextFrom = next, to.Truncate(time.Second)
	return c
}

// forThe1st is a change that is put back once all that is left of it is what is wished for the
// next 1st, which is then what it wants after its turn.
func forThe1st(c service.PaidChange) service.PaidChange {
	if !c.NextFrom.IsZero() {
		c.After, c.Turn = c.Later, c.NextFrom
		c.Later, c.NextFrom = nil, time.Time{}
	}
	return c
}

// drafted is how long after the turn an invoice of a month that isn't known to be charged is
// still waited for, once the plan has ended.
const drafted = 3 * 24 * time.Hour

// putBackTurned is putBack once Stripe has turned the month. What a month should have been is
// what was wished for it, else what was there before the change. Stripe is set to what the
// running one should be from its start, or the plan ended, and what the months were charged
// beyond theirs goes back. An invoice that isn't paid yet says nothing of that: the change stays
// noted until it is. What is wished for the next 1st is in Later: it is noted again once the
// month is mended, since putting back takes every note away.
func (b *Background) putBackTurned(ctx context.Context, organization string, change service.PaidChange, sub pay.Subscription) (service.PaidChange, pay.Subscription, error) {
	defer b.tellNoted() // what is noted as left, of all months at once
	done := func() (service.PaidChange, pay.Subscription, error) {
		return service.PaidChange{}, sub, b.o.Main.PaidChangeOver(organization, change.Key)
	}
	should := monthShould(change, sub.PaidUntil)
	if len(should) == 0 && sub.State != pay.Ended {
		if err := b.endSubscription(ctx, unpaidKey(sub.ID), organization, sub.ID); err != nil {
			return change, sub, err
		}
	}
	charged := false
	for _, p := range sub.Payments {
		if p.Change || !p.Until.After(change.Turn) {
			continue
		}
		charged = true
		ended := len(should) == 0 || sub.State == pay.Ended
		if _, err := b.giveBackBeyond(ctx, organization, sub.ID, p, monthShould(change, p.Until), ended); err != nil {
			return change, sub, err
		}
	}
	over := len(should) == 0 || sub.State == pay.Ended
	// What Stripe has noted for the next 1st is kept before anything takes it away. So is that
	// the month which was wished for has come: what is chosen from now on is for the one after.
	if came := !change.NextFrom.IsZero() && sub.PaidUntil.Truncate(time.Second).After(change.NextFrom); !over && (came || change.NextFrom.IsZero()) {
		change = movedOn(change, should, pay.WishWithout(notedAt(sub), sub.Prices, should, sub.Payments), sub.PaidUntil)
		if err := b.o.Main.KeepPaidChange(organization, change); err != nil {
			return change, sub, err
		}
	}
	switch {
	case over && (charged || !b.now().Before(change.Turn.Add(drafted))):
		return done()
	case over || sub.State != pay.Active:
		if charged {
			return change, sub, nil
		}
		return change, sub, errWaits
	}
	prices, err := b.beside(sub.Prices, change, should)
	if err != nil {
		return change, sub, err
	}
	err = b.linesStay(ctx, organization, sub, prices, b.o.Till.PutBack(ctx, change.Key, sub.ID, pay.IDs(prices)))
	if refused(err) {
		log.Printf("organization %s: the former plan is noted for the 1st: %v", organization, err)
		change.Prices, change.After = should, nil
		return change, sub, b.hold(ctx, organization, forThe1st(change), sub)
	}
	if err != nil || !charged {
		return change, sub, err
	}
	if change.Later == nil {
		return done()
	}
	change.Kind, change.Prices = service.ChangeLess, should
	change = forThe1st(change)
	if err := b.o.Main.KeepPaidChange(organization, change); err != nil {
		return change, sub, err
	}
	sub, err = b.o.Till.Subscription(ctx, sub.ID)
	return change, sub, err
}

// hold notes for the 1st what Stripe won't have at once.
func (b *Background) hold(ctx context.Context, organization string, change service.PaidChange, sub pay.Subscription) (err error) {
	want := change.After
	if want == nil {
		want = change.Prices
	}
	if len(want) == 0 {
		err = b.o.Till.CancelAtEnd(ctx, change.Key, sub.ID)
	} else {
		err = b.o.Till.ChangeLater(ctx, change.Key, sub.ID, pay.IDs(want))
	}
	if err != nil {
		return err
	}
	change.Kind, change.After = service.ChangeHeld, want
	return b.o.Main.KeepPaidChange(organization, change)
}
