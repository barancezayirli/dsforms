// Package pay has the words for paying: what is sold, what an organization has bought and how
// it was paid. It asks nobody and keeps nothing. internal/stripepay fills them from Stripe.
package pay

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// What a call to Stripe ends with when it doesn't end well.
// After begins the key of a customer that takes the place of one that was deleted at Stripe,
// whose id follows it.
const After = "after/"

var (
	// ErrAway is Stripe that can't be reached, takes too long, or answers what can't be read.
	// It says nothing about what was asked: not that it is paid, nor that it isn't there.
	ErrAway = errors.New("Stripe doesn't answer")
	// ErrBusy stands beside ErrAway where Stripe says that it gets too many questions: whoever
	// has more of them to ask stops for now.
	ErrBusy = errors.New("Stripe has too many questions")
	// ErrBeside stands beside ErrAway where Stripe refuses a request for naming something that it
	// doesn't have, a customer or a price: asked again it says the same, so nothing was begun.
	ErrBeside = errors.New("Stripe doesn't have what the request names")
	// ErrMissing is the thing a call is about, where Stripe says it doesn't have it. Something
	// beside it that is missing, a price or an invoice, is ErrAway: nothing is known then.
	ErrMissing = errors.New("Stripe has no such thing")
	// ErrChanged is a wish that no longer fits what there is at Stripe, or that was counted for
	// a month that is over: whoever asks looks again, and lets the customer choose anew.
	ErrChanged = errors.New("things have changed at Stripe: look again")
	// ErrUnclosed is something that is noted as it was asked, while a change that waits for the
	// bank could not be closed with it, and may still be paid. It stands beside ErrAway where the
	// closing got no answer, and never beside a refusal: nothing that was asked is refused.
	ErrUnclosed = errors.New("it is noted, and what waits for the bank isn't closed yet")
	// ErrUnconfirmed stands beside the error of a Change whose request that buys was sent, and
	// ended with no answer that says nothing was made: it may still be taken.
	ErrUnconfirmed = errors.New("it isn't known whether it was bought")
	// ErrNotActive is a change of a subscription that isn't paid, has ended or hasn't begun.
	ErrNotActive = errors.New("the subscription isn't active")
	// ErrNothingToPay is an invoice that is closed, so that nobody owes it.
	ErrNothingToPay = errors.New("there is nothing to pay")
	// ErrNotYet is that a paused subscription can't go on now: the bill of its last paused month would be charged.
	ErrNotYet = errors.New("not before the bill of the paused month is void")
	// ErrRequest is a request of our own that Stripe can't accept as it is written. It is a
	// mistake of ours, and asking again doesn't help. The error names the field and Stripe's
	// code for it, for the log.
	ErrRequest = errors.New("Stripe refuses how we asked")
	// ErrNotSold stands beside ErrRequest where the refusal names neither a field nor a code:
	// so Stripe refuses a product that it won't sell, as one without a right tax code (tried at
	// its test account on 2026-12-28).
	ErrNotSold = errors.New("Stripe doesn't sell it")
	// ErrNotProven is news without a proof of ours, or with one that is too old.
	ErrNotProven = errors.New("the news isn't proven to come from Stripe")
	// ErrOtherMode is news of Stripe's test mode for a live key, or the other way round.
	ErrOtherMode = errors.New("the news is from Stripe's other mode")
	// ErrTooLong is news of more than 1 MB.
	ErrTooLong = errors.New("the news is too long")
)

// Busy is ErrBusy with how long Stripe says to wait before it is asked again, 0 where it says
// nothing.
func Busy(wait time.Duration) error { return busy{wait} }

type busy struct{ wait time.Duration }

func (busy) Error() string   { return ErrBusy.Error() }
func (busy) Is(e error) bool { return e == ErrBusy }

// Wait is how long Stripe says with err to wait, 0 where it says nothing.
func Wait(err error) time.Duration {
	var said busy
	errors.As(err, &said)
	return said.wait
}

// PaidAlready is what opening a payment page ends with where the same wish was paid already.
type PaidAlready struct {
	Subscription string // the one that began with it
}

func (PaidAlready) Error() string { return "it is paid already" }

// Money is a sum in the smallest part of its currency: 1250 and "usd" is $12.50.
type Money struct {
	Amount   int64
	Currency string
}

// IDs are the ids of these prices, in their order, nil for none.
func IDs(prices []Price) (ids []string) {
	for _, one := range prices {
		ids = append(ids, one.ID)
	}
	return ids
}

// SameIDs says whether two lists name the same, each as often, in whatever order.
func SameIDs(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

// SamePrices says whether two lists are for the same prices, each as often, in whatever order.
func SamePrices(a, b []Price) bool { return SameIDs(IDs(a), IDs(b)) }

// Sum is what these prices come to together, in the currency of the last of them, and in the
// one that is given where there is none.
func Sum(currency string, prices []Price) Money {
	out := Money{Currency: currency}
	for _, one := range prices {
		out.Amount, out.Currency = out.Amount+one.Sum.Amount, one.Sum.Currency
	}
	return out
}

// String is the sum as a person reads it: "12.50 USD". Where the currency has no smaller part,
// as jpy, the number is the sum itself (https://docs.stripe.com/currencies#zero-decimal).
func (m Money) String() string {
	in := strings.ToUpper(m.Currency)
	if m.Currency == "jpy" {
		return fmt.Sprintf("%d %s", m.Amount, in)
	}
	sign, cents := "", m.Amount
	if cents < 0 {
		sign, cents = "-", -cents
	}
	return fmt.Sprintf("%s%d.%02d %s", sign, cents/100, cents%100, in)
}

// Product is one thing that is sold in Stripe, as somebody has set it up there.
type Product struct {
	ID, Name string
	OnSale   bool
	Settings map[string]string
	Prices   []Price // those that are on sale
	TaxCode  string  // what it is to Stripe's tax, "" where nobody said so
}

// Price is what a product costs for each Count of Every ("month").
type Price struct {
	ID          string
	Product     string // its id
	Sum         Money
	Every       string
	Count       int
	TaxIncluded bool
	// Monthly says that it is one whole sum each month for one piece: not in steps, not by
	// use, not for several together, and without a part of a cent. Sum is nothing to rely on
	// where it isn't.
	Monthly bool
	// Lapses says, of a price that is had, that it came by a change whose payment is disputed:
	// where the bank hasn't decided in time, it goes. For is the product that takes its place
	// then, "" for none.
	Lapses bool
	For    string
	// DisputedPaid is when the payment was made that is disputed, in seconds, on every price of
	// whoever has such a dispute running.
	DisputedPaid int64 `json:",omitempty"`
}

// Smallest is the smallest sum of a currency that Stripe takes, by its table
// (https://docs.stripe.com/currencies). Where the limit really is depends on the bank account
// that is paid out to. known is false for a currency that isn't in the table here.
func Smallest(currency string) (cents int64, known bool) {
	cents, known = smallest[currency]
	return cents, known
}

var smallest = map[string]int64{
	"usd": 50, "eur": 50, "cad": 50, "aud": 50, "chf": 50, "nzd": 50, "sgd": 50, "jpy": 50, "gbp": 30,
	"sek": 300, "nok": 300, "dkk": 250, "pln": 200, "ron": 200, "aed": 200, "myr": 200, "hkd": 400,
	"czk": 1500, "huf": 17500,
}

// State is how a subscription stands.
type State int

const (
	Unsure   State = iota // Stripe says it with a word that we don't know: neither paid nor ended
	Active                // it is paid
	Late                  // a month isn't paid
	NotBegun              // the first payment is still to come
	Ended
)

// Subscription is what an organization has bought, as Stripe has it.
type Subscription struct {
	ID, Customer string
	Organization string // the id we gave it, "" where it isn't ours
	State        State
	Word         string    // Stripe's own for State
	Paused       bool      // the bills of its months are void, though Stripe says that it is active
	PausedByHand bool      // the pause has no mark of ours: somebody set it at Stripe, and it is theirs to end
	PausedFor    time.Time // since when the organization was suspended for which we set the pause, zero where that isn't known
	Prices       []Price   // the plan and the extras that count now
	Began        time.Time // Stripe's own start of it
	PaidUntil    time.Time
	EndsAt       time.Time // when it ends, zero where it goes on
	EndedAt      time.Time // zero while it is there
	Next         []Price   // what counts from NextAt on, nil where nothing else is noted
	NextAt       time.Time
	// Loose says that lines of putting a change back are still there for the next invoice, and
	// LooseSum what they come to.
	Loose    bool
	LooseSum Money
	// NotedAsked is when what is noted was chosen, as AskedAt gave it with the request that noted
	// it, and else when Stripe says it was begun: zero for nothing.
	NotedAsked time.Time
	// NotedHere says that what is noted was noted by a request of ours, which said when.
	NotedHere bool
	Waiting   *Waiting // a change that the bank wants confirmed
	Open      *Invoice // one that is to be paid, and is none of Waiting
	Card      Card
	// Method is Stripe's id of that way of paying, by which another is told from it: two cards can
	// look the same. It is on no page and in no log.
	Method string
	// Payments are the last ones, the newest first, and behind them each earlier one that was
	// paid back or disputed, however long ago.
	Payments []Payment
}

// Waiting is a change that begins once the customer has confirmed it.
type Waiting struct {
	Prices []Price // the plan and the extras that count then
	Page   string  // Stripe's, where it is confirmed
	Until  time.Time
	Wish   string // the wish that Change was asked with
}

// Card is how it is paid: "card" with its brand and last four digits, or another word such as
// "link", which has neither.
type Card struct{ Kind, Brand, Last4 string }

// Payment is one invoice that was paid, with what became of its money.
type Payment struct {
	Invoice string
	At      time.Time
	Prices  []Price   // what it was for: of a change only what it brought
	Left    []Price   // of a change, what it took the place of, which Stripe credits on the same invoice
	Change  bool      // a change in the middle of the month, and not the month itself
	From    time.Time // the days it was for, as Stripe has them, whenever it was paid
	Until   time.Time
	Sum     Money
	// Charged is what the lines for the month itself asked for, with the tax that came on top:
	// without what was carried over from before.
	Charged int64
	// Carried is what lines of our own putting back, that stayed over the turn, added to a
	// month, below zero where they made it cheaper. What they added goes back (Beyond).
	Carried int64
	// ByCredit is how much of what was asked a credit paid, by lines or by the customer's balance.
	ByCredit int64
	// Ours is how much of PaidBack we gave back since it was beyond what should have been charged.
	// That ends nothing, also where it is all that was paid.
	Ours int64
	// ToBalance is how much we gave back onto the customer's balance, where a credit had paid what
	// was beyond. It is not in PaidBack, which is of the card.
	ToBalance int64
	PaidBack  Money // also what the bank took back for good: all of it once a dispute is lost
	// Lapsed says of a change that it counts as lost since its dispute wasn't decided in time,
	// though no money has gone back by that: it is out of what they have, and nothing of it is to
	// be given back. It is set by this package alone, never read from Stripe.
	Lapsed bool
	// Undone says of a change that came late that what it did to the balance was taken back (Till's
	// TakeBack). It counts as one that went back, at WentBack, and nothing of it is to be given back.
	Undone bool
	// WentBack is when all of it had gone back, as Stripe says. It is zero where a part is left.
	WentBack time.Time
	// Wish is of a change: the wish that Change was asked with.
	Wish string
	// Asked is of a change: when it was chosen, as AskedAt gave it, and else when its invoice was
	// made.
	Asked time.Time
	// Made is when Stripe made its invoice: no choice is later than that, and one that is long
	// before it waited on its way there.
	Made time.Time
	// Disputed says that the bank has taken the money back until it is decided, and DisputedAt
	// since when. One that is won is as if nothing had been.
	Disputed   bool
	DisputedAt time.Time
	// WonTaken and WonBack are of a dispute that was won: when the bank had taken the money and
	// when it came back. Of several it is the one for which that lasted longest.
	WonTaken, WonBack time.Time
}

// Invoice is one sum that Stripe has asked for.
type Invoice struct {
	ID, Number string
	At         time.Time
	Sum        Money
	PaidBack   Money // how much of it came back, by us or by Stripe
	Disputed   bool  // the bank has taken the money back until it is decided
	State      InvoiceState
	Page, PDF  string // Stripe's
	Tries      int
	NextTry    time.Time // Stripe's own next one, zero where it has none
	OpenSince  time.Time // when Stripe first tried to take it, about an hour after At for a month
	Confirm    bool      // open, and the bank waits for it to be confirmed; of Subscription.Open alone
	// Refused is what the bank last said no to for it, and RefusedMethod Stripe's id of that way
	// of paying: of Subscription.Open alone, and zero where none was refused or it isn't known.
	Refused       Card
	RefusedMethod string
	RefusedAt     time.Time // when the bank said so, by Stripe's clock
}

// InvoiceState is how an invoice stands.
type InvoiceState int

const (
	InvoiceUnsure InvoiceState = iota // with a word that we don't know
	InvoiceOpen
	InvoicePaid
	InvoiceClosed
	InvoiceNotCharged // of a month in which the subscription was paused: void, and no card was asked
)

// Order is what somebody wants to pay for on Stripe's page.
type Order struct {
	Customer, Organization string
	Prices                 []string // the ids of the plan's and the extras'
	Back, Left             string   // where the page leads after paying, and without
}

// Page is a payment page of Stripe.
type Page struct {
	ID, URL string
	Until   time.Time
}

// PageState is how a payment page stands, or ended.
type PageState int

const (
	PageUnsure PageState = iota
	PageEnded            // it can't be paid any more
	PagePaid             // it was paid before it could be ended
	PageOpen             // it can still be paid, and nothing was paid on it until now
)

// PageEnd is how a payment page stands, with the subscription that began on it.
type PageEnd struct {
	State        PageState
	Subscription string
}

// Preview is what a change costs.
type Preview struct {
	Today Money // for the days left
	// MaybeLater says that Today is less than twice the Smallest sum, and more than nothing.
	// Stripe takes it today or adds it to the next payment, and nobody can know which before.
	MaybeLater bool
	Monthly    Money     // from the next 1st on
	At         time.Time // when it was counted: the change is made with the same moment
}

// StillWanted is how long after it was chosen something bigger may still be taken by Stripe,
// where no answer said what became of the request. Later it can't be any more.
const StillWanted = time.Hour

// Outcome is what became of something that is to be paid at once.
type Outcome int

const (
	NotKnown  Outcome = iota
	Done              // it is paid, and holds
	Refused           // the bank said no: nothing has changed, and nothing is owed
	ToConfirm         // the bank wants the customer to confirm it, on Page and before Until
)

// Result is an Outcome with what the customer needs for it.
type Result struct {
	Outcome Outcome
	Page    string
	Until   time.Time
}

// About is what a piece of news gives a reason to look at.
type About int

const (
	Nothing     About = iota // another product on the account, or a kind that we don't know
	TheProducts              // what is sold has changed
	ACustomer                // something about what a customer has bought
)

// News is what Stripe tells. It is only a reason to look, and never what is written down.
type News struct {
	ID, Kind string
	About    About
	// Those that the news names, each "" where it doesn't.
	Organization, Customer, Subscription, Payment string
	At                                            time.Time
}
