package hosted

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/sender"
)

// Till is what the service asks of Stripe. *stripepay.Client is one.
type Till interface {
	Catalogue(ctx context.Context) ([]pay.Product, error)
	News(body io.Reader, signature string) (pay.News, error)
	// Subscription is how one stands, and Subscriptions those of a customer, or of all where it
	// is "": one page of Stripe's list, with where the next one begins.
	Subscription(ctx context.Context, id string) (pay.Subscription, error)
	Subscriptions(ctx context.Context, customer, after string) (some []pay.Subscription, next string, err error)
	// Payer is the customer of a payment, for news that names nothing else.
	Payer(ctx context.Context, payment string) (string, error)
	// Customer is who an organization is there, made where it isn't yet. Checkout opens a payment
	// page, the same one for the same key, and ends with pay.PaidAlready where that was paid.
	// EndCheckout has a page paid no more, and says whether it was before.
	Customer(ctx context.Context, key, organization, email string) (string, error)
	Checkout(ctx context.Context, key string, order pay.Order) (pay.Page, error)
	EndCheckout(ctx context.Context, page string) (pay.PageEnd, error)
	// Preview is what it costs to have these prices from now on, and Change has them hold for the
	// sum of that moment. ChangeLater and CancelAtEnd note for the next 1st what holds then, or
	// that nothing does, each in the place of whatever was noted, and KeepAsIs takes it back.
	// CardPage is where a customer changes the card.
	Preview(ctx context.Context, subscription string, prices []string) (pay.Preview, error)
	Change(ctx context.Context, wish, subscription string, prices []string, at time.Time) (pay.Result, error)
	ChangeLater(ctx context.Context, key, subscription string, prices []string) error
	CancelAtEnd(ctx context.Context, key, subscription string) error
	KeepAsIs(ctx context.Context, key, subscription string) error
	CardPage(ctx context.Context, customer, back string) (string, error)
	EndNow(ctx context.Context, key, subscription string) error
	// PayAgain has an open invoice tried once more, with the card of the plan. StopTries has
	// Stripe itself try it no more.
	PayAgain(ctx context.Context, key, invoice string) (pay.Result, error)
	StopTries(ctx context.Context, key, invoice string) error
	PayBack(ctx context.Context, key, invoice string) (pay.Money, error)
	// Invoices are all of a customer, the newest first. Receipts is the address that the receipts
	// go to, and SendReceipts has them go to another one.
	Invoices(ctx context.Context, customer string) ([]pay.Invoice, error)
	Receipts(ctx context.Context, customer string) (email string, err error)
	SendReceipts(ctx context.Context, customer, email string) error
}

// atTill is what a Background knows of its own of Stripe.
type atTill struct {
	// turn has one look at Stripe wait for the other, so that the older answer is never the
	// one that stays. It is a channel of one, and not a sync.Mutex, for the reason of
	// mailNote.held. What stands below it is of whoever has the turn.
	turn chan struct{}
	// read says that this program has read what is sold since it started.
	read bool
	// untold is what is wrong there and whoever runs the service wasn't told of yet.
	untold []pay.Mistake
	// refusing says that the log has said that news was refused, since the last one that was
	// taken: who sends false ones writes no line for each.
	refusing atomic.Bool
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
		if b.till.refusing.CompareAndSwap(false, true) {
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
	if news.About != pay.Nothing {
		// Stripe tells it again where it isn't answered 200.
		if err := b.o.Main.NoteNews(news); err != nil {
			log.Printf("Stripe: %v", err)
			http.Error(w, "try again", http.StatusServiceUnavailable)
			return
		}
	}
	w.WriteHeader(http.StatusOK)
}

// LookAtStripe reads what is sold where there is a reason to: this program hasn't read it since
// it started, or news came of it since. And it tells whoever runs the service of each mistake
// they weren't told of yet. It does nothing where Stripe isn't set up.
func (b *Background) LookAtStripe(ctx context.Context) { b.atStripe(ctx, false) }

// atStripe is LookAtStripe, which with anyway reads without a reason, as the round does.
func (b *Background) atStripe(ctx context.Context, anyway bool) {
	if b.o.Till == nil {
		return
	}
	done, ok := b.o.Work.Round("")
	if !ok {
		return
	}
	defer done()
	select {
	case b.till.turn <- struct{}{}:
	case <-b.o.Work.Stopping():
		return
	}
	defer func() { <-b.till.turn }()
	// Said once, until it is another reason or has worked again.
	b.say("Stripe: what is sold couldn't be taken over, and stays as it was", "", b.takeOver(ctx, anyway))
	b.tellMistakes()
}

// takeOver reads what is sold and has it hold, or keeps what is wrong with it. The news is
// read before Stripe is asked, and only that news is looked at then: what comes meanwhile is a
// reason to ask again.
func (b *Background) takeOver(ctx context.Context, anyway bool) error {
	news, err := b.o.Main.NewsToLookAt(pay.TheProducts)
	if err != nil {
		return err
	}
	if !anyway && b.till.read && len(news) == 0 {
		return nil
	}
	products, err := b.o.Till.Catalogue(ctx)
	if err != nil {
		return err
	}
	list, mistakes := pay.ReadCatalogue(products)
	if len(mistakes) == 0 {
		if err := b.o.Main.TakeCatalogue(list); err != nil {
			return err
		}
	}
	untold, err := b.o.Main.KeepMistakes(mistakes)
	if err != nil {
		return err
	}
	b.till.untold = untold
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

// mostNamed is how many mistakes one email names.
const mostNamed = 50

// tellMistakes writes to whoever runs the service what is wrong in Stripe and new. One that the
// mail server refused goes out at a later look.
func (b *Background) tellMistakes() {
	if len(b.till.untold) == 0 || b.o.Accounts == nil {
		return
	}
	done := b.o.Work.Begin("email")
	defer done()
	err := b.o.Accounts.mail(b.o.Accounts.Contact, mistakesEmail(b.till.untold), "whoever runs the service")
	if handler.Unsure(err) { // it may have arrived, so it is not sent again
		err = nil
	}
	b.say("the email about what is wrong in Stripe", "", err)
	if err != nil {
		return
	}
	if err := b.o.Main.MistakesTold(b.till.untold); err != nil {
		log.Printf("Stripe: %v", err)
		return
	}
	b.till.untold = nil
}

func mistakesEmail(all []pay.Mistake) email {
	e := written("Something to mend in Stripe", "Something to mend in Stripe",
		"The plans and extras that are set up in Stripe couldn't be taken over. What is sold stays as it was until this is mended there.",
		"", "", `"formward plan check" says at once whether it is right.`)
	var lines []string
	for _, one := range all[:min(len(all), mostNamed)] {
		lines = append(lines, sender.OneLine(one.String(), sender.BreaksOrTurns))
	}
	if more := len(all) - len(lines); more > 0 {
		lines = append(lines, fmt.Sprintf("and %d more", more))
	}
	e.Body = []letter.Span{{Text: strings.Join(lines, "\n")}}
	return e
}
