package main

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The program itself is stopped again and again while messages come in, and everything that a form does goes
// on afterwards (T46; design §5). When it stops, and what goes wrong beside it, is by chance. The chance has a
// number, which a failure names: STOPS=<number> repeats it.
//
// What the design allows: whatever was taken by somebody and not yet written down as the program ended is done
// once more ten minutes later (E5). So each step may have been done once more for each time that it was cut off,
// and no more often. Twenty has nothing twice (E6), and a waitlist nobody. In the end all is well, so nothing is
// lost either: only what a mail server refuses for good, or was tried five times, may have failed.
//
// Meanwhile an agent and a person put tags on the messages and take them off (T56; TAG-AC18): the step for a tag
// is held to the same, by the messages that were given it, and one that waits for a person is never done.

// theTimesOfStops is how much of it one test does.
type theTimesOfStops struct{ stops, visitors, held int }

func TestAnInstallIsStoppedAtRandom(t *testing.T) { // ACT-AC50, ACT-AC14, E5, E6, TAG-AC18, TAG-R3
	t.Parallel()
	eachNumber(t, 1, 4, func(t *testing.T, number uint64) {
		stopsAtRandom(t, number, theTimesOfStops{stops: 3, visitors: 3, held: 1})
	})
}

func TestSlow_AnInstallIsStoppedAtRandom(t *testing.T) { // ACT-AC50, ACT-AC14, E5, E6, TAG-AC18, TAG-R3
	t.Parallel()
	eachNumber(t, 5, 12, func(t *testing.T, number uint64) {
		stopsAtRandom(t, number, theTimesOfStops{stops: 8, visitors: 6, held: 2})
	})
}

// eachNumber does it with so many numbers, or with STOPS alone.
func eachNumber(t *testing.T, first, many uint64, stops func(t *testing.T, number uint64)) {
	t.Helper()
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

	// tag says who gives it the tag, "" for nobody: "agent", "person", "both" at once, or an agent whose tag a
	// person takes off again, "off", which the agent then gives once more, at once, "again", or once its step is
	// done, "later".
	tag    string
	asked  bool // somebody has sent that
	tagged bool // and was told that it has the tag
	off    bool // or that it is off again, and of "again" and "later" that it is on after that
}

// whoTags are the ways in which a message may get its tag. Some get none.
var whoTags = []string{"", "", "agent", "person", "both", "off", "again", "later"}

const forLeads = "Sales lead"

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
	agent  string // a token that reads and tags
	visits []*aVisit
	sorted atomic.Int64   // how often an agent has asked, each time from a computer of its own
	cut    map[string]int // how often a run was cut off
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
	ada, err := s.GetUserByUsername("ada")
	if err == nil {
		x.agent, _, err = s.CreateAPIToken(ada.ID, "Sorter", []string{"read", "tag"}, nil, 0)
	}
	if err := errors.Join(err, s.Close()); err != nil {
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
	x.last = append(mailingBy(x.o.box), "RATE_BURST=10000", "RATE_PER_MINUTE=10000", "MCP_ENABLED=true", "MCP_ALLOW_INSECURE=true")
	for _, who := range []string{"leads", "nobody"} { // whom the step for a tag tells, and the one that waits for a person
		srv := httptest.NewServer(x.o.takes(who))
		t.Cleanup(srv.Close)
		x.o.at[who] = srv.URL
	}
	return x
}

// rows and sql are of the data file of the form.
func (x *stopping) rows(t *testing.T, query string) []string { return readsFile(t, x.db, query) }

func (x *stopping) sql(t *testing.T, statements ...string) { changesFile(t, x.db, statements...) }

// goesThrough has it stopped so many times, and looks at everything once all is well again.
func (x *stopping) goesThrough(times theTimesOfStops) {
	x.t.Helper()
	x.sql(x.t, "CREATE TABLE zz_claims (id)",
		"CREATE TRIGGER zz_claimed AFTER UPDATE OF claimed_until ON runs WHEN new.claimed_until <> '' BEGIN INSERT INTO zz_claims VALUES (new.id); END")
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
	for _, one := range []store.Step{
		{Kind: store.StepWebhook, On: true, Target: x.o.at["leads"], OnlyTag: forLeads},
		{Kind: store.StepWebhook, Target: x.o.at["nobody"], Waits: true, AddedBy: formBuilder},
		{Kind: store.StepWebhook, Target: x.o.at["nobody"], OnlyTag: forLeads, Waits: true, AddedBy: formBuilder},
	} {
		one.FormID, one.AddedAt = "f1", time.Now().Add(-2*time.Hour) // before any message came
		if _, err := s.AddStep(one); err != nil {
			x.t.Fatal(err)
		}
	}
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
	v.tag = pickOf(x.chance, whoTags...)
	x.visits = append(x.visits, v)
	return v
}

// round starts the program, has messages come in all at once, and stops it somewhere in between, as
// something is about to be taken or was just taken: by force, or as it is asked to. Then either all goes on
// as before, or nobody answers any more, so that the time of the stop is up.
func (x *stopping) round(times theTimesOfStops) {
	x.t.Helper()
	x.tenMinutesLater()
	for _, who := range []string{"slack", "discord", "webhook", "twenty", "mail", "leads"} {
		status := 0
		if x.chance.IntN(8) == 0 {
			status = http.StatusServiceUnavailable
			if who == "mail" {
				status = 451
			}
		}
		x.o.answers(who, status)
	}
	at, how := 1+x.chance.IntN(8*(times.visitors+times.held)), x.chance.IntN(5)
	byForce, silent := how > 1, how > 0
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
	n, over, signal, ended := 0, false, x.signal, x.ended
	underWay := x.claimed // is asked once it has ended: what was under way since it was asked to stop
	hasEnded := func() {
		if _, err := ended(longest); err != nil {
			x.t.Errorf("it was to end: %v", err)
		}
	}
	isOver := func(isTaken bool) bool {
		mu.Lock()
		defer mu.Unlock()
		if isTaken == taken {
			n++
		}
		now := !over && isTaken == taken && n == at
		over = over || now
		switch {
		case now && byForce:
			_ = signal(syscall.SIGKILL)
			hasEnded()
		case now:
			underWay = x.claimedFromNow()
			_ = signal(syscall.SIGTERM) // it may have ended
		}
		return over
	}
	x.o.nears(func(_ string, isTaken bool) (gone bool) {
		switch {
		case !isOver(isTaken):
			return false
		case !byForce && silent && isTaken == taken:
			hasEnded() // and gets no answer before
			return true
		}
		return byForce
	})
	var left []*aVisit // what the stop before had left, chosen before any of them is under way
	for _, v := range x.visits {
		if v.asked && !slices.Contains(visits, v) {
			left = append(left, v)
		}
	}
	var all sync.WaitGroup
	for i, v := range visits {
		all.Go(func() {
			x.comes(site, v, len(x.visits)*10+i)
			x.tags(site, v)
		})
	}
	for _, v := range left {
		all.Go(func() { x.tags(site, v) })
	}
	all.Wait()
	x.goesOn(ended)
	mu.Lock()
	asked := over && !byForce
	mu.Unlock()
	if asked {
		hasEnded()
	}
	x.stop()
	x.o.nears(nil)
	x.cutsOff(underWay())
}

// claimed is what is under way, or was as the program was killed.
func (x *stopping) claimed() []string {
	x.t.Helper()
	return x.rows(x.t, "SELECT id FROM runs WHERE state = 'waits' AND claimed_until <> ''")
}

// claimedFromNow has the file note what is under way now, and whatever begins later: a program that is asked to
// stop gives up what it can't finish, and nobody could say how soon after that somebody here looks.
func (x *stopping) claimedFromNow() (all func() []string) {
	x.t.Helper()
	from := x.rows(x.t, "SELECT count(*) FROM zz_claims")[0]
	now := x.claimed()
	return func() []string {
		return slices.Concat(now, x.rows(x.t, "SELECT id FROM zz_claims WHERE rowid > "+from), x.claimed())
	}
}

// cutsOff notes what the end of the program cut off: it still waits, and was under way by then.
func (x *stopping) cutsOff(underWay []string) {
	x.t.Helper()
	for _, id := range x.rows(x.t, "SELECT id FROM runs WHERE state = 'waits'") {
		if slices.Contains(underWay, id) {
			x.cut[id]++
		}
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

// isSorted says whether its tag is as v.tag wants it.
func (v *aVisit) isSorted() bool {
	return v.tag == "" || v.off || v.tagged && !slices.Contains([]string{"off", "again", "later"}, v.tag)
}

// tags has a message get its tag as v.tag says, and says what was answered. Whoever was not answered, since the
// program was gone or the message is not in the inbox, asks again the next time.
func (x *stopping) tags(site string, v *aVisit) {
	if v.isSorted() {
		return
	}
	calls := func(tool string, args map[string]any) map[string]any {
		_, said, err := support.Ask(func(r *http.Request) (*http.Response, error) {
			r.Header.Set("X-Forwarded-For", fmt.Sprintf("2001:db8:56::%x", x.sorted.Add(1)))
			return (&http.Client{Timeout: longest, Transport: &http.Transport{DisableKeepAlives: true}}).Do(r)
		}, site, x.agent, tool, args)
		if err != nil {
			return nil
		}
		return said
	}
	var id string
	for _, one := range list(calls("list_submissions", map[string]any{"form_id": "f1", "status": "all", "limit": 100}), "submissions") {
		if fields, _ := one["fields"].(map[string]any); fields["message"] == v.text {
			id = fmt.Sprint(one["id"])
		}
	}
	if id == "" {
		return
	}
	presses := func(what, name string) bool {
		resp, err := x.owner.client.PostForm(site+x.root+"/admin/submissions/"+id+"/tag", url.Values{what: {name}})
		if err != nil {
			return false
		}
		resp.Body.Close()
		return resp.StatusCode == http.StatusSeeOther
	}
	asks := func(name string) bool {
		of := list(calls("tag_submissions", map[string]any{"submission_ids": []string{id}, "tag": name}), "results")
		return len(of) == 1 && of[0]["ok"] == true
	}
	v.asked = true
	switch v.tag {
	case "agent":
		v.tagged = asks(forLeads)
	case "person":
		v.tagged = presses("add", " sales  LEAD ")
	case "both":
		var both sync.WaitGroup
		var one, other bool
		both.Go(func() { one = asks(forLeads) })
		both.Go(func() { other = presses("add", "SALES LEAD") })
		both.Wait()
		v.tagged = one || other
	case "off":
		v.tagged = v.tagged || asks(forLeads)
		v.off = v.tagged && presses("remove", forLeads)
	case "again", "later":
		v.tagged = v.tagged || asks(forLeads)
		if v.tag == "later" && len(x.rows(x.t, "SELECT id FROM runs WHERE for_tag = 1 AND state = 'waits' AND submission_id = '"+id+"'")) > 0 {
			return // the rest comes the next time
		}
		v.off = v.tagged && presses("remove", forLeads) && asks(" SALES lead")
	}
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
	x.sql(x.t, "UPDATE runs SET not_before = '' WHERE state = 'waits'",
		"UPDATE runs SET claimed_until = datetime('now', '-1 second') WHERE state = 'waits' AND claimed_until <> ''",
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
		for _, v := range x.visits {
			x.tags(x.owner.site, v)
		}
		x.goesOn(x.ended)
		sorted := !slices.ContainsFunc(x.visits, func(v *aVisit) bool { return v.asked && !v.isSorted() })
		if sorted && x.rows(x.t, "SELECT (SELECT count(*) FROM runs WHERE state = 'waits') + (SELECT count(*) FROM submissions WHERE is_held = 2)")[0] == "0" {
			return
		}
		x.stop()
		x.cutsOff(x.claimed())
	}
	x.t.Fatalf("ACT-AC50 with all well there still wait %q", x.rows(x.t, "SELECT kind, tries, said FROM runs WHERE state = 'waits' UNION ALL SELECT 'a message', '', id FROM submissions WHERE is_held = 2"))
}

// isAllDone looks at everything that anybody has, while the program runs.
func (x *stopping) isAllDone() {
	x.t.Helper()
	// By address, and to the owner by text. One that was handed over and never confirmed counts as sent.
	confirmed, mailed, told := map[string]int{}, map[string]int{}, map[string]int{}
	for _, m := range slices.Concat(x.o.box.Got(), x.o.box.Held()) {
		switch e := m.Open(x.t); {
		case m.To[0] == theOwner:
			for _, v := range x.visits {
				if strings.Contains(e.Text, v.text) {
					told[v.text]++
				}
			}
		case strings.Contains(e.Text, "/thanks/"):
			mailed[m.To[0]]++
		default:
			confirmed[m.To[0]]++
		}
	}
	notes := map[string]int{}
	for _, note := range x.o.Live(twentytest.Notes) {
		notes[x.o.NoteText(note)]++
	}

	more, moreConfirmed := map[string]int{}, map[string]int{}
	gaveUp, wrote := map[string]bool{}, map[string]bool{} // by address: something was tried five times, a message is in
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
		wrote[v.who] = wrote[v.who] || in
		runs := map[string]string{}
		if in {
			for _, row := range x.rows(x.t, "SELECT kind, id, tries, state, why || said FROM runs WHERE for_tag = 0 AND submission_id = '"+strings.Fields(got[0])[0]+"'") {
				kind, rest, _ := strings.Cut(row, " ")
				runs[kind] = rest
			}
			if len(runs) != len(theWholeWay) {
				x.t.Errorf("ACT-AC50 the message %s has the steps %q, want one of each of the %d", v.text, runs, len(theWholeWay))
			}
		}
		x.isTagged(v, in, got)
		came := map[string]int{"email": told[v.text], "twenty": notes[v.text]}
		for _, way := range []string{"slack", "discord", "webhook"} {
			for _, body := range x.o.got(way) {
				if strings.Contains(x.o.read(way, body), v.text) {
					came[way]++
				}
			}
		}
		for _, way := range theWholeWay {
			id, rest, _ := strings.Cut(runs[way], " ")
			tries, stands, _ := strings.Cut(rest, " ")
			state, why, _ := strings.Cut(stands, " ")
			done, toThem := state == "done", way == "freebie" || way == "waitlist"
			spent := state == "failed" && tries >= fmt.Sprint(store.RunTries)
			gaveUp[v.who] = gaveUp[v.who] || toThem && spent
			may := spent || toThem && state == "failed" && isNobody(v.who) || way == "freebie" && state == "left_out" // it has the address: whether one went is asked below
			if in && !done && (!may || strings.TrimSpace(why) == "") {
				x.t.Errorf("ACT-AC50 of the message %s the step %s is %q after %s tries, want it done, as all is well", v.text, way, stands, tries)
			}
			switch way {
			case "freebie":
				more[v.who] += x.cut[id]
				continue
			case "waitlist":
				moreConfirmed[v.who] += x.cut[id]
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
				x.t.Errorf("ACT-AC50 the message %s went out %d times by %q, want once, or %d times at most as it was cut off (the step is %q)", v.text, n, way, most, stands)
			}
		}
	}
	for _, v := range x.visits {
		least := 0
		if wrote[v.who] && !isNobody(v.who) && !gaveUp[v.who] {
			least = 1
		}
		if n := mailed[v.who]; n < least || n > 1+more[v.who] {
			x.t.Errorf("ACT-AC50 %s has %d emails with the freebie, want one, or %d at most as one was cut off", v.who, n, 1+more[v.who])
		}
		if n := confirmed[v.who]; n < least || n > 1+moreConfirmed[v.who] {
			x.t.Errorf("ACT-AC50 %s has %d confirmations of the waitlist, want one, or %d at most as one was cut off", v.who, n, 1+moreConfirmed[v.who])
		}
		want := map[bool]string{false: "0", true: "1"}[wrote[v.who]]
		if on := x.rows(x.t, "SELECT count(*) FROM waitlist_entries WHERE email = '"+v.who+"'")[0]; on != want {
			x.t.Errorf("ACT-AC50 %s is on the waitlist %s times, want %s", v.who, on, want)
		}
		if v.page == "" {
			continue
		}
		page := (&session{x.owner.site, http.DefaultClient}).page(x.t, v.page)
		_, words := readHTML(page)
		if says := strings.Contains(words, alsoSent); says && mailed[v.who] == 0 {
			x.t.Errorf("ACT-AC50 the page of %s speaks of an email, and none went", v.who)
		}
	}
	if told := x.o.got("nobody"); len(told) > 0 {
		x.t.Errorf("TAG-R6 a step that waits for a person ran %d times", len(told))
	}
	for _, way := range []string{"agent", "person", "both", "off", "again", "later"} {
		if !slices.ContainsFunc(x.visits, func(v *aVisit) bool { return v.tag == way && v.tagged }) {
			x.t.Logf("no message was tagged by %q with this number", way)
		}
	}
	if !slices.ContainsFunc(x.visits, func(v *aVisit) bool { return v.tagged }) {
		x.t.Error("nobody tagged anything, so this tests little")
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

// isTagged looks at the tag of one message, and at what came of the step for it: once for whoever got the tag,
// however often and by whomever it was given, and with a reason where it was left out.
func (x *stopping) isTagged(v *aVisit, in bool, got []string) {
	x.t.Helper()
	came := 0
	for _, body := range x.o.got("leads") {
		if strings.Contains(x.o.read("leads", body), v.text) {
			came++
		}
	}
	if !in || v.tag == "" {
		if came > 0 {
			x.t.Errorf("TAG-R3 the message %s went out %d times by the step for a tag, and never had one", v.text, came)
		}
		return
	}
	id := strings.Fields(got[0])[0]
	tags := x.rows(x.t, "SELECT key FROM tags WHERE submission_id = '"+id+"'")
	runs := x.rows(x.t, "SELECT id, tries, state, why || said FROM runs WHERE for_tag = 1 AND submission_id = '"+id+"'")
	if want := map[bool][]string{false: {"sales lead"}}[v.tag == "off"]; !v.tagged || v.off == slices.Contains([]string{"agent", "person", "both"}, v.tag) || !slices.Equal(tags, want) {
		x.t.Errorf("TAG-AC5 the message %s, tagged by %q (told that it is: %v, that it is off: %v), has the tags %q, want %q", v.text, v.tag, v.tagged, v.off, tags, want)
	}
	if len(runs) != 1 {
		x.t.Errorf("TAG-R3 the message %s got a tag, and its step has the runs %q, want one", v.text, runs)
		return
	}
	run, rest, _ := strings.Cut(runs[0], " ")
	if x.cut[run] > 0 {
		x.t.Logf("the step for the tag of %s was cut off", v.text)
	}
	tries, stands, _ := strings.Cut(rest, " ")
	state, why, _ := strings.Cut(stands, " ")
	least, most := 1, 1+x.cut[run]
	switch {
	case state == "failed" && tries >= fmt.Sprint(store.RunTries):
		least = 0
	case state == "left_out" && v.tag == "off":
		least, most = 0, x.cut[run]
	case state != "done":
		x.t.Errorf("TAG-R3 the step for the tag of %s is %q after %s tries, want it done, as all is well", v.text, stands, tries)
	}
	if state != "done" && strings.TrimSpace(why) == "" {
		x.t.Errorf("TAG-AC18 the step for the tag of %s is %q, and nothing says why", v.text, state)
	}
	if came < least || came > most {
		x.t.Errorf("TAG-R3 the message %s went out %d times by the step for its tag, want %d to %d (the step is %q)", v.text, came, least, most, stands)
	}
}

// isNobody says whether the mail server knows nobody of this address (newBeyond).
func isNobody(address string) bool { return strings.HasPrefix(address, "nobody") }
