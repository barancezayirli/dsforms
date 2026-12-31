package hosted

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/ratelimit"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
)

// Till is what the service asks of Stripe. *stripepay.Client is one.
type Till interface {
	Catalogue(ctx context.Context) ([]pay.Product, error)
	News(body io.Reader, signature string) (pay.News, error)
	// Subscription is how one stands, and Subscriptions those of a customer, or of all where it
	// is "": one page of Stripe's list, with where the next one begins.
	Subscription(ctx context.Context, id string) (pay.Subscription, error)
	Subscriptions(ctx context.Context, customer, after string) (some []pay.Subscription, next string, err error)
	// GoneBack are the customers of which money went back or is disputed since then.
	GoneBack(ctx context.Context, since time.Time) ([]string, error)
	// PaidSince is one page of the invoices that are paid, down to those made before since.
	PaidSince(ctx context.Context, since time.Time, after string) (some []pay.Paid, next string, err error)
	// Unnamed are those of a customer that name no organization, which Subscriptions leaves out.
	Unnamed(ctx context.Context, customer string) ([]pay.Subscription, error)
	// Payer is the customer of a payment, for news that names nothing else.
	Payer(ctx context.Context, payment string) (string, error)
	// Customer is who an organization is there, made where it isn't yet. Checkout opens a payment
	// page, the same one for the same key, and ends with pay.PaidAlready where that was paid.
	// EndCheckout has a page paid no more, and says whether it was before. ReadCheckout only
	// says how it stands.
	Customer(ctx context.Context, key, organization, email string) (string, error)
	Checkout(ctx context.Context, key string, order pay.Order) (pay.Page, error)
	EndCheckout(ctx context.Context, page string) (pay.PageEnd, error)
	ReadCheckout(ctx context.Context, page string) (pay.PageEnd, error)
	// Preview is what it costs to have these prices from now on, and Change has them hold for the
	// sum of that moment. ChangeLater and CancelAtEnd note for the next 1st what holds then, or
	// that nothing does, each in the place of whatever was noted, and KeepAsIs takes it back.
	// CardPage is where a customer changes the card.
	Preview(ctx context.Context, subscription string, prices []string) (pay.Preview, error)
	Change(ctx context.Context, wish, subscription string, prices []string, at time.Time) (pay.Result, error)
	ChangeLater(ctx context.Context, key, subscription string, prices []string) error
	CancelAtEnd(ctx context.Context, key, subscription string) error
	KeepAsIs(ctx context.Context, key, subscription string) error
	// DropWaiting closes the change of this wish that waits for the bank, so that it can't be
	// paid any more.
	DropWaiting(ctx context.Context, subscription, wish string) error
	// PutBack has these prices hold again for no money, after a change that was paid back.
	PutBack(ctx context.Context, key, subscription string, prices []string) error
	CardPage(ctx context.Context, customer, back string) (string, error)
	EndNow(ctx context.Context, key, subscription string) error
	// Pause has the bills of the months be void, for a suspension of that moment, and GoOn has them charged again from the next one on. GoOn is
	// pay.ErrNotYet as long as the bill of a paused month would still be charged by it.
	Pause(ctx context.Context, subscription string, since time.Time) error
	GoOn(ctx context.Context, subscription string) error
	// PayAgain has an open invoice tried once more, with the card of the plan. StopTries has
	// Stripe itself try it no more.
	PayAgain(ctx context.Context, key, invoice string) (pay.Result, error)
	StopTries(ctx context.Context, key, invoice string) error
	PayBack(ctx context.Context, key, invoice string) (pay.Money, error)
	// TakeBack undoes on the customer's balance what an invoice that took no money did to it, once.
	TakeBack(ctx context.Context, key, invoice string) error
	// Invoices are all of a customer, the newest first. Receipts is the address that the receipts
	// go to, and SendReceipts has them go to another one.
	Invoices(ctx context.Context, customer string) ([]pay.Invoice, error)
	Receipts(ctx context.Context, customer string) (email string, err error)
	SendReceipts(ctx context.Context, customer, email string) error
	// PayBackPart gives back so much that this sum has come back in all.
	PayBackPart(ctx context.Context, key, invoice string, inAll pay.Money) (pay.Money, error)
}

// atTill is what a Background knows of its own of Stripe.
type atTill struct {
	// turn has one look at Stripe wait for the other, so that the older answer is never the
	// one that stays. It is a channel of one, and not a sync.Mutex, for the reason of
	// mailNote.held. What stands below it is of whoever has the turn.
	turn chan struct{}
	// read says that this program has read what is sold since it started.
	read bool
	// seen is what the last look found wrong there, and again that one of it was new then: what
	// one look alone has seen may be half of a change, so it is looked at once more.
	seen  map[string]bool
	again bool
	// untold is what two looks found wrong and whoever runs the service wasn't told of yet.
	untold []pay.Mistake
	// untaxed are the products that the last look found without a tax code. The email about
	// what is wrong names them, so a page that is refused for one is not told of by itself.
	untaxed map[string]bool
	// nobody has one telling of a subscription for nobody wait for the other (nobody.go).
	nobody chan struct{}
	// ended says that a first look has ended, and with it whether somebody can sign up.
	ended bool
	// refusing says that the log has said that news was refused, since the last one that was
	// taken: who sends false ones writes no line for each.
	refusing atomic.Bool
	// noted says that something was noted for the runner since tellNoted last looked.
	noted atomic.Bool
	// leftWith has, of each owner who is at Stripe's page of the card, the payment that was
	// missing as it was kept then, a service.Missing. It is read once. After a restart nothing is said of the new card.
	leftWith sync.Map

	// news has one going through Stripe's news of customers wait for the other, and warning
	// one email about a trouble for the other. Both are channels of one, as turn is.
	news, warning chan struct{}
	// looks are the turns of the organizations that are looked at, and lostSince is when
	// Stripe first said of each that it has no such subscription. Both under Background.mu.
	looks map[string]*orgTurn
	// pages and asking bound what the loads of pages ask Stripe (page_asks.go).
	pages     *ratelimit.Limiter
	asking    map[string]*orgTurn
	lostSince map[string]time.Time
	// failedAt is when asking about each failed last, for the turns of the news. letting are those whose waiting is to be let in, and lettingIn how many are at
	// it. All under Background.mu.
	failedAt  map[string]time.Time
	letting   []service.Look
	lettingIn int
}

// TakeNews answers POST /stripe/news: 200 once the news is noted, and it is then looked at
// beside the answer. What isn't proven is refused, and leaves nothing behind.
func (b *Background) TakeNews(w http.ResponseWriter, r *http.Request) {
	if b.o.Till == nil {
		http.NotFound(w, r)
		return
	}
	news, err := b.o.Till.News(r.Body, r.Header.Get("Stripe-Signature"))
	if err != nil {
		// A body that broke off says nothing of the secret.
		if errors.Is(err, pay.ErrNotProven) && b.till.refusing.CompareAndSwap(false, true) {
			log.Printf("Stripe: news was refused: %v. Is STRIPE_WEBHOOK_SECRET that of this address? The next ones are refused without a line", err)
		}
		status := http.StatusBadRequest
		if errors.Is(err, pay.ErrTooLong) {
			status = http.StatusRequestEntityTooLarge
		}
		http.Error(w, "refused", status)
		return
	}
	b.till.refusing.Store(false)
	// News of a customer that names no organization is another product's on the same account,
	// unless the customer is kept here: it is forgotten before anything is written or asked.
	if news.Kind == "customer.updated" && news.Organization == "" {
		kept, err := b.o.Main.KeepsCustomer(news.Customer)
		if err != nil {
			log.Printf("Stripe: %v", err)
			http.Error(w, "try again", http.StatusServiceUnavailable)
			return
		}
		if !kept {
			news.About = pay.Nothing
		}
	}
	if news.About != pay.Nothing {
		// Stripe tells it again where it isn't answered 200.
		if err := b.o.Main.NoteNews(news); err != nil {
			log.Printf("Stripe: %v", err)
			http.Error(w, "try again", http.StatusServiceUnavailable)
			return
		}
		select {
		case b.told <- struct{}{}:
		default:
		}
	}
	w.WriteHeader(http.StatusOK)
}

// LookAtStripe reads what is sold where there is a reason to: this program hasn't read it since
// it started, or news came of it since, or the last look found something wrong that was new.
// And it tells whoever runs the service of each mistake that two looks found and they weren't
// told of yet. Then it looks at each organization that news of a customer is about. It does
// nothing where Stripe isn't set up. Last it sends what is owed to whoever runs the service.
func (b *Background) LookAtStripe(ctx context.Context) {
	b.soldAtStripe(ctx, false)
	b.newsAtStripe(ctx)
	b.atStripe(ctx, b.lookAtDeeds)
	b.tellByHand() // not of the round, which reads the notes once
}

// soldAtStripe is the first half of LookAtStripe, which with anyway reads without a reason, as
// the round does. It is also where what is past is dropped from memory (await.go), Stripe set
// up or not.
func (b *Background) soldAtStripe(ctx context.Context, anyway bool) {
	b.dropPast()
	b.atStripe(ctx, func(ctx context.Context) { b.readSold(ctx, anyway) })
}

// newsAtStripe is the other half.
func (b *Background) newsAtStripe(ctx context.Context) {
	b.atStripe(ctx, func(ctx context.Context) {
		if !b.o.Work.Stopped() {
			b.lookAtCustomers(ctx)
		}
	})
}

// atStripe does something that asks Stripe, unless a stop has begun.
func (b *Background) atStripe(ctx context.Context, do func(context.Context)) {
	if b.o.Till == nil {
		return
	}
	done, ok := b.o.Work.Round("")
	if !ok {
		return
	}
	defer done()
	ctx, cancel := b.endedByStop(ctx)
	defer cancel()
	do(ctx)
}

// readSold reads what is sold, in its turn.
func (b *Background) readSold(ctx context.Context, anyway bool) {
	select {
	case b.till.turn <- struct{}{}:
	case <-b.o.Work.Stopping():
		return
	}
	defer func() { <-b.till.turn }()
	err := b.takeOver(ctx, anyway)
	if err != nil && b.o.Work.Stopped() { // that has not failed: the next start looks
		return
	}
	// Said once, until it is another reason or has worked again.
	b.say("Stripe: what is sold couldn't be taken over, and stays as it was", "", err)
	b.sayWhoCanSignUp()
	b.tellMistakes()
	b.endForNobody(ctx)
}

// sayWhoCanSignUp says once, when the first look has ended, that nobody can. At a first start
// there is no first plan before that, which is no news.
func (b *Background) sayWhoCanSignUp() {
	if b.till.ended {
		return
	}
	b.till.ended = true
	switch _, err := b.o.Main.FirstPlan(); {
	case errors.Is(err, service.ErrNotOpen):
		log.Print(`there is no first plan yet, so nobody can sign up: it comes from the plan set up in Stripe with first=yes, and "formward plan check" says what is wrong there`)
	case err != nil:
		log.Print(err)
	}
}

// takeOver reads what is sold and has it hold, or keeps what is wrong with it. The news is
// read before Stripe is asked, and only that news is looked at then: what comes meanwhile is a
// reason to ask again.
func (b *Background) takeOver(ctx context.Context, anyway bool) error {
	news, err := b.o.Main.NewsToLookAt(pay.TheProducts)
	if err != nil {
		return err
	}
	if !anyway && b.till.read && !b.till.again && len(news) == 0 {
		return nil
	}
	products, err := b.o.Till.Catalogue(ctx)
	if err != nil {
		return err
	}
	list, mistakes := pay.ReadCatalogue(products)
	turned, err := b.o.Main.Turned(list)
	if err != nil {
		return err
	}
	if mistakes = append(mistakes, turned...); len(mistakes) == 0 {
		if err := b.o.Main.TakeCatalogue(list); err != nil {
			return err
		}
	}
	untold, err := b.o.Main.KeepMistakes(mistakes)
	if err != nil {
		return err
	}
	b.seenTwice(mistakes, untold)
	b.till.untaxed = map[string]bool{}
	for _, one := range mistakes {
		if one.Setting == pay.SettingTaxCode {
			b.till.untaxed[one.Product] = true
		}
	}
	ids := make([]string, len(news))
	for i, one := range news {
		ids[i] = one.ID
	}
	if err := b.o.Main.NewsLookedAt(ids...); err != nil {
		return err
	}
	b.till.read = true
	return nil
}

// seenTwice takes what a look found wrong: of untold, those that the look before found too are
// now to be told.
func (b *Background) seenTwice(found, untold []pay.Mistake) {
	key := func(one pay.Mistake) string { return one.Product + "\n" + one.String() }
	seen, fresh := map[string]bool{}, false
	for _, one := range found {
		seen[key(one)] = true
		fresh = fresh || !b.till.seen[key(one)]
	}
	b.till.untold = slices.DeleteFunc(untold, func(one pay.Mistake) bool { return !b.till.seen[key(one)] })
	b.till.seen, b.till.again = seen, fresh
	if fresh { // the log has their number alone: somebody typed what is in them
		things := fmt.Sprintf("are %d things", len(found))
		if len(found) == 1 {
			things = "is 1 thing"
		}
		log.Printf(`Stripe: there %s to mend in Stripe before what is sold there is taken over: "formward plan check" names them`, things)
	}
}

// mostNamed is how many mistakes one email names.
const mostNamed = 50

// tellMistakes writes to whoever runs the service what is wrong in Stripe and new. One that the
// mail server refused goes out at a later look.
func (b *Background) tellMistakes() {
	if len(b.till.untold) == 0 || b.o.Accounts == nil {
		return
	}
	if !b.toRunner("the email about what is wrong in Stripe", mistakesEmail(b.till.untold)) {
		return
	}
	if err := b.o.Main.MistakesTold(b.till.untold); err != nil {
		log.Printf("Stripe: %v", err)
		return
	}
	b.till.untold = nil
}

func mistakesEmail(all []pay.Mistake) email {
	var lines []string
	for _, one := range all[:min(len(all), mostNamed)] {
		// Each part is cleared of signs that somebody typed; then the name, and what was typed
		// as a value, are set apart.
		one.Setting = sender.OneLine(one.Setting, sender.BreaksOrTurns)
		one.Name = letter.Apart(sender.OneLine(one.Name, sender.BreaksOrTurns))
		one.Value = letter.Apart(sender.OneLine(one.Value, sender.BreaksOrTurns))
		lines = append(lines, one.String())
	}
	if more := len(all) - len(lines); more > 0 {
		lines = append(lines, fmt.Sprintf("and %d more", more))
	}
	return listed("Something to mend in Stripe",
		"The plans and extras that are set up in Stripe couldn't be taken over. What is sold stays as it was until this is mended there.",
		"", lines, `"formward plan check" says at once whether it is right.`)
}
