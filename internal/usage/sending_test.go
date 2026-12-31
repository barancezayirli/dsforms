package usage

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net/http"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/internal/usage/usagetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// How events are sent (T69 of phase 6): once, one after another, with nobody who waits for it. What is expected comes from
// E14 to E16 of planning/designs/phase-6-ready-to-launch.md. That "once" is once is shown by what is sent after it: events
// go out in the order in which they came, so whatever would be sent again before that is there by then.

const (
	ourSite = "https://forms.example"
	aPhone  = "Mozilla/5.0 (Linux; Android 15; Pixel 9) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/139.0.7258.143 Mobile Safari/537.36"
	aNumber = "zz-number-0123456789abcdef"
)

// aNoon is one, so that no test goes over midnight by itself.
var aNoon = time.Date(2027, time.March, 20, 12, 0, 0, 0, time.UTC)

// counts is a Counter that sends to a made-up OpenPanel, on a clock of the test's.
type counts struct {
	*Counter
	t     *testing.T
	panel *usagetest.Panel
	work  *underway.Work
	clock atomic.Int64
	ends  int // how many fences there were
}

func newCounts(t *testing.T) *counts {
	t.Helper()
	c := &counts{t: t, panel: usagetest.New(t), work: new(underway.Work)}
	c.itIs(aNoon)
	c.Counter = New(Options{Address: c.panel.URL, ID: usagetest.ID, Secret: usagetest.Secret, Work: c.work, Now: func() time.Time { return time.Unix(0, c.clock.Load()) }})
	t.Cleanup(func() { c.work.Stop(); ends(t, c.work) }) // before the made-up one is gone, or the next test reads of it in the log
	return c
}

func (c *counts) itIs(at time.Time) { c.clock.Store(at.UnixNano()) }

// someone is a visitor, each n on a computer of their own.
func someone(n int) Visitor {
	return Visitor{Address: fmt.Sprintf("10.%d.%d.7", n/256%256, n%256), Browser: aPhone}
}

// numbered is the one event of a step by which a test knows it again.
func numbered(n int) string { return fmt.Sprintf("%s-%d", aNumber, n) }

// comes waits until a step with this number is there.
func (c *counts) comes(number string) {
	c.t.Helper()
	support.Comes(c.t, "the step of "+number, func() (any, bool) {
		all := c.panel.All()
		return all, slices.ContainsFunc(all, func(one usagetest.Came) bool { return one.Number == number })
	})
}

// fence sends a step of its own and waits for it: whatever was to be sent before it has been.
func (c *counts) fence() {
	c.t.Helper()
	c.ends++
	number := fmt.Sprintf("zz-fence-number-%d", c.ends)
	c.Step(SignedUp, number, "")
	c.comes(number)
}

// but the fences, what came.
func (c *counts) came() []usagetest.Came {
	return slices.DeleteFunc(c.panel.All(), func(one usagetest.Came) bool { return strings.HasPrefix(one.Number, "zz-fence-") })
}

func (c *counts) allMayBeSent() {
	c.t.Helper()
	for _, one := range c.panel.All() {
		if wrong := one.Wrong(ourSite); wrong != "" {
			c.t.Errorf("LCH-AC7 %s: %s\n%.600s", one, wrong, one.Body)
		}
	}
}

func TestAnEventIsAsOpenPanelReadsIt(t *testing.T) { // LCH-R6, LCH-AC7, E14, E15
	t.Parallel()
	c := newCounts(t)
	ada := Visitor{Address: "203.0.113.7", Browser: aPhone}
	c.Visit(ada, ourSite+"/pricing", "https://news.example/zz-story?q=zz-query#zz-place")
	c.Step(SignedUp, aNumber, "")
	c.Step(PlanStarted, aNumber, "Small")
	c.fence()
	all := c.came()
	if len(all) != 3 {
		t.Fatalf("E14 there came %v, want a visit and two steps", all)
	}
	c.allMayBeSent()
	visit := all[0]
	if visit.Page != ourSite+"/pricing" || strings.TrimSuffix(visit.From, "/") != "https://news.example" || visit.Number != c.NumberOf(ada) {
		t.Errorf("E14 the visit is %s, want the page, the host alone, and the number that the visitor has today", visit)
	}
	if visit.Address() != "203.0.113.0" || visit.Browser() != "Mozilla/5 (Linux; Android 15; Pixel 9) AppleWebKit/537 (KHTML, like Gecko) Chrome/139 Mobile Safari/537" {
		t.Errorf("E14 the visitor is %q at %q, want both cut", visit.Browser(), visit.Address())
	}
	if all[1].Name != "signed_up" || all[1].Number != aNumber || all[2].Name != "plan_started" || all[2].Number != aNumber || all[2].Plan != "Small" {
		t.Errorf("E15 the steps are %v", all[1:])
	}
	// OpenPanel reads the address of a page and asks nothing else of ours.
	if raw := c.panel.Bytes(); strings.Contains(raw, "zz-story") || strings.Contains(raw, "zz-query") || strings.Contains(raw, "zz-place") || strings.Contains(raw, "203.0.113.7") || strings.Contains(raw, "7258") {
		t.Errorf("LCH-AC7 what was cut off is in what was sent:\n%s", raw)
	}
}

// TestWhateverStandsInARequestNothingMoreIsSent: a stranger chooses what the heads of a request say.
func TestWhateverStandsInARequestNothingMoreIsSent(t *testing.T) { // LCH-R7, LCH-AC7, E14
	t.Parallel()
	c := newCounts(t)
	long := strings.Repeat("zz-long ", 20_000)
	strange := []string{
		"https://ada:zz-word@news.example/zz-in", "//news.example/zz-in", "news.example/zz-in", "javascript:alert('zz-in')", "data:text/html,zz-in", "file:///home/zz-in", "about:client",
		"https:///zz-in", "https://news.example:8443/zz-in", "https://[2001:db8::1]/zz-in", "https://zz in.example/", "\x00zz-in", "https://" + strings.Repeat("zz-long.", 5000) + "example/", long, "https://news.example?zz-in", "https://news.example#zz-in",
	}
	for _, from := range strange {
		c.Visit(someone(1), ourSite+"/", from)
	}
	c.Visit(someone(2), ourSite+"/pricing?token=zz-in&next=zz-in", "")
	c.Visit(someone(2), ourSite+"/pricing#zz-in", "")
	c.Visit(Visitor{"zz-in, 203.0.113.7", aPhone}, ourSite+"/", "")
	c.Visit(Visitor{"203.0.113.7", aPhone + " " + long}, ourSite+"/", "")
	c.Visit(Visitor{"203.0.113.7", aPhone + "\r\nX-More: zz-in"}, ourSite+"/", "")
	c.Visit(Visitor{"203.0.113.7", aPhone + " \x00\x7fö\xff"}, ourSite+"/", "")
	c.Visit(Visitor{"203.0.113.7", aPhone + " ö"}, ourSite+"/", "")
	c.fence()
	if n := len(c.came()); n != len(strange)+7 {
		t.Errorf("E14 of %d visits %d came: whatever a browser says, the page was opened", len(strange)+7, n)
	}
	c.allMayBeSent()
	if raw := c.panel.Bytes(); strings.Contains(raw, "zz-in") || strings.Contains(raw, "zz-word") || strings.Count(raw, "zz-long") > 200 {
		t.Errorf("LCH-AC7 of what a stranger wrote there is sent:\n%.3000s", raw)
	}
	for _, one := range c.came() {
		if strings.ContainsFunc(one.Browser(), func(r rune) bool { return r < ' ' || r > '~' }) {
			t.Errorf("E14 a browser is sent as %q, with signs that no browser has in its name", one.Browser())
		}
	}
	// It keeps nobody else from being counted.
	c.Visit(someone(3), ourSite+"/self-hosting", "")
	c.fence()
	if all := c.came(); len(all) == 0 || all[len(all)-1].Page != ourSite+"/self-hosting" {
		t.Errorf("E16 after all that the next visit isn't sent: %v", all)
	}
}

// ---- the number ----

func TestAVisitorHasOneNumberForADay(t *testing.T) { // LCH-R7, E14
	t.Parallel()
	c := newCounts(t)
	const small = "Mozilla/5.0 (Linux; Android 15; Pixel 9) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/139.0.7258.66 Mobile Safari/537.36"
	of := func(v Visitor) string {
		t.Helper()
		c.Visit(v, ourSite+"/", "")
		number := c.NumberOf(v)
		if len(number) < 16 || len(number) > 64 {
			t.Fatalf("E14 the number of %v is %q, want 16 to 64 signs: a longer one is ignored", v, number)
		}
		return number
	}
	ada := of(Visitor{"203.0.113.7", aPhone})
	for what, one := range map[string]struct {
		who  Visitor
		same bool
	}{
		"herself again":                             {Visitor{"203.0.113.7", aPhone}, true},
		"another end of the address":                {Visitor{"203.0.113.200", aPhone}, true},
		"another small version":                     {Visitor{"203.0.113.7", small}, true},
		"another network":                           {Visitor{"203.0.114.7", aPhone}, false},
		"another browser":                           {Visitor{"203.0.113.7", strings.Replace(aPhone, "Chrome/139", "Chrome/140", 1)}, false},
		"another phone":                             {Visitor{"203.0.113.7", strings.Replace(aPhone, "Pixel 9", "Pixel 8", 1)}, false},
		"no address, as behind a proxy that is new": {Visitor{"", aPhone}, false},
	} {
		if got := of(one.who); (got == ada) != one.same {
			t.Errorf("E14 %s has the same number: %v, want %v", what, got == ada, one.same)
		}
	}
	// It is hers for the day, by the clock in UTC, and no longer.
	c.itIs(aNoon.Add(12*time.Hour - time.Second))
	if again := of(Visitor{"203.0.113.7", aPhone}); again != ada {
		t.Error("E14 in the last second of the day she has another number")
	}
	c.itIs(aNoon.Add(12 * time.Hour))
	if known := c.NumberOf(Visitor{"203.0.113.7", aPhone}); known != "" {
		t.Errorf("E14 on the next day, before any visit, she is known by the number %.8s", known)
	}
	tomorrow := of(Visitor{"203.0.113.7", aPhone})
	if tomorrow == ada {
		t.Error("E14 on the next day she has the number of the day before")
	}
	// The secret of a day is thrown away: the day before doesn't come back with the clock.
	c.itIs(aNoon)
	if back := of(Visitor{"203.0.113.7", aPhone}); back == ada {
		t.Error("E14 the secret of the day before is still there on the day after")
	}
	c.fence()
	c.allMayBeSent()
}

// TestANumberSaysNothingOfWhoeverHasIt: two programs that run at the same time give the same visitor other numbers, so
// nobody who has the program finds one out by trying all addresses.
func TestANumberSaysNothingOfWhoeverHasIt(t *testing.T) { // LCH-R7, E14
	t.Parallel()
	seen := map[string]bool{}
	for range 5 {
		c := newCounts(t)
		c.Visit(someone(1), ourSite+"/", "")
		seen[c.NumberOf(someone(1))] = true
	}
	if len(seen) != 5 || seen[""] {
		t.Errorf("E14 five programs give one visitor %d numbers, want each its own", len(seen))
	}
}

func TestWhoeverWasNotSeenTodayHasNoNumber(t *testing.T) { // LCH-R6, E15
	t.Parallel()
	c := newCounts(t)
	c.Visit(someone(1), ourSite+"/", "")
	if number := c.NumberOf(someone(2)); number != "" {
		t.Errorf("E15 somebody who opened no page has the number %.8s, which a stranger who comes later would share", number)
	}
	if c.NumberOf(someone(1)) == "" {
		t.Error("E15 whoever opened one has none")
	}
}

// TestTwoVisitorsOfOneDayAreTwoInMostCases: two are one only where the first three numbers of the address and the whole of
// the cut browser are the same. It is measured of visitors by chance: two for each network, which is far more than a website
// that begins has, and with some browsers that many have and others that few do.
func TestTwoVisitorsOfOneDayAreTwoInMostCases(t *testing.T) { // LCH-R7, E14
	t.Parallel()
	c := newCounts(t)
	letGo := c.panel.Holds(t) // what they send is not what this is about
	defer letGo()
	names := slices.Sorted(maps.Keys(browsers))
	const visitors, networks = 2000, 1000
	random := rand.New(rand.NewPCG(1, 2))
	pairs, numbers := map[[2]int]bool{}, map[string]bool{}
	for range visitors {
		network, browser := random.IntN(networks), min(random.IntN(len(names)), random.IntN(len(names)))
		who := Visitor{fmt.Sprintf("100.%d.%d.%d", 64+network/250, network%250, 1+random.IntN(250)), names[browser]}
		c.Visit(who, ourSite+"/", "")
		pairs[[2]int{network, browser}] = true
		numbers[c.NumberOf(who)] = true
	}
	if len(numbers) != len(pairs) {
		t.Errorf("E14 %d visitors are %d different networks and browsers, and have %d numbers", visitors, len(pairs), len(numbers))
	}
	if len(numbers) < visitors*3/4 {
		t.Errorf("E14 of %d visitors only %d are told apart", visitors, len(numbers))
	}
	t.Logf("of %d visitors %d are told apart", visitors, len(numbers))
}

// ---- once, and in turn ----

// TestEventsGoOutInTheOrderInWhichTheyCame, one after another: a plan that is told before the first message is not on the way from
// a visit to a paid plan, as OpenPanel reads it.
func TestEventsGoOutInTheOrderInWhichTheyCame(t *testing.T) { // LCH-R6, E15
	t.Parallel()
	c := newCounts(t)
	letGo := c.panel.Holds(t)
	var want, got []string
	for n := range 10 {
		c.Step([]string{SignedUp, FirstForm, FirstMessage, PlanStarted, PlanChanged, PlanEnded}[n%6], numbered(n), "")
		want = append(want, numbered(n))
	}
	letGo()
	c.fence()
	for _, one := range c.came() {
		got = append(got, one.Number)
	}
	if !slices.Equal(got, want) {
		t.Errorf("LCH-R6 there came %q, want %q", got, want)
	}
	if n := c.panel.AtOnce(); n != 1 {
		t.Errorf("LCH-R6 %d were sent at one moment, so that the later one can be there first", n)
	}
}

// breaksOff ends the connection in the middle of an answer.
func breaksOff(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Length", "100")
	_, _ = io.WriteString(w, `{"deviceId":`)
	_ = http.NewResponseController(w).Flush()
	panic(http.ErrAbortHandler)
}

func hangsUp(w http.ResponseWriter, _ *http.Request) {
	conn, _, err := http.NewResponseController(w).Hijack()
	if err == nil {
		conn.Close()
	}
}

func saysThat(status int, kind, text string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", kind)
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, text)
	}
}

// TestWhateverOpenPanelAnswersAnEventIsSentOnce: it may have been kept all the same, and a second one counts twice.
func TestWhateverOpenPanelAnswersAnEventIsSentOnce(t *testing.T) { // LCH-R6, E16
	t.Parallel()
	elsewhere := usagetest.New(t)
	for what, says := range map[string]http.HandlerFunc{
		"that it is broken": saysThat(500, "text/plain", "zz"), "that its proxy reaches nobody": saysThat(502, "text/html", "<h1>zz</h1>"), "that it is busy": saysThat(503, "text/plain", ""),
		"that it is too much": saysThat(429, "application/json", "{}"), "that the secret is wrong": saysThat(401, "text/plain", "zz"), "that it can't read it": saysThat(400, "application/json", `{"error":"zz"}`),
		"that it has that already": saysThat(200, "text/plain", "Duplicate event"), "nothing": saysThat(200, "text/plain", ""), "no JSON that it said was": saysThat(200, "application/json", "{"),
		"a list": saysThat(200, "application/json", "[1]"), "that it used another number": saysThat(200, "application/json", `{"deviceId":"zz-other","sessionId":""}`), "that it used none": saysThat(200, "application/json", `{"deviceId":"","sessionId":""}`),
		"half of it": breaksOff, "nothing, and hangs up": hangsUp,
		"that it has moved":           func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, elsewhere.URL+"/api/track", 307) },
		"that it has moved, for good": func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, elsewhere.URL+"/api/track", 308) },
		"that it is on another page":  func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/login", 302) },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := newCounts(t)
			c.fence() // so that there is a connection to be used again
			c.panel.Answers(says)
			c.Step(FirstForm, aNumber, "")
			c.Visit(someone(1), ourSite+"/", "")
			c.comes(aNumber)
			support.Comes(t, "the visit after it", func() (any, bool) { n := len(c.came()); return n, n >= 2 })
			c.panel.Answers(nil)
			c.fence()
			for _, later := range []time.Duration{time.Minute, time.Hour, 25 * time.Hour} {
				c.itIs(aNoon.Add(later))
				c.fence()
			}
			if all := c.came(); len(all) != 2 {
				t.Errorf("E16 it answers %s, and there came %v, want each once", what, all)
			}
			c.allMayBeSent()
		})
	}
	t.Cleanup(func() {
		if n := elsewhere.Connections(); n != 0 {
			t.Errorf("LCH-AC7 what OpenPanel leads to was asked %d times, with the secret", n)
		}
	})
}

// TestOneThatNeverAnswersHoldsUpTheNextForTwoSecondsAndNoLonger. The deadline of support.Comes is far more than that,
// and far less than the time after which a system gives up a connection.
func TestOneThatNeverAnswersHoldsUpTheNextForTwoSecondsAndNoLonger(t *testing.T) { // LCH-R6, E16
	t.Parallel()
	var sent atomic.Int64
	forEver := func(w http.ResponseWriter, r *http.Request) {
		line := []byte(strings.Repeat("x", 64<<10))
		for r.Context().Err() == nil {
			n, err := w.Write(line)
			sent.Add(int64(n))
			if err != nil {
				return
			}
		}
	}
	drips := func(w http.ResponseWriter, r *http.Request) {
		for {
			_, _ = io.WriteString(w, " ")
			_ = http.NewResponseController(w).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(100 * time.Millisecond): // it is slow: nothing waits for this
			}
		}
	}
	for what, says := range map[string]http.HandlerFunc{
		"says nothing": func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }, "drips": drips, "never ends": forEver,
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := newCounts(t)
			c.panel.Answers(says)
			c.Step(FirstForm, numbered(1), "")
			c.Step(FirstForm, numbered(2), "")
			c.comes(numbered(1))
			c.comes(numbered(2))
			c.panel.Answers(nil)
			c.fence()
			if n := len(c.came()); n != 2 {
				t.Errorf("E16 one that %s has %d events, want each of the two once", what, n)
			}
		})
	}
	t.Cleanup(func() {
		if n := sent.Load(); n > 32<<20 {
			t.Errorf("E16 of an answer that never ends %d MB were read", n>>20)
		}
	})
}

// ---- too much, and the end ----

var saidDropped = regexp.MustCompile(`(\d+) events? (?:was|were) dropped`)

// dropped is how many the log says were dropped, and in how many lines.
func dropped(said string) (n, lines int) {
	for _, m := range saidDropped.FindAllStringSubmatch(said, -1) {
		one, _ := strconv.Atoi(m[1])
		n, lines = n+one, lines+1
	}
	return n, lines
}

// TestAFloodOfVisitsWaitsForNobodyAndKeepsLittle is not run beside others, as it reads the log.
func TestAFloodOfVisitsWaitsForNobodyAndKeepsLittle(t *testing.T) { // LCH-R6, E16
	said := ownprocess.LogOf(t)
	c := newCounts(t)
	letGo := c.panel.Holds(t)
	const flood = 5000
	var all sync.WaitGroup
	for one := range 10 {
		all.Go(func() {
			for n := range flood / 10 {
				c.Visit(someone(one*1000+n), ourSite+"/", "https://news.example/")
			}
		})
	}
	all.Wait() // OpenPanel answers nobody meanwhile, so that whoever waited for it would be here for hours
	letGo()
	// What comes once there is room again is sent. Until then it is dropped like the others.
	told := flood
	support.Comes(t, "a step after the flood", func() (any, bool) {
		c.Step(SignedUp, numbered(told), "")
		told++
		came := c.came()
		return len(came), slices.ContainsFunc(came, func(one usagetest.Came) bool { return one.Name == SignedUp })
	})
	visits := func() (n int) {
		for _, one := range c.came() {
			if one.IsVisit() {
				n++
			}
		}
		return n
	}
	if n := visits(); n < 10 || n > 1000 {
		t.Errorf("E16 of %d visits at once %d were kept to be sent, want a few, and not nearly all", flood, n)
	}
	// Each is either there or counted. The last ones may still be on their way.
	support.Comes(t, "every event to be sent or to be said to be dropped", func() (any, bool) {
		lost, _ := dropped(said.String())
		came := len(c.came())
		return fmt.Sprintf("%d came and %d are said to be dropped, of %d", came, lost, told), came+lost == told
	})
	if _, lines := dropped(said.String()); lines > 100 {
		t.Errorf("E16 a flood of %d visits writes %d lines into the log", flood, lines)
	}
	for _, word := range []string{usagetest.Secret, usagetest.ID, "10.0.", "Pixel"} {
		if strings.Contains(said.String(), word) {
			t.Errorf("LCH-R7 the log says %q:\n%.2000s", word, said.String())
		}
	}
	c.allMayBeSent()
}

// TestAFloodOfVisitorsLeavesNoTrace: whoever was here today is known again, and that is not for so many that it fills the
// memory. It is not run beside others, as it measures it.
func TestAFloodOfVisitorsLeavesNoTrace(t *testing.T) { // LCH-R6, E16
	ownprocess.LogOf(t)
	c := newCounts(t)
	letGo := c.panel.Holds(t)
	defer letGo()
	inUse := func() int64 {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return int64(m.HeapAlloc)
	}
	c.Visit(someone(1), ourSite+"/", "")
	before := inUse()
	const visitors = 100_000
	for n := range visitors {
		c.Visit(Visitor{fmt.Sprintf("%d.%d.%d.7", 11+n/65536, n/256%256, n%256), aPhone}, ourSite+"/", "")
	}
	more := inUse() - before
	if more > 6<<20 {
		t.Errorf("E16 after %d visitors of one day %d kB more are in use, want 6 MB at most", visitors, more>>10)
	}
	t.Logf("after %d visitors %d kB more are in use", visitors, more>>10)
	runtime.KeepAlive(c)
}

// TestAStopWaitsForNothingThatIsStillToBeSent: OpenPanel says nothing, and much waits for it.
func TestAStopWaitsForNothingThatIsStillToBeSent(t *testing.T) { // LCH-R6, E16
	said := ownprocess.LogOf(t)
	c := newCounts(t)
	c.panel.Holds(t)
	const told = 100
	for n := range told {
		c.Step(FirstForm, numbered(n), "")
	}
	support.Comes(t, "the first of them", func() (any, bool) { n := len(c.came()); return n, n > 0 })
	c.work.Stop()
	ctx, done := context.WithTimeout(context.Background(), support.Hangs)
	defer done()
	if left := c.work.Wait(ctx); len(left) > 0 {
		t.Fatalf("E16 the stop still waits for %v", left)
	}
	// Two seconds for each would be over three minutes. The one that is under way may end, and another may have begun.
	came := len(c.came())
	if came > 20 {
		t.Errorf("E16 after the stop %d of %d were still tried, each with its two seconds", came, told)
	}
	c.Step(FirstForm, aNumber, "") // a request that is still answered as the program ends
	c.Visit(someone(1), ourSite+"/", "")
	support.Comes(t, "what was not sent to be said", func() (any, bool) {
		lost, _ := dropped(said.String())
		return fmt.Sprintf("%d came and %d are said to be dropped, of %d", came, lost, told), lost >= told-came
	})
	// The next start knows nothing of it.
	next := New(Options{Address: c.panel.URL, ID: usagetest.ID, Secret: usagetest.Secret, Work: new(underway.Work), Now: time.Now})
	c.panel.Answers(nil)
	next.Step(SignedUp, "zz-fence-number-next", "")
	c.comes("zz-fence-number-next")
	seen := map[string]int{}
	for _, one := range c.came() {
		if seen[one.Number]++; seen[one.Number] > 1 {
			t.Errorf("E16 %s is sent %d times", one, seen[one.Number])
		}
	}
	if n := len(c.came()); n != came {
		t.Errorf("E16 after the stop %d more were sent", n-came)
	}
}

// ---- what the log says ----

// TestTheLogSaysThatAnEventWasNotCounted, and never whose it was: OpenPanel says "200" also for what it leaves out.
func TestTheLogSaysThatAnEventWasNotCounted(t *testing.T) { // LCH-R6, E15, E16
	said := ownprocess.LogOf(t)
	c := newCounts(t)
	at := aNoon
	for what, one := range map[string]struct {
		says http.HandlerFunc
		any  string // one of these words is in the line
	}{
		"it says 200 in plain text":  {saysThat(200, "text/plain", "Duplicate event"), "not|no JSON|plain|unread"},
		"it used another number":     {saysThat(200, "application/json", `{"deviceId":"zz-another-number","sessionId":"zz"}`), "number"},
		"it used no number":          {saysThat(200, "application/json", `{"deviceId":"","sessionId":""}`), "number"},
		"it says 500":                {saysThat(500, "text/plain", "zz-its-own-words"), "500"},
		"it says 401":                {saysThat(401, "text/plain", "zz-its-own-words"), "401"},
		"nobody is there any longer": {hangsUp, ""},
	} {
		c.fence() // so that nothing of the one before is still to be said
		at = at.Add(time.Minute)
		c.itIs(at) // it is said once a minute
		said.Reset()
		c.panel.Answers(one.says)
		c.Step(FirstForm, aNumber, "")
		support.Comes(t, "the log to say that "+what, func() (any, bool) {
			text := said.String()
			return text, strings.Contains(text, "usage: ") && regexp.MustCompile(cmp.Or(one.any, ".")).MatchString(text)
		})
		c.panel.Answers(nil)
		c.fence()
		for _, word := range []string{aNumber, "zz-another-number", "zz-its-own-words", usagetest.Secret, usagetest.ID} {
			if strings.Contains(said.String(), word) {
				t.Errorf("LCH-R7 %s, and the log says %q: %s", what, word, said.String())
			}
		}
	}
	// And one that was counted is no news.
	c.fence()
	said.Reset()
	c.Step(FirstForm, aNumber, "")
	c.fence()
	if text := said.String(); text != "" {
		t.Errorf("E16 all is well, and the log says %q", text)
	}
}

// ---- who isn't counted ----

func TestAStepOfNobodyIsNotSent(t *testing.T) { // LCH-R7, E17
	t.Parallel()
	c := newCounts(t)
	for _, step := range []string{SignedUp, FirstForm, FirstMessage, PlanStarted, PlanChanged, PlanEnded} {
		c.Step(step, "", "Small")
	}
	c.fence()
	if all := c.came(); len(all) != 0 {
		t.Errorf("E17 somebody without a number has %v", all)
	}
}
