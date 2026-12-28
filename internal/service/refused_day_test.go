package service_test

import (
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
)

// The day on which the bank said no to the card that is named: that of the refusal itself, and not the one
// on which somebody looked. It is kept for a card that is refused after since, when the payment was first
// missing (Q1 of phase 3's end).

var (
	firstCard  = pay.Card{Kind: "card", Brand: "visa", Last4: "0341"}
	secondCard = pay.Card{Kind: "card", Brand: "visa", Last4: "9995"}
	thirdCard  = pay.Card{Kind: "card", Brand: "visa", Last4: "0069"}
)

func ofFebruary(day int) time.Time { return time.Date(2027, 2, day, 11, 0, 0, 0, time.UTC) }

// misses has the service look at a payment that is missing since February 1, or since another moment, on a
// day on which Stripe says that the bank refused a card at a moment. The zero card is none.
func (w *world) misses(id string, since, looked time.Time, card pay.Card, refused time.Time) {
	w.t.Helper()
	w.now = looked
	s := w.paid("small")
	s.State, s.Failed, s.Invoice, s.Asked = pay.Late, since, "in_1", looked
	s.Card, s.Method = card, "pm_"+card.Last4
	if card.Kind == "" {
		s.Method = ""
	} else {
		s.Refused, s.RefusedMethod, s.RefusedAt = card, s.Method, refused
	}
	w.standsAs(id, s)
}

// TestTheDayOfARefusalIsTheBanks also where nobody looked until days later, and it is that of the first
// refusal of this card.
func TestTheDayOfARefusalIsTheBanks(t *testing.T) { // PAY-AC26, PAY-R14, T31 Q1
	t.Parallel()
	none, since := pay.Card{}, ofFebruary(1)
	for name, tc := range map[string]struct {
		does func(w *world, id string)
		want int // the day of February
	}{
		"after none was refused": {func(w *world, id string) {
			w.misses(id, since, since, none, time.Time{})
			w.misses(id, since, ofFebruary(7), secondCard, ofFebruary(4))
		}, 4},
		"after another was": {func(w *world, id string) {
			w.misses(id, since, since, firstCard, since)
			w.misses(id, since, ofFebruary(7), secondCard, ofFebruary(4))
		}, 4},
		"at the first look there was": {func(w *world, id string) {
			w.misses(id, since, ofFebruary(7), secondCard, ofFebruary(4))
		}, 4},
		"refused again since": {func(w *world, id string) {
			w.misses(id, since, since, none, time.Time{})
			w.misses(id, since, ofFebruary(5), secondCard, ofFebruary(4))
			w.misses(id, since, ofFebruary(9), secondCard, ofFebruary(8))
		}, 4},
		"by a try of ours, after none was refused": {func(w *world, id string) {
			w.misses(id, since, since, none, time.Time{})
			w.now = ofFebruary(5)
			w.must(w.MissingTried(id, secondCard, false, true))
		}, 5},
		"by a try of ours, and read later": {func(w *world, id string) {
			w.misses(id, since, since, none, time.Time{})
			w.now = ofFebruary(5)
			w.must(w.MissingTried(id, secondCard, false, true))
			w.misses(id, since, ofFebruary(6), secondCard, ofFebruary(5))
		}, 5},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, id := soldWorld(t)
			tc.does(w, id)
			kept, err := w.Missing(id)
			w.must(err)
			if want := ofFebruary(tc.want); kept.Refused != secondCard || !kept.RefusedAt.Equal(want) {
				t.Errorf("Q1 %+v is kept as refused at %s, want %+v at %s", kept.Refused, kept.RefusedAt, secondCard, want)
			}
		})
	}
}

// What a build wrote that knew no refused_at: at a look, and after a try of its own.
const (
	olderLook = "INSERT INTO missing_payments (organization_id, subscription, since, invoice, disputed, confirm, method, tried, " +
		"refused_kind, refused_brand, refused_last4, open_cents, open_currency) VALUES (?, 'sub_1', ?, 'in_1', 0, 0, ?, ?, ?, ?, ?, 1100, 'usd') ON CONFLICT (organization_id) DO UPDATE SET " +
		"subscription = excluded.subscription, invoice = excluded.invoice, disputed = excluded.disputed, confirm = excluded.confirm, " +
		"open_cents = excluded.open_cents, open_currency = excluded.open_currency, method = excluded.method, " +
		"tried = IIF(since = excluded.since, tried, excluded.tried), " +
		"refused_kind = IIF(excluded.refused_kind <> '' OR since <> excluded.since, excluded.refused_kind, refused_kind), " +
		"refused_brand = IIF(excluded.refused_kind <> '' OR since <> excluded.since, excluded.refused_brand, refused_brand), " +
		"refused_last4 = IIF(excluded.refused_kind <> '' OR since <> excluded.since, excluded.refused_last4, refused_last4), " +
		"seventh = IIF(since = excluded.since, seventh, 0), ending = IIF(since = excluded.since, ending, 0), " +
		"due = IIF(since = excluded.since, due, 0), since = excluded.since"
	olderTry = "UPDATE missing_payments SET tried = IIF(method = '', ?, method), seventh = 0, refused_kind = 'card', refused_brand = ?, refused_last4 = ? WHERE organization_id = ?"
)

// TestADayThatAnOlderBuildLeftIsNotThatOfItsCard: it named another card, or began with a later month, and
// left the day of the one before. The next look has the day that Stripe says.
func TestADayThatAnOlderBuildLeftIsNotThatOfItsCard(t *testing.T) { // PAY-AC26, T31 Q1
	t.Parallel()
	march := time.Date(2027, 3, 1, 11, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		since, at time.Time
		older     func(w *world, id string) error
	}{
		"at a look": {ofFebruary(1), ofFebruary(8), func(w *world, id string) error {
			return second(w.DB().Exec(olderLook, id, ofFebruary(1).UnixNano(), "pm_0069", "pm_0069", "card", "visa", "0069"))
		}},
		"after a try": {ofFebruary(1), ofFebruary(8), func(w *world, id string) error {
			return second(w.DB().Exec(olderTry, "card/visa/0069", "visa", "0069", id))
		}},
		"of a later month": {march, march.Add(49 * time.Hour), func(w *world, id string) error {
			return second(w.DB().Exec(olderLook, id, march.UnixNano(), "pm_0069", "pm_0069", "card", "visa", "0069"))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, id := soldWorld(t)
			w.misses(id, ofFebruary(1), ofFebruary(1), firstCard, ofFebruary(1))
			w.misses(id, ofFebruary(1), ofFebruary(5), secondCard, ofFebruary(5))
			if kept, err := w.Missing(id); err != nil || !kept.RefusedAt.Equal(ofFebruary(5)) {
				t.Fatalf("before the older build it was refused at %s (%v), so this tests nothing", kept.RefusedAt, err)
			}
			w.must(tc.older(w, id))
			w.now = tc.at.Add(time.Hour)
			w.Main = w.opened()
			kept, err := w.Missing(id)
			w.must(err)
			if kept.Refused != thirdCard || kept.RefusedAt.Equal(ofFebruary(5)) {
				t.Errorf("Q1 after the older build %+v is kept as refused at %s, which is the day of the card before", kept.Refused, kept.RefusedAt)
			}
			w.misses(id, tc.since, tc.at.Add(2*time.Hour), thirdCard, tc.at)
			kept, err = w.Missing(id)
			w.must(err)
			if kept.Refused != thirdCard || !kept.RefusedAt.Equal(tc.at) {
				t.Errorf("Q1 once Stripe was asked %+v is kept as refused at %s, want at %s", kept.Refused, kept.RefusedAt, tc.at)
			}
		})
	}
}
