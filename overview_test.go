package main

import (
	"database/sql"
	"fmt"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// notAll is the warning over a page that could not read everything (design E9).
const notAll = "Some data could not be loaded, so counts here may be wrong or missing."

// dash is what a number that can't be read shows (GRD-D22).
const dash = "—"

// amounts is a place with four different numbers in every period, so that one
// taken from a wrong place gives another figure. Every group is a day or more
// from where a period begins, so midnight during a test changes nothing.
//
//	days ago   Busy             Quiet
//	3          6 and 2 held
//	10         3                1
//	20         -                2 and 6 held
//	45         10
//	75         11 and 9 held
//	120        30 and 4 held
//	200        -                1
//
// Never has nothing. 14 are unread, 13 of them of Busy; 5 people are on a waitlist.
type amounts struct {
	busy, quiet, never string // the ids of the three forms
	from               time.Time
}

const aDay = 24 * time.Hour

// passed is how many midnights went by since the messages were written: the
// chart ends today.
func (m amounts) passed() int {
	return int(time.Now().UTC().Truncate(aDay).Sub(m.from.Truncate(aDay)) / aDay)
}

var groups = []struct{ daysAgo, busy, busyHeld, quiet, quietHeld int }{
	{3, 6, 2, 0, 0}, {10, 3, 0, 1, 0}, {20, 0, 0, 2, 6}, {45, 10, 0, 0, 0}, {75, 11, 9, 0, 0}, {120, 30, 4, 0, 0}, {200, 0, 0, 1, 0},
}

func fillAmounts(t *testing.T, s *store.Store) amounts {
	t.Helper()
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	made := amounts{busy: "form-busy", quiet: "form-quiet", never: "form-never", from: time.Now().UTC()}
	ok(s.CreateForm(store.Form{ID: made.busy, Name: "Busy", EmailTo: "hello@example.com"}))
	ok(s.CreateForm(store.Form{ID: made.quiet, Name: "Quiet", EmailTo: "sales@example.com"}))
	ok(s.CreateForm(store.Form{ID: made.never, Name: "Never"}))

	unread := map[string]int{made.busy: 13, made.quiet: 1}
	n := 0
	write := func(form string, at time.Time, accepted, held int) {
		for range accepted {
			n++
			id := fmt.Sprintf("message-%d", n)
			_, err := s.TakeSubmission(store.Submission{ID: id, FormID: form, CreatedAt: at,
				RawData: `{"name":"Jane Doe","email":"jane@example.com","message":"A question"}`}, store.NoLimit())
			ok(err)
			if unread[form] > 0 {
				unread[form]--
			} else {
				ok(s.MarkRead(id))
			}
		}
		for range held {
			n++
			_, err := s.TakeHeldSubmission(store.Submission{ID: fmt.Sprintf("message-%d", n), FormID: form, CreatedAt: at,
				RawData: `{"name":"A seller","message":"[url=http://example.com]"}`}, 6, 6,
				[]store.SpamSignal{{Check: screen.CheckMarkup, Field: "message", Match: "[url=", Weight: 6}}, store.NoLimit())
			ok(err)
		}
	}
	for _, g := range groups {
		at := made.from.AddDate(0, 0, -g.daysAgo)
		write(made.busy, at, g.busy, g.busyHeld)
		write(made.quiet, at, g.quiet, g.quietHeld)
	}
	ok(s.CreateWaitlist(store.Waitlist{ID: "list", Name: "Launch"}))
	for i := range 5 {
		_, err := s.TakeEntry(store.WaitlistEntry{ID: fmt.Sprintf("signup-%d", i), WaitlistID: "list",
			Email: fmt.Sprintf("signup-%d@example.com", i), CreatedAt: time.Now()}, store.NoLimit())
		ok(err)
	}
	return made
}

// numbers are the figures a page shows, each by what it says beside it.
type numbers map[string]string

// overviewOf is what Overview shows of the amounts for a period of so many days.
func overviewOf(days int) numbers {
	n := numbers{
		"unread": "14", "awaiting review": "21", "waitlist": "5", "forms": "3", "held in quarantine": "21",
		"Busy": "60 15 13 78%", "Quiet": "4 6 1 75%", "Never": "0 0 0 0%",
	}
	for name, by := range map[string]map[int]string{
		"submissions":     {7: "6", 30: "12", 90: "33"},
		"previous":        {7: "4", 30: "10", 90: "30"},
		"change":          {7: "+50%", 30: "+20%", 90: "+10%"},
		"held":            {7: "2", 30: "8", 90: "17"},
		"share held":      {7: "25%", 30: "40%", 90: "34%"},
		"Link markup hit": {7: "2", 30: "8", 90: "17"},
	} {
		n[name] = by[days]
	}
	return n
}

// readOverview reads the figures of the page, from the words a person reads.
func readOverview(t *testing.T, a answer, days int) numbers {
	t.Helper()
	got := numbers{}
	_, words, found := strings.Cut(a.words, "Good ") // morning, afternoon or evening
	parts := regexp.MustCompile(`^(.*?) Submissions (.*?) Unread (.*?) Spam held (.*?) Waitlist (.*?) Submissions over time (.*)$`).FindStringSubmatch(words)
	if !found || parts == nil {
		t.Fatalf("%s: the greeting and the four numbers are not on the page: %.900q", a.path, words)
	}
	head, submissions, unread, held, waitlist, rest := parts[1], parts[2], parts[3], parts[4], parts[5], parts[6]
	first := func(s string) string { return strings.Fields(s + " nothing")[0] }
	read := func(name, in, pattern string) {
		if m := regexp.MustCompile(pattern).FindStringSubmatch(in); m != nil {
			got[name] = m[1]
		}
	}
	got["submissions"], got["unread"], got["held"], got["waitlist"] = first(submissions), first(unread), first(held), first(waitlist)
	read("previous", submissions, fmt.Sprintf(`vs\. (\S+) previous %dd`, days))
	read("change", strings.TrimPrefix(submissions, first(submissions)), `^ (\S+%|—)`)
	read("share held", strings.TrimPrefix(held, first(held)), `^ (\S+%|—)`)
	read("awaiting review", held, `(\S+) awaiting review`)
	read("forms", head, `(\S+) forms? on this instance`)
	read("held in quarantine", head, `(\S+) submissions? held in quarantine`)
	read("Link markup hit", rest, `Link markup (\S+) · w6`)
	_, table, _ := strings.Cut(rest, " By form ")
	table, _, _ = strings.Cut(table, " Recent ")
	for _, form := range []string{"Busy", "Quiet", "Never"} {
		read(form, table, form+` (\S+ \S+ \S+ \S+%|\S+ \S+ \S+ —)`)
	}
	return got
}

// day is one day of the chart, each part as a share of the highest day.
type day struct{ accepted, held int }

// chart reads the drawing of Overview: how much of each kind on each day, from
// the first day on, in percent of the highest. There is none when drawn is false.
func chart(t *testing.T, a answer) (days []day, drawn bool) {
	t.Helper()
	type bar struct {
		x, y, height float64
		kind         string
	}
	var bars []bar
	for _, el := range a.elements {
		if el.name != "rect" {
			continue
		}
		num := func(name string) float64 {
			f, err := strconv.ParseFloat(el.attr(name), 64)
			if err != nil {
				t.Fatalf("%s: a bar of the chart has %s=%q", a.path, name, el.attr(name))
			}
			return f
		}
		bars = append(bars, bar{num("x"), num("y"), num("height"), el.attr("class") + el.attr("fill")})
	}
	if len(bars) == 0 {
		return nil, false
	}
	slices.SortStableFunc(bars, func(a, b bar) int { return int(a.x*1000) - int(b.x*1000) })
	highest, lowest, bottomKind := 0.0, 0.0, ""
	for i := 0; i < len(bars); {
		sum := 0.0
		for x := bars[i].x; i < len(bars) && bars[i].x == x; i++ {
			sum += bars[i].height
			if end := bars[i].y + bars[i].height; bars[i].height > 0 && end > lowest+.01 {
				lowest = end
			}
		}
		highest = max(highest, sum)
	}
	// Held is the kind at the foot of a day that has both.
	for _, b := range bars {
		for _, on := range bars {
			if on.x == b.x && on.kind != b.kind && on.height > 0 && b.height > 0 && b.y > on.y {
				bottomKind = b.kind
			}
		}
	}
	for i := 0; i < len(bars); {
		var d day
		for x := bars[i].x; i < len(bars) && bars[i].x == x; i++ {
			share := 0
			if highest > 0 {
				share = int(bars[i].height/highest*100 + .5)
			}
			if bars[i].kind == bottomKind {
				d.held += share
			} else {
				d.accepted += share
			}
		}
		days = append(days, d)
	}
	return days, true
}

// chartOf is what the chart shows of the amounts for so many days.
func chartOf(made amounts, days int) []day {
	passed := made.passed()
	most := 0
	for _, g := range groups {
		if g.daysAgo+passed < days {
			most = max(most, g.busy+g.busyHeld+g.quiet+g.quietHeld)
		}
	}
	out := make([]day, days)
	for _, g := range groups {
		if g.daysAgo+passed < days {
			share := func(n int) int { return int(float64(n)/float64(most)*100 + .5) }
			out[days-1-g.daysAgo-passed] = day{share(g.busy + g.quiet), share(g.busyHeld + g.quietHeld)}
		}
	}
	return out
}

// drawings are the drawings of a page: not its icons, which use another's lines.
func drawings(a answer) int {
	n := 0
	for _, el := range a.elements {
		if el.name == "svg" && el.attr("viewbox") != "" {
			n++
		}
	}
	return n
}

func (e element) has(name string) bool {
	return slices.ContainsFunc(e.attrs, func(a attribute) bool { return a.name == name })
}

// picked is the period that is marked as picked, however it is offered.
func picked(a answer) []string {
	var out []string
	for _, el := range a.elements {
		value := el.attr("value")
		if el.attr("name") != "range" {
			u, err := url.Parse(el.attr("href"))
			if err != nil || !u.Query().Has("range") {
				continue
			}
			value = u.Query().Get("range")
		}
		current := el.attr("aria-current")
		if el.has("checked") || current != "" && current != "false" || el.attr("aria-pressed") == "true" {
			out = append(out, value)
		}
	}
	return out
}

func TestEachNumberOfOverviewIsItsOwn(t *testing.T) { // GRD-R16, GRD-AC18
	t.Parallel()
	r, s := testRouter(t)
	made := fillAmounts(t, s)
	v := admin(t, r)
	for _, tt := range []struct {
		ask  string
		days int
	}{
		{"?range=7", 7}, {"?range=30", 30}, {"?range=90", 90}, {"", 30},
		// None of these is a period that is offered.
		{"?range=abc", 30}, {"?range=9999", 30}, {"?range=", 30}, {"?range=-7", 30}, {"?range=07", 30}, {"?range=7.0", 30}, {"?range=%3Cb%3E", 30},
	} {
		a := must(t, v.get("/admin"+tt.ask), 200)
		got := readOverview(t, a, tt.days)
		for name, want := range overviewOf(tt.days) {
			if got[name] != want {
				t.Errorf("GRD-R16 %s: %s shows %q, want %q", a.path, name, got[name], want)
			}
		}
		if p := picked(a); !slices.Equal(p, []string{strconv.Itoa(tt.days)}) {
			t.Errorf("GRD-R16 %s: picked is %q, want %d alone", a.path, p, tt.days)
		}
		if !strings.Contains(a.words, fmt.Sprintf("last %d days", tt.days)) {
			t.Errorf("GRD-R16 %s: the spam reasons are not said to be of the last %d days", a.path, tt.days)
		}
		if days, _ := chart(t, a); !slices.Equal(days, chartOf(made, tt.days)) {
			t.Errorf("GRD-R16 %s: the chart shows, in percent of the highest day,\n%v\nwant\n%v", a.path, days, chartOf(made, tt.days))
		}
		if strings.Contains(a.words, notAll) {
			t.Errorf("GRD-D22 %s: the warning is there, and everything could be read", a.path)
		}
	}
}

func TestOverviewDrawsOneChart(t *testing.T) { // GRD-AC40
	t.Parallel()
	r, s := testRouter(t)
	fillAmounts(t, s)
	a := must(t, admin(t, r).get("/admin"), 200)
	if n := drawings(a); n != 1 {
		t.Errorf("GRD-AC40 %d drawings on Overview, want the one chart: a number with no history of its own has none", n)
	}
	if days, _ := chart(t, a); len(days) != 30 {
		t.Errorf("GRD-AC40 the chart has %d days, want 30", len(days))
	}
}

func TestAKnownNothingIsZeroAndNoDash(t *testing.T) { // GRD-D22, home.overview.2 and 4
	t.Parallel()
	r, s := testRouter(t)
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Never"}); err != nil {
		t.Fatal(err)
	}
	a := must(t, admin(t, r).get("/admin"), 200)
	got := readOverview(t, a, 30)
	want := numbers{"submissions": "0", "previous": "0", "unread": "0", "held": "0", "awaiting review": "0", "waitlist": "0", "forms": "1", "Never": "0 0 0 0%"}
	for name, want := range want {
		if got[name] != want {
			t.Errorf("GRD-D22 %s shows %q, want %q: a dash means that it can't be read", name, got[name], want)
		}
	}
	for _, says := range []string{"Nothing has arrived yet.", "Nothing has been held in this period."} {
		if !strings.Contains(a.words, says) {
			t.Errorf("GRD-AC18 with nothing sent yet the page does not say %q", says)
		}
	}
}

// firstSteps are the three steps of the first day, in their order.
var firstSteps = regexp.MustCompile(`(?i)\bcreate (?:a|your first) form\b.*\bon your (?:site|website)\b.*\bsend (?:a|yourself a) test\b`)

func TestTheFirstDayShowsTheThreeStepsAndNothingElse(t *testing.T) { // GRD-AC18, home.overview.3 (lead, 2026-12-21)
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	a := must(t, v.get("/admin"), 200)
	_, main, _ := strings.Cut(a.body, "<main")
	main, _, _ = strings.Cut(main, "</main>")
	elements, words := readHTML("<main" + main)
	if !firstSteps.MatchString(words) || !strings.Contains(words, "Good ") {
		t.Errorf("GRD-AC18 no greeting, or no steps: create a form, put it on your site, send a test: %.900q", words)
	}
	if strings.Contains(words, notAll) {
		t.Error("GRD-AC18 the first day warns that something could not be loaded")
	}
	for _, not := range []string{"Submissions over time", "Spam held", "Waitlist", "By form", "Recent", "Top spam signals", "Rate limit", "Accepted", "No forms yet", "Nothing has"} {
		if strings.Contains(words, not) {
			t.Errorf("GRD-AC18 the first day has %q on it", not)
		}
	}
	if m := regexp.MustCompile(`(?:^|\s)(?:0%?|—)(?:\s|$)`).FindString(words); m != "" {
		t.Errorf("GRD-AC18 the first day shows %q: %.900q", strings.TrimSpace(m), words)
	}
	if n := drawings(a); n != 0 {
		t.Errorf("GRD-AC18 %d drawings on the first day, want none", n)
	}
	cards, newForm := 0, false
	for _, el := range elements {
		if slices.Contains(strings.Fields(el.attr("class")), "card") {
			cards++
		}
		if u, err := url.Parse(el.attr("href")); el.attr("name") == "range" || err == nil && u.Query().Has("range") {
			t.Errorf("GRD-AC18 the first day offers a period: <%s>", el.name)
		}
		newForm = newForm || el.name == "a" && el.attr("href") == "/admin/forms/new"
	}
	if cards != 1 || !newForm {
		t.Errorf("GRD-AC18 %d cards on the first day, want one, with a link that creates a form (%v)", cards, newForm)
	}
	steps := strings.Split(main, "<li")[1:]
	if len(steps) != 3 {
		t.Fatalf("GRD-AC18 %d steps, want 3", len(steps))
	}
	for i, name := range []string{"Create a form", "Put it on your site", "Send a test"} {
		step, _, _ := strings.Cut(steps[i], "</li>")
		_, says := readHTML("<li" + step)
		before, how, found := strings.Cut(says, name)
		if !found || strings.TrimSpace(before) != "" || len(strings.Fields(how)) < 3 {
			t.Errorf("GRD-AC18 step %d is %q, want %q and a short line on how", i+1, says, name)
		}
	}

	if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact"}); err != nil {
		t.Fatal(err)
	}
	if a := must(t, v.get("/admin"), 200); firstSteps.MatchString(a.words) {
		t.Error("GRD-AC18 the steps of the first day are still there with a form")
	}
}

func TestAWaitlistWithoutAFormHasItsHome(t *testing.T) { // GRD-AC18, home.overview.3 (lead, 2026-12-21)
	t.Parallel()
	for _, signups := range []int{0, 2} {
		r, s := testRouter(t)
		if err := s.CreateWaitlist(store.Waitlist{ID: "w1", Name: "Launch"}); err != nil {
			t.Fatal(err)
		}
		for i := range signups {
			if _, err := s.TakeEntry(store.WaitlistEntry{ID: fmt.Sprint("e", i), WaitlistID: "w1", Email: fmt.Sprintf("jane%d@example.com", i)}, store.NoLimit()); err != nil {
				t.Fatal(err)
			}
		}
		v := admin(t, r)
		a := must(t, v.get("/admin"), 200)
		if firstSteps.MatchString(a.words) {
			t.Errorf("GRD-AC18 with a waitlist of %d the first day's steps are shown", signups)
			continue
		}
		got := readOverview(t, a, 30)
		if got["waitlist"] != fmt.Sprint(signups) || got["submissions"] != "0" || got["forms"] != "0" {
			t.Errorf("GRD-AC18 with a waitlist of %d and no form, Overview shows %v", signups, got)
		}
		if !strings.Contains(a.words, "Rate limit") || !strings.Contains(a.words, "100 burst") {
			t.Error("GRD-AC18 with a waitlist and no form the rate limit is not shown")
		}
		watchQueries(t, s).eachRefused(v, func() answer { return v.get("/admin") }, func(where string, a answer) {
			if a.status == 200 && firstSteps.MatchString(a.words) {
				t.Errorf("GRD-D22 %s: there is a waitlist, and the first day's steps are shown", where)
			}
		})
	}
}

// sayings are what a page says when there is nothing. None of them may be said
// when it is not known.
var sayings = regexp.MustCompile(`No forms yet|Create your first form|Nothing has arrived yet|Nothing has been held|Page not found|(?:^| )0 (?:forms?|submissions?)\b`)

// wentWrong is the page for something that broke, with a way back.
func wentWrong(a answer) bool {
	return strings.Contains(a.words, "Something went wrong") &&
		slices.ContainsFunc(a.elements, func(el element) bool { return el.name == "a" && strings.HasPrefix(el.attr("href"), "/admin") })
}

// neverFalse fails when a page that could not read everything says so nowhere,
// or shows anything but the true figure or a dash. The menu shows no figure then,
// or that of fillAmounts, unless truth has another as "menu Waitlists".
func neverFalse(t *testing.T, where string, a answer, got, truth numbers) {
	t.Helper()
	if !strings.Contains(a.words, notAll) {
		t.Errorf("GRD-D22 %s: no warning", where)
	}
	if m := sayings.FindString(a.words); m != "" {
		t.Errorf("GRD-D22 %s: says %q, which is not known", where, m)
	}
	for name, want := range truth {
		is, has := got[name]
		if !has || is == want {
			continue
		}
		trues, shown := strings.Fields(want), strings.Fields(is)
		for i, one := range shown {
			if one != dash && (i >= len(trues) || one != trues[i]) {
				t.Errorf("GRD-D22 %s: %s shows %q, want %q or %s", where, name, is, want, dash)
				break
			}
		}
	}
	_, counts := menu(a)
	for name, want := range map[string]string{"Forms": "14", "Waitlists": "5", "Quarantine": "21"} {
		if more, has := truth["menu "+name]; has {
			want = more
		}
		if n, has := counts[name]; has && n != want {
			t.Errorf("GRD-D22 %s: the menu shows %s at %s, want %s or nothing", where, n, name, want)
		}
	}
}

func TestOverviewNeverShowsAWrongNumberWhicheverQueryFails(t *testing.T) { // GRD-D22, GRD-AC18, GRD-AC40, design E9
	t.Parallel()
	r, s := testRouter(t)
	made := fillAmounts(t, s)
	v := admin(t, r)
	q := watchQueries(t, s)
	unknown := map[string]bool{}
	noChart := false
	q.eachRefused(v, func() answer { return v.get("/admin") }, func(where string, a answer) {
		if a.status >= 500 && wentWrong(a) {
			return
		}
		got := readOverview(t, a, 30)
		neverFalse(t, where, a, got, overviewOf(30))
		for name, is := range got {
			unknown[name] = unknown[name] || is == dash
		}
		if firstSteps.MatchString(a.words) {
			t.Errorf("GRD-AC18 %s: the steps of the first day, and there are three forms", where)
		}
		switch days, drawn := chart(t, a); {
		case drawn && !slices.Equal(days, chartOf(made, 30)):
			t.Errorf("GRD-AC40 %s: the chart shows %v, want %v or no chart", where, days, chartOf(made, 30))
		case !drawn && drawings(a) > 0:
			t.Errorf("GRD-AC40 %s: an empty chart is drawn", where)
		case !drawn:
			noChart = true
			if regexp.MustCompile(`Quarantined( 0)+ `).MatchString(a.words) {
				t.Errorf("GRD-AC40 %s: the numbers at the side of a chart that is not there", where)
			}
		}
	})
	for _, name := range []string{"submissions", "unread", "held", "waitlist", "awaiting review"} {
		if !unknown[name] {
			t.Errorf("GRD-D22 %s was never a dash, whichever query failed", name)
		}
	}
	if !noChart {
		t.Error("GRD-AC40 the chart was always drawn, whichever query failed")
	}
}

func TestAMessageOnOverviewIsShownAsTyped(t *testing.T) { // GRD-AC18
	t.Parallel()
	r, s := testRouter(t)
	const form, name, text = `Contact <b>us</b> & "them"`, `<script>alert(1)</script>`, `<img src=x onerror=alert(2)> {{.Nav}} &amp; [a](http://example.com)`
	if err := s.CreateForm(store.Form{ID: "f1", Name: form}); err != nil {
		t.Fatal(err)
	}
	v := admin(t, r)
	must(t, newVisitor(t, r).post("/f/f1", url.Values{"name": {name}, "message": {text}}), 302)
	a := must(t, v.get("/admin"), 200)
	for _, typed := range []string{form, name, text} {
		if !strings.Contains(a.words, typed) {
			t.Errorf("GRD-AC18 %q is not shown as typed", typed)
		}
	}
	for _, el := range a.elements {
		if el.name == "img" || el.name == "b" || strings.HasPrefix(el.attr("href"), "http://example.com") || strings.Contains(el.text, "alert(") {
			t.Errorf("GRD-AC18 what was typed became <%s> on the page", el.name)
		}
	}
}

func TestSomeoneSendingTooFastIsNamed(t *testing.T) { // GRD-AC18, home.overview.8
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		r, s := routerWith(t, serverDeps{cfg: config.Config{RateBurst: 2, RatePerMinute: 1}})
		if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact"}); err != nil { // the first day has no panels
			t.Fatal(err)
		}
		for range 5 {
			req := httptest.NewRequest("POST", site+"/f/nobody", nil)
			req.Header.Set("X-Forwarded-For", "203.0.113.9")
			_ = newVisitor(t, r).send(req)
		}
		a := must(t, admin(t, r).get("/admin"), 200)
		if !regexp.MustCompile(`Rate limit 2 burst · 1 / min .*203\.0\.113\.9 5 throttled`).MatchString(a.words) {
			t.Errorf("GRD-AC18 the page does not say that 203.0.113.9 sent 5 and is slowed down: %q", a.words)
		}
	})
}

// routerWith is testRouter with settings and services of the test's own. With a
// DBPath it serves that data file, else an empty one.
func routerWith(t *testing.T, d serverDeps) (*chi.Mux, *store.Store) {
	t.Helper()
	d.noRounds = true // see testRouterWith
	return withItsRounds(t, d)
}

// withItsRounds is routerWith for an install that also sends what is due by itself, at its start and by
// the clock, as the program does.
func withItsRounds(t *testing.T, d serverDeps) (*chi.Mux, *store.Store) {
	t.Helper()
	data := d.cfg.DBPath
	if data == "" {
		d.cfg.DBPath = t.TempDir() + "/own.db"
		data = oneCache(d.cfg.DBPath)
	}
	if d.cfg.BaseURL == "" {
		d.cfg.BaseURL = site
	}
	d.cfg.SecretKey = strings.Repeat("a", 32)
	if d.cfg.RateBurst == 0 {
		d.cfg.RateBurst, d.cfg.RatePerMinute = 100, 600
	}
	if d.templates == nil {
		d.templates = shippedTemplates(t)
	}
	s := installAt(t, data)
	t.Cleanup(func() { closeAll(t, s) })
	if d.work == nil {
		d.work = untilTheEnd(t)
	}
	d.store, d.everyone, d.limits = s, roles.Everything(), handler.NoLimits{}
	return routes(d), s
}

// closeAll closes a store and returns when nothing writes to its file any more, so
// that the folder can go: closing does not wait for a token's last use.
func closeAll(t *testing.T, s *store.Store) {
	t.Helper()
	db := s.DB()
	if err := s.Close(); err != nil {
		t.Error(err)
	}
	support.Comes(t, "the connections of a closed store to end", func() (any, bool) { n := db.Stats().OpenConnections; return n, n == 0 })
}

func TestAPageOfManyFormsAsksNoMoreOfTheDatabase(t *testing.T) { // T7, across all forms
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	add := func(from, to int) {
		t.Helper()
		tx, err := s.DB().Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback() //nolint:errcheck // after Commit it does nothing
		run := func(query string, args ...any) {
			t.Helper()
			if _, err := tx.Exec(query, args...); err != nil {
				t.Fatal(err)
			}
		}
		at := sql.Named("at", time.Now().UTC().AddDate(0, 0, -3).Format("2006-01-02 15:04:05"))
		for i := from; i <= to; i++ {
			id := sql.Named("id", fmt.Sprintf("f%d", i))
			run(`INSERT INTO forms (id, name) VALUES (@id, 'Form ' || @id)`, id)
			run(`INSERT INTO submissions (id, form_id, data, created_at) VALUES ('a-' || @id, @id, '{"name":"Jane"}', @at)`, id, at)
			run(`INSERT INTO submissions (id, form_id, data, created_at, is_held) VALUES ('h-' || @id, @id, '{"name":"Bot"}', @at, 1)`, id, at)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	add(1, 1)
	q := watchQueries(t, s)
	paths := []string{"/admin", "/admin/forms"}
	one := map[string]int{}
	for _, path := range paths {
		one[path] = q.During(nil, func() { must(t, v.get(path), 200) })
		if one[path] < 3 {
			t.Fatalf("%s asked %d queries: they are not counted", path, one[path])
		}
	}
	add(2, 200)
	for _, path := range paths {
		var a answer
		many := q.During(nil, func() { a = must(t, v.get(path), 200) })
		if !strings.Contains(a.words, "Form f1 ") || !strings.Contains(a.words, "Form f200 ") {
			t.Errorf("%s does not show all 200 forms", path)
		}
		if many != one[path] {
			t.Errorf("%s asks %d queries for one form and %d for 200", path, one[path], many)
		}
		t.Logf("%s: %d queries, two of them for the sign-in", path, many)
	}
}

func TestTheOldChartColoursAreGone(t *testing.T) { // GRD-AC18, GRD-AC19
	t.Parallel()
	l := shipped(t)
	for _, old := range []string{"--a-500", "--a-700", "--a-800"} {
		for file, text := range map[string]string{"the stylesheet": l.css, "home.html": l.templates["home.html"], "dashboard.html": l.templates["dashboard.html"]} {
			if strings.Contains(text, old) {
				t.Errorf("%s still has %s", file, old)
			}
		}
	}
}

// "By form" stands under the switch for 7, 30 and 90 days, and its numbers don't
// change with it.
func TestByFormSaysThatItsNumbersAreOfAllTime(t *testing.T) { // S1, GRD-R16
	t.Parallel()
	r, s := testRouter(t)
	fillAmounts(t, s)
	v := admin(t, r)
	for _, days := range []int{7, 30, 90} {
		a := must(t, v.get(fmt.Sprintf("/admin?range=%d", days)), 200)
		_, card, _ := strings.Cut(mainOf(a).words, " By form ")
		head, _, found := strings.Cut(card, " Received ")
		if !found {
			t.Fatalf("S1 with %d days there is no list by form: %.300q", days, mainOf(a).words)
		}
		if !strings.Contains(strings.ToLower(head), "all time") {
			t.Errorf("S1 with %d days picked, over the numbers by form stands %q, without \"all time\"", days, head)
		}
	}
}
