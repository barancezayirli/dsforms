package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"maps"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What becomes of a purchase over a note, however its request ended and whatever comes before the note is gone (Q7 of
// the QA of phase 3). Whether Stripe took it decides, and nothing else: whoever bought has it in April too, and whoever
// didn't has what was noted. The notes and the purchases are in hosted_note_buys_test.go.

// taking is when Stripe takes the purchase.
type taking int

const (
	notAtAll     taking = iota
	thereAndThen        // before its answer goes out
	secondsLater        // three seconds after whoever asked has an answer, or none
)

// anEnding is how the request of a purchase ends.
type anEnding struct {
	takes  taking
	status int   // of an answer in the place of Stripe's own, 0 for none
	fails  error // what there is in the place of an answer, nil for one
}

// eachEnding is each of them. Of a 409 and a 500 Stripe says that whoever gets one doesn't know what was done.
var eachEnding = map[string]anEnding{
	"answered": {takes: thereAndThen},
	"given up after ten seconds, and it never comes": {fails: context.DeadlineExceeded},
	"given up after ten seconds, and it was taken":   {takes: thereAndThen, fails: context.DeadlineExceeded},
	"given up after ten seconds, and taken then":     {takes: secondsLater, fails: context.DeadlineExceeded},
	"cut off, and it never comes":                    {fails: errDead},
	"cut off, and it was taken":                      {takes: thereAndThen, fails: errDead},
	"cut off, and taken then":                        {takes: secondsLater, fails: errDead},
	"500, and it never comes":                        {status: 500},
	"500, and it was taken":                          {takes: thereAndThen, status: 500},
	"500, and taken then":                            {takes: secondsLater, status: 500},
	"409, and it never comes":                        {status: 409},
	"409, and taken then":                            {takes: secondsLater, status: 409},
	"429":                                            {status: 429},
	"400":                                            {status: 400},
}

// saysNo is an answer of Stripe that says no.
func saysNo(r *http.Request, status int) *http.Response {
	kind := "invalid_request_error"
	code := ""
	switch status {
	case 500:
		kind = "api_error"
	case 409:
		code = `, "code": "lock_timeout"`
	case 429:
		code = `, "code": "rate_limit"`
	}
	said := fmt.Sprintf(`{"error": {"type": %q%s, "message": "This can't be done as it was asked."}}`, kind, code)
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(said)), Request: r}
}

// aWay is a way to Stripe on which the first purchase ends like that.
type aWay struct {
	http.RoundTripper
	ends anEnding

	mu     sync.Mutex
	then   func() // in the moment in which it has ended, before whoever asked goes on. nil for nothing
	bought bool   // it was asked
	cut    bool   // from the purchase on Stripe changes nothing any more: no such request gets there
	lands  func() // has Stripe take it, where it does so later
	next   func() // right before the purchase after the first one gets there, once. nil for nothing
	lost   bool   // that one is done, and its answer is lost
}

func (w *aWay) RoundTrip(r *http.Request) (*http.Response, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if r.Method == http.MethodGet || r.URL.Path == "/v1/invoices/create_preview" {
		return w.RoundTripper.RoundTrip(r)
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	r.Body.Close()
	again := func(ctx context.Context) *http.Request {
		one := r.Clone(ctx)
		one.Body = io.NopCloser(bytes.NewReader(body))
		return one
	}
	ok, _ := path.Match(thePurchase, r.URL.Path)
	ok = ok && bytes.Contains(body, []byte("items"))
	if ok && w.bought && w.next != nil {
		w.next()
		w.next = nil
		a, err := w.RoundTripper.RoundTrip(again(r.Context()))
		if w.lost && err == nil {
			a.Body.Close()
			return nil, errDead
		}
		return a, err
	}
	if w.bought || !ok {
		if w.bought && w.cut {
			return nil, errDead
		}
		return w.RoundTripper.RoundTrip(again(r.Context()))
	}
	w.bought = true
	var a *http.Response
	switch w.ends.takes {
	case thereAndThen:
		if a, err = w.RoundTripper.RoundTrip(again(r.Context())); err != nil || a.StatusCode != http.StatusOK {
			return a, err // which the test then finds not bought
		}
	case secondsLater:
		w.lands = func() {
			if a, err := w.RoundTripper.RoundTrip(again(context.Background())); err == nil {
				a.Body.Close()
			}
		}
	}
	if w.then != nil {
		w.then()
	}
	switch {
	case w.ends.fails != nil:
		return nil, w.ends.fails
	case w.ends.status != 0:
		return saysNo(r, w.ends.status), nil
	}
	return a, nil
}

// landing has Stripe take what it takes later: nil where there is nothing, or not yet.
func (w *aWay) landing() func() {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.lands
}

// asked says whether the first purchase was asked for, and waits whether something is still to come before the next one.
func (w *aWay) asked() (is, waits bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.bought, w.next != nil
}

// ended has this done in the moment in which the first purchase has ended.
func (w *aWay) ended(then func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.then = then
}

// comesNext has this come right before the next purchase after the first.
func (w *aWay) comesNext(next func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.next = next
}

// asksThrough has a next start of the program go by such a way.
func (c *counter) asksThrough(w http.RoundTripper) {
	c.t.Helper()
	c.startsAgain(func(d *hostedDeps) {
		c.asBefore(d)
		d.paidThrough(c.t, w)
	})
	c.takesOver()
}

// landed is three seconds later, by when Stripe has taken what it takes.
func (b *aBuyer) landed(w *aWay) {
	b.t.Helper()
	b.passes(3 * time.Second)
	if lands := w.landing(); lands != nil {
		lands()
	}
	asked, _ := w.asked()
	b.is("this tests what it says: it was asked, and is bought", fmt.Sprint(asked, b.isBought(b.saidThere())), fmt.Sprint(true, w.ends.takes != notAtAll))
}

// stopped ends the program for good, as where its machine is lost.
func (c *counter) stopped() { c.t.Helper(); c.work.Stop(); c.settled() }

// comesBack is the service on a copy, ten minutes after it was lost.
func (b *aBuyer) comesBack(folder string) *aBuyer {
	b.t.Helper()
	b.stopped()
	b.passes(10 * time.Minute)
	is := *b
	is.counter = b.putBack(folder)
	is.takesOver()
	return &is
}

// between is what comes after the press. Stripe takes it meanwhile, where it does so later. The first three are of one
// service, and in the others it is lost, or starts anew, before Stripe could be asked to replace the note. Beside the
// pages the service goes on asking for a change that isn't finished, for a minute of real time, so nothing here waits
// for that.
var between = map[string]struct {
	cut   bool
	comes func(b *aBuyer, w *aWay, before, moment string) *aBuyer
}{
	"nothing": {false, func(b *aBuyer, w *aWay, _, _ string) *aBuyer { b.landed(w); return b }},
	"a look at once": {false, func(b *aBuyer, w *aWay, _, _ string) *aBuyer {
		b.must(b.behind.Look(b.t.Context(), b.acme))
		b.landed(w)
		b.must(b.behind.Look(b.t.Context(), b.acme))
		return b
	}},
	"the night, Stripe is away until then": {true, func(b *aBuyer, w *aWay, _, _ string) *aBuyer {
		b.landed(w)
		b.itIs(utc(time.March, 17, 3, 30))
		w.mu.Lock()
		w.cut = false
		w.mu.Unlock()
		b.behind.Round(b.t.Context())
		b.settled()
		return b
	}},
	"a restart": {true, func(b *aBuyer, w *aWay, _, _ string) *aBuyer {
		b.landed(w)
		b.startsAgain(b.asBefore)
		b.takesOver()
		return b
	}},
	"a copy of before":     {true, func(b *aBuyer, w *aWay, before, _ string) *aBuyer { b.landed(w); return b.comesBack(before) }},
	"a copy of the moment": {true, func(b *aBuyer, w *aWay, _, moment string) *aBuyer { b.landed(w); return b.comesBack(moment) }},
	"a copy of after": {true, func(b *aBuyer, w *aWay, _, _ string) *aBuyer {
		b.landed(w)
		b.takesOver()
		b.stopped()
		after, _ := b.copiedAsItIs()
		return b.comesBack(after)
	}},
}

// reads is how often the page of the plan says to an owner that it could not be done, opened three times.
func (b *aBuyer) reads(when string) (times int) {
	b.t.Helper()
	for _, who := range []*visitor{b.owner(), b.anotherOwner(), b.owner()} {
		times += strings.Count(mainOf(plainly(who.at("/plan"))).words, couldNotBe)
	}
	return times
}

// eachNoted is an organization with each note, from which the tests have copies.
func eachNoted(t *testing.T) (all map[string]*counter) {
	t.Helper()
	all = map[string]*counter{}
	for note := range buysOver {
		all[note] = hasNoted(t, note, stripetest.Good)
		all[note].stopped()
	}
	return all
}

// overEach are the purchases over each note, in one order.
func overEach() (all [][2]string) {
	for _, note := range slices.Sorted(maps.Keys(buysOver)) {
		for _, what := range slices.Sorted(maps.Keys(buysOver[note])) {
			all = append(all, [2]string{note, what})
		}
	}
	return all
}

// aKept is one cell of that table: a purchase over a note, how its request ends and what comes then.
type aKept struct{ note, what, how, comes string }

func (k aKept) called() string { return k.what + " over " + k.note + "/" + k.how + "/" + k.comes }

// keptCells are every purchase over each note, each ending of its request and all that can come between. The thin ones have
// each ending with each of what comes between once, and the purchases in turn.
func keptCells(thin bool) (cells []aKept) {
	all := overEach()
	for i, how := range slices.Sorted(maps.Keys(eachEnding)) {
		for j, comes := range slices.Sorted(maps.Keys(between)) {
			for k, over := range all {
				if thin == (k == (i+j)%len(all)) {
					cells = append(cells, aKept{over[0], over[1], how, comes})
				}
			}
		}
	}
	return cells
}

func keptTable(t *testing.T, cells []aKept) {
	t.Helper()
	from := eachNoted(t)
	for _, one := range cells {
		t.Run(one.called(), func(t *testing.T) {
			t.Parallel()
			staysBought(t, from[one.note], one.note, buysOver[one.note][one.what], eachEnding[one.how], one.comes)
		})
	}
}

// staysBought is one of them: taken is what they have in April, and no page says that it could not be done, or that the plan
// ends. Not taken is as it was noted, and that is said once.
func staysBought(t *testing.T, from *counter, note string, buys aPurchase, ends anEnding, comes string) {
	t.Helper()
	b := buyer(from.again(t), eachNote[note], buys)
	w := &aWay{RoundTripper: b.stripe.Transport(), ends: ends, cut: between[comes].cut}
	b.asksThrough(w)
	before, _ := b.copiedAsItIs()
	var moment string
	w.ended(func() { moment = b.copied() })
	ada := b.owner()
	press := plainly(ada.lands(b.notToStripe("design E7", buys.does(b.counter, ada))))
	said := strings.Count(press.words, couldNotBe)
	taken := ends.takes != notAtAll
	if taken && said > 0 {
		t.Errorf("design E7 Stripe takes it, and they read %q", couldNotBe)
	}
	b = between[comes].comes(b, w, before, moment)
	later := b.reads("soon")
	b.goesOn()
	later += b.reads("an hour later")
	has := b.stands("an hour later")
	copied := strings.HasPrefix(comes, "a copy")
	switch {
	case taken:
		if later > 0 {
			t.Errorf("design E7 Stripe took it, and they read %q %d times", couldNotBe, later)
		}
		b.is("PAY-AC13 bought, Stripe has", has, buys.then)
		b.saysItIsBought("an hour later")
		for _, who := range []string{b.ada.Username, b.mia.Username} {
			if n := len(lettersTo(b.letters, who)); n > 0 {
				t.Errorf("PAY-AC32 nothing that was paid is lost, and %s has %d emails", who, n)
			}
		}
	case copied && later > 1 || !copied && said+later != 1: // a copy doesn't know what the lost service said
		t.Errorf("design E7 it was not taken. The press says so %d times, and the page then %d times, want once", said, later)
	}
	b.passes(25 * time.Hour)
	b.goesOn()
	b.ends(has)
}

// TestWhatStripeTookIsKeptHoweverItEnded is an eighth of the table, and the two that the review of Q7 found.
func TestWhatStripeTookIsKeptHoweverItEnded(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-AC16, PAY-AC32, PAY-R8, ORG-AC31, design E7, E24, E30, Q7
	t.Parallel()
	thin := keptCells(true)
	if len(thin) != 98 {
		t.Errorf("%d cells run, want 98", len(thin))
	}
	keptTable(t, thin)
	for _, note := range []string{"the end", "a smaller plan"} {
		from := hasNoted(t, note, stripetest.Good)
		from.stopped()
		for how, comes := range map[string]string{"answered": "a copy of the moment", "cut off, and taken then": "nothing"} {
			t.Run("found over "+note+"/"+how+"/"+comes, func(t *testing.T) {
				t.Parallel()
				staysBought(t, from, note, buysOver[note]["a bigger plan"], eachEnding[how], comes)
			})
		}
	}
}

// The rest of it, in even shares: each has a part of its own on GitHub, see TestEachShareOfATableHasItsTest.

func TestSlow_WhatStripeTookIsKeptHoweverItEnded_1(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-AC16, PAY-AC32, PAY-R8, ORG-AC31, design E7, E24, E30, Q7
	t.Parallel()
	keptTable(t, support.Share(keptCells(false), 1, 3))
}

func TestSlow_WhatStripeTookIsKeptHoweverItEnded_2(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-AC16, PAY-AC32, PAY-R8, ORG-AC31, design E7, E24, E30, Q7
	t.Parallel()
	keptTable(t, support.Share(keptCells(false), 2, 3))
}

func TestSlow_WhatStripeTookIsKeptHoweverItEnded_3(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-AC16, PAY-AC32, PAY-R8, ORG-AC31, design E7, E24, E30, Q7
	t.Parallel()
	keptTable(t, support.Share(keptCells(false), 3, 3))
}

// aLaterNote is what is noted for the 1st after the purchase, by an owner here or by somebody at Stripe.
type aLaterNote struct {
	here  bool // by an owner, on our page
	does  func(b *aBuyer)
	then  func(note string) string
	april func(note string) int64
}

// canBeBeside says whether it can be noted while what was noted before the purchase is still there: no owner notes anything
// here without Stripe, and what is noted already isn't noted again.
func (l aLaterNote) canBeBeside(note string) bool {
	_, was, _ := strings.Cut(eachNote[note].stays, "; then ")
	_, is, _ := strings.Cut(l.then(note), "; then ")
	return !l.here && is != was
}

func always[T any](is T) func(string) T { return func(string) T { return is } }

// stoppedBefore is one thing where an extra was stopped before, which goes on to stop, and another where none was.
func stoppedBefore[T any](is, isNot T) func(string) T {
	return func(note string) T {
		if note == "a stopped extra" || note == "both of the last" {
			return is
		}
		return isNot
	}
}

var laterNotes = map[string]aLaterNote{
	"an owner cancels":               {true, func(b *aBuyer) { _ = pressing(cancelAt)(b.counter, b.owner()) }, always("Email, Huge; then nothing"), always[int64](0)},
	"an owner goes down to Small":    {true, func(b *aBuyer) { _ = down("small")(b.counter, b.owner()) }, stoppedBefore("Email, Huge; then Small", "Email, Huge; then Email, Small"), stoppedBefore[int64](1100, 1800)},
	"it is made to end at Stripe":    {false, func(b *aBuyer) { b.byHand() }, always("Email, Huge; then nothing"), always[int64](0)},
	"Small is noted at Stripe":       {false, func(b *aBuyer) { b.byHand("small", "mail") }, always("Email, Huge; then Email, Small"), always[int64](1800)},
	"Small alone is noted there":     {false, func(b *aBuyer) { b.byHand("small") }, always("Email, Huge; then Small"), always[int64](1100)},
	"Big, as before, is noted there": {false, func(b *aBuyer) { b.byHand("big") }, always("Email, Huge; then Big"), always[int64](3300)},
}

// byHand has these noted at Stripe, or the end, and the service doesn't hear of it.
func (b *aBuyer) byHand(shorts ...string) {
	b.t.Helper()
	at, subscription := b.there()
	if len(shorts) == 0 {
		b.must(at.CancelAtEnd(b.t.Context(), "zz-hand", subscription))
		return
	}
	b.must(at.ChangeLater(b.t.Context(), "zz-hand", subscription, b.priced(shorts...)))
}

// aNoted is one cell of the table of what is noted after a purchase.
type aNoted struct{ note, how, later, comes string }

func (n aNoted) called() string { return n.note + ", " + n.how + "/" + n.later + "/" + n.comes }

// notedCells is every note, purchase, later note and what comes then. The thin one has the notes in turn.
func notedCells(thin bool) (cells []aNoted) {
	notes := slices.Sorted(maps.Keys(buysOver))
	for i, later := range slices.Sorted(maps.Keys(laterNotes)) {
		for j, how := range []string{"answered", "cut off, and taken then", notYetReplaced} {
			for k, comes := range []string{"nothing", "a restart", "a copy of before", "a copy of the moment", "a copy of after"} {
				for l, note := range notes {
					if thin == (l == (i+j+k)%len(notes)) && (how != notYetReplaced || laterNotes[later].canBeBeside(note)) {
						cells = append(cells, aNoted{note, how, later, comes})
					}
				}
			}
		}
	}
	return cells
}

func notedTable(t *testing.T, cells []aNoted) {
	t.Helper()
	from := eachNoted(t)
	for _, one := range cells {
		t.Run(one.called(), func(t *testing.T) {
			t.Parallel()
			staysAfter(t, from[one.note], one.note, one.how, laterNotes[one.later], one.comes)
		})
	}
}

// notYetReplaced is a purchase that was answered, and then the service can't reach Stripe to take away what was noted.
const notYetReplaced = "answered, and what was noted is still there"

func staysAfter(t *testing.T, from *counter, note, how string, later aLaterNote, comes string) {
	t.Helper()
	b := buyer(from.again(t), eachNote[note], buysOver[note]["a bigger plan"])
	w := &aWay{RoundTripper: b.stripe.Transport(), ends: eachEnding["answered"], cut: how == notYetReplaced}
	want, had := later.then(note), b.buys.then
	if how == notYetReplaced {
		had = b.halfway
	} else {
		w.ends = eachEnding[how]
	}
	b.asksThrough(w)
	copies := map[string]string{}
	copies["a copy of before"], _ = b.copiedAsItIs()
	w.ended(func() { copies["a copy of the moment"], _ = b.copiedAsItIs() })
	_ = b.buys.does(b.counter, b.owner())
	b.landed(w)
	b.passes(2 * time.Minute)
	b.takesOver()
	b.is("PAY-AC13 bought, Stripe has", b.saidThere(), had)
	copies["a copy of after"], _ = b.copiedAsItIs()
	b.passes(time.Minute)
	later.does(b)
	b.is("PAY-AC14 noted, Stripe has", b.saidThere(), want)
	switch folder := copies[comes]; {
	case folder != "":
		b = b.comesBack(folder)
	case comes == "a restart":
		b.startsAgain(b.asBefore)
	}
	w.mu.Lock()
	w.cut = false
	w.mu.Unlock()
	for range 2 {
		b.goesOn()
		b.is("PAY-AC14 later Stripe has", b.saidThere(), want)
		b.agrees("PAY-AC14 later", b.owner()).saysNone(t, "design E7 later", couldNotBe)
		b.passes(25 * time.Hour)
	}
	b.took(theFirst(13, 0), later.april(note))
	b.agrees("PAY-AC14 on the 1st", b.owner())
}

// TestWhatIsNotedAfterAPurchaseStays: it is newer than the purchase, also where it says the same as the note that went with
// it, and also for a copy of the service from before it. This is a fifth of the table.
func TestWhatIsNotedAfterAPurchaseStays(t *testing.T) { // PAY-AC14, PAY-AC25, PAY-R8, ORG-AC31, design E24, E30, Q7
	t.Parallel()
	thin := notedCells(true)
	if len(thin) != 75 {
		t.Errorf("%d cells run, want 75", len(thin))
	}
	notedTable(t, thin)
}

// The rest of it, in even shares.

func TestSlow_WhatIsNotedAfterAPurchaseStays_1(t *testing.T) { // PAY-AC14, PAY-AC25, PAY-R8, ORG-AC31, design E24, E30, Q7
	t.Parallel()
	notedTable(t, support.Share(notedCells(false), 1, 2))
}

func TestSlow_WhatIsNotedAfterAPurchaseStays_2(t *testing.T) { // PAY-AC14, PAY-AC25, PAY-R8, ORG-AC31, design E24, E30, Q7
	t.Parallel()
	notedTable(t, support.Share(notedCells(false), 2, 2))
}

// Not found within a minute, and made after all (decided for Q7 on 2026-12-28): for the owner an ending that is no definite
// refusal is being confirmed for a minute, then it could not be done, once, and every choice is open. We go on asking what
// became of it for an hour.

// sinceThen is what an owner chooses after that minute, and before Stripe takes the purchase after all.
var sinceThen = map[string]struct {
	does pressIt // nil for nothing
	then func(note string) string
	pays func(note string) int64
}{
	"nothing":             {nil, nil, nil}, // as any purchase
	"the end":             {pressing(cancelAt), always("Email, Huge; then nothing"), always[int64](0)},
	"a smaller plan":      {down("small"), stoppedBefore("Email, Huge; then Small", "Email, Huge; then Email, Small"), stoppedBefore[int64](1100, 1800)},
	"the same once again": {up("huge"), nil, nil},
}

// paysOnceFrom gives what fails unless from here on one payment was taken, of the half of the month that is left or up to
// two minutes less, and nothing went back.
func (b *aBuyer) paysOnceFrom() (once func(most float64)) {
	b.t.Helper()
	charges := func() []any { return b.inStripe("GET", "charges", "limit", "100")["data"].([]any) }
	before := map[any]bool{}
	for _, one := range charges() {
		before[one.(map[string]any)["id"]] = true
	}
	return func(most float64) {
		b.t.Helper()
		var taken []any
		back := 0.0
		for _, one := range charges() {
			if c := one.(map[string]any); !before[c["id"]] && c["paid"] == true {
				taken, back = append(taken, c["amount"]), back+c["amount_refunded"].(float64)
			}
		}
		if len(taken) != 1 || taken[0].(float64) > most || taken[0].(float64) < most-10 || back != 0 {
			b.t.Errorf("PAY-R14 for March %v is taken and %v paid back, want %v once and nothing", taken, back, most)
		}
	}
}

// foundLate has nothing come of a purchase for a while, and then it is made. Stripe tells nothing of it, or does.
func foundLate(t *testing.T, from *counter, note, how, since string, after time.Duration, told bool) {
	t.Helper()
	one := sinceThen[since]
	b := buyer(from.again(t), eachNote[note], buysOver[note]["a bigger plan"])
	w := &aWay{RoundTripper: b.stripe.Transport(), ends: eachEnding[how]}
	b.asksThrough(w)
	looks := func() {
		b.t.Helper()
		if told {
			b.takesOver()
			return
		}
		b.behind.LookAtStripe(b.t.Context())
	}
	said := 0
	reads := func(who *visitor) (page answer) {
		b.t.Helper()
		page = mainOf(plainly(who.at("/plan")))
		said += strings.Count(page.words, couldNotBe)
		return page
	}
	ada := b.owner()
	press := plainly(ada.lands(b.notToStripe("design E7", b.buys.does(b.counter, ada))))
	if strings.Contains(press.words, couldNotBe) {
		t.Errorf("design E7 nobody knows yet, and they read %q", couldNotBe)
	}
	for range 2 {
		reads(ada).saysAll(t, "design E7 in the first minute", beingAsked)
		b.passes(25 * time.Second)
		looks()
	}
	if said > 0 {
		t.Errorf("design E7 in the first minute they read %q", couldNotBe)
	}
	b.passes(15 * time.Second)
	looks()
	reads(ada)
	reads(b.anotherOwner()).saysNone(t, "design E7 after the first minute", beingAsked)
	reads(ada)
	if said != 1 {
		t.Errorf("design E7 after the first minute they read %q %d times, want once", couldNotBe, said)
	}
	b.is("design E30 after the first minute Stripe has", b.saidThere(), b.noted.stays)
	paidOnce := b.paysOnceFrom()
	if one.does != nil {
		_ = one.does(b.counter, ada)
	}
	b.passes(after)
	looks()
	w.landing()()
	if !b.isBought(b.saidThere()) {
		t.Fatalf("Stripe has %q, so this tests nothing", b.saidThere())
	}
	for range 3 {
		b.passes(5 * time.Minute)
		looks()
	}
	want, april := b.buys.then, b.buys.april
	if one.then != nil {
		want, april = one.then(note), one.pays(note)
	}
	said = 0
	for range 2 {
		b.is("PAY-AC13 found, Stripe has", b.saidThere(), want)
		reads(ada)
		if one.then == nil {
			b.saysItIsBought("found")
		}
		b.agrees("PAY-AC13 found", b.anotherOwner()).saysNone(t, "design E7 found", beingAsked)
		if said > 0 {
			t.Errorf("design E7 found, and they read %q %d times more", couldNotBe, said)
		}
		b.passes(25 * time.Hour)
		b.goesOn()
	}
	paidOnce((99000 - 3300) / 2)
	b.took(theFirst(13, 0), april)
	b.agrees("PAY-AC14 on the 1st", b.owner())
}

// TestAPurchaseIsFoundWithinTheHour, whatever was chosen since: what was chosen last is what the 1st brings, and until then
// they have what they paid for, once.
func TestAPurchaseIsFoundWithinTheHour(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-AC25, PAY-R8, PAY-R14, design E4, E7, E30, Q7
	t.Parallel()
	from, ran := eachNoted(t), 0
	for i, how := range []string{"given up after ten seconds, and taken then", "cut off, and taken then", "500, and taken then"} {
		for note := range buysOver {
			for since, one := range sinceThen {
				if one.then != nil { // what is noted already is no choice
					_, was, _ := strings.Cut(eachNote[note].stays, "; then ")
					if _, is, _ := strings.Cut(one.then(note), "; then "); is == was {
						continue
					}
				}
				ran++
				after, told := []time.Duration{2 * time.Minute, 20 * time.Minute, 40 * time.Minute}[i], i == 1
				t.Run(fmt.Sprintf("%s, %s/%s since/taken %v later", note, how, since, after), func(t *testing.T) {
					t.Parallel()
					foundLate(t, from[note], note, how, since, after, told)
				})
			}
		}
	}
	if ran != 48 {
		t.Errorf("%d cells ran, want 48", ran)
	}
}

// aSecond is what is bought once more, by whoever finds that nothing came of it, or beside another owner.
var aSecond = map[string]struct {
	over  map[string]aPurchase // by the note
	short string               // of what is on sale
	name  string
	march float64
	says  string // what is read once it is there
}{
	"an extra": {map[string]aPurchase{"nothing": {addsTheHall, "Big, Email, Hall", 64000}, "a smaller plan": buysOver["a smaller plan"]["an extra"]},
		"hall", "Hall", 60000 / 2, "Hall is on"},
	"a bigger plan": {map[string]aPurchase{"nothing": {up("huge"), "Email, Huge", 99700}, "a smaller plan": buysOver["a smaller plan"]["a bigger plan"]},
		"huge", "Huge", (99000 - 3300) / 2, "is on the Huge plan now"},
}

// TestTheSameIsTakenRightBeforeASecondOne, between our look and our request (tried on 2026-12-28). Stripe refuses a second
// extra then, in the words of nothing that isn't sold, and takes a second plan without an invoice. Either way it is theirs,
// and is paid once: they read that, nobody has to mend anything in Stripe, and it is on sale to others as before.
func TestTheSameIsTakenRightBeforeASecondOne(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-AC16, PAY-R14, PAY-R16, design E4, E7, Q7
	t.Parallel()
	for what, one := range aSecond {
		for note, buys := range one.over {
			from := hasNoted(t, note, stripetest.Good)
			from.stopped()
			for _, whose := range []string{"the first one, which got no answer", "that of another owner"} {
				for _, lost := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s over %s/%s/the answer is lost %v", what, note, whose, lost), func(t *testing.T) {
						t.Parallel()
						b := buyer(from.again(t), eachNote[note], buys)
						w := &aWay{RoundTripper: b.stripe.Transport(), ends: eachEnding["cut off, and taken then"], lost: lost,
							bought: whose == "that of another owner"} // then the first press here is the second one
						b.asksThrough(w)
						ada := b.owner()
						paidOnce := b.paysOnceFrom()
						if whose == "that of another owner" {
							at, subscription := b.there()
							now := map[string][]string{"hall": {"big", "mail", "hall"}, "huge": {"huge", "mail"}}[one.short]
							w.comesNext(func() {
								_, err := at.Change(context.WithoutCancel(t.Context()), "zz-another", subscription, b.priced(now...), b.now())
								b.must(err)
							})
						} else {
							_ = buys.does(b.counter, ada)
							b.passes(65 * time.Second)
							b.behind.LookAtStripe(t.Context())
							_ = b.reads("after the first minute")
							w.comesNext(w.landing())
						}
						press := plainly(mainOf(must(t, ada.lands(b.notToStripe("design E4", buys.does(b.counter, ada))), http.StatusOK)))
						if _, waits := w.asked(); waits {
							t.Fatal("it wasn't asked for once more, so this tests nothing")
						}
						press.saysNone(t, "design E4 the second press", couldNotBe)
						if !lost {
							press.saysAll(t, "design E4 the second press", one.says)
						}
						said := b.reads("soon")
						b.goesOn()
						if said += b.reads("an hour later"); said > 0 {
							t.Errorf("design E7 it is theirs, and they read %q %d times", couldNotBe, said)
						}
						b.is("PAY-AC13 an hour later Stripe has", b.saidThere(), buys.then)
						paidOnce(one.march)
						for _, one := range lettersTo(b.letters, contact) {
							t.Errorf("PAY-R16 nothing is to be mended, and whoever runs the service has %q", one.Open(t).Subject)
						}
						ben := b.as(b.ben, b.box) // who never had a paid plan
						at := b.payFor("small")
						if one.short == "huge" {
							at = thePlans
						}
						mainOf(plainly(must(t, ben.at(at), http.StatusOK))).saysAll(t, "PAY-AC4 on sale to others is", one.name)
						b.passes(25 * time.Hour)
						b.goesOn()
						b.ends(b.saidThere())
					})
				}
			}
		}
	}
}
