package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Many organizations on the built program (T15 of phase 2, ORG-AC30, design E12 and E13): each
// test once with a few, for every task, and once with 3,000 and the limits of a release. The
// driver is in hosted_crowd_test.go.

func aSeed() uint64 { return rand.Uint64N(1_000_000) }

func each(n int) func(int) bool { return func(i int) bool { return i < n } }

func allPlain(int) string { return plain }

// TestAFewOrganizationsAreAskedAtOnce and the slow one: random requests to more organizations
// than may be open, and then a mail server that takes its time: an organization whose email is
// under way stays open, and messages come to more of them than ever may be.
func TestAFewOrganizationsAreAskedAtOnce(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	areAskedAtOnce(t, little)
}

func TestSlow_ThreeThousandOrganizationsAreAskedAtOnce(t *testing.T) { // ORG-AC30, E12
	areAskedAtOnce(t, usual)
}

func areAskedAtOnce(t *testing.T, z size) {
	c := z.crowdOf(t, allPlain)
	mails := heldUp(t)
	c.mailing(mails.Box)
	c.starts(t)
	most := c.watched(t)
	c.rush(t, aSeed(), each(z.each))()
	if full, _ := c.saysNoTrouble(t, "random requests"); full > 0 {
		t.Errorf("E12 with %d at once %d were told to come again, want none: %d may be open for visitors", z.atOnce, full, z.most)
	}
	c.comesDown(t, "after the traffic")
	most().isWithin(t, z.usually, fmt.Sprintf("with %d at once", z.atOnce))

	mails.haveCome(t, c)

	// Others come as the mail server goes on, and stay. They are fewer than may be open, so it
	// goes back to that number, and does not wait for them to go.
	var over atomic.Bool
	var others func()
	c.isHeldOpen(t, mails, func() { others = c.rush(t, aSeed(), func(int) bool { return !over.Load() }) })
	over.Store(true)
	others()
	c.saysNoTrouble(t, "after the emails")
	c.stops(t, c.site, syscall.SIGTERM)
	c.ends(t)
	c.keptItsWord(t, false)
	mails.eachCameOnce(t, z.most+z.most/10)
}

// slowMails is a mail server that says nothing to the emails about what was "said slowly" until it
// is let go. The program waits minutes for that.
type slowMails struct {
	*postbox.Box
	came  sync.Map // the words → a channel, closed when the email about them is there
	letGo func()
}

var saidSlowly = regexp.MustCompile(`said slowly \d+\.`)

func heldUp(t *testing.T) *slowMails {
	g, s := newGate(t), &slowMails{}
	s.letGo = g.letGo
	s.Box = postbox.Open(t, &postbox.Box{Answer: func(m postbox.Mail) string {
		if words := saidSlowly.FindString(m.Raw); words != "" {
			s.about(words) <- struct{}{}
			g.wait()
		}
		return ""
	}})
	return s
}

func (s *slowMails) about(words string) chan struct{} {
	came, _ := s.came.LoadOrStore(words, make(chan struct{}, 2)) // it never waits to say so, also of a second one
	return came.(chan struct{})
}

var saidInARush = regexp.MustCompile(`said \d+-\d+-\d+`)

// haveCome waits until the email about each message of a rush is there: until then one of them can
// have the place where the next is counted.
func (s *slowMails) haveCome(t *testing.T, c *crowd) {
	t.Helper()
	c.within(t, "the emails about the messages of the rush to be there", func() (bool, int, string) {
		here := map[string]bool{}
		for _, m := range s.Got() {
			here[saidInARush.FindString(m.Raw)] = true
		}
		came, all := 0, 0
		c.notes(func() {
			for words := range c.told {
				if all++; here[words] {
					came++
				}
			}
		})
		return came == all, came, fmt.Sprintf("%d of %d", came, all)
	})
}

// taken is how many emails about each message that was held up the mail server has taken.
func (s *slowMails) taken() map[string]int {
	got := map[string]int{}
	for _, m := range s.Got() {
		if words := saidSlowly.FindString(m.Raw); words != "" {
			got[words]++
		}
	}
	return got
}

// eachCameOnce fails unless each of so many messages was told of in one email.
func (s *slowMails) eachCameOnce(t *testing.T, want int) {
	t.Helper()
	got := s.taken()
	var bad []string
	for words, n := range got {
		if n != 1 {
			bad = append(bad, fmt.Sprintf("%d emails about %q, want 1", n, words))
		}
	}
	if few(t, "ORG-AC30 after the end", bad); len(got) != want {
		t.Errorf("ORG-AC30 there are emails about %d messages, want %d", len(got), want)
	}
}

// isHeldOpen has a message come to a tenth more organizations than may ever be open, whose
// emails are held up. The most that may be get in and are thanked at once, and the others are told to
// come again. They do: once the mail server goes on each of them is thanked too. meanwhile is
// called right before that. What the program uses is watched until every one of these emails is
// out and no more are open than may be.
func (c *crowd) isHeldOpen(t *testing.T, mails *slowMails, meanwhile func()) {
	t.Helper()
	type slow struct {
		to     *crowded
		words  string
		in     bool
		waited time.Duration
	}
	client := &http.Client{Timeout: hangs, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return c.comes(ctx) }}}
	all := make([]*slow, c.most+c.most/10)
	for n := range all {
		all[n] = &slow{to: c.all[n], words: fmt.Sprintf("said slowly %d.", n)}
		c.sent[all[n].words] = all[n].to
	}
	// As many come at once as the mail server can have at its door, for the same reason: one who
	// is thanked makes room when their email is there. Those who are refused fill it as well.
	//
	// And no more than the program counts emails at once, which is for half of what may be open. An
	// email that finds no place there is put off, its organization is not held open by it, and
	// one more than ever may be open gets in (TestEmailsThatFoundNoPlaceToBeCountedGoAfter).
	door := make(chan struct{}, min(atTheDoor, c.open/2))
	together := func(which []*slow, do func(*slow)) (wait func()) {
		var done sync.WaitGroup
		for _, it := range which {
			done.Go(func() {
				door <- struct{}{}
				defer func() { <-door }()
				do(it)
			})
		}
		return done.Wait
	}
	asks := func(it *slow) isTold {
		began := time.Now()
		a := c.asks(client, "POST", "/f/"+it.to.mark+"-f1", url.Values{"message": {it.words}}, map[string]string{"Accept": "application/json"})
		it.in, it.waited = a.status == http.StatusOK, time.Since(began)
		c.notes(func() { c.thanked[it.words], c.refused[it.words] = it.in, a.status == http.StatusServiceUnavailable })
		if !it.in && a.status != http.StatusServiceUnavailable {
			c.wrong("a message to %s is answered %d %q, %v after %v", it.to.mark, a.status, a.body, a.err, it.waited)
		}
		return a
	}
	peak := c.watched(t)
	together(all, func(it *slow) {
		if asks(it); !it.in {
			return
		}
		select {
		case <-mails.about(it.words):
		case <-time.After(hangs):
			c.wrong("%s was thanked, and %v later there is no email about it", it.to.mark, hangs)
		}
	})()
	var in, out []*slow
	var longest time.Duration
	for _, it := range all {
		if longest = max(longest, it.waited); it.in {
			in = append(in, it)
		} else if out = append(out, it); it.waited < time.Second { // which both programs give everybody at least
			t.Errorf("E12 a message to %s is refused after %v, and has not waited for a place", it.to.mark, it.waited)
		}
	}
	u, err := c.uses()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d messages got in and %d were refused, the longest wait %v", len(in), len(out), longest)
	if len(in) != c.most || u.open != c.most {
		t.Errorf("E12 %d messages got in and %d databases are open, want %d of both", len(in), u.open, c.most)
	}

	// One that is open answers meanwhile, and whoever comes for another is told in a page.
	if len(in) > 0 && len(out) > 0 {
		words := "said to one that is open"
		c.sent[words] = in[0].to
		person := map[string]string{"Accept": "text/html"}
		if a := c.asks(client, "POST", "/f/"+in[0].to.mark+"-f2", url.Values{"message": {words}}, person); a.status != http.StatusFound {
			t.Errorf("ORG-AC30 with as many open as may be, one that is open answers %d %.200q, %v", a.status, a.body, a.err)
		}
		c.thanked[words] = true
		if a := c.asks(client, "POST", "/f/"+out[0].to.mark+"-f2", url.Values{"message": {"said in vain"}}, person); a.status != http.StatusServiceUnavailable ||
			a.again == "" || !strings.Contains(a.body, "try again") {
			t.Errorf("E12 with as many open as may be, another is answered %d %.200q (Retry-After %q), %v; want that they try again", a.status, a.body, a.again, a.err)
		}
	}
	after := c.watched(t) // before the other ends, so that no moment is without one
	most := peak()
	if most.isWithin(t, c.atMost, "with as many held open as may be"); most.open > c.most {
		t.Errorf("E12 %d databases were open at one moment, want at most %d", most.open, c.most)
	}
	wait := together(out, func(it *slow) {
		for end := time.Now().Add(support.Hangs); !it.in; {
			if a := asks(it); a.status != http.StatusOK && (a.status != http.StatusServiceUnavailable || time.Now().After(end)) {
				c.wrong("%s, which came again, has no place by now: %d, %v", it.to.mark, a.status, a.err)
				return
			}
		}
	})
	meanwhile()
	mails.letGo()
	wait()
	c.within(t, "the emails that were held up to be out", func() (bool, int, string) {
		n := len(mails.taken())
		return n >= len(all), n, fmt.Sprintf("%d of %d", n, len(all))
	})
	c.comesDown(t, fmt.Sprintf("while %d visitors go on after the emails", c.atOnce))
	may := c.atMost
	may.files += placesBehind * 7 // who tries again what was put off has places beside the visitors'
	const then = "from when the mail server goes on until it has come down again"
	most = after()
	if most.isWithin(t, may, then); most.open > c.most+placesBehind {
		t.Errorf("E12 %s %d databases were open at one moment, want at most the %d of the visitors and the %d of the work behind", then, most.open, c.most, placesBehind)
	}
}

// placesBehind is how many databases the work behind has open beside those of the visitors, by
// design E12.
const placesBehind = 13

// TestEmailsThatAreDueBesideVisitorsWhoHoldEveryPlace: each organization has emails that nobody
// sent yet, as after a night in which the mail server was away, and now it takes its time. No more
// are open than the visitors and the work behind may have together, and each email goes once.
func TestEmailsThatAreDueBesideVisitorsWhoHoldEveryPlace(t *testing.T) { // ORG-AC30, E12, ACT-AC12, ACT-R2
	t.Parallel()
	c := little.crowdOf(t, func(int) string { return due })
	c.main(t, func(db *sql.DB) error {
		_, err := db.Exec("INSERT INTO steps_due (organization_id, due, note) SELECT id, '2026-01-01 00:00:00', 1 FROM organizations")
		return err
	})
	g := newGate(t)
	box := postbox.Open(t, &postbox.Box{Answer: func(postbox.Mail) string { g.wait(); return "" }})
	c.mailing(box)
	c.starts(t)
	peak := c.watched(t)
	c.asked(t, g, 1, "mail server")

	client := &http.Client{Timeout: hangs, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	var refused atomic.Int32
	var asked, all sync.WaitGroup
	asked.Add(len(c.all))
	for n, it := range c.all {
		words := fmt.Sprintf("said slowly %d.", n)
		c.sent[words] = it
		all.Go(func() {
			first := sync.OnceFunc(asked.Done)
			defer first()
			for end := time.Now().Add(support.Hangs); ; first() {
				a := c.asks(client, "POST", "/f/"+it.mark+"-f1", url.Values{"message": {words}}, map[string]string{"Accept": "application/json"})
				if a.status == http.StatusOK {
					c.notes(func() { c.thanked[words] = true })
					return
				}
				if refused.Add(1); a.status != http.StatusServiceUnavailable || time.Now().After(end) {
					c.wrong("a message to %s is answered %d %q, %v", it.mark, a.status, a.body, a.err)
					return
				}
			}
		})
	}
	asked.Wait()
	if refused.Load() == 0 {
		t.Error("every visitor found a place at once, so this tests nothing")
	}
	g.letGo()
	all.Wait()
	want := map[string]int{"About the boxes": acceptedEach, "About the lids": lastMonthEach, "said slowly": 1}
	c.within(t, "every email to have come", func() (bool, int, string) {
		n := len(box.Got())
		return n >= len(c.all)*(acceptedEach+lastMonthEach+1), n, fmt.Sprint(n)
	})
	most := peak()
	most.isWithin(t, load{files: (c.most+placesBehind)*7 + besides}, "with emails that are due")
	if most.open > c.most+placesBehind {
		t.Errorf("E12 %d databases were open at one moment, want at most the %d of the visitors and the %d of the work behind", most.open, c.most, placesBehind)
	}
	c.comesDown(t, "after the emails")
	c.stops(t, c.site, syscall.SIGTERM)
	c.ends(t)
	c.notes(func() { few(t, "ORG-AC30 beside the emails", c.trouble) })
	got := map[string]int{}
	for _, m := range box.Got() {
		for words := range want {
			if strings.Contains(m.Raw, words) {
				got[m.To[0]+" "+words]++
			}
		}
	}
	var bad []string
	for _, it := range c.all {
		for words, n := range want {
			if is := got[it.mark+"@tells.example "+words]; is != n {
				bad = append(bad, fmt.Sprintf("%s got %d emails about %q, want %d", it.mark, is, words, n))
			}
		}
	}
	few(t, "ACT-R2 after the end", bad)
	c.main(t, func(db *sql.DB) error {
		var left int
		err := db.QueryRow("SELECT count(*) FROM steps_due").Scan(&left)
		if left != 0 {
			t.Errorf("E12 %d organizations are still noted, and nothing waits there", left)
		}
		return err
	})
	c.keptItsWord(t, false)
}

// TestAFewOrganizationsThroughAStopAndAKill and the slow one: the program is stopped while
// visitors write, started again and killed, and after the next round everything is there.
func TestAFewOrganizationsThroughAStopAndAKill(t *testing.T) { // ORG-AC30, ORG-AC27, E13
	t.Parallel()
	throughAStopAndAKill(t, little)
}

func TestSlow_ThreeThousandOrganizationsThroughAStopAndAKill(t *testing.T) { // ORG-AC30, ORG-AC27, E13
	throughAStopAndAKill(t, usual)
}

func throughAStopAndAKill(t *testing.T, z size) {
	c := z.crowdOf(t, allPlain)
	c.mailing(postbox.Open(t))
	always := func(int) bool { return true }
	enough := 5 * z.atOnce
	writes := func(what string, end func()) {
		t.Helper()
		before := c.stored()
		c.starts(t)
		wait := c.rush(t, aSeed(), always)
		c.until(t, fmt.Sprintf("%d more to be thanked", enough), func() (bool, string) {
			n := c.stored() - before
			return n >= enough, fmt.Sprint(n)
		})
		end()
		wait()
		c.saysNoTrouble(t, what)
	}
	writes("until the stop", func() {
		c.stops(t, c.site, syscall.SIGTERM)
		c.ends(t)
	})
	c.closedAll(t)
	writes("until the kill", func() { c.stop() }) // that of the program as it runs now

	c.owesARound(t)
	c.starts(t)
	most := c.watched(t)
	wait := c.rush(t, aSeed(), each(z.each/5))
	c.roundIsDone(t)
	wait()
	most().isWithin(t, z.usually, "beside the round after the kill")
	c.saysNoTrouble(t, "beside the round after the kill")
	c.stops(t, c.site, syscall.SIGTERM)
	c.ends(t)
	c.keptItsWord(t, true)
}

// TestANightInWhichSomeAreOverTheirLimit and the slow one: a third of all organizations have
// messages that wait and no more room, another third have room by now. Each owner of the first is
// told once, each message of the second is let in and told of once, and a visitor
// waits no longer than at a service that has no night at the same moment.
func TestANightInWhichSomeAreOverTheirLimit(t *testing.T) { // ORG-AC30, ORG-AC24, ORG-AC20, E12
	t.Parallel()
	c, box := aNight(t, little)
	// Another night, in which nothing is new. It is here alone: with many it says the same,
	// and takes as long as the first.
	c.owesARound(t)
	c.starts(t)
	c.roundIsDone(t)
	c.stops(t, c.site, syscall.SIGTERM)
	c.ends(t)
	c.toldOnce(t, box)
	c.keptItsWord(t, true)
}

// Fifteen hundred are three times what may be open. With three thousand, which the round goes
// through after the kill above, GitHub's part would not end within its ten minutes with room.
func TestSlow_ANightInWhichFiveHundredAreOverTheirLimit(t *testing.T) { // ORG-AC30, ORG-AC24, ORG-AC20, E12
	z := usual
	z.many = 1500
	aNight(t, z)
}

func aNight(t *testing.T, z size) (*crowd, *postbox.Box) {
	// At each of the two services. That neither kind of email waits for the other is held in
	// internal/hosted, email by email: here most owners are told because a visitor wrote to
	// them, long before the round comes to them, and the order says nothing about turns.
	z.atOnce /= 2
	kinds := func(n int) string { return []string{over, owed, plain}[n%3] }
	c := z.crowdOf(t, kinds)
	// A mail server that takes its time, so that what is to be told of piles up.
	box := postbox.Open(t, &postbox.Box{Answer: func(postbox.Mail) string { <-time.After(50 * time.Millisecond); return "" }})
	c.mailing(box)
	c.besideARound(t, z.crowdOf(t, kinds))

	third := z.many / 3
	c.within(t, "every owner and every message to be told of", func() (bool, int, string) {
		owners, notices := toldOf(box)
		return len(owners) >= third && len(notices) >= third, len(owners) + len(notices), fmt.Sprintf("%d owners, %d messages", len(owners), len(notices))
	})
	c.stops(t, c.site, syscall.SIGTERM)
	c.ends(t)
	c.toldOnce(t, box)
	c.keptItsWord(t, true)
	return c, box
}

// toldOf is where, among all emails that arrived, those about a limit are and those about a
// message that waited until the night.
func toldOf(box *postbox.Box) (owners, notices []int) {
	for n, m := range box.Got() {
		switch {
		case strings.HasSuffix(m.To[0], "@people.example"):
			owners = append(owners, n)
		case strings.Contains(m.Raw, lateWords):
			notices = append(notices, n)
		}
	}
	return owners, notices
}

// toldOnce fails unless each owner of one over its limit got one email about it, and each that
// had room one about its message, and nobody else either.
func (c *crowd) toldOnce(t *testing.T, box *postbox.Box) {
	t.Helper()
	got := map[string]int{}
	for _, m := range box.Got() {
		if strings.HasSuffix(m.To[0], "@people.example") || strings.Contains(m.Raw, lateWords) {
			got[m.To[0]]++
		}
	}
	var bad []string
	for _, it := range c.all {
		want := map[string][2]int{plain: {0, 0}, over: {1, 0}, owed: {0, 1}}[it.kind]
		if have := [2]int{got[it.owner], got[it.mark+"@tells.example"]}; have != want {
			bad = append(bad, fmt.Sprintf("%s, which is %q: %d emails about the limit and %d about its message, want %d and %d", it.mark, it.kind, have[0], have[1], want[0], want[1]))
		}
	}
	few(t, "ORG-AC24 after the night", bad)
}

// besideARound has visitors ask this service, which goes through all of its organizations
// meanwhile, and at the same moment as many ask another one like it, which has no round. It
// returns when the round is done: this one still runs, and the other has ended.
func (c *crowd) besideARound(t *testing.T, other *crowd) {
	t.Helper()
	other.mailing(postbox.Open(t))
	c.owesARound(t)
	c.starts(t)
	other.starts(t)
	most := c.watched(t)
	var over atomic.Bool
	seed := aSeed()
	// A round of a few can be done before anybody is answered.
	until := func(n int) bool { return n < c.each || !over.Load() }
	here, there := c.rush(t, seed, until), other.rush(t, seed, until)
	c.roundIsDone(t)
	over.Store(true)
	here()
	there()
	u := most()
	// Those just being closed have their files too. How many are open is not held to the number
	// itself: with all of them in use a visitor's is opened beyond it (E12).
	u.isWithin(t, c.usually, "beside the round")
	full, waits := c.saysNoTrouble(t, "beside the round")
	fullThere, waitsThere := other.saysNoTrouble(t, "at the same moment with no round")
	if full > 0 || fullThere > 0 {
		t.Errorf("E12 beside a round %d were told to come again, and without one %d, want none", full, fullThere)
	}
	noLonger(t, waits, waitsThere)
	other.stops(t, other.site, syscall.SIGTERM)
	other.ends(t)
	other.keptItsWord(t, false)
}

// noLonger fails when visitors waited clearly longer than those of the same moment who had
// nothing else beside them.
//
// On a slow disk with twice as many organizations as may be open, about half of them find theirs
// open, with a round and without. The others wait until another is closed for it. Without a round
// one is closed after the other, so nearly everybody stands in that line, and the few who are in
// are answered at once. A round opens organizations beside the usual number, and then many are
// closed together: more visitors are in at a time, and more are answered. So the slower part of
// them waits less than without a round, and the quicker half longer, by some tenths of a second
// in the middle: mostly those who write, for the turn to write to the main database. That is so
// too with a round that only opens each and writes nothing. It is not so of every round.
//
// So the middle one is no measure of what a round holds up. The quickest tenth shows what holds
// up everybody. The mean says how many are answered in a time, as each comes again at once: it
// may not be twice as long, only that little longer. The 95 of 100 show who waits long.
func noLonger(t *testing.T, waits, than []time.Duration) {
	t.Helper()
	const more = 250 * time.Millisecond
	clearly := func(what string, here, there, most time.Duration) {
		t.Helper()
		if here > most {
			t.Errorf("ORG-AC30 beside a round %s %v, and without one %v: want at most %v", what, here, there, most)
		}
	}
	tenth, middling, late := longestOf(than, 10), mean(than), longestOf(than, 95)
	clearly("the quickest tenth of the visitors was answered within", longestOf(waits, 10), tenth, 2*tenth+more)
	clearly("a visitor waited in the mean", mean(waits), middling, middling+more)
	clearly("95 of 100 visitors were answered within", longestOf(waits, 95), late, 2*late+more)
}

// TestARoundWhileVisitorsWriteOnASlowDisk and the slow one: closing a database is what takes
// long there, and what is being closed is open still.
func TestARoundWhileVisitorsWriteOnASlowDisk(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	z := little
	z.as = &build{name: "little-slow-disk", set: map[string]string{"open": "5", "most": "10", "placeWithin": "1s", "stopWithin": "1m", "slowToClose": "20ms"}}
	onASlowDisk(t, z)
}

// A thousand is twice what may be open, so that each is closed for another. As for
// the night above, three thousand would take too much of the ten minutes of GitHub's part.
func TestSlow_ARoundThroughAThousandOnASlowDisk(t *testing.T) { // ORG-AC30, E12
	z := usual
	z.many = 1000
	z.usually.memory = 0 // it is no release
	z.as = &build{name: "slow-disk", unraced: true, set: map[string]string{"stopWithin": "1m", "slowToClose": "20ms"}}
	onASlowDisk(t, z)
}

func onASlowDisk(t *testing.T, z size) {
	z.atOnce /= 2
	c := z.crowdOf(t, allPlain)
	c.mailing(postbox.Open(t))
	c.besideARound(t, z.crowdOf(t, allPlain))
	c.stops(t, c.site, syscall.SIGTERM)
	c.ends(t)
	c.keptItsWord(t, true)
}

// TestOrganizationsAreClosedWhileTheMainDatabaseIsBusy: somebody else has the turn to write to
// it, and whoever comes is served and thanked all the same. Nothing that is noted there of an
// organization keeps it open, so what is open goes back to the usual number while that lasts.
// It is no guard of what is closed only at the look of each minute, because its work ended after
// its last visitor had gone: that is TestWhatIsOverTheNumberIsClosedAsItsWorkEnds of internal/orgs.
func TestOrganizationsAreClosedWhileTheMainDatabaseIsBusy(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	c := little.crowdOf(t, allPlain)
	c.mailing(postbox.Open(t))
	c.starts(t)
	letGo := dbfail.HoldTurn(t, c.data("service.db"))
	began := time.Now()
	c.rush(t, aSeed(), each(c.each))()
	if full, _ := c.saysNoTrouble(t, "while the main database is busy"); full > 0 {
		t.Errorf("ORG-AC30 with %d at once %d were told to come again, want none: %d may be open for visitors", c.atOnce, full, c.most)
	}
	// The time counts from the last visitor: whoever writes waits up to a second for the main
	// database, so on a slow computer the visitors alone take 20 seconds.
	gone := time.Now()
	for {
		// A write that waits gives up after 30 seconds. An email that could not be counted is
		// tried again then, half as many at once as may be open, in the places that the work
		// behind has beside the usual ones.
		most := c.open
		if time.Since(began) > 30*time.Second {
			most += c.open / 2
		}
		u, err := c.uses()
		if err == nil && u.open <= most {
			break
		}
		if time.Since(gone) > 20*time.Second {
			t.Errorf("ORG-AC30 20 seconds after the last visitor, with the main database busy, %v are open, want at most %d databases (%v)", u, most, err)
			break
		}
		<-time.After(50 * time.Millisecond)
	}
	letGo()
	c.stops(t, c.site, syscall.SIGTERM)
	c.ends(t)
	c.keptItsWord(t, false)
}

// TestTheCheckOfManyOrganizationsNoticesEachBrokenPromise: the others are worth as much as the
// look at the end, so here each promise is broken on purpose, one organization for each.
func TestTheCheckOfManyOrganizationsNoticesEachBrokenPromise(t *testing.T) { // ORG-AC30, ORG-AC9, ORG-AC19
	t.Parallel()
	z := little
	z.many = 7
	c := z.crowdOf(t, allPlain)
	stores := func(it *crowded, id, words string) {
		t.Helper()
		s, err := store.OpenWork(c.data("orgs", it.id+".db"))
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.TakeSubmission(written(t, it.mark+"-f1", it.mark+id, 0, map[string]string{"message": words}), store.Allow(time.Now(), 1000, 1000, 14))
		if err := errors.Join(err, s.Close()); err != nil {
			t.Fatal(err)
		}
	}
	said := func(it *crowded, words string, thanked bool) {
		c.sent[words], c.thanked[words], c.refused[words] = it, thanked, !thanked
	}
	said(c.all[0], "said well", true)
	stores(c.all[0], "-x", "said well")
	if bad := c.notKept(t, false); len(bad) > 0 {
		t.Fatalf("every promise was kept, and it says %q", bad)
	}

	said(c.all[1], "said missing", true)
	said(c.all[2], "said twice", true)
	stores(c.all[2], "-x", "said twice")
	stores(c.all[2], "-y", "said twice")
	said(c.all[1], "said elsewhere", true)
	stores(c.all[3], "-x", "said elsewhere")
	said(c.all[4], "said refused", false)
	stores(c.all[4], "-x", "said refused")
	db, err := support.Open(c.data("orgs", c.all[5].id+".db"))
	if err == nil {
		_, err = db.Exec("UPDATE tally SET accepted = accepted + 1")
		err = errors.Join(err, db.Close())
	}
	if err != nil {
		t.Fatal(err)
	}
	c.back[c.all[6].mark+"-h0"] = true
	all := strings.Join(c.notKept(t, false), "\n")
	for _, want := range []string{"said missing", "said twice", "said elsewhere", "said refused", c.all[5].mark + " counts", c.all[6].mark + "-h0 was given back"} {
		if !strings.Contains(all, want) {
			t.Errorf("nothing is said of %q. All that is said:\n%s", want, all)
		}
	}
	if strings.Contains(all, "said well") {
		t.Errorf("one that is there once is called broken:\n%s", all)
	}
}
