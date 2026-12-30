package main

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/stripepay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The journey by chance (T31 of phase 3): two organizations whose owners, Stripe and the service
// do one thing after another, whichever chance picks, while requests fail, news gets lost and the
// program is stopped or killed on its way. What they can do is in hosted_journey_steps_test.go,
// and what has to be true after it in hosted_journey_true_test.go. What is expected comes from
// planning/specs/payments.md (PAY-R14, PAY-R7), and §4 and §5 of the design. Every name, number
// and price is made up.
//
// Each journey has a number, and the same number is the same journey. One alone, or many:
//
//	JOURNEY=17 go test . -run '^TestAJourneyByChance$' -v
//	JOURNEY=301 JOURNEYS=300 go test . -run '^TestAJourneyByChance$' (301 to 600)
//	JOURNEYS=2000 go test . -run '^TestAJourneyByChance$' -timeout 60m

const (
	journeysEachTime = 3   // that every run of the tests makes
	enoughForAll     = 250 // in so many each step and each mishap comes
	stepsOfEach      = 18
)

// errKilled is what a program that was killed gets from Stripe.
var errKilled = errors.New("the program was killed")

// mishap is what happens at one request to Stripe while something is done.
type mishap struct {
	at   int    // the how manyth
	what string // one of mishaps
	how  stripetest.Trouble
}

const (
	fails       = "it goes wrong"
	holds       = "somebody else acts meanwhile"
	stopped     = "the program is stopped"
	killedAsks  = "the program is killed before it"
	killedKnows = "the program is killed after it"
)

var mishaps = []string{fails, fails, holds, stopped, killedAsks, killedKnows}

var troublesOfStripe = map[stripetest.Trouble]string{stripetest.Away: "no answer", stripetest.Never: "never an answer", stripetest.Lost: "done, and the answer is lost",
	stripetest.Fails: "a failure", stripetest.Busy: "too many questions", stripetest.Garbled: "done, and half an answer"}

func (m mishap) String() string {
	if m.what == fails {
		return fmt.Sprintf("at request %d %s: %s", m.at, m.what, troublesOfStripe[m.how])
	}
	return fmt.Sprintf("at request %d %s", m.at, m.what)
}

// wire is the way of one program to Stripe.
type wire struct {
	j *journey

	mu      sync.Mutex
	asked   int
	next    *mishap
	met     bool
	dead    bool
	folder  string        // what a kill leaves
	holding chan struct{} // while a request is held, and closed to let it go
}

// expects is what is to happen from now on. nil is nothing.
func (w *wire) expects(m *mishap) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.asked, w.next, w.met = 0, m, false
}

// held is a request that waits to be let go, or nil. It is given once.
func (w *wire) held() (one chan struct{}) {
	w.mu.Lock()
	defer w.mu.Unlock()
	one, w.holding = w.holding, nil
	return one
}

func (w *wire) isDead() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.dead
}

// wentWrong says whether something happened at a request since the deed began, or Stripe is away.
func (w *wire) wentWrong() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.met || w.j.away != 0
}

// dies leaves the folder as it is at this moment. What the program does from then on comes to nothing.
func (w *wire) dies() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.dead {
		w.dead = true
		if err := os.CopyFS(w.folder, os.DirFS(w.j.dir)); err != nil {
			w.j.t.Error(err)
		}
	}
}

func (w *wire) RoundTrip(r *http.Request) (*http.Response, error) {
	w.mu.Lock()
	if w.dead {
		w.mu.Unlock()
		return nil, errKilled
	}
	w.asked++
	now := ""
	if w.next != nil && !w.met && w.asked == w.next.at {
		w.met, now = true, w.next.what
	}
	if now != "" {
		w.j.meets(*w.next)
	}
	var held chan struct{}
	if now == holds {
		held = make(chan struct{})
		w.holding = held
	}
	w.mu.Unlock()

	how := w.j.away
	switch now {
	case fails:
		how = w.next.how
	case holds:
		<-held
	case stopped:
		w.j.work.Stop()
		select { // until what is asked is told of the stop, where it is
		case <-r.Context().Done():
		case <-time.After(time.Second):
		}
	case killedAsks:
		w.dies()
		return nil, errKilled
	}
	ends, isEnd := strings.CutPrefix(r.URL.Path, "/v1/subscriptions/")
	isEnd = isEnd && r.Method == http.MethodDelete && w.j.goesOnAtStripe(ends)
	if how != 0 {
		w.j.stripe.Meets(r.Method+" "+r.URL.Path, how)
	}
	a, err := w.j.stripe.Transport().RoundTrip(r)
	if isEnd && !w.j.goesOnAtStripe(ends) {
		w.j.mu.Lock()
		w.j.ours[ends] = true
		w.j.mu.Unlock()
	}
	if now == killedKnows {
		w.dies()
		if err == nil {
			_, _ = io.Copy(io.Discard, a.Body)
			err = a.Body.Close()
		}
		return nil, errors.Join(errKilled, err)
	}
	return a, err
}

// journey is the world of one of them.
type journey struct {
	*counter
	number uint64
	chance *rand.Rand
	box    *postbox.Box
	wire   *wire

	mu        sync.Mutex           // two who act at once write down what they were given
	owners    map[string][]who     // of each organization
	ways      map[string][]page    // the payment pages that each was led to
	tabs      map[string][]openTab // the pages before them that are still open in a browser
	told      int                  // how much of Stripe's news has met its fate
	later     []stripetest.News    // what is to come yet
	had       map[string]map[string]bool
	byHand    map[string]int64     // what somebody at Stripe gave back of each payment
	backAt    map[string]time.Time // and when they did last
	ended     map[string]bool      // the subscriptions that a customer ended at Stripe
	poor      map[string]bool      // the customers whose card will be refused, or questioned
	ours      map[string]bool      // those that the service ended
	away      stripetest.Trouble   // what every request meets for now, 0 is none
	unsure    int                  // nights in a row in which a request went wrong, and most the longest
	most      int
	wished    map[string]wish // what the page said after the last press to end something or to keep it
	pressed   map[string]bool // whether anybody ever chose anything of what is paid
	pressing  map[string]int  // how many do so now, and presses how many did
	presses   map[string]int
	madeThere map[string]bool // the subscriptions that never went by a page of the service
	asides    int             // how many payments were made aside
	waited    int             // how many times messages were made that wait
	often     []int           // of each of chances, on this journey
	mostly    string          // the organization that most happens to
	names     map[string]string
	gone      map[string]time.Time // since when nobody finds an organization that was deleted
	decided   map[string]time.Time // when the bank decided a dispute, by its payment
	knew      map[string]bool      // the subscriptions that the service had as it deleted their organization

	aside  *stripepay.Client        // what is done at Stripe without the service
	beside []func(j *journey) *deed // what can happen while a request is held

	log  []string
	done map[string]int // how often each step and each mishap came
}

type who struct {
	name string
	as   func() *visitor
}

// openTab is a form that somebody has open.
type openTab struct {
	by   who
	path string
	form url.Values
	sum  int64 // that the page named, -1 where it can't be told
	half bool  // it is one of the two whole cents beside half a one, and the other is right too
}

// aJourney is the service on a day, with a Stripe that sells and two organizations that have
// paid for nothing. It is made while the test holds the clock.
func aJourney(t *testing.T, number uint64, box *postbox.Box) *journey {
	t.Helper()
	// By 242 the first three, which every run of the tests makes, come to a payment, a second one, a
	// refused card, a month that isn't paid, a killed program, email that is added and an organization
	// that is deleted, in few nights: those take the time.
	j := &journey{number: number, chance: rand.New(rand.NewPCG(number, 242)), box: box, owners: map[string][]who{}, ways: map[string][]page{}, tabs: map[string][]openTab{},
		names: map[string]string{}, gone: map[string]time.Time{}, decided: map[string]time.Time{}, knew: map[string]bool{}, wished: map[string]wish{}, pressed: map[string]bool{}, pressing: map[string]int{}, presses: map[string]int{},
		ours: map[string]bool{}, poor: map[string]bool{}, madeThere: map[string]bool{}, had: map[string]map[string]bool{}, byHand: map[string]int64{}, backAt: map[string]time.Time{}, ended: map[string]bool{}, done: map[string]int{}, beside: whileHeld}
	day := time.Date(2027, time.January, 21, 0, 0, 0, 0, time.UTC).AddDate(0, 0, j.chance.IntN(400)).Add(time.Duration(j.chance.IntN(24*60)) * time.Minute)
	j.counter = aCounter(t, day)
	for _, id := range []string{j.acme, j.box2()} { // on a plan without emails these would be tried for ever
		j.in(id, func(s *store.Store) {
			_, err := s.DB().Exec("UPDATE deliveries SET status = 'sent' WHERE status = 'pending'")
			j.must(err)
		})
	}
	j.startsAgain(j.setUp)
	aside, err := stripepay.New(stripepay.Options{Key: stripetest.Key, Secret: stripetest.Secret, URL: "https://stripe.invalid", Direct: j.stripe.Transport(), Now: func() time.Time { return j.now() }})
	j.must(err)
	j.aside = aside
	j.becomes(j.mia, j.acme, "owner")
	j.becomes(j.mia, j.box2(), "owner")
	as := func(name string) who { return who{name: name} }
	j.owners[j.acme] = []who{as("ada"), as("mia")}
	j.owners[j.box2()] = []who{as("ben"), as("mia")}
	for id, all := range j.owners {
		for n := range all {
			user := map[string]int{"ada": 0, "ben": 1, "mia": 2}[all[n].name]
			all[n].as = func() *visitor { return j.as([]accessUser{j.ada, j.ben, j.mia}[user], id) }
		}
		j.had[id], j.names[id] = map[string]bool{"Start": true}, j.nameOf(id)
	}
	// The first plan has no room for a message, so that all of them wait.
	j.inStripe("POST", "products/"+j.product["start"], "metadata[submissions]", "0")
	j.behind.LookAtStripe(t.Context())
	j.told = len(j.stripe.News())
	// Whatever is as likely as anything else hardly ever comes together. So each journey leaves
	// some of it out, and does some of it more often.
	for _, one := range chances {
		j.often = append(j.often, one.often*picks(j, []int{0, 1, 1, 4}))
	}
	for n := range 3 { // but for these, without which nothing is ever paid
		j.often[n] = max(j.often[n], chances[n].often)
	}
	j.mostly = picks(j, []string{j.acme, j.box2(), ""})
	j.says("it is %s", day.Format("Mon January 2, 2006 15:04"))
	return j
}

// setUp is how each program of a journey is started.
func (j *journey) setUp(d *hostedDeps) {
	withContact(d)
	d.sendsTo(j.box)
	d.limits.Idle = 1000 * time.Hour // to open a database again takes longer than all else of a night
	j.wire = &wire{j: j, folder: filepath.Join(j.t.TempDir(), "left")}
	client, err := stripepay.New(stripepay.Options{Key: stripetest.Key, Secret: stripetest.Secret, URL: "https://stripe.invalid", Direct: j.wire, Now: d.now})
	if err != nil {
		j.t.Fatal(err)
	}
	d.till = client
}

func (j *journey) says(format string, args ...any) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.log = append(j.log, j.now().UTC().Format("01-02 15:04:05 ")+fmt.Sprintf(format, args...))
}

// meets writes down a mishap as it happens.
func (j *journey) meets(m mishap) {
	j.mu.Lock()
	defer j.mu.Unlock()
	what := m.what
	if what == fails {
		what = troublesOfStripe[m.how]
	}
	j.done[what]++
	j.log = append(j.log, j.now().UTC().Format("01-02 15:04:05 ")+"  "+m.String())
}

func (j *journey) called(id string) string {
	return map[string]string{j.acme: "Acme", j.box2(): "Boxworks"}[id]
}

// picks is one of several, by chance.
func picks[T any](j *journey, all []T) T { return all[j.chance.IntN(len(all))] }

func (j *journey) likely(percent int) bool { return j.chance.IntN(100) < percent }

// begins does something beside the test, and returns when nothing goes on any more without time
// that passes or a request that is let go.
func (j *journey) begins(do func()) (done <-chan struct{}) {
	over := make(chan struct{})
	go func() {
		defer close(over)
		do()
	}()
	synctest.Wait()
	return over
}

// acts has something done, with a mishap or none, and meanwhile what happens while it is held.
// A program that was stopped or killed by it is started again.
func (j *journey) acts(name string, do func(), m *mishap, meanwhile *deed) {
	j.t.Helper()
	j.done[name]++
	program := j.counter.hosted
	w := j.wire
	w.expects(m)
	all := []<-chan struct{}{j.begins(do)}
	for n := 0; ; n++ {
		support.Passes(100 * time.Millisecond) // for whoever naps until a lock of SQLite is free: they wait for nothing that has to pass
		if held := w.held(); held != nil {
			j.done["meanwhile, "+meanwhile.name]++
			j.says("  meanwhile %s", meanwhile.says)
			all = append(all, j.begins(meanwhile.do))
			close(held)
			synctest.Wait()
		}
		if !slices.ContainsFunc(all, func(one <-chan struct{}) bool { return !isOver(one) }) {
			break
		}
		if n == 12 {
			j.t.Fatalf("PAY-R16 %q doesn't come to an end in %d seconds", name, n*11)
		}
		j.lets(11 * time.Second) // each question to Stripe ends after ten seconds
	}
	w.mu.Lock()
	met := w.met
	w.mu.Unlock()
	w.expects(nil)
	switch {
	case w.isDead():
		program.work.Stop()
		j.counter.hosted = program.onAFolderLike(w.folder, j.setUp)
		j.starts2()
	case met && m.what == stopped:
		j.startsAgain(j.setUp)
		j.starts2()
	}
	j.sees()
}

// starts2 is what a program does as it is started.
func (j *journey) starts2() {
	j.lets(time.Second)
	j.behind.LookAtStripe(j.t.Context())
	synctest.Wait()
}

// lets time pass for the service and for Stripe. Whatever waits by a clock of its own, such as the
// end of a question to Stripe, has a quarter of a minute of it at most: what comes back
// each minute or hour would come thousands of times on a journey, and find nothing.
func (j *journey) lets(d time.Duration) {
	j.itIs(j.now().Add(d))
	support.Passes(min(d, 15*time.Second))
}

// passes is lets for a long time, with what the service does in it: it looks for news every 45
// seconds, which is once here where nothing has changed, and has its round each night.
func (j *journey) passes(d time.Duration) {
	j.t.Helper()
	until := j.now().Add(d)
	for soon := j.now().Add(time.Minute); j.now().Before(soon) && j.now().Before(until); {
		j.lets(min(5*time.Second, until.Sub(j.now())))
	}
	for {
		now := j.now().UTC()
		night := time.Date(now.Year(), now.Month(), now.Day(), 3, 30, 0, 0, time.UTC)
		if !night.After(now) {
			night = night.AddDate(0, 0, 1)
		}
		if night.After(until) {
			break
		}
		j.lets(night.Sub(now))
		j.night(j.aMishap(15), j.meanwhile())
		if j.t.Failed() {
			return
		}
	}
	if j.now().Before(until) {
		j.lets(until.Sub(j.now()))
	}
	j.behind.LookAtStripe(j.t.Context())
	synctest.Wait()
	j.sees()
}

// night is the round of one. What waits is deleted by nobody who has paid for room for it.
func (j *journey) night(m *mishap, meanwhile *deed) {
	j.t.Helper()
	paid, waits := map[string]string{}, map[string]map[string]string{}
	for id := range j.owners {
		for _, b := range j.hasNow(id) {
			if b.plan != "Start" { // email alone has no room for any
				paid[id] = b.plan
			}
		}
		waits[id] = j.messages(id)
	}
	if j.unsure++; j.away == 0 && m == nil {
		j.unsure = 0
	}
	j.most = max(j.most, j.unsure)
	j.acts("the round of the night", func() { j.behind.Round(j.t.Context()) }, m, meanwhile)
	for id, plan := range paid {
		if len(waits[id]) > 0 && slices.Contains(slices.Collect(maps.Values(waits[id])), "waits") {
			j.done["came to: a night with a message that waits, and a payment nobody has seen"]++
		}
		var gone []string
		after := j.messages(id)
		for one := range waits[id] {
			if after[one] == "" {
				gone = append(gone, one)
			}
		}
		if len(gone) > 0 {
			j.t.Errorf("PAY-R7, PAY-R16 in the night to %s the messages %v were deleted, though %s has paid for %s, which has room for them",
				j.now().UTC().Format("January 2, 2006"), slices.Sorted(slices.Values(gone)), j.called(id), plan)
		}
	}
}

// aMishap is one in so many percent of all cases, or none.
func (j *journey) aMishap(percent int) *mishap {
	if !j.likely(percent) {
		return nil
	}
	m := &mishap{at: 1 + j.chance.IntN(6), what: picks(j, mishaps)}
	if m.what == fails {
		m.how = picks(j, slices.Sorted(maps.Keys(troublesOfStripe)))
	}
	return m
}

// meanwhile is something that can happen while a request is held.
func (j *journey) meanwhile() *deed {
	for {
		if d := picks(j, j.beside)(j); d != nil {
			return d
		}
	}
}

// hearsNews has what Stripe told since the last time come once, twice, later or never, and in
// whatever order.
func (j *journey) hearsNews() {
	j.t.Helper()
	all := j.stripe.News()
	var now []stripetest.News
	lost := 0
	now, j.later = append(now, j.later...), nil
	for _, one := range all[j.told:] {
		switch n := j.chance.IntN(100); {
		case n < 55:
			now = append(now, one)
		case n < 70:
			now = append(now, one, one)
		case n < 85:
			j.later = append(j.later, one)
		default:
			lost++
		}
	}
	j.done["news that is lost"] += lost
	j.done["news that comes later"] += len(j.later)
	j.told = len(all)
	if len(now) == 0 {
		return
	}
	j.chance.Shuffle(len(now), func(a, b int) { now[a], now[b] = now[b], now[a] })
	j.says("%d news come, %d are lost, %d come later", len(now), lost, len(j.later))
	j.acts("news", func() {
		for _, one := range now {
			if a := j.hearsOf(one.Body, stripetest.Proof(one.Body, stripetest.Secret, j.now()), nil); a.status != http.StatusOK {
				j.later = append(j.later, one) // Stripe tells it again
			}
		}
		j.behind.LookAtStripe(j.t.Context())
	}, j.aMishap(20), j.meanwhile())
}

// goes is one journey, and a quiet day after it.
func (j *journey) goes() {
	steps := stepsOfEach
	if j.number <= journeysEachTime { // watched for races, a step takes ten times as long
		steps /= 2
	}
	for range steps {
		d := j.next()
		j.says("%s", d.says)
		j.acts(d.name, d.do, j.aMishap(40), j.meanwhile())
		if d.after != nil && !j.t.Failed() {
			d.after()
		}
		if j.t.Failed() {
			return
		}
		j.hearsNews()
		if j.likely(40) && !j.t.Failed() { // else the next one comes at the same moment
			j.passes(j.aWhile())
		}
		if j.t.Failed() {
			return
		}
	}
	j.says("a quiet day")
	j.away = 0
	if j.likely(30) {
		j.later = nil // the rest never comes
	}
	for _, one := range j.later {
		j.hears(one)
	}
	j.quiet(26 * time.Hour)
	// Stripe turns a month ten hours after us, and only then comes the night that sees it.
	now := j.now().UTC()
	if seen := time.Date(now.Year(), now.Month(), 2, 4, 0, 0, 0, time.UTC); now.Before(seen) {
		j.quiet(seen.Sub(now))
	}
	if !j.t.Failed() {
		j.isTrue()
	}
}

// quiet is time in which nothing goes wrong and nobody does anything.
func (j *journey) quiet(d time.Duration) {
	j.lets(time.Minute)
	j.behind.LookAtStripe(j.t.Context())
	until := j.now().Add(d)
	for {
		now := j.now().UTC()
		night := time.Date(now.Year(), now.Month(), now.Day(), 3, 30, 0, 0, time.UTC)
		if !night.After(now) {
			night = night.AddDate(0, 0, 1)
		}
		if night.After(until) {
			break
		}
		j.lets(night.Sub(now))
		j.night(nil, nil)
	}
	j.lets(until.Sub(j.now()))
	j.behind.LookAtStripe(j.t.Context())
	j.lets(time.Minute)
	j.sees()
}

func numberOf(t *testing.T, setting string) uint64 {
	t.Helper()
	is := os.Getenv(setting)
	if is == "" {
		return 0
	}
	n, err := strconv.ParseUint(is, 10, 64)
	if err != nil || n == 0 {
		t.Fatalf("%s is %q, want a number from 1 on", setting, is)
	}
	return n
}

// TestAJourneyByChance: a quiet day later Stripe and the service say the same, nothing was
// charged twice and is kept, nobody has what somebody else paid for, and no page and no email
// said what isn't so.
func TestAJourneyByChance(t *testing.T) { // PAY-R14, PAY-R7, PAY-AC15, PAY-AC30, PAY-AC32, design §5
	t.Parallel()
	first, many := uint64(1), uint64(journeysEachTime)
	if one := numberOf(t, "JOURNEY"); one > 0 {
		first, many = one, 1
	}
	if all := numberOf(t, "JOURNEYS"); all > 0 {
		many = all
	}
	aFolderOfTwo(t, t.TempDir()) // what every test shares is made by the real clock
	shippedTemplates(t)
	var mu sync.Mutex
	done, ran := map[string]int{}, uint64(0)
	t.Run("all", func(t *testing.T) {
		for number := first; number < first+many; number++ {
			t.Run(fmt.Sprint(number), func(t *testing.T) {
				t.Parallel()
				j := travels(t, number)
				mu.Lock()
				defer mu.Unlock()
				ran++
				for what, n := range j.done {
					done[what] += n
				}
			})
		}
	})
	if testing.Verbose() {
		for _, what := range slices.Sorted(maps.Keys(done)) {
			t.Logf("%6d %s", done[what], what)
		}
	}
	if ran != many || first != 1 || t.Failed() {
		return // a part of them needn't have mustHappen in it
	}
	var never []string
	for _, what := range mustHappen(many) {
		if done[what] == 0 {
			never = append(never, what)
		}
	}
	if len(never) > 0 {
		t.Errorf("in %d journeys these never happened, so they test nothing of it: %q", many, never)
	}
}

// travels goes on one journey, and says all of it where it fails.
func travels(t *testing.T, number uint64) (j *journey) {
	t.Helper()
	box, now := postbox.Open(t), time.Now()
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(now)) // the mail server is outside, where it is today
		defer func() {
			if j != nil && (t.Failed() || testing.Verbose()) {
				t.Logf("journey %d, again with JOURNEY=%d go test . -run '^TestAJourneyByChance$':\n%s", number, number, strings.Join(j.log, "\n"))
			}
		}()
		j = aJourney(t, number, box)
		j.goes()
	})
	return j
}

// TestTheNumberOfAJourneyRepeatsIt, to the word and to the cent.
func TestTheNumberOfAJourneyRepeatsIt(t *testing.T) { // PAY-R14, design §5
	t.Parallel()
	aFolderOfTwo(t, t.TempDir())
	shippedTemplates(t)
	was := make([]string, 2)
	t.Run("both", func(t *testing.T) {
		for n := range was {
			t.Run(fmt.Sprint("time ", n+1), func(t *testing.T) {
				t.Parallel()
				was[n] = strings.Join(travels(t, 3).log, "\n")
			})
		}
	})
	if was[0] != "" && was[1] != "" && was[0] != was[1] { // else one of them was left out
		t.Errorf("journey 3 was\n%s\n\nand is now\n%s", was[0], was[1])
	}
}
