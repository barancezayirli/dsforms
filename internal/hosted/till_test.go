package hosted_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What is sold comes from Stripe, and what Stripe tells is a reason to look there (T20 of
// phase 3): the running service against a Stripe of the tests. What is expected comes from
// planning/specs/payments.md, the design's §2, §3 and E1 to E3, E12, E13, E21, E23, and the
// epic's T20. Every name, number and price is made up.

// runner is whoever runs the service (CONTACT_EMAIL).
const runner = "zz-runner@forms.example"

// shop is a folder with a Stripe beside it, where three plans and an extra are set up rightly.
type shop struct {
	*folder
	stripe         *stripetest.Stripe
	client         *stripepay.Client
	product, price map[string]string // the ids in Stripe, by a short name
	told           int               // how much of Stripe's news was sent here, or never will be
}

func newShop(t testing.TB, organizations int) *shop {
	t.Helper()
	s := &shop{folder: newFolder(t, organizations), stripe: stripetest.New(t), product: map[string]string{}, price: map[string]string{}}
	s.tells, s.asked = true, runner
	s.sells("start", "Start", 0, "formward=plan first=yes place=1 forms=3 users=2 submissions=70 held_days=9 emails=0 agents=no")
	s.sells("small", "Small", 1100, "formward=plan place=2 forms=13 users=12 submissions=170 held_days=19 emails=40 agents=yes")
	s.sells("big", "Big", 3300, "formward=plan place=3 forms=31 users=21 submissions=710 held_days=29 emails=410 agents=yes")
	s.sells("mail", "Email", 700, "formward=extra place=1 emails=430")
	client, err := stripepay.New(stripepay.Options{Key: stripetest.Key, Secret: stripetest.Secret, URL: "https://stripe.invalid", Direct: s.stripe.Transport(), Now: s.now})
	s.must(err)
	s.client = client
	s.unheard()
	return s
}

// sells makes a product with these settings, as "forms=3 users=2".
func (s *shop) sells(short, name string, cents int, settings string) {
	s.t.Helper()
	all := map[string]string{}
	for _, one := range strings.Fields(settings) {
		setting, value, _ := strings.Cut(one, "=")
		all[setting] = value
	}
	s.product[short], s.price[short] = s.stripe.Sells(name, cents, all)
}

// sets changes settings of a product in Stripe. One that is empty is taken away.
func (s *shop) sets(short, settings string) {
	s.t.Helper()
	var form []string
	for _, one := range strings.Split(settings, "|") {
		setting, value, _ := strings.Cut(one, "=")
		form = append(form, "metadata["+setting+"]", value)
	}
	s.changes(short, form...)
}

func (s *shop) changes(short string, form ...string) {
	s.t.Helper()
	if got := s.stripe.Does("POST", "products/"+s.product[short], form...); got["error"] != nil {
		s.t.Fatalf("Stripe refuses the change of %s: %v", short, got["error"])
	}
}

// opens is a start of the program with this Stripe.
func (s *shop) opens() *running { return s.starts(setup{till: s.client}) }

// posts sends something to the address for news, and gives the answer.
func (r *running) posts(body io.Reader, proof string) int {
	req := httptest.NewRequest("POST", "https://forms.example/stripe/news", body)
	if proof != "" {
		req.Header.Set("Stripe-Signature", proof)
	}
	w := httptest.NewRecorder()
	r.TakeNews(w, req)
	return w.Code
}

// proof is what Stripe signs something with now.
func (s *shop) proof(body []byte) string { return stripetest.Proof(body, stripetest.Secret, s.now()) }

// hears sends all that Stripe has to tell since the last time.
func (s *shop) hears(r *running) {
	s.t.Helper()
	all := s.stripe.News()
	if len(all) == s.told {
		s.t.Fatal("Stripe has nothing to tell, so this tests nothing")
	}
	for _, n := range all[s.told:] {
		if got := r.posts(bytes.NewReader(n.Body), s.proof(n.Body)); got != http.StatusOK {
			s.t.Fatalf("PAY-R15 genuine news %s is answered %d, want 200", n.Kind, got)
		}
	}
	s.told = len(all)
}

// unheard has the news until now never come.
func (s *shop) unheard() { s.told = len(s.stripe.News()) }

// catchesUp is what the service does each minute about Stripe, with all that it began.
func (r *running) catchesUp() {
	r.t.Helper()
	r.LookAtStripe(context.Background())
	r.settled()
}

// reads is how many times the list of products was asked for.
func (s *shop) reads() (n int) {
	for _, one := range s.stripe.Asked() {
		if one.Method == "GET" && one.Path == "/v1/products" && one.Form.Get("starting_after") == "" {
			n++
		}
	}
	return n
}

// sold is what can be chosen, with its forms and price, or emails for an extra.
func (s *shop) sold() string {
	s.t.Helper()
	var out []string
	s.by(func(m *service.Main) error {
		plans, extras, err := m.OnSale()
		for _, p := range plans {
			out = append(out, fmt.Sprintf("%s %d for %d", p.Name, p.Forms, p.Sum.Amount))
		}
		for _, x := range extras {
			out = append(out, fmt.Sprintf("%s %d for %d", x.Name, x.Emails, x.Sum.Amount))
		}
		return err
	})
	return strings.Join(out, ", ")
}

const asSetUp = "Start 3 for 0, Small 13 for 1100, Big 31 for 3300, Email 430 for 700"

// pays puts an organization on a plan that is sold, as one that has paid for it is.
func (s *shop) pays(n int, name string) {
	s.t.Helper()
	s.by(func(m *service.Main) error {
		plans, _, err := m.OnSale()
		if err != nil {
			return err
		}
		for _, p := range plans {
			if p.Name == name {
				return m.PutOnPlan(s.ids[n], p.ID)
			}
		}
		return fmt.Errorf("no plan %q is on sale", name)
	})
}

// waits is the news about something that nobody has looked at yet, how much of it there is.
func (s *shop) waits(about pay.About) (n int) {
	s.t.Helper()
	s.by(func(m *service.Main) error {
		all, err := m.NewsToLookAt(about)
		n = len(all)
		return err
	})
	return n
}

// written are the emails to whoever runs the service, each as one text.
func (s *shop) written() (all []string) {
	s.outside.mu.Lock()
	defer s.outside.mu.Unlock()
	for _, l := range s.letters {
		if l.to == runner {
			all = append(all, l.subject+"\n"+fmt.Sprint(l.Letter))
		}
	}
	return all
}

// hasWritten fails unless there are so many of them, and gives the last.
func (s *shop) hasWritten(what string, want int) (last string) {
	s.t.Helper()
	all := s.written()
	if len(all) != want {
		s.t.Fatalf("PAY-AC3 %s there are %d emails to whoever runs the service, want %d:\n%s", what, len(all), want, strings.Join(all, "\n---\n"))
	}
	if want == 0 {
		return ""
	}
	return all[want-1]
}

func (s *shop) names(what, text string, words ...string) {
	s.t.Helper()
	for _, one := range words {
		if !strings.Contains(text, one) {
			s.t.Errorf("PAY-AC3 %s it doesn't say %q:\n%s", what, one, text)
		}
	}
}

// TestWhatIsMadeInStripeIsSoldWithinAMinute, while the service runs and without a restart.
func TestWhatIsMadeInStripeIsSoldWithinAMinute(t *testing.T) { // PAY-AC1, PAY-AC2, PAY-R1
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newShop(t, 1)
		s.from(night.Add(12 * time.Hour))
		r := s.starts(setup{till: s.client, polls: day, clock: time.Now})
		r.Start()
		support.Passes(time.Minute)
		s.is("PAY-AC1 a minute after the start on sale are", s.sold(), asSetUp)

		s.sells("middle", "Middle", 2200, "formward=plan place=2 forms=20 users=1 submissions=1 held_days=1 emails=1 agents=no")
		s.sets("small", "forms=14")
		s.hears(r)
		support.Passes(time.Minute)
		s.is("PAY-AC1 a minute after the news on sale are", s.sold(), "Start 3 for 0, Small 14 for 1100, Middle 20 for 2200, Big 31 for 3300, Email 430 for 700")
		r.stops()
	})
}

// TestWithoutNewsStripeIsReadAtTheStartAndAtNight, and in between by nobody: it counts how often
// it is asked.
func TestWithoutNewsStripeIsReadAtTheStartAndAtNight(t *testing.T) { // PAY-AC1, PAY-AC30, design E2, E3
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newShop(t, 0)
		s.from(night.Add(12 * time.Hour))
		s.roundAt(s.now().Add(-time.Hour))
		r := s.starts(setup{till: s.client, polls: day, clock: time.Now})
		r.Start()
		support.Passes(time.Minute)
		if n := s.reads(); n != 1 {
			t.Errorf("design E3 a minute after the start Stripe's list was read %d times, want once", n)
		}
		s.sets("small", "forms=14")
		s.unheard()
		support.Passes(11 * time.Hour) // the round is in an hour less
		if n := s.reads(); n != 1 {
			t.Errorf("design E3 without news Stripe's list was read %d times by the evening, want once", n)
		}
		support.Passes(2 * time.Hour)
		s.is("PAY-AC1 the news never came, and after the night on sale are", s.sold(), strings.Replace(asSetUp, "Small 13", "Small 14", 1))
		if n := s.reads(); n != 2 {
			t.Errorf("design E3 after the night Stripe's list was read %d times, want twice", n)
		}
		r.stops()

		s.sets("small", "forms=15")
		r = s.starts(setup{till: s.client, polls: day, clock: time.Now})
		r.Start()
		support.Passes(time.Minute)
		s.is("PAY-AC1 changed while it was stopped, a minute after the start on sale are", s.sold(), strings.Replace(asSetUp, "Small 13", "Small 15", 1))
		r.stops()
	})
}

// TestAHigherLimitLetsInWhatWaitsAndALowerOneTakesNothing: by the ways that are there already.
func TestAHigherLimitLetsInWhatWaitsAndALowerOneTakesNothing(t *testing.T) { // PAY-AC2, design E12
	t.Parallel()
	s := newShop(t, 2)
	s.sets("small", "submissions=0")
	r := s.opens()
	r.catchesUp()
	s.pays(0, "Small")
	s.pays(1, "Big")
	r.looks()
	s.comes(0, 0, s.now().Add(-time.Hour), "m1", "m2", "s1")
	s.is("before", s.where(0), "m1 waits, m2 waits, s1 waits")
	r.stops()
	r = s.opens() // which has opened nobody yet

	s.sets("small", "submissions=170")
	s.hears(r)
	r.catchesUp()
	r.looks()
	s.is("PAY-AC2 with a higher limit there is", s.where(0), "m1 in, m2 in, s1 in")
	s.hasTold("PAY-AC2 of what came in", append(both(0, "m1", "m2"), welcomed("s1")...)...)
	s.is("PAY-AC2 opened is only the one whose plan was changed", r.opened(), "0x1")

	s.sets("small", "submissions=1|forms=0|users=0")
	s.hears(r)
	r.catchesUp()
	r.looks()
	r.round()
	s.is("PAY-AC2 with lower limits there is", s.where(0), "m1 in, m2 in, s1 in")
	s.is("PAY-AC2 with lower limits there are forms", s.list(0, "SELECT id FROM forms"), "f0")
	s.by(func(m *service.Main) error {
		p, err := m.InForce(s.ids[0])
		s.is("PAY-AC2 with lower limits it may have", fmt.Sprint(p.Forms, p.Users, p.Messages), "0 0 1")
		return err
	})
}

// TestAMistakeHoldsUpTheWholeListAndNothingElse: what was changed rightly beside it holds with
// it, once it is mended, without a restart.
func TestAMistakeHoldsUpTheWholeListAndNothingElse(t *testing.T) { // PAY-AC3, PAY-R2, design E13
	t.Parallel()
	s := newShop(t, 0)
	r := s.opens()
	r.catchesUp()
	s.sets("small", "forms=1,000")
	s.sets("big", "forms=32")
	s.hears(r)
	r.catchesUp()
	s.is("PAY-AC3 with a mistake on sale are", s.sold(), asSetUp)
	s.hasWritten("at the first look at a mistake", 0) // it may be half of a change
	r.catchesUp()
	mail := s.hasWritten("with a mistake that is still there", 1)
	s.names("the email about a mistake:", mail, "Small", "forms", "1,000", "Something to mend in Stripe",
		"The plans and extras that are set up in Stripe couldn't be taken over. What is sold stays as it was until this is mended there.")
	if strings.Contains(mail, stripetest.Key) || strings.Contains(mail, stripetest.Secret) {
		t.Error("PAY-R15 the email has a secret in it")
	}
	s.sets("small", "forms=15")
	s.hears(r)
	r.catchesUp()
	s.is("PAY-AC3 with it mended on sale are", s.sold(), "Start 3 for 0, Small 15 for 1100, Big 32 for 3300, Email 430 for 700")
	s.hasWritten("with it mended", 1)
}

// TestOneEmailForEachNewMistake, however often it is seen, also after a restart.
func TestOneEmailForEachNewMistake(t *testing.T) { // PAY-AC3, design E13
	t.Parallel()
	s := newShop(t, 0)
	r := s.opens()
	r.catchesUp()
	again := func(times int) { // looks at Stripe for another reason
		t.Helper()
		for n := range times {
			s.changes("big", "name", fmt.Sprint("Big ", n))
			s.hears(r)
			r.catchesUp()
		}
	}
	s.sets("small", "forms=abc")
	again(100)
	s.names("the email about the first:", s.hasWritten("after a hundred looks", 1), "Small", "forms", "abc")
	r.stops()
	r = s.opens()
	r.catchesUp()
	r.round()
	s.hasWritten("after a restart and a night", 1)

	s.sets("mail", "emails=1.5")
	again(3)
	s.names("the email about the second:", s.hasWritten("with a second mistake", 2), "Email", "emails", "1.5")

	s.sets("small", "forms=13")
	again(1)
	s.hasWritten("with the first mended", 2)
	s.sets("small", "forms=abc")
	again(3)
	s.names("the email about the first, made again:", s.hasWritten("with the first made again", 3), "Small", "forms", "abc")

	// Another value in its place is another mistake, and so is another setting.
	s.sets("small", "forms=abd")
	again(2)
	s.names("the email about another value:", s.hasWritten("with another value", 4), "abd")
	// Two at once are each told, together or apart.
	s.sets("small", "forms=13|users=zz-u|agents=zz-a")
	again(2)
	all := strings.Join(s.written()[4:], "\n")
	for _, one := range []string{"zz-u", "zz-a"} {
		if !strings.Contains(all, one) {
			t.Errorf("PAY-AC3 with two new mistakes nobody is told of %s:\n%s", one, all)
		}
	}
	if n := len(s.written()); n > 6 {
		t.Errorf("PAY-AC3 of two new mistakes there are %d emails", n-4)
	}
}

// changesPrice does the first step of it: Stripe never changes a price, so there is a new one
// first, and then the old one is archived. In between the plan has two. It gives the second step.
func (s *shop) changesPrice(short string, cents int) (second func()) {
	s.t.Helper()
	old := s.price[short]
	made := s.stripe.Does("POST", "prices", "product", s.product[short], "currency", "usd", "unit_amount", fmt.Sprint(cents), "recurring[interval]", "month", "tax_behavior", "inclusive")
	s.price[short], _ = made["id"].(string)
	if s.price[short] == "" {
		s.t.Fatalf("Stripe makes no price: %v", made)
	}
	return func() {
		s.t.Helper()
		if got := s.stripe.Does("POST", "prices/"+old, "active", "false"); got["error"] != nil {
			s.t.Fatalf("Stripe archives no price: %v", got["error"])
		}
	}
}

// TestAPriceIsChangedInTwoStepsWithoutAnEmail, also where the list is read between them, and the
// night comes after. Meanwhile the old price is asked.
func TestAPriceIsChangedInTwoStepsWithoutAnEmail(t *testing.T) { // PAY-AC3, PAY-AC1, review M2
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newShop(t, 0)
		s.from(night.Add(12 * time.Hour))
		s.roundAt(s.now().Add(-time.Hour))
		r := s.starts(setup{till: s.client, polls: day, clock: time.Now})
		r.Start()
		support.Passes(time.Minute)
		began := s.reads()
		second := s.changesPrice("small", 1500)
		s.hears(r)
		for end := time.Now().Add(time.Minute); s.reads() == began; {
			if time.Now().After(end) {
				t.Fatal("PAY-AC1 a minute after the news nobody has read the list, so this tests nothing")
			}
			support.Passes(time.Second)
		}
		s.is("PAY-AC3 between the two steps on sale are", s.sold(), asSetUp)
		second()
		s.hears(r)
		support.Passes(time.Minute)
		s.is("PAY-AC1 a minute after the second step on sale are", s.sold(), strings.Replace(asSetUp, "1100", "1500", 1))
		support.Passes(13 * time.Hour) // the round is in an hour less
		s.hasWritten("of a price that was changed", 0)
		r.stops()
	})
}

// TestAMistakeIsToldOnceItIsStillThereAMinuteLater, and not only in the night. After that nobody
// asks Stripe until there is a reason, whether or not the email went out.
func TestAMistakeIsToldOnceItIsStillThereAMinuteLater(t *testing.T) { // PAY-AC3, PAY-AC30, design E3, review M2
	t.Parallel()
	for what, refuses := range map[string]bool{"and is told": false, "and the mail server is away": true} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s := newShop(t, 0)
				s.from(night.Add(12 * time.Hour))
				s.roundAt(s.now().Add(-time.Hour))
				if refuses {
					s.answers(func(string) error { return errors.New("zz the mail server is away") })
				}
				r := s.starts(setup{till: s.client, polls: day, clock: time.Now})
				r.Start()
				support.Passes(time.Minute)
				began := s.reads()
				s.sets("small", "forms=abc")
				s.hears(r)
				support.Passes(2 * time.Minute) // one for each of the two looks
				if !refuses {
					s.names("the email about a mistake:", s.hasWritten("two minutes after a mistake", 1), "Small", "forms", "abc")
				}
				support.Passes(10 * time.Hour)
				if n := s.reads() - began; n != 2 {
					t.Errorf("design E3 for one mistake Stripe's list was read %d times by the evening, want twice", n)
				}
				if refuses {
					s.answers(nil)
					support.Passes(time.Minute)
				}
				s.hasWritten("by the evening", 1)
				r.stops()
			})
		})
	}
}

// TestAMistakeFoundAtNightIsToldWithinAMinute: the look after that of the round is no night away.
func TestAMistakeFoundAtNightIsToldWithinAMinute(t *testing.T) { // PAY-AC3, review M2
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newShop(t, 0)
		s.from(night.Add(12 * time.Hour))
		s.roundAt(s.now().Add(-time.Hour))
		r := s.starts(setup{till: s.client, polls: day, clock: time.Now})
		r.Start()
		support.Passes(time.Minute)
		began := s.reads()
		s.sets("small", "forms=abc")
		s.unheard() // its news never comes
		for end := time.Now().Add(day); s.reads() == began; {
			if time.Now().After(end) {
				t.Fatal("PAY-AC1 in a whole day nobody has read the list")
			}
			support.Passes(10 * time.Second)
		}
		support.Passes(time.Minute)
		s.names("the email about it:", s.hasWritten("a minute after the night", 1), "Small", "forms", "abc")
		r.stops()
	})
}

// TestOnlyWhatIsStillThereIsTold: what was wrong at one look and is something else at the next.
func TestOnlyWhatIsStillThereIsTold(t *testing.T) { // PAY-AC3, review M2
	t.Parallel()
	s := newShop(t, 0)
	r := s.opens()
	r.catchesUp()
	s.sets("small", "forms=abc")
	s.sets("big", "users=zz-u")
	s.hears(r)
	r.catchesUp()
	s.sets("small", "forms=abd")
	s.hears(r)
	r.catchesUp()
	one := s.hasWritten("with one that is still there", 1)
	s.names("the email about that:", one, "Big", "users", "zz-u")
	for _, not := range []string{"abc", "abd"} {
		if strings.Contains(one, not) {
			t.Errorf("PAY-AC3 the email says %q, which only one look has seen:\n%s", not, one)
		}
	}
	r.catchesUp()
	s.names("the email about the other:", s.hasWritten("with the other still there", 2), "Small", "abd")

	// Mended between two looks, and made again: that is the first look at it once more.
	s.sets("small", "forms=13")
	s.sets("big", "users=zz-w")
	s.hears(r)
	r.catchesUp()
	s.sets("big", "users=21")
	s.hears(r)
	r.catchesUp()
	s.sets("big", "users=zz-w")
	s.hears(r)
	r.catchesUp()
	s.hasWritten("with one that was mended and made again", 2)
	r.catchesUp()
	s.names("the email about it:", s.hasWritten("with it still there", 3), "zz-w")
}

// TestAnEmailAboutAMistakeThatIsRefusedGoesOutLater, without news and after a restart too, and
// then once.
func TestAnEmailAboutAMistakeThatIsRefusedGoesOutLater(t *testing.T) { // PAY-AC3, PAY-R2
	t.Parallel()
	s := newShop(t, 0)
	s.sets("small", "forms=abc")
	s.unheard()
	s.answers(func(string) error { return errors.New("zz the mail server is away") })
	r := s.opens()
	for range 3 {
		r.catchesUp()
	}
	s.hasWritten("while the mail server refuses", 0)
	r.stops()
	s.answers(nil)
	r = s.opens()
	for range 3 {
		r.catchesUp()
	}
	s.names("the email that comes later:", s.hasWritten("with the mail server back", 1), "Small", "forms", "abc")
}

// TestWhenStripeIsAwayTheListStays: that is no mistake of whoever set it up, and nobody gets an
// email. Once it answers, what is new holds within a minute, by the reason there was.
func TestWhenStripeIsAwayTheListStays(t *testing.T) { // PAY-AC3, PAY-AC10, PAY-R16, design E3
	t.Parallel()
	for what, tc := range map[string]struct {
		match string
		how   stripetest.Trouble
	}{
		"no answer":                 {"* *", stripetest.Away},
		"an answer that never ends": {"GET /v1/products", stripetest.Never},
		"half of the products":      {"GET /v1/products", stripetest.Garbled},
		"the products, no prices":   {"GET /v1/prices", stripetest.Away},
		"half of the prices":        {"GET /v1/prices", stripetest.Garbled},
		"a failure":                 {"* *", stripetest.Fails},
		"too many questions":        {"* *", stripetest.Busy},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) { // the calls end after a time of their own
				s := newShop(t, 0)
				r := s.opens()
				r.catchesUp()
				s.sets("small", "forms=14")
				mended := s.stripe.Breaks(tc.match, tc.how)
				s.hears(r)
				for range 3 {
					r.catchesUp()
				}
				r.round()
				s.is("PAY-AC3 while Stripe is away on sale are", s.sold(), asSetUp)
				s.hasWritten("while Stripe is away", 0)
				mended()
				r.catchesUp()
				s.is("PAY-AC10 when it answers again on sale are", s.sold(), strings.Replace(asSetUp, "Small 13", "Small 14", 1))
				s.hasWritten("when it answers again", 0)
				r.stops()
			})
		})
	}
}

// TestAStartWhileStripeIsAway: the service answers as before, and takes the list as soon as
// Stripe is back, though no news came.
func TestAStartWhileStripeIsAway(t *testing.T) { // PAY-AC1, PAY-R16
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newShop(t, 0)
		s.from(night.Add(12 * time.Hour))
		s.roundAt(s.now().Add(-time.Hour))
		mended := s.stripe.Breaks("* *", stripetest.Away)
		r := s.starts(setup{till: s.client, polls: day, clock: time.Now})
		r.Start()
		support.Passes(10 * time.Minute)
		s.is("PAY-R16 while Stripe is away on sale is", s.sold(), "")
		mended()
		support.Passes(time.Minute)
		s.is("PAY-AC1 a minute after it is back on sale are", s.sold(), asSetUp)
		s.hasWritten("after that start", 0)
		r.stops()
	})
}

// TestNothingOfOursInStripeIsAMistake, and never a reason to sell nothing: another key, or the
// settings were taken away.
func TestNothingOfOursInStripeIsAMistake(t *testing.T) { // PAY-AC3, PAY-R2
	t.Parallel()
	for what, away := range map[string]func(s *shop, short string){
		"without our setting": func(s *shop, short string) { s.sets(short, "formward=") },
		"not on sale":         func(s *shop, short string) { s.changes(short, "active", "false") },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s := newShop(t, 1)
			r := s.opens()
			r.catchesUp()
			s.pays(0, "Small")
			for _, short := range []string{"start", "small", "big", "mail"} {
				away(s, short)
			}
			s.stripe.Does("POST", "products", "name", "Of another shop")
			s.unheard()
			for range 3 {
				r.round() // no news of a product without our setting is about ours
			}
			s.is("PAY-AC3 on sale are", s.sold(), asSetUp)
			s.hasWritten("with nothing of ours", 1)
			s.by(func(m *service.Main) error {
				p, err := m.InForce(s.ids[0])
				s.is("PAY-AC3 who has a plan has forms", fmt.Sprint(p.Forms), "13")
				return err
			})
		})
	}
}

// TestManyNewsAreOneReasonToLook, and what gives none is none.
func TestManyNewsAreOneReasonToLook(t *testing.T) { // PAY-AC30, PAY-AC31, design E1, E3, E23
	t.Parallel()
	s := newShop(t, 0)
	r := s.opens()
	r.catchesUp()
	began := s.reads()
	for n := range 50 {
		s.sets("small", fmt.Sprint("forms=", 100+n))
	}
	news := s.stripe.News()[s.told:]
	s.hears(r)
	for _, n := range slices.Backward(news) { // once more, in the wrong order
		if got := r.posts(bytes.NewReader(n.Body), s.proof(n.Body)); got != http.StatusOK {
			t.Fatalf("design E1 news that comes twice is answered %d, want 200", got)
		}
	}
	r.catchesUp()
	s.is("PAY-AC30 on sale are", s.sold(), strings.Replace(asSetUp, "Small 13", "Small 149", 1))
	if n := s.reads() - began; n != 1 {
		t.Errorf("design E3 for 50 changes told twice the list was read %d times, want once", n)
	}
	r.catchesUp()
	if got := r.posts(bytes.NewReader(news[0].Body), s.proof(news[0].Body)); got != http.StatusOK {
		t.Errorf("design E1 news that was looked at already is answered %d, want 200", got)
	}
	r.catchesUp()
	if n := s.reads() - began; n != 1 {
		t.Errorf("design E1 for news that was looked at the list was read again: %d times", n)
	}

	// Of something that isn't ours.
	s.stripe.Does("POST", "products", "name", "Of another shop")
	s.hears(r)
	r.catchesUp()
	if n := s.reads() - began; n != 1 {
		t.Errorf("PAY-AC31 for a product that isn't ours the list was read: %d times", n)
	}
	if n := s.waits(pay.TheProducts); n != 0 {
		t.Errorf("design E3 looked at, %d news still wait", n)
	}
}

// TestNewsAboutACustomerIsKeptForWhoeverLooks at customers (T21): it is no reason to read what
// is sold, and nothing it says is written down.
func TestNewsAboutACustomerIsKeptForWhoeverLooks(t *testing.T) { // PAY-R14, design E1, E3
	t.Parallel()
	s := newShop(t, 1)
	r := s.opens()
	r.catchesUp()
	began := s.reads()
	s.stripe.Bought(s.ids[0], stripetest.Good, s.price["small"])
	s.hears(r)
	r.catchesUp()
	if n := s.reads() - began; n != 0 {
		t.Errorf("design E3 for the news of a customer the list of products was read %d times", n)
	}
	if n := s.waits(pay.ACustomer); n == 0 {
		t.Error("design E3 the news about a customer is gone, and nobody has looked at them")
	}
	r.stops()
	for _, name := range []string{"service.db", "service.db-wal"} {
		content, err := os.ReadFile(strings.TrimSuffix(s.file(-1), "service.db") + name)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		for _, word := range []string{"owner@example.com", string(stripetest.Good), "visa"} {
			if bytes.Contains(content, []byte(word)) {
				t.Errorf("design E1 what the news says is written down in %s: %q", name, word)
			}
		}
	}
}

// TestNewsThatComesWhileStripeIsReadIsAnotherReason: what was read is from before it. And where
// the round reads Stripe meanwhile, the older answer is not the one that stays.
func TestNewsThatComesWhileStripeIsReadIsAnotherReason(t *testing.T) { // PAY-AC30, PAY-AC1, design E1
	t.Parallel()
	for what, round := range map[string]bool{"and then the next look": false, "and the round of the night": true} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s := newShop(t, 0)
				r := s.opens()
				done, letGo := s.stripe.Holds("GET /v1/prices") // after the products
				defer letGo()
				var both sync.WaitGroup
				both.Go(func() { r.LookAtStripe(context.Background()) })
				support.Within(t, support.Hangs, done, "the first look to have read the products")
				s.sets("small", "forms=14")
				s.hears(r)
				if round {
					both.Go(func() { r.Round(context.Background()) })
					support.Passes(time.Second) // it has come as far as it can beside the first look
				}
				letGo()
				both.Wait()
				r.catchesUp()
				s.is("PAY-AC1 changed while it was read on sale are", s.sold(), strings.Replace(asSetUp, "Small 13", "Small 14", 1))
				r.stops()
			})
		})
	}
}

// TestNewsIsAnsweredOnceItIsNoted, before anybody asks Stripe: it waits only seconds for it.
func TestNewsIsAnsweredOnceItIsNoted(t *testing.T) { // PAY-R14, PAY-R16, design E1, E3
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newShop(t, 0)
		r := s.opens()
		r.catchesUp()
		mended := s.stripe.Breaks("* *", stripetest.Never)
		s.sets("small", "forms=12")
		s.hears(r)
		var look sync.WaitGroup
		look.Go(func() { r.LookAtStripe(context.Background()) })
		support.Passes(time.Second) // it asks Stripe now, and waits for its answer
		s.sets("small", "forms=14")
		began := time.Now()
		s.hears(r)
		if took := time.Since(began); took > time.Second {
			t.Errorf("design E3 while Stripe doesn't answer its news is answered after %v", took)
		}
		look.Wait()
		mended()
		r.catchesUp()
		s.is("design E3 on sale are", s.sold(), strings.Replace(asSetUp, "Small 13", "Small 14", 1))
		r.stops()
	})
}

// TestNewsThatCanNotBeNotedIsToldAgain: Stripe sends it again only where it isn't answered 200.
func TestNewsThatCanNotBeNotedIsToldAgain(t *testing.T) { // PAY-R14, design E3
	t.Parallel()
	s := newShop(t, 0)
	r := s.opens()
	r.catchesUp()
	s.sets("small", "forms=14")
	news := s.stripe.News()[s.told]
	s.sql(-1, "CREATE TRIGGER zz BEFORE INSERT ON stripe_news BEGIN SELECT RAISE(ABORT, 'zz'); END")
	if got := r.posts(bytes.NewReader(news.Body), s.proof(news.Body)); got < 500 {
		t.Errorf("design E3 news that can't be noted is answered %d, want a 5xx", got)
	}
	s.sql(-1, "DROP TRIGGER zz")
	s.hears(r)
	r.catchesUp()
	s.is("design E3 told again on sale are", s.sold(), strings.Replace(asSetUp, "Small 13", "Small 14", 1))
}

// TestTheSameNewsManyTimesAtOnce is answered 200 each time, and is one.
func TestTheSameNewsManyTimesAtOnce(t *testing.T) { // PAY-AC30, design E1
	t.Parallel()
	s := newShop(t, 0)
	r := s.opens()
	r.catchesUp()
	s.sets("small", "forms=14")
	news := s.stripe.News()[s.told]
	answers := make([]int, 20)
	var all sync.WaitGroup
	for n := range answers {
		all.Go(func() { answers[n] = r.posts(bytes.NewReader(news.Body), s.proof(news.Body)) })
	}
	all.Wait()
	for _, got := range answers {
		if got != http.StatusOK {
			t.Errorf("design E1 the same news many times at once is answered %v, want 200 each time", answers)
			break
		}
	}
	r.settled()
	if n := s.waits(pay.TheProducts); n > 1 {
		t.Errorf("design E1 it is noted %d times", n)
	}
}

// TestNewsThatIsNotProvenLeavesNothingBehind.
func TestNewsThatIsNotProvenLeavesNothingBehind(t *testing.T) { // PAY-AC31, PAY-R15, design E21
	t.Parallel()
	s := newShop(t, 0)
	r := s.opens()
	r.catchesUp()
	began := s.reads()
	s.sets("small", "forms=14")
	body := s.stripe.News()[s.told].Body
	live := bytes.ReplaceAll(body, []byte(`"livemode": false`), []byte(`"livemode": true`))
	if bytes.Equal(live, body) {
		t.Fatal("the news doesn't say its mode")
	}
	long := append(slices.Clone(body), bytes.Repeat([]byte(" "), stripepay.MostNews+1-len(body))...)
	for what, tc := range map[string]struct {
		body  []byte
		proof string
	}{
		"without a proof":          {body, ""},
		"with a proof of another":  {body, stripetest.Proof(body, "whsec_"+"another", s.now())},
		"changed on its way":       {bytes.Replace(body, []byte("Small"), []byte("Smell"), 1), s.proof(body)},
		"from an hour ago":         {body, stripetest.Proof(body, stripetest.Secret, s.now().Add(-time.Hour))},
		"with a proof that is one": {body, "t=,v1="},
		"of Stripe's other mode":   {live, s.proof(live)},
		"over 1 MB":                {long, s.proof(long)},
		"that says nothing":        {nil, s.proof(nil)},
		"that is no news":          {[]byte("hello"), s.proof([]byte("hello"))},
	} {
		if got := r.posts(bytes.NewReader(tc.body), tc.proof); got < 400 || got > 499 {
			t.Errorf("PAY-AC31 news %s is answered %d, want a refusal", what, got)
		}
	}
	r.catchesUp()
	if n, asked := s.waits(pay.TheProducts), s.reads()-began; n != 0 || asked != 0 {
		t.Errorf("PAY-AC31 of news that was refused %d are noted, and Stripe's list was read %d times", n, asked)
	}
	// Whole up to the limit, and not a byte less.
	full := long[:stripepay.MostNews]
	if got := r.posts(bytes.NewReader(full), s.proof(full)); got != http.StatusOK {
		t.Errorf("design §3 genuine news of 1 MB is answered %d, want 200", got)
	}
}

// unread is a body that nobody may touch.
type unread struct{ read bool }

func (u *unread) Read([]byte) (int, error) { u.read = true; return 0, io.EOF }

// TestNewsThatCanNotBeProvenIsNotEvenRead: its header says so already, and what somebody sends
// with it costs nothing. What the proof takes is read, whatever else stands in the header.
func TestNewsThatCanNotBeProvenIsNotEvenRead(t *testing.T) { // PAY-AC31, PAY-R15, review I1
	t.Parallel()
	s := newShop(t, 0)
	r := s.opens()
	r.catchesUp()
	const sum = "5257a869e7ecebeda32affa62cdca3fa51cad7e77a0e56ff536d0ce8e108d8bd"
	at := func(ago time.Duration) string { return fmt.Sprintf("t=%d", s.now().Add(-ago).Unix()) }
	for what, proof := range map[string]string{
		"without a header":                         "",
		"with something else in it":                "zz",
		"without a time":                           "v1=" + sum,
		"with an empty time":                       "t=,v1=" + sum,
		"with a time that is none":                 "t=zz,v1=" + sum,
		"without a sum":                            at(0),
		"with an empty sum":                        at(0) + ",v1=",
		"with a sum of an older kind":              at(0) + ",v0=" + sum,
		"from a second over five minutes ago":      at(5*time.Minute+time.Second) + ",v1=" + sum,
		"from a year ago":                          at(365*day) + ",v1=" + sum,
		"from the first second there was":          "t=1,v1=" + sum,
		"with a time that no number is so big":     "t=99999999999999999999999,v1=" + sum,
		"with a new time, and an old one after it": at(0) + "," + at(time.Hour) + ",v1=" + sum,
	} {
		body := new(unread)
		if got := r.posts(body, proof); got < 400 || got > 499 {
			t.Errorf("PAY-AC31 news %s is answered %d, want a refusal", what, got)
		}
		if body.read {
			t.Errorf("PAY-AC31 news %s is read, and its header says that it can't be proven", what)
		}
	}
	s.sets("small", "forms=14")
	body := s.stripe.News()[s.told].Body
	genuine := s.proof(body)
	stamp, own, _ := strings.Cut(genuine, ",")
	for what, proof := range map[string]string{
		"as Stripe sends it":                     genuine,
		"with an older kind beside it":           genuine + ",v0=" + sum,
		"with two secrets, while one is changed": stamp + ",v1=" + sum + "," + own,
		"from a second under five minutes ago":   stripetest.Proof(body, stripetest.Secret, s.now().Add(-5*time.Minute+time.Second)),
	} {
		if got := r.posts(bytes.NewReader(body), proof); got != http.StatusOK {
			t.Errorf("PAY-R15 genuine news %s is answered %d, want 200", what, got)
		}
	}
}

// endless is a body that goes on, and counts how much of it is read.
type endless struct{ read int }

func (e *endless) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = ' '
	}
	e.read += len(p)
	return len(p), nil
}

// TestAFloodOfFalseNewsCostsNothing: not a write, no question to Stripe, no line of the log for
// each, and of each no more than 1 MB is read.
func TestAFloodOfFalseNewsCostsNothing(t *testing.T) { // PAY-AC31, PAY-R15
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	s := newShop(t, 0)
	r := s.opens()
	r.catchesUp()
	s.sets("small", "forms=14")
	body := s.stripe.News()[s.told].Body
	aside, err := support.Open(s.file(-1))
	s.must(err)
	defer aside.Close()
	aside.SetMaxOpenConns(1)
	version := func() (n int) {
		s.must(aside.QueryRow("PRAGMA data_version").Scan(&n))
		return n
	}
	was, asked := version(), len(s.stripe.Asked())
	const many = 600
	said := ownprocess.Logged(func() {
		for n := range many {
			proof := stripetest.Proof(body, fmt.Sprint("whsec_", n), s.now())
			if n%3 == 0 { // what somebody has caught, once
				proof = stripetest.Proof(body, stripetest.Secret, s.now().Add(-time.Hour))
			}
			if got := r.posts(bytes.NewReader(body), proof); got < 400 || got > 499 {
				t.Fatalf("PAY-AC31 false news is answered %d", got)
			}
		}
		big := new(endless)
		if got := r.posts(big, "t=1,v1=00"); got < 400 || got > 499 {
			t.Errorf("PAY-AC31 news without an end is answered %d", got)
		}
		if big.read > stripepay.MostNews+64<<10 {
			t.Errorf("PAY-AC31 of news without an end %d bytes are read", big.read)
		}
	})
	if now := version(); now != was {
		t.Error("PAY-R15 false news was written down")
	}
	if n := len(s.stripe.Asked()) - asked; n != 0 {
		t.Errorf("PAY-R15 for false news Stripe was asked %d times", n)
	}
	if lines := strings.Count(said, "\n"); lines > many/50 {
		t.Errorf("PAY-R15 of %d false news the log has %d lines:\n%.600s", many, lines, said)
	}
}

// TestTheLogSaysOnceThatStripeIsAway, and not each minute.
func TestTheLogSaysOnceThatStripeIsAway(t *testing.T) { // PAY-R16
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	s := newShop(t, 0)
	r := s.opens()
	r.catchesUp()
	mended := s.stripe.Breaks("* *", stripetest.Away)
	s.sets("small", "forms=14")
	s.hears(r)
	said := ownprocess.Logged(func() {
		for range 60 {
			r.catchesUp()
		}
	})
	if n := strings.Count(said, "\n"); n < 1 || n > 3 || !strings.Contains(said, "Stripe") {
		t.Errorf("PAY-R16 in an hour without Stripe the log has %d lines, want one that says so:\n%.600s", n, said)
	}
	if strings.Contains(said, stripetest.Key) {
		t.Error("PAY-R15 the log has the key")
	}
	mended()
	r.catchesUp()
	s.is("PAY-R16 when it answers again on sale are", s.sold(), strings.Replace(asSetUp, "Small 13", "Small 14", 1))
}

// TestNewsIsForgottenAfterAMonth, once it was looked at: told again after that it is new.
func TestNewsIsForgottenAfterAMonth(t *testing.T) { // design §2
	t.Parallel()
	s := newShop(t, 0)
	r := s.opens()
	r.catchesUp()
	tells := func() (waits int) {
		s.by(func(m *service.Main) error {
			return m.NoteNews(pay.News{ID: "evt_zz", Kind: "product.updated", About: pay.TheProducts, At: s.now()})
		})
		return s.waits(pay.TheProducts)
	}
	if n := tells(); n != 1 {
		t.Fatalf("design §2 %d news are noted, want one", n)
	}
	r.catchesUp()
	began := s.now()
	for _, tc := range []struct{ days, waits int }{{1, 0}, {29, 0}, {31, 1}} {
		s.later(began.Add(time.Duration(tc.days) * day))
		r.round()
		if n := tells(); n != tc.waits {
			t.Errorf("design §2 told again after %d days %d news wait to be looked at, want %d", tc.days, n, tc.waits)
		}
	}
}

// TestWithoutStripeNothingOfItIsDone: a hosted service without the two settings is as before.
func TestWithoutStripeNothingOfItIsDone(t *testing.T) { // PAY-AC5, PAY-R4
	t.Parallel()
	f := newFolder(t, 1)
	f.tells, f.asked = true, runner
	r := f.starts(setup{})
	before := f.list(-1, "SELECT id || forms || first FROM plans ORDER BY id")
	r.LookAtStripe(context.Background())
	r.settled()
	r.round()
	f.is("PAY-R4 the plans are", f.list(-1, "SELECT id || forms || first FROM plans ORDER BY id"), before)
	if told := f.all(); len(told) != 0 {
		t.Errorf("PAY-R4 without Stripe somebody was told %q", told)
	}
}

// TestAStopWaitsForNoAnswerOfStripe: Docker gives a stop ten seconds, and Stripe may take as long
// for one answer. A look that the stop ends has not failed, and what it was for is looked at after
// the next start.
func TestAStopWaitsForNoAnswerOfStripe(t *testing.T) { // PAY-R16, PAY-AC10, review M1
	t.Parallel()
	for what, look := range map[string]func(r *running){
		"the look of each minute": func(r *running) { r.LookAtStripe(context.Background()) },
		"the round of the night":  func(r *running) { r.Round(context.Background()) },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			if !ownprocess.Is(t) { // it reads the log
				return
			}
			synctest.Test(t, func(t *testing.T) {
				s := newShop(t, 0)
				s.from(night.Add(12 * time.Hour))
				r := s.starts(setup{till: s.client, clock: time.Now})
				r.catchesUp()
				s.sets("small", "forms=14")
				s.hears(r)
				mended := s.stripe.Breaks("* *", stripetest.Never)
				asked := len(s.stripe.Asked())
				var took time.Duration
				said := ownprocess.Logged(func() {
					ended := make(chan time.Time, 1)
					go func() { look(r); ended <- time.Now() }()
					support.Passes(3 * time.Second)
					if len(s.stripe.Asked()) == asked {
						t.Error("Stripe wasn't asked, so this tests nothing")
					}
					began := time.Now()
					r.work.Stop()
					took = (<-ended).Sub(began)
				})
				if took > time.Second {
					t.Errorf("PAY-R16 a stop waits %v for an answer of Stripe, want a second at most", took)
				}
				if strings.Contains(said, "Stripe") || strings.Contains(said, "sign up") {
					t.Errorf("PAY-R16 the log calls it a failure that a stop ended the look:\n%s", said)
				}
				r.stops()
				mended()
				r = s.starts(setup{till: s.client, clock: time.Now})
				r.catchesUp()
				s.is("PAY-AC10 after the next start on sale are", s.sold(), strings.Replace(asSetUp, "Small 13", "Small 14", 1))
				r.stops()
			})
		})
	}
}

// TestTheLineAboutAWrongSecretIsKeptForThat: a body that broke off says nothing of the secret, and
// doesn't use up the one line that there is.
func TestTheLineAboutAWrongSecretIsKeptForThat(t *testing.T) { // PAY-R15, PAY-AC31, review M3
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	s := newShop(t, 0)
	r := s.opens()
	r.catchesUp()
	s.sets("small", "forms=14")
	body := s.stripe.News()[s.told].Body
	breaksOff := func() {
		t.Helper()
		half := io.MultiReader(bytes.NewReader(body[:len(body)/2]), iotest.ErrReader(io.ErrUnexpectedEOF))
		if got := r.posts(half, s.proof(body)); got == http.StatusOK {
			t.Error("PAY-R14 half of the news is answered 200, so Stripe never sends it again")
		}
	}
	if said := ownprocess.Logged(func() { breaksOff(); breaksOff() }); strings.Contains(said, "STRIPE_WEBHOOK_SECRET") {
		t.Errorf("PAY-R15 of a body that broke off the log speaks of the secret:\n%s", said)
	}
	wrong := func() {
		t.Helper()
		if got := r.posts(bytes.NewReader(body), stripetest.Proof(body, "whsec_"+"another", s.now())); got < 400 || got > 499 {
			t.Errorf("PAY-AC31 news of another secret is answered %d", got)
		}
	}
	if said := ownprocess.Logged(func() { wrong(); breaksOff(); wrong() }); strings.Count(said, "STRIPE_WEBHOOK_SECRET") != 1 {
		t.Errorf("PAY-R15 of a wrong secret, after a body that broke off and with one in between, the log says:\n%s\nwant one line that names the setting", said)
	}
}

// TestTheLogSaysOnceThatThereIsSomethingToMend: whoever reads only the log sees why nothing new is
// sold. What was typed isn't in it.
func TestTheLogSaysOnceThatThereIsSomethingToMend(t *testing.T) { // PAY-AC3, PAY-R15, review M4
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	s := newShop(t, 0)
	r := s.opens()
	r.catchesUp()
	mends := map[string]string{"1": "there is 1 thing to mend in Stripe", "2": "there are 2 things to mend in Stripe", "3": "there are 3 things to mend in Stripe"}
	lines := func(what, wrong string, looks int, settings ...string) string {
		t.Helper()
		for _, one := range settings {
			s.sets("small", one)
		}
		s.hears(r)
		said := ownprocess.Logged(func() {
			for range looks {
				r.catchesUp()
			}
		})
		n := 0
		for line := range strings.Lines(said) {
			if strings.Contains(line, "formward plan check") {
				n++
				if want := mends[wrong]; want == "" || !strings.Contains(line, want) {
					t.Errorf("PAY-AC3 %s the line doesn't say %q: %s", what, want, line)
				}
			}
		}
		if wrong != "" && n != 1 {
			t.Errorf("PAY-AC3 %s %d lines of the log name \"formward plan check\", want one:\n%s", what, n, said)
		}
		for _, typed := range []string{"Small", "zz-f", "zz-u", "zz-w"} {
			if strings.Contains(said, typed) {
				t.Errorf("PAY-R15 %s the log has %q, which somebody typed:\n%s", what, typed, said)
			}
		}
		return said
	}
	lines("at the first look at two mistakes", "2", 1, "forms=zz-f|users=zz-u")
	s.changes("big", "name", "Big, still made up")
	if said := lines("", "", 5); said != "" {
		t.Errorf("PAY-AC3 at five more looks with the same two the log says once more:\n%s", said)
	}
	lines("with a third", "3", 3, "agents=zz-w")
	if said := lines("", "", 2, "forms=13|users=12|agents=yes"); said != "" {
		t.Errorf("PAY-AC3 with all of it mended the log says:\n%s", said)
	}
	lines("with one of them made again", "1", 2, "forms=zz-f")
}

// TestThatNobodyCanSignUpIsSaidOnceItIsKnown: at a first start there is no first plan until the
// first look has ended, half a second later. That is no news. With none after that it is.
func TestThatNobodyCanSignUpIsSaidOnceItIsKnown(t *testing.T) { // PAY-AC1, PAY-AC3, PAY-R16, the lead's L1
	t.Parallel()
	const line = "there is no first plan yet, so nobody can sign up"
	for what, tc := range map[string]struct {
		before func(s *shop)
		had    bool // a list from before
		says   int
	}{
		"all is right":                           {func(*shop) {}, false, 0},
		"no plan is the first":                   {func(s *shop) { s.sets("start", "first=no") }, false, 1},
		"there is a mistake elsewhere":           {func(s *shop) { s.sets("big", "forms=zz") }, false, 1},
		"Stripe is away":                         {func(s *shop) { s.stripe.Breaks("* *", stripetest.Away) }, false, 1},
		"a mistake, and a first one from before": {func(s *shop) { s.sets("big", "forms=zz") }, true, 0},
		"Stripe is away, and one from before":    {func(s *shop) { s.stripe.Breaks("* *", stripetest.Away) }, true, 0},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			if !ownprocess.Is(t) { // it reads the log
				return
			}
			s := newShop(t, 0)
			s.sql(-1, "DELETE FROM plans")
			if tc.had {
				r := s.opens()
				r.catchesUp()
				r.stops()
			}
			tc.before(s)
			s.unheard()
			r := s.opens()
			said := ownprocess.Logged(r.catchesUp)
			if n := strings.Count(said, line); n != tc.says {
				t.Errorf("PAY-AC1 after the first look the log says %d times that nobody can sign up, want %d:\n%s", n, tc.says, said)
			}
			if again := ownprocess.Logged(func() { r.catchesUp(); r.catchesUp() }); strings.Contains(again, line) {
				t.Errorf("PAY-AC1 at the next looks the log says it again:\n%s", again)
			}
		})
	}
}
