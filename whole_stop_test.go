package main

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The program itself is stopped again and again while messages come in, and everything that a form does goes
// on afterwards (T46; design §5). When it stops, and what goes wrong beside it, is by chance. The chance has a
// number, which a failure names: STOPS=<number> repeats it.
//
// What the design allows: whatever was taken by somebody and not yet written down as the program was killed is
// done once more ten minutes later (E5). So each step may have been done once more for each time that it was
// under way at a kill, and no more often. Twenty has nothing twice (E6), and a waitlist nobody.

// theTimesOfStops is how much of it one test does.
type theTimesOfStops struct{ stops, visitors, held int }

func TestAnInstallIsStoppedAtRandom(t *testing.T) { // ACT-AC50, ACT-AC14, E5, E6
	t.Parallel()
	stopsAtRandom(t, cmp.Or(numberOf(t, "STOPS"), 1), theTimesOfStops{stops: 3, visitors: 3, held: 1})
}

func TestSlow_AnInstallIsStoppedAtRandom(t *testing.T) { // ACT-AC50, ACT-AC14, E5, E6
	t.Parallel()
	eachNumber(t, func(t *testing.T, number uint64) {
		stopsAtRandom(t, number, theTimesOfStops{stops: 8, visitors: 6, held: 2})
	})
}

// eachNumber is twelve of them, or the one that is to be repeated.
func eachNumber(t *testing.T, stops func(t *testing.T, number uint64)) {
	first, many := uint64(2), uint64(12)
	if one := numberOf(t, "STOPS"); one > 0 {
		first, many = one, 1
	}
	for number := first; number < first+many; number++ {
		t.Run(fmt.Sprint(number), func(t *testing.T) { stops(t, number) })
	}
}

// TestWhatWaitedOverAStopDoesNotWaitForTwenty: thirty messages are owed everything as the program starts. All
// can be told to everybody else at once, while one after another gets its turn in Twenty. A step waits ten
// seconds at most for the one before it, whichever message that is of.
func TestWhatWaitedOverAStopDoesNotWaitForTwenty(t *testing.T) { // ACT-AC50, ACT-AC20, E3, E17
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		tw, path := twentytest.New(t), t.TempDir()+"/own.db"
		starts := func() (*crm, func()) {
			work := new(underway.Work)
			d := serverDeps{work: work, mailer: &tellsNobody{}, confirms: &thanks{}}
			d.cfg.DBPath = path
			c := startCRM(t, tw, withItsRounds, d)
			return c, func() { work.Stop(); c.s.Close() }
		}
		c, stops := starts()
		c.connects(c.Key)
		if err := c.s.CreateWaitlist(confirmsWith("w1", "Workshop places")); err != nil {
			t.Fatal(err)
		}
		ofSteps(t, c.s, "f1", "email "+theOwner)
		c.savesPeople("f1")
		ofSteps(t, c.s, "f1", "waitlist w1")
		stops()
		s, err := store.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		const many = 30
		for n := range many {
			accepted(t, s, "f1", fmt.Sprintf("m%02d", n), time.Minute, map[string]string{"email": fmt.Sprintf("person%d@example.com", n), "message": "Hello"})
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}

		from := time.Now()
		c, stops = starts()
		defer func() { stops() }()
		for _, kind := range []string{"email", "waitlist"} {
			within := map[string]time.Duration{"email": 5 * time.Second, "waitlist": 30 * time.Second}[kind]
			c.inTime(time.Hour, "each step "+kind+" to be done", func() (string, bool) {
				done := value(t, c.s.DB(), "SELECT count(*) FROM runs WHERE kind = ? AND state = 'done'", kind)
				return done + " are", done == fmt.Sprint(many)
			})
			last, err := time.Parse(time.DateTime, value(t, c.s.DB(), "SELECT datetime(max(ended_at)) FROM runs WHERE kind = ?", kind))
			if err != nil {
				t.Fatal(err)
			}
			if took := last.Sub(from.Truncate(time.Second)); took > within {
				t.Errorf("ACT-AC20 the last of %d steps %q was done %v after the start, want %v at most: they wait for Twenty", many, kind, took, within)
			}
		}
	})
}

// aVisit is somebody's message, on arrival or as one that was held.
type aVisit struct {
	text, who string
	id        string // of one that was held
	sent      bool   // the visitor, or whoever pressed "Not spam", was told that it worked
	page      string // where the visitor landed
}

// stopping is a program that is stopped at random, with all that was sent to it: an install, or the hosted
// service with one organization (hosted_whole_stop_test.go).
type stopping struct {
	*program
	db     string                     // the data file of the form
	root   string                     // before the addresses of its pages
	signs  func(site string) *session // its owner in
	before func()                     // is done before each start, nil for nothing
	runs   time.Duration              // at most before a stop, 0 is until goesOn has seen enough
	room   string                     // says in SQL whether one that waits may be let in now
	t      *testing.T
	o      *beyond
	chance *rand.Rand
	owner  *session
	visits []*aVisit
	cut    map[string]int // how often a run was under way at a kill
	saved  string         // how many are to be done in Twenty before the next stop
}

func stopsAtRandom(t *testing.T, number uint64, times theTimesOfStops) {
	t.Helper()
	x := newStopping(t, number, installed(t, cutting))
	x.db, x.room = x.data(newData), "0"
	x.signs = func(site string) *session { return signIn(t, site, "ada", passphrase) }
	s, err := store.Open(x.db)
	if err != nil {
		t.Fatal(err)
	}
	x.makes(s, times.stops*times.held)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	x.goesThrough(times)
}

func newStopping(t *testing.T, number uint64, p *program) *stopping {
	t.Helper()
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("to repeat it: STOPS=%d go test . -run '^%s$'", number, strings.Split(t.Name(), "/")[0])
		}
	})
	x := &stopping{program: p, t: t, o: newBeyond(t).onThisComputer(), chance: rand.New(rand.NewPCG(number, 46)), cut: map[string]int{}}
	x.last = append(mailingBy(x.o.box), "RATE_BURST=10000", "RATE_PER_MINUTE=10000")
	return x
}

// rows and sql are of the data file of the form.
func (x *stopping) rows(t *testing.T, query string) []string { return readsFile(t, x.db, query) }

func (x *stopping) sql(t *testing.T, statements ...string) { changesFile(t, x.db, statements...) }

// goesThrough has it stopped so many times, and looks at everything once all is well again.
func (x *stopping) goesThrough(times theTimesOfStops) {
	x.t.Helper()
	for range times.stops {
		x.round(times)
	}
	x.o.answersAll()
	x.goesOnToTheEnd()
	x.isAllDone()
}

// makes gives it a form that does everything, and messages that are held.
func (x *stopping) makes(s *store.Store, held int) {
	x.t.Helper()
	aForm(x.t, s, "f1", "Quote request")
	if err := s.CreateWaitlist(confirmsWith("w1", "Workshop places")); err != nil {
		x.t.Fatal(err)
	}
	ids := ofSteps(x.t, s, "f1", "email "+theOwner, "slack "+x.o.at["slack"], "discord "+x.o.at["discord"], "webhook "+x.o.at["webhook"], "waitlist w1", "twenty")
	savesIn(x.t, s, ids[5], x.o.Twenty, x.o.at["twenty"])
	givesFile(x.t, s, "f1", "Price list 2027.pdf", priceList)
	for n := range held {
		v := x.somebody()
		v.id = fmt.Sprintf("held-%03d", n)
		if _, err := s.TakeHeldSubmission(written(x.t, "f1", v.id, time.Hour, map[string]string{"name": "Elif Demir", "email": v.who, "message": v.text}), 8, 6, nil, store.NoLimit()); err != nil {
			x.t.Fatal(err)
		}
	}
}

// somebody has a message of their own. Now and then it is one who wrote before, or whose address is none.
func (x *stopping) somebody() *aVisit {
	n := len(x.visits)
	v := &aVisit{text: fmt.Sprintf("zz-text-%03d", n), who: fmt.Sprintf("person%03d@example.com", n)}
	switch by := x.chance.IntN(6); {
	case by == 0:
		v.who = "nobody-" + v.who
	case by < 3 && n > 0:
		v.who = x.visits[x.chance.IntN(n)].who
	}
	x.visits = append(x.visits, v)
	return v
}

// round starts the program, has messages come in all at once, and stops it somewhere in between: by force as
// something is about to be taken or was just taken, or as it is asked to.
func (x *stopping) round(times theTimesOfStops) {
	x.t.Helper()
	x.tenMinutesLater()
	for _, who := range []string{"slack", "discord", "webhook", "twenty", "mail"} {
		status := 0
		if x.chance.IntN(8) == 0 {
			status = http.StatusServiceUnavailable
			if who == "mail" {
				status = 451
			}
		}
		x.o.answers(who, status)
	}
	at, byForce := 1+x.chance.IntN(8*(times.visitors+times.held)), x.chance.IntN(4) > 0
	taken := x.chance.IntN(2) == 0

	site := x.start(x.t)
	if x.owner == nil {
		x.owner = x.signs(site)
	}
	x.owner.site = site
	var visits []*aVisit
	for range times.visitors {
		visits = append(visits, x.somebody())
	}
	for _, v := range x.visits {
		if v.id != "" && !v.sent && len(visits) < times.visitors+times.held {
			visits = append(visits, v)
		}
	}

	var mu sync.Mutex
	n, signal, ended := 0, x.signal, x.ended
	x.o.nears(func(_ string, isTaken bool) (gone bool) {
		mu.Lock()
		defer mu.Unlock()
		if isTaken == taken {
			n++
		}
		if n != at || isTaken != taken {
			return n > at && byForce
		}
		if !byForce {
			_ = signal(syscall.SIGTERM) // it may have ended
			x.cutsOff()
			return false
		}
		_ = signal(syscall.SIGKILL)
		if _, err := ended(longest); err != nil {
			x.t.Errorf("it was killed: %v", err)
		}
		return true
	})
	var all sync.WaitGroup
	for i, v := range visits {
		all.Go(func() { x.comes(site, v, len(x.visits)*10+i) })
	}
	all.Wait()
	x.goesOn(ended)
	x.stop()
	x.o.nears(nil)
	x.cutsOff()
}

// cutsOff notes what is under way as the program is stopped, or was as it was killed.
func (x *stopping) cutsOff() {
	x.t.Helper()
	for _, id := range x.rows(x.t, "SELECT id FROM runs WHERE state = 'waits' AND claimed_until <> ''") {
		x.cut[id]++
	}
}

// comes sends one message, or gives one back from the quarantine. The program can be gone meanwhile.
func (x *stopping) comes(site string, v *aVisit, computer int) {
	if v.id != "" {
		resp, err := x.owner.client.PostForm(site+x.root+"/admin/quarantine/"+v.id+"/restore", url.Values{})
		if err == nil {
			resp.Body.Close()
			v.sent = resp.StatusCode == http.StatusSeeOther
		}
		return
	}
	typed := typedBy("Elif Demir", v.who)
	typed.Set("message", v.text)
	req, err := http.NewRequest("POST", site+"/f/f1", strings.NewReader(typed.Encode()))
	if err != nil {
		x.t.Error(err)
		return
	}
	req.Header.Set("Content-Type", urlencoded)
	req.Header.Set("X-Forwarded-For", fmt.Sprintf("2001:db8:46::%x", computer))
	client := &http.Client{Timeout: longest, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return
	}
	resp.Body.Close()
	if v.sent = resp.StatusCode == http.StatusFound; !v.sent {
		x.t.Errorf("ACT-AC50 a visitor is answered %s", resp.Status)
	}
	v.page = resp.Header.Get("Location")
}

// goesOn waits until every step was tried, or the program has ended, or two more were saved in Twenty: a program
// that was just started does so at once, and has the third wait for its turn for seconds.
func (x *stopping) goesOn(ended func(time.Duration) (int, error)) {
	x.t.Helper()
	const saved = " FROM runs WHERE kind = 'twenty' AND state <> 'waits'"
	began := time.Now()
	enough := "SELECT count(*) >= " + x.saved + saved
	if err := support.Until("all to be tried, or the program to end", func() (bool, string, error) {
		if _, err := ended(0); err == nil {
			return true, "", nil
		}
		due := x.rows(x.t, "SELECT (SELECT count(*) FROM runs WHERE state = 'waits' AND not_before <= datetime('now')) + (SELECT count(*) FROM waitlist_entries WHERE confirm_owed = 1 AND waits_until <= datetime('now')) + (SELECT count(*) FROM submissions WHERE is_held = 2 AND "+x.room+")")[0]
		over := x.runs > 0 && time.Since(began) > x.runs
		return over || due == "0" || x.rows(x.t, enough)[0] == "1", due + " are due", nil
	}); err != nil {
		x.t.Fatalf("%v\n%s", err, x.logged())
	}
}

// tenMinutesLater, or whenever something is to be tried again, for a program that is not running.
func (x *stopping) tenMinutesLater() {
	x.t.Helper()
	x.sql(x.t, "UPDATE runs SET claimed_until = '', not_before = '' WHERE state = 'waits'",
		"UPDATE waitlist_entries SET sending_until = datetime('now', '-1 second') || substr(sending_until, 20) WHERE sending_until <> ''")
	if x.before != nil {
		x.before()
	}
	x.saved = x.rows(x.t, "SELECT 2 + count(*) FROM runs WHERE kind = 'twenty' AND state <> 'waits'")[0]
}

// goesOnToTheEnd starts the program, with all well, until nothing waits any more.
func (x *stopping) goesOnToTheEnd() {
	x.t.Helper()
	for range len(x.visits) + store.RunTries {
		x.tenMinutesLater()
		x.owner.site = x.start(x.t)
		x.goesOn(x.ended)
		if x.rows(x.t, "SELECT (SELECT count(*) FROM runs WHERE state = 'waits') + (SELECT count(*) FROM submissions WHERE is_held = 2)")[0] == "0" {
			return
		}
		x.stop()
		x.cutsOff()
	}
	x.t.Fatalf("ACT-AC50 with all well there still wait %q", x.rows(x.t, "SELECT kind, tries, said FROM runs WHERE state = 'waits' UNION ALL SELECT 'a message', '', id FROM submissions WHERE is_held = 2"))
}

// isAllDone looks at everything that anybody has, while the program runs.
func (x *stopping) isAllDone() {
	x.t.Helper()
	confirmed, mailed := map[string]int{}, map[string]int{} // by address, whom an email reached
	perhaps := map[string]int{}                             // and was handed over, and never confirmed
	told := map[string]int{}                                // by text, the owner
	sorts := func(all []postbox.Mail, confirms, freebies map[string]int) {
		for _, m := range all {
			switch e := m.Open(x.t); {
			case m.To[0] == theOwner:
				for _, v := range x.visits {
					if strings.Contains(e.Text, v.text) {
						told[v.text]++
					}
				}
			case strings.Contains(e.Text, "/thanks/"):
				freebies[m.To[0]]++
			default:
				confirms[m.To[0]]++
			}
		}
	}
	sorts(x.o.box.Got(), confirmed, mailed)
	sorts(x.o.box.Held(), perhaps, perhaps)
	notes := map[string]int{}
	for _, note := range x.o.Live(twentytest.Notes) {
		notes[x.o.NoteText(note)]++
	}

	more, moreConfirmed, gave := map[string]int{}, map[string]int{}, map[string]bool{}
	for _, v := range x.visits {
		got := x.rows(x.t, "SELECT id, is_held FROM submissions WHERE json_extract(data, '$.message') = '"+v.text+"'")
		switch {
		case v.sent && (len(got) != 1 || strings.HasSuffix(got[0], " 1")):
			x.t.Errorf("ACT-AC50 the message %s was let in, and there is %q", v.text, got)
			continue
		case len(got) > 1:
			x.t.Errorf("ACT-AC50 the message %s is there %d times", v.text, len(got))
		}
		in := len(got) == 1 && strings.HasSuffix(got[0], " 0")
		runs := map[string]string{}
		if in {
			for _, row := range x.rows(x.t, "SELECT kind, id, state, why || said FROM runs WHERE submission_id = '"+strings.Fields(got[0])[0]+"'") {
				kind, rest, _ := strings.Cut(row, " ")
				runs[kind] = rest
			}
			if len(runs) != len(theWholeWay) {
				x.t.Errorf("ACT-AC50 the message %s has the steps %q, want one of each of the %d", v.text, runs, len(theWholeWay))
			}
		}
		came := map[string]int{"email": told[v.text], "twenty": notes[v.text]}
		for _, way := range []string{"slack", "discord", "webhook"} {
			for _, body := range x.o.came[way] {
				if strings.Contains(x.o.read(way, body), v.text) {
					came[way]++
				}
			}
		}
		for _, way := range theWholeWay {
			id, rest, _ := strings.Cut(runs[way], " ")
			state, why, _ := strings.Cut(rest, " ")
			done := state == "done"
			if in && !done && (state != "failed" && state != "left_out" || strings.TrimSpace(why) == "") {
				x.t.Errorf("ACT-AC50 of the message %s the step %s is %q, and nothing says why", v.text, way, rest)
			}
			switch way {
			case "freebie":
				more[v.who] += x.cut[id]
				gave[v.who] = gave[v.who] || done
				continue
			case "waitlist":
				moreConfirmed[v.who] += x.cut[id]
				if on := x.rows(x.t, "SELECT count(*) FROM waitlist_entries WHERE email = '"+v.who+"'")[0]; done && on != "1" || !in && on != "0" && !x.wrote(v) {
					x.t.Errorf("ACT-AC50 %s is on the waitlist %s times (the step is %q)", v.who, on, rest)
				}
				continue
			}
			most := 0
			if in {
				most = 1
				if way != "twenty" {
					most += x.cut[id]
				}
			}
			if n := came[way]; n > most || done && n == 0 {
				x.t.Errorf("ACT-AC50 the message %s went out %d times by %q, want once, or %d times at most as it was cut off (the step is %q)", v.text, n, way, most, rest)
			}
		}
	}
	for _, v := range x.visits {
		if n := mailed[v.who]; n > 1+more[v.who] || gave[v.who] && n+perhaps[v.who] == 0 {
			x.t.Errorf("ACT-AC50 %s has %d emails with the freebie, want one, or %d at most as one was cut off (sent as the steps say: %v)", v.who, n, 1+more[v.who], gave[v.who])
		}
		if n := confirmed[v.who]; n > 1+moreConfirmed[v.who] {
			x.t.Errorf("ACT-AC50 %s has %d confirmations of the waitlist, want one, or %d at most as one was cut off", v.who, n, 1+moreConfirmed[v.who])
		}
		if v.page == "" {
			continue
		}
		page := (&session{x.owner.site, http.DefaultClient}).page(x.t, v.page)
		_, words := readHTML(page)
		if says := strings.Contains(words, alsoSent); says && mailed[v.who]+perhaps[v.who] == 0 {
			x.t.Errorf("ACT-AC50 the page of %s speaks of an email, and none went", v.who)
		}
	}
	people := map[string]int{}
	for _, one := range x.o.Live(twentytest.People) {
		people[one.Text("emails.primaryEmail")]++
	}
	for who, n := range people {
		if n != 1 {
			x.t.Errorf("E6 in Twenty %s is there %d times", who, n)
		}
	}
}

// wrote says whether the person of a visit has another message that was let in.
func (x *stopping) wrote(v *aVisit) bool {
	for _, other := range x.visits {
		if other != v && other.who == v.who {
			return true
		}
	}
	return false
}
