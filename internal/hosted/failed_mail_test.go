package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// The words of the email about a payment that failed (T27 of phase 3, PAY-AC41), drawn in
// planning/design/batch-2 as email.account.failed. The page that its button leads to says the same
// (hosted_failed_test.go). In light and in dark it looks as every letter does (internal/letter).
// The driver is in failed_test.go. Every name, number and price is made up.

// theFirst ends each of them, with the day on which two weeks are over.
const theFirst = " On February 15 Boxworks goes to the Start plan, and nothing is deleted."

// TestTheEmailOfAFailedPaymentSaysWhatIsDrawn, with the days of UTC counted from the real one, and
// where something else is so, that. It says of nothing that it comes once that is over.
func TestTheEmailOfAFailedPaymentSaysWhatIsDrawn(t *testing.T) { // PAY-AC41, PAY-AC26, design E32, E33, email.account.failed
	if !ownprocess.Is(t) { // it sets the time zone
		return
	}
	time.Local = time.FixedZone("zz", 13*3600) // where the failure, and the end, are on the day after
	for name, tc := range map[string]struct {
		card        stripetest.Card
		gone        string    // the card was removed: "before" the month was due, or "after" the bank said no
		theirs      bool      // the plan has no card of its own, and its customer has chosen this one
		until       time.Time // the mail server takes nothing before, zero where it does at once
		title, says string    // says is a pattern
		none        string    // and this is one that must not fit
	}{
		"as drawn": {card: stripetest.Poor, title: didNotGo,
			says: `The bank said no to Visa ending in 9995\. We try again on February 8\.` + theFirst},
		"with no brand and no digits": {card: stripetest.PoorLink, title: didNotGo,
			says: `The bank said no( to (Link|the payment|your payment|your card))?\. We try again on February 8\.` + theFirst},
		"once it was tried again": {card: stripetest.Poor, until: firstTry.Add(8 * day), title: didNotGo,
			says: `The bank said no( again)? to Visa ending in 9995\..*` + theFirst, none: `We try again|February 8`},
		"where the bank asks": {card: stripetest.Asks, title: ``,
			says: `.*\b[Cc]onfirm.*` + theFirst, none: `said no|\bfailed\b`},
		"of a month that found no card": {gone: "before", title: didNotGo,
			says: `There is no card for this plan any more\.` + theFirst, none: `said no|[Tt]ry again`},
		"of a card that was removed since": {card: stripetest.Poor, gone: "after", until: firstTry.Add(2 * day), title: didNotGo,
			says: `There is no card for this plan any more\.` + theFirst, none: `said no|[Tt]ry again|9995`},
		"with the card of the customer alone": {card: stripetest.Poor, theirs: true, title: didNotGo,
			says: `The bank said no to Visa ending in 9995\. We try again on February 8\.` + theFirst, none: `no card`},
		"of a dispute": {card: stripetest.Disputed, title: ``,
			says: `.*\bdispute.*` + theFirst, none: `said no|[Tt]ry again|[Cc]onfirm`},
	} {
		s, r := opensAt(t, 1, firstTry.AddDate(0, 0, -9))
		s.called(0, "Boxworks")
		if !tc.until.IsZero() {
			s.refusing("zz-", fmt.Errorf("send mail: %w", context.Canceled))
		}
		if tc.gone == "before" || tc.theirs {
			customer, subscription := s.buys(0, "small", "mail")
			if tc.theirs {
				s.stripe.Chooses(customer, tc.card)
				s.stripe.RemovesOwn(subscription)
			} else {
				s.stripe.Removes(customer)
			}
			s.at(firstTry.Add(5 * time.Minute))
			s.hears(r)
			r.minute()
		} else if customer, _ := s.owes(r, tc.card); tc.gone == "after" {
			s.at(s.now().Add(time.Hour))
			s.stripe.Removes(customer)
			s.hears(r)
			r.minute()
		}
		if !tc.until.IsZero() {
			s.goesOnTo(r, tc.until)
			s.answers(nil)
			s.sleeps(r)
		}
		all := slices.DeleteFunc(slices.Clone(s.letters), func(one aLetter) bool { return !strings.HasPrefix(one.to, "zz-ada") })
		if len(all) != 1 {
			t.Errorf("PAY-AC41 %s: Ada has %d emails, want one", name, len(all))
			continue
		}
		l := all[0]
		if tc.title != "" && (l.subject != tc.title || l.Title != tc.title) {
			t.Errorf("PAY-AC41 %s it is called %q, with the title %q; want %q", name, l.subject, l.Title, tc.title)
		}
		says := bare(l.Intro)
		if !regexp.MustCompile("^" + tc.says + "$").MatchString(says) {
			t.Errorf("PAY-AC41 %s it says %q, want %s", name, says, tc.says)
		}
		if tc.none != "" && regexp.MustCompile(tc.none).MatchString(l.subject+" "+says) {
			t.Errorf("PAY-AC41 %s it says %q: %q", name, l.subject, says)
		}
		if found := regexp.MustCompile(`  | [.,]|\bending in\s*\.|undefined|<nil>|%!`).FindString(says); found != "" {
			t.Errorf("PAY-AC26 %s it has a gap, %q: %q", name, found, says)
		}
		want := letter.Link{Text: "Fix payment", URL: "https://forms.example/o/" + s.ids[0] + "/admin/plan/fix"}
		if tc.card == stripetest.Disputed && l.Button != nil {
			want.Text = l.Button.Text // nothing is to be paid there
		}
		if l.Button == nil || *l.Button != want {
			t.Errorf("PAY-AC41 %s the button is %+v, want %+v", name, l.Button, want)
		}
		if l.Foot != "Formward, a home for your website's forms." || l.Brand != "Formward" || !l.Mark {
			t.Errorf("PAY-AC41 %s it is of %q, mark %v, and ends with %q; want what every email of the service has", name, l.Brand, l.Mark, l.Foot)
		}
		hosted.SaysTheSame(t, name, l.Letter)
		r.stops()
	}
}

// TestAHostileNameInTheEmailOfAFailedPayment is a name in quotes, and nothing else.
func TestAHostileNameInTheEmailOfAFailedPayment(t *testing.T) { // PAY-AC41, ORG-AC32
	t.Parallel()
	names := slices.Sorted(maps.Values(hosted.HostileNames))
	s, r := opensAt(t, len(names), firstTry.AddDate(0, 0, -9))
	for n, name := range names {
		s.called(n, name)
		customer, _ := s.buys(n, "small")
		s.paysWith(customer, []stripetest.Card{stripetest.Refused, stripetest.Asks, stripetest.Disputed}[n%3])
	}
	s.hears(r)
	r.minute()
	s.at(firstTry.Add(5 * time.Minute))
	s.hears(r)
	r.minute()
	if len(s.letters) != len(names) {
		t.Fatalf("PAY-AC41 %d emails, want one for each of %d", len(s.letters), len(names))
	}
	for _, one := range s.letters {
		n := slices.IndexFunc(s.ids, func(id string) bool { return one.Button != nil && strings.Contains(one.Button.URL, id) })
		if n < 0 {
			t.Errorf("PAY-AC41 the email %q leads to none of them: %+v", one.subject, one.Button)
			continue
		}
		hosted.NameIsQuoted(t, one.subject, one.subject, one.Letter, names[n])
	}
}

// TestTheLogOfAFailedPaymentNamesNobody: the organization and the person by their ids alone, and
// nothing that Stripe or the bank said.
func TestTheLogOfAFailedPaymentNamesNobody(t *testing.T) { // PAY-R16, PAY-AC26
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	s, r := opensAt(t, 1, firstTry.AddDate(0, 0, -9))
	s.refusing("zz-ada", errors.New("550 5.1.1 <zz-ada@people.example>: unknown"))
	var customer, subscription string
	said := ownprocess.Logged(func() {
		customer, subscription = s.owes(r, stripetest.Refused)
		s.goesOnTo(r, twoWeeks.Add(day))
	})
	if !strings.Contains(said, s.ids[0]) || !strings.Contains(said, "550 5.1.1") {
		t.Errorf("PAY-AC26 an email to an owner was refused, and the log says %q; want the organization, and why", said)
	}
	for _, word := range []string{"@", "zz-name", "people.example", customer, subscription, "in_0", "4242", "0341", "insufficient", "declined"} {
		if strings.Contains(said, word) {
			t.Errorf("PAY-R16 the log has %q in it: %s", word, said)
		}
	}
}

// TestTheLogOfAnEmailToTheRunnerHasNoAddress: the mail server refuses each email to whoever runs the service, and
// names them as it does. The log says why, and of which email, and has no address.
func TestTheLogOfAnEmailToTheRunnerHasNoAddress(t *testing.T) { // ORG-AC34, PAY-R16, phase 3 D7
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	for _, one := range []struct {
		says string // of the email in the log
		does func(s *shop, r *running)
	}{
		{"what is wrong in Stripe", func(s *shop, _ *running) { s.sets("small", "forms=zz") }},
		{"a second subscription", func(s *shop, _ *running) { s.buys(0, "small"); s.buys(0, "big") }},
		{"what Stripe refuses", func(s *shop, _ *running) {
			s.buys(0, "small")
			s.buys(0, "big")
			s.stripe.Breaks(backTo, stripetest.Refuses)
		}},
		{"a payment for nobody", func(s *shop, r *running) {
			s.buys(0, "small")
			s.hears(r)
			r.catchesUp()
			s.isDeleted(0)
			s.at(noonOfApril)
		}},
	} {
		s, r := opensAt(t, 1, march)
		s.answers(func(string) error { return errors.New("550 5.1.1 <" + runner + ">: unknown") })
		said := ownprocess.Logged(func() {
			one.does(s, r)
			s.stripeTellsAll(r)
			for range 3 {
				r.minute()
			}
			s.sleeps(r)
		})
		found := false
		for line := range strings.Lines(said) {
			found = found || strings.Contains(line, one.says) && strings.Contains(line, "550 5.1.1")
		}
		if !found {
			t.Errorf("PAY-R16 no line says why the email about %s was not sent: %s", one.says, said)
		}
		if strings.Contains(said, "@") || strings.Contains(said, "forms.example") {
			t.Errorf("ORG-AC34 of the email about %s the log has an address: %s", one.says, said)
		}
	}
}
