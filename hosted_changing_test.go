package main

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// The driver of the tests of changing what is paid (T24 of phase 3, and T25): beside
// hosted_counter_test.go, whose counter it goes on with. What is expected comes from
// planning/specs/payments.md, the design's E4 to E34, the epic, and the drawings plan.pay.change,
// plan.pay.down and plan.choose.unfit. Every name, number and price is made up.

const (
	upgradeFor = "Upgrade and pay "
	goDown     = "Go down on "
	keepMine   = "Keep my plan"
	otherCard  = "Use another card"
	keepAt     = "/plan/keep"
	bankSaidNo = "The bank said no"
)

// aPayer is the counter on a day of a month that Acme has paid whole for these.
func aPayer(t *testing.T, day time.Time, shorts ...string) *counter {
	t.Helper()
	return aPayerOf(t, nil, day, shorts...)
}

// aPayerWithMail is aPayer where emails go out. Ada and Mia own Acme, and Jon is an admin of it.
func aPayerWithMail(t *testing.T, day time.Time, shorts ...string) *counter {
	t.Helper()
	c := aPayerOf(t, postbox.Open(t), day, shorts...)
	c.becomes(c.mia, c.acme, roles.Owner)
	c.joinsAs(c.jon, c.acme, c.ada, roles.Admin)
	return c
}

func aPayerOf(t *testing.T, letters *postbox.Box, day time.Time, shorts ...string) *counter {
	t.Helper()
	c := aPayerAt(t, day, func(d *hostedDeps) {
		if letters != nil {
			d.sendsTo(letters)
		}
	}, shorts...)
	c.letters = letters
	return c
}

// aPayerAt is aPayer in a program that is started with something else beside.
func aPayerAt(t *testing.T, day time.Time, more func(*hostedDeps), shorts ...string) *counter {
	t.Helper()
	c := aCounter(t, time.Date(day.Year(), day.Month()-1, 20, 12, 0, 0, 0, time.UTC), more)
	c.paysFor(stripetest.Good, shorts...)
	c.itIs(day)
	c.takesOver()
	return c
}

// paysFor has Acme pay for these from now on, as if it came from the payment page.
func (c *counter) paysFor(with stripetest.Card, shorts ...string) {
	c.t.Helper()
	c.stripe.Bought(c.acme, with, c.priced(shorts...)...)
	c.takesOver()
	now, _, _ := c.stands()
	if len(now) != len(shorts) {
		c.t.Fatalf("Stripe has %q for it, want %q", now, shorts)
	}
}

func (c *counter) priced(shorts ...string) (all []string) {
	for _, short := range shorts {
		all = append(all, c.price[short])
	}
	return all
}

// alsoSells is one plan more. Such a one is dearer or cheaper as its price says, whatever it allows.
func (c *counter) alsoSells(short, name string, cents int, settings string) {
	c.t.Helper()
	c.product[short], c.price[short] = c.stripe.Sells(name, cents, stripeSettings(settings))
	c.takesOver()
}

// there is somebody who changes it at Stripe beside the pages: another page of ours that is
// built later, or a customer at Link.
func (c *counter) there() (at *stripepay.Client, subscription string) {
	c.t.Helper()
	at, err := stripepay.New(stripepay.Options{Key: stripetest.Key, Secret: stripetest.Secret, URL: "https://stripe.invalid", Direct: c.stripe.Transport(), Now: c.now})
	c.must(err)
	return at, fmt.Sprint(c.subscription()["id"])
}

// notes has it noted for the 1st that these hold then, or none, and the service hears of it.
func (c *counter) notes(shorts ...string) {
	c.t.Helper()
	at, subscription := c.there()
	if key := fmt.Sprint("zz-", c.now().UnixNano()); len(shorts) == 0 {
		c.must(at.CancelAtEnd(c.t.Context(), key, subscription))
	} else {
		c.must(at.ChangeLater(c.t.Context(), key, subscription, c.priced(shorts...)))
	}
	c.must(c.behind.Look(c.t.Context(), c.acme)) // there is no news of what is only noted
}

// picks has Acme pay with another card from now on, chosen on Stripe's page of it.
func (c *counter) picks(with stripetest.Card) {
	c.t.Helper()
	c.picksUnseen(with)
	c.takesOver()
}

// picksUnseen is picks, and the service has not heard of it.
func (c *counter) picksUnseen(with stripetest.Card) {
	c.t.Helper()
	at, _ := c.there()
	page, err := at.CardPage(c.t.Context(), fmt.Sprint(c.subscription()["customer"]), "https://forms.example/ok")
	c.must(err)
	c.stripe.Picks(page, with)
}

// ---- what Stripe has ----

// subscription is that of Acme at Stripe, as somebody sees it who works there.
func (c *counter) subscription() map[string]any {
	c.t.Helper()
	found := c.subscriptions()
	if len(found) != 1 {
		c.t.Fatalf("PAY-R14 Acme has %d subscriptions, want one", len(found))
	}
	return found[0]
}

// subscriptions are those of Acme that are there: one that has ended isn't among them.
func (c *counter) subscriptions() (found []map[string]any) {
	c.t.Helper()
	rows, _ := c.inStripe("GET", "subscriptions", "limit", "100")["data"].([]any)
	for _, one := range rows {
		if is := one.(map[string]any); is["metadata"].(map[string]any)["organization"] == c.acme {
			found = append(found, is)
		}
	}
	return found
}

// stands is what Stripe has Acme pay for, by the names of the things, and what is noted for the
// 1st at that moment: nil where all goes on. An end is an empty list. From midnight UTC on what
// was noted counts here, and Stripe itself takes ten hours more (design E22).
func (c *counter) stands() (now, next []string, at time.Time) {
	c.t.Helper()
	if len(c.subscriptions()) == 0 {
		return []string{}, nil, at
	}
	is := c.subscription()
	price := func(id any) string {
		return fmt.Sprint(c.sale(c.inStripe("GET", "prices/"+fmt.Sprint(id))["product"])["name"])
	}
	var until int64
	for _, one := range is["items"].(map[string]any)["data"].([]any) {
		row := one.(map[string]any)
		now, until = append(now, price(row["price"].(map[string]any)["id"])), int64(row["current_period_end"].(float64))
	}
	if is["cancel_at"] != nil {
		next = []string{}
	} else if k, _ := is["schedule"].(string); k != "" {
		for _, one := range c.inStripe("GET", "subscription_schedules/"+k)["phases"].([]any) {
			if phase := one.(map[string]any); int64(phase["start_date"].(float64)) >= until {
				for _, row := range phase["items"].([]any) {
					next = append(next, price(row.(map[string]any)["price"]))
				}
			}
		}
	}
	slices.Sort(now)
	slices.Sort(next)
	if slices.Equal(next, now) { // a schedule that changes nothing notes nothing
		next = nil
	}
	if at = time.Unix(until, 0).UTC().Truncate(24 * time.Hour); next != nil && !c.now().Before(at) {
		return next, nil, at
	}
	return now, next, at
}

func (c *counter) sale(id any) map[string]any {
	c.t.Helper()
	return c.inStripe("GET", "products/"+fmt.Sprint(id))
}

// saidThere puts stands into words: "Big, Email; then Small", or "; then nothing".
func (c *counter) saidThere() string {
	c.t.Helper()
	now, next, _ := c.stands()
	says := strings.Join(now, ", ")
	switch {
	case next == nil:
		return says
	case len(next) == 0:
		return says + "; then nothing"
	}
	return says + "; then " + strings.Join(next, ", ")
}

// billed are the sums of the invoices that were paid, the oldest first. One that was too small
// to take is among them, and its sum is on the next one's payment.
func (c *counter) billed() (all []int64) { c.t.Helper(); return c.invoicesThatAre("paid") }

// owed are those that are open.
func (c *counter) owed() []int64 { c.t.Helper(); return c.invoicesThatAre("open") }

func (c *counter) invoicesThatAre(status string) (all []int64) {
	c.t.Helper()
	rows, _ := c.inStripe("GET", "invoices", "limit", "100", "status", status)["data"].([]any)
	for _, one := range slices.Backward(rows) {
		all = append(all, int64(one.(map[string]any)["total"].(float64)))
	}
	return all
}

// writes is how many requests there were that make or change something at Stripe.
func (c *counter) writes() (n int) {
	for _, one := range c.stripe.Asked() {
		if one.Method != http.MethodGet && one.Path != "/v1/invoices/create_preview" {
			n++
		}
	}
	return n
}

// ---- what our side says ----

// agrees fails unless the limits in force and the page of the plan say what Stripe has.
func (c *counter) agrees(what string, v *visitor) answer {
	c.t.Helper()
	now, next, at := c.stands()
	plan, emails := c.gives(now)
	c.is(what+" and Stripe has "+c.saidThere()+", here it has", c.has(c.acme), fmt.Sprintf("%s with %d emails", plan, emails))
	a := plainly(mainOf(v.at("/plan")))
	a.saysAll(c.t, what, "is on the "+plan+" plan")
	then, _ := c.gives(next)
	if keeps := a.buttonOf(keepMine) != nil || a.buttonOf("Keep the plan") != nil; next == nil || then == plan {
		if keeps {
			c.t.Errorf("%s nothing is noted for the plan, and the page has %q", what, keepMine)
		}
	} else if !keeps {
		c.t.Errorf("design E30 %s the %s plan is noted, and the page has no %q: %.500s", what, then, keepMine, a.words)
	} else {
		a.saysAll(c.t, "design E30 "+what, then, at.Format("January 2"), at.AddDate(0, 0, -1).Format("January 2"))
	}
	return a
}

// gives is the plan and the emails of what is paid for: the first plan where no other is.
func (c *counter) gives(names []string) (plan string, emails int) {
	c.t.Helper()
	add := func(is map[string]any) bool {
		settings := is["metadata"].(map[string]any)
		var n int
		if s, has := settings["emails"].(string); has {
			_, err := fmt.Sscan(s, &n)
			c.must(err)
		}
		emails += n
		return settings["formward"] == "plan"
	}
	for _, name := range names {
		for _, id := range c.product {
			if is := c.sale(id); is["name"] == name && add(is) {
				plan = name
			}
		}
	}
	if plan == "" {
		is := c.sale(c.product["start"])
		add(is)
		plan = fmt.Sprint(is["name"])
	}
	return plan, emails
}

// namedSum is a page that names a sum, and what its button sends.
type namedSum struct {
	page           answer
	button         string // all of it
	path           string
	form           url.Values
	today, monthly int64 // in cents, as the page says them
}

// offers opens the page of a plan for somebody who pays already.
func (c *counter) offers(v *visitor, short string) namedSum {
	c.t.Helper()
	return c.offerOn(v, c.opensPay(v, short), upgradeFor)
}

// offerOn reads a page that names a sum. Its button begins with these words, and names the sum
// too: "Upgrade and pay $12.30", or "Add and pay $1.20" for an extra (T25).
func (c *counter) offerOn(v *visitor, page answer, begins string) namedSum {
	c.t.Helper()
	o := namedSum{page: page}
	for _, one := range buttonsOf(page) {
		if strings.HasPrefix(one, begins) {
			o.button = one
		}
	}
	if o.button == "" {
		c.t.Fatalf("%s (%d) has no button that begins with %q, but %q: %.600s", page.path, page.status, begins, buttonsOf(page), mainOf(page).words)
	}
	o.path, o.form = v.fills(page, o.button, nil)
	today := strings.Fields(strings.ReplaceAll(page.said(c.t, "Today"), ", ", " "))[0]
	o.today, o.monthly = centsOf(c.t, today), centsOf(c.t, strings.SplitN(page.said(c.t, "Every month"), ", ", 2)[0])
	if sum := strings.TrimPrefix(o.button, begins); sum != today {
		c.t.Errorf("plan.pay.change the button says %q, and the page %q today", o.button, today)
	}
	return o
}

// centsOf reads a sum as Shown writes it: "$1,234.50" or "$0".
func centsOf(t *testing.T, sum string) int64 {
	t.Helper()
	plain, is := strings.CutPrefix(strings.ReplaceAll(sum, ",", ""), "$")
	if !is {
		t.Fatalf("%q is no sum in dollars", sum)
	}
	if plain == "0" {
		return 0
	}
	return centsIn(t, plain)
}

// presses sends what a page would, and says whether it was done. Then exactly the sum was taken
// that the page named. Else nothing was, and all is as it was (the epic's T24, PAY-AC13).
func (c *counter) presses(what string, v *visitor, o namedSum) (done bool, a answer) {
	c.t.Helper()
	had, was := c.billed(), c.saidThere()
	a = plainly(v.lands(c.notToStripe(what, v.post(o.path, o.form))))
	switch more := c.billed()[len(had):]; {
	case len(more) == 1 && more[0] == o.today:
		return true, a
	case len(more) > 0:
		c.t.Fatalf("PAY-AC13 %s the page named %d, and taken is %v", what, o.today, more)
	}
	if is := c.saidThere(); is != was {
		c.t.Fatalf("PAY-AC13 %s nothing was taken, and Stripe has %s, which was %s", what, is, was)
	}
	if owed := c.owed(); len(owed) > 0 {
		c.t.Errorf("PAY-AC13 %s nothing was done, and %v is owed", what, owed)
	}
	return false, a
}

// upgrades goes all the way to a bigger plan, or fails.
func (c *counter) upgrades(v *visitor, short string) answer {
	c.t.Helper()
	done, a := c.presses("to "+short, v, c.offers(v, short))
	if !done {
		c.t.Fatalf("PAY-AC13 to %s nothing was done: %.600s", short, mainOf(a).words)
	}
	return a
}

// goesDown chooses a smaller plan for the 1st, which takes no sum.
func (c *counter) goesDown(v *visitor, short string) answer {
	c.t.Helper()
	had := c.billed()
	a := plainly(v.lands(c.notToStripe("to "+short, v.post(c.downOn(v, c.opensPay(v, short))))))
	if got := c.billed(); len(got) != len(had) {
		c.t.Fatalf("PAY-AC14 to go down to %s %v was taken", short, got[len(had):])
	}
	now, next, _ := c.stands()
	if next == nil { // in the first hours of the 1st it is of the month that begins
		next = now
	}
	if then, _ := c.gives(next); then != fmt.Sprint(c.sale(c.product[short])["name"]) {
		c.t.Fatalf("PAY-AC14 to go down to %s was chosen, and Stripe has %s: %.400s", short, c.saidThere(), mainOf(a).words)
	}
	return a
}

// downOn is what the page of a smaller plan would send.
func (c *counter) downOn(v *visitor, page answer) (path string, form url.Values) {
	c.t.Helper()
	for _, one := range buttonsOf(page) {
		if strings.HasPrefix(one, goDown) {
			return v.fills(page, one, nil)
		}
	}
	c.t.Fatalf("plan.pay.down %s (%d) has no button that begins with %q, but %q: %.600s", page.path, page.status, goDown, buttonsOf(page), mainOf(page).words)
	return "", nil
}

// keeps presses the button on the page of the plan that takes back what was noted for it.
func (c *counter) keeps(v *visitor) answer {
	c.t.Helper()
	return plainly(v.lands(c.notToStripe("PAY-AC14 to keep it", v.press(plainly(v.at("/plan")), keepMine, nil))))
}

// hasForms makes forms until there are so many.
func (c *counter) hasForms(v *visitor, n int) {
	c.t.Helper()
	for {
		is, err := c.main.Forms(c.acme)
		c.must(err)
		if is >= n {
			return
		}
		if a := v.post(v.root+"/admin/forms/new", url.Values{"name": {fmt.Sprint("Form ", is)}}); a.status != http.StatusFound && a.status != http.StatusSeeOther {
			c.t.Fatalf("form %d is answered %d: %.300s", is+1, a.status, mainOf(a).words)
		}
	}
}

// invitesMore invites somebody more, so that so many places are taken.
func (c *counter) invitesMore(n int) {
	c.t.Helper()
	for {
		is, err := c.main.People(c.acme)
		c.must(err)
		if is >= n {
			return
		}
		_, _, err = c.main.CreateInvite(service.Invite{Organization: c.acme, Email: fmt.Sprintf("zz-%d@people.example", is), Role: service.Member, By: c.ada.ID, Until: c.now().Add(1000 * time.Hour)})
		c.must(err)
	}
}

// asBefore are the settings of a next start: the same Stripe, and the same mail server.
func (c *counter) asBefore(d *hostedDeps) {
	withContact(d)
	d.paidAt(c.t, c.stripe)
	if c.letters != nil {
		d.sendsTo(c.letters)
	}
}

// again is the same organization once more, for another test, with a Stripe, a folder and a mail server of its own. What
// was made for the first one is not made anew.
func (c *counter) again(t *testing.T) *counter {
	t.Helper()
	is := &counter{hosted: &hosted{t: t, two: c.two}, stripe: c.stripe.Copied(t), product: maps.Clone(c.product), price: maps.Clone(c.price)}
	if c.letters != nil {
		is.letters = postbox.Open(t)
	}
	is.clock.Store(c.clock.Load())
	is.hosted = is.onAFolderLike(c.dir, is.asBefore)
	return is
}

// ---- a program that is killed ----

var errDead = errors.New("the program was killed")

// killing is where a program is killed: right before its nth request to Stripe, or right after that
// was done and before its answer is here.
type killing struct {
	request int
	done    bool
}

// mortal is the way to Stripe of a program that is killed at a step. It leaves its folder as it is
// in that moment, and nothing it does later comes to anything.
type mortal struct {
	http.RoundTripper
	leaves func()
	folder string

	mu    sync.Mutex
	lives bool // from here on its steps are counted
	ends  killing
	asked int
	dead  bool
	from  string    // steps count from the first request like this one that was done, as path.Match takes it. "" for all
	kept  string    // the folder at the last of the steps
	steps []killing // those at which something is otherwise than at the one before
}

// writes says whether something was written here since the last step.
func (m *mortal) writes() bool {
	var is strings.Builder
	_ = filepath.WalkDir(m.folder, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if f, err := d.Info(); err == nil { // else it went in this moment
				fmt.Fprintln(&is, path, f.Size(), f.ModTime().UnixNano())
			}
		}
		return nil
	})
	was := m.kept
	m.kept = is.String()
	return m.kept != was
}

func (m *mortal) dies(at killing) bool {
	if !m.dead && m.ends == at {
		m.dead = true
		m.leaves()
	}
	return m.dead
}

func (m *mortal) RoundTrip(r *http.Request) (*http.Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.lives {
		return m.RoundTripper.RoundTrip(r)
	}
	m.asked++
	at := killing{m.asked, false}
	if m.writes() && m.from == "" { // else it would leave what it left at the one before
		m.steps = append(m.steps, at)
	}
	if m.dies(at) {
		return nil, errDead
	}
	a, err := m.RoundTripper.RoundTrip(r)
	if at.done = true; r.Method != http.MethodGet && r.URL.Path != "/v1/invoices/create_preview" {
		if is, _ := path.Match(m.from, r.URL.Path); is {
			m.from = ""
		}
		if m.from != "" {
			return a, err
		}
		m.steps = append(m.steps, at)
	}
	if m.dies(at) && err == nil {
		_, _ = io.Copy(io.Discard, a.Body)
		return nil, errors.Join(errDead, a.Body.Close())
	}
	return a, err
}

// killedAtEach does something in a program that is killed at each of its steps, each time with a
// Stripe and a folder of its own. after has the next start of it, on what it left.
func killedAtEach(t *testing.T, makes func(t *testing.T) *counter, do func(c *counter), after func(c *counter)) {
	t.Helper()
	killedFrom(t, "", makes, do, after)
}

// killedFrom is killedAtEach for the steps after the first request like that one: what comes before it is the same as in
// another test.
func killedFrom(t *testing.T, from string, makes func(t *testing.T) *counter, do func(c *counter), after func(c *counter)) {
	t.Helper()
	lives := func(t *testing.T, ends killing) (steps []killing, next *counter) {
		t.Helper()
		c, left := makes(t), filepath.Join(t.TempDir(), "left")
		m := &mortal{RoundTripper: c.stripe.Transport(), ends: ends, from: from, folder: c.dir, leaves: func() { c.must(os.CopyFS(left, os.DirFS(c.dir))) }}
		c.startsAgain(func(d *hostedDeps) {
			c.asBefore(d)
			d.paidThrough(t, m)
		})
		c.takesOver() // what is sold is read at a start, and that is no step of what is done here
		m.mu.Lock()
		m.lives = true
		m.mu.Unlock()
		do(c)
		m.mu.Lock()
		dead := m.dead
		m.mu.Unlock()
		if !dead { // one that is dead would go on asking for as long as it waits for an answer
			c.settled()
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if ends == (killing{}) {
			return m.steps, nil
		}
		if !m.dead { // what is asked beside an answer comes once more or once less
			m.dead = true
			m.leaves()
		}
		return nil, &counter{hosted: c.onAFolderLike(left, c.asBefore), stripe: c.stripe, product: c.product, price: c.price, letters: c.letters}
	}
	steps, _ := lives(t, killing{})
	if len(steps) == 0 || from == "" && len(steps) < 2 { // what one request does has one before it and one after
		t.Fatalf("the program has %d steps, so this tests nothing", len(steps))
	}
	for _, one := range steps {
		t.Run(fmt.Sprintf("request %d, done %v", one.request, one.done), func(t *testing.T) {
			t.Parallel()
			_, next := lives(t, one)
			after(next)
		})
	}
}
