package hosted

import (
	"database/sql"
	"fmt"
	"html"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The plan's page (T12 of phase 2), over a real main database and a real file of messages.
// Who may open it, and the pages where something waits, are tested in a whole program.

// on puts the clock at a moment, and ada in a browser that is signed in then.
func (o *team) on(moment string) {
	o.t.Helper()
	at, err := time.Parse(time.RFC3339, moment)
	o.must(err)
	o.clock.Store(at.UnixNano())
	o.as(o.ada)
}

// has is what the plan of every organization here is.
func (o *team) has(name string, c plan.Change) {
	o.t.Helper()
	_, err := o.main.SetPlan("first", service.PlanChange{Name: &name, Change: c})
	o.must(err)
}

// small is a plan with these numbers, and 14 days for a held message.
func small(forms, users, messages int) plan.Change { return AllOn(forms, users, messages, 14) }

// AllOn is a plan with these numbers, more emails than any test sends, and with everything that
// is on or off on, for the tests from outside of this package too.
func AllOn(forms, users, messages, days int) plan.Change {
	emails := support.Plenty
	return support.SwitchedOn(plan.Change{Forms: &forms, Users: &users, Messages: &messages, HeldDays: &days, Emails: &emails})
}

// excepts agrees on something else until a day.
func (o *team) excepts(until string, c plan.Change) {
	o.t.Helper()
	last, err := time.Parse(time.DateOnly, until)
	o.must(err)
	o.must(o.main.SetException(service.Exception{Organization: o.id, Exception: plan.Exception{Change: c, LastDay: last}, Why: whyTyped}))
}

// whyTyped is for whoever runs the service, and nobody else.
const whyTyped = "zz-they asked us on the phone"

// forms adds so many forms, as the front door knows them.
func (o *team) makesForms(n int) {
	o.t.Helper()
	for i := range n {
		id := fmt.Sprintf("zz-form-%d", i)
		o.must(o.main.AddAddress(o.id, service.AForm, id))
		o.must(o.forms.CreateForm(store.Form{ID: id, Name: id}))
	}
}

// counted has a month count so many messages, in the organization's file and in the copy of it.
func (o *team) counted(month string, n int) {
	o.t.Helper()
	_, err := o.forms.DB().Exec("INSERT INTO tally (month, accepted) VALUES (?, ?) ON CONFLICT (month) DO UPDATE SET accepted = excluded.accepted", month, n)
	o.must(err)
	o.must(o.main.CopyTally(o.id, month, service.Tally{Accepted: n}))
}

// waits puts n messages that came on a day among those that wait.
func (o *team) waits(day string, n int) {
	o.t.Helper()
	at, err := time.Parse(time.DateOnly, day)
	o.must(err)
	at = at.Add(9 * time.Hour)
	for i := range n {
		out, err := o.forms.TakeSubmission(store.Submission{ID: fmt.Sprint("zz-", day, "-", i), FormID: "adas", RawData: `{"message":"zz-secret"}`, CreatedAt: at}, store.Allow(at, 0, 0, 14))
		o.must(err)
		if out == store.InInbox {
			o.t.Fatal("it does not wait")
		}
	}
}

// planPage is the plan's page as it is read.
type planPage struct{ body, words string }

func (o *team) planPage() planPage {
	o.t.Helper()
	code, body := o.ask("GET", o.at("/plan"), nil)
	if code != 200 {
		o.t.Fatalf("ORG-AC17 the plan's page answers %d: %.300s", code, body)
	}
	for _, one := range notApart(mainOf.FindString(body)) {
		o.t.Errorf("M3 the plan's page has an email that is not set apart: %q", one)
	}
	p := planPage{body: body, words: readable(mainOf.FindString(body))}
	for _, not := range []string{whyTyped, "zz-secret", "See plans", "Upgrade", "Agent skills"} {
		if strings.Contains(p.words, not) {
			o.t.Errorf("ORG-R12 the plan's page says %q: %s", not, p.words)
		}
	}
	return p
}

// readable is what one reads of some HTML, in one line.
func readable(page string) string {
	text := html.UnescapeString(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(page, " "))
	text = strings.Join(strings.Fields(plainly(text)), " ")
	return regexp.MustCompile(` ([.,;:!?)])`).ReplaceAllString(text, "$1")
}

// row is what the page says is used of one thing, as "2 of 5".
func (p planPage) row(of string) string {
	m := regexp.MustCompile(regexp.QuoteMeta(of) + `:? (\d[\d,]*\b|—)(?: of (\d[\d,]*\b))?`).FindStringSubmatch(p.words)
	if m == nil {
		return "no row"
	}
	if m[2] == "" {
		return m[1]
	}
	return m[1] + " of " + m[2]
}

func (p planPage) has(t *testing.T, item string, says ...string) {
	t.Helper()
	for _, want := range says {
		if !strings.Contains(p.words, want) {
			t.Errorf("%s the plan's page does not say %q: %s", item, want, p.words)
		}
	}
}

func (p planPage) hasNot(t *testing.T, item string, patterns ...string) {
	t.Helper()
	for _, not := range patterns {
		if found := regexp.MustCompile(not).FindString(p.words); found != "" {
			t.Errorf("%s the plan's page says %q: %s", item, found, p.words)
		}
	}
}

// bars are how full the bars of the rows are drawn, each a part of its row.
func (p planPage) bars(t *testing.T) (all []float64) {
	t.Helper()
	for _, m := range regexp.MustCompile(`style="width:\s*([^";%]*)%`).FindAllStringSubmatch(mainOf.FindString(p.body), -1) {
		n, err := strconv.ParseFloat(m[1], 64)
		if err != nil || !(n >= 0 && n <= 100) {
			t.Errorf("ORG-AC17 a bar is %q%% of its row wide", m[1])
		}
		all = append(all, n)
	}
	return all
}

// line is what one line of what the plan has says, with the words only a screen reader reads.
func (p planPage) line(t *testing.T, of string) string {
	t.Helper()
	for _, item := range regexp.MustCompile(`(?s)<li\b.*?</li>`).FindAllString(mainOf.FindString(p.body), -1) {
		if words := readable(item); strings.Contains(strings.ToLower(words), strings.ToLower(of)) {
			return words
		}
	}
	t.Errorf("ORG-AC17 what the plan has is no list with a line for %q: %s", of, p.words)
	return ""
}

const (
	thisMonth = "Submissions this month"
	unsure    = "Some data could not be loaded, so counts here may be wrong or missing."
)

// TestThePlansPageSaysWhatIsUsed beside what the plan has, with the numbers as they are kept.
func TestThePlansPageSaysWhatIsUsed(t *testing.T) { // ORG-AC17, ORG-R10, plan.usage.small
	t.Parallel()
	o := newTeam(t)
	o.on("2026-12-22T09:00:00Z")
	o.has("Small", small(5, 3, 1000))
	o.makesForms(2)
	o.counted("2026-12", 214)
	o.counted("2026-11", 999) // of another month
	p := o.planPage()
	p.has(t, "ORG-AC17", "Plan", "Acme is on the Small plan.", "What you use", "5 forms", "3 users", "1,000 submissions a month", "Ask us for more")
	for of, want := range map[string]string{thisMonth: "214 of 1,000", "Forms": "2 of 5", "Users": "2 of 3"} {
		if is := p.row(of); is != want {
			t.Errorf("ORG-AC17 %s: %s, want %s", of, is, want)
		}
	}
	bars := p.bars(t)
	if len(bars) != 3 || int(bars[0]) != 21 || bars[1] != 40 || int(bars[2]) != 66 {
		t.Errorf("ORG-AC17 the bars are %v%% full, want 21, 40 and 66 of 100", bars)
	}
	if n := strings.Count(p.words, "Counts start again on January 1."); n != 1 {
		t.Errorf("ORG-AC17 when the counts start again is said %d times, want once", n)
	}
	first := strings.Index(p.words, "Counts start again")
	if first < strings.Index(p.words, "What you use") || first > strings.Index(p.words, thisMonth) {
		t.Errorf("ORG-AC17 that the counts start again does not stand under the heading, before the first bar: %s", p.words)
	}
	p.hasNot(t, "ORG-AC17", `(?i)\binvites?\b`, `\bextra`, `waiting`, `left this month`, `\buntil\b`)
	if !strings.Contains(p.body, `mailto:hello@forms.example?subject=Acme"`) {
		t.Error("ORG-R12 \"Ask us for more\" is not an email about Acme")
	}

	o.has("Tiny", small(1, 1, 1))
	p = o.planPage()
	p.has(t, "ORG-AC17", "Acme is on the Tiny plan.", "1 form", "1 user", "1 submission a month")
	p.hasNot(t, "ORG-AC17", `\b1 forms\b`, `\b1 users\b`, `\b1 submissions\b`)
}

// TestWhatCountsIsWhatCameIn: a message and a sign-up that were let in count, one that is
// held or waits does not, and one that is deleted still does.
func TestWhatCountsIsWhatCameIn(t *testing.T) { // ORG-AC17, ORG-R10
	t.Parallel()
	o := newTeam(t)
	o.on("2026-12-22T09:00:00Z")
	o.has("Small", small(5, 3, 1000))
	o.must(o.forms.CreateWaitlist(store.Waitlist{ID: "zz-list", Name: "zz-list"}))
	allowed := store.Allow(o.now(), 1000, 1000, 14)
	for _, id := range []string{"zz-1", "zz-2"} {
		_, err := o.forms.TakeSubmission(store.Submission{ID: id, FormID: "adas", RawData: "{}"}, allowed)
		o.must(err)
	}
	_, err := o.forms.TakeEntry(store.WaitlistEntry{ID: "zz-3", WaitlistID: "zz-list", Email: "zz@waits.example"}, allowed)
	o.must(err)
	_, err = o.forms.TakeHeldSubmission(store.Submission{ID: "zz-4", FormID: "adas", RawData: "{}"}, 9, 6, nil, allowed)
	o.must(err)
	_, err = o.forms.DB().Exec("DELETE FROM submissions WHERE id = 'zz-1'")
	o.must(err)
	kept, err := o.forms.Tally("2026-12")
	o.must(err)
	o.must(o.main.CopyTally(o.id, "2026-12", service.Tally{Accepted: kept.Accepted, Held: kept.Held}))
	if is := o.planPage().row(thisMonth); is != "3 of 1,000" {
		t.Errorf("ORG-AC17 %s: %s, want 3 of 1,000: two messages and a sign-up", thisMonth, is)
	}
}

// TestWaitingInvitesArePeople: each has a place until it is taken back or over, and the row
// says how many of its people are none yet.
func TestWaitingInvitesArePeople(t *testing.T) { // ORG-AC17, ORG-AC18, ORG-R11
	t.Parallel()
	o := newTeam(t)
	o.on("2026-12-22T09:00:00Z")
	o.has("Small", small(5, 9, 1000))
	o.invited("ivy@people.example", service.Member)
	o.invited("eve@people.example", service.Admin)
	shows := func(when, row, says, not string) {
		t.Helper()
		p := o.planPage()
		if is := p.row("Users"); is != row {
			t.Errorf("ORG-AC18 %s, users: %s, want %s", when, is, row)
		}
		if says != "" {
			p.has(t, "ORG-AC18 "+when+",", says)
		}
		p.hasNot(t, "ORG-AC18 "+when+",", not)
	}
	shows("with two invites", "4 of 9", "2 invites", `\b1 invite\b`)
	o.then(o.at("/members/invites/"+o.waiting("eve@people.example")+"/back"), nil, 405) // a look takes nothing back
	o.then(o.at("/members/invites/"+o.waiting("eve@people.example")+"/back"), map[string][]string{}, 303)
	shows("with one taken back", "3 of 9", "1 invite", `\b1 invites\b`)
	o.later(400 * 24 * time.Hour) // longer than any invite is good
	o.as(o.ada)
	shows("with one that is over", "2 of 9", "", `(?i)\binvites?\b`)
	o.must(o.main.RemoveMember(o.id, o.mia.ID, o.ada.ID))
	if p := o.planPage(); !regexp.MustCompile(`Users:? 1 of 9(?:,| \()? ?you\b`).MatchString(p.words) {
		t.Errorf("ORG-AC17 of the only one it is not said that it is oneself: %s", p.words)
	}
}

// TestWhatThePlanHasInWords: each line that is on or off says so in words, not by a mark alone.
func TestWhatThePlanHasInWords(t *testing.T) { // ORG-AC17, ACT-R23, plan.usage.small
	t.Parallel()
	o := newTeam(t)
	o.on("2026-12-22T09:00:00Z")
	no := regexp.MustCompile(`(?i)\bnot\b|\bno\b`)
	for _, f := range plan.AllFeatures {
		for _, on := range []bool{true, false} {
			for emails, says := range map[int]string{0: "", 1: "1 email a month", 2500: "2,500 emails a month"} {
				c := settingsOf(!on) // it is told apart from each of the others
				c.Emails = &emails
				o.has("Small", support.Switch(c, f, on))
				p := o.planPage()
				lines := map[string]bool{"email": emails > 0}
				for _, one := range plan.AllFeatures {
					lines[wordFor(t, one)] = (one == f) == on
				}
				for line, want := range lines {
					words := p.line(t, line)
					if no.MatchString(words) == want || len(words) <= len(line) {
						t.Errorf("ACT-R23 with %s %v, the others not so, and %d emails the line of %s reads %q, which does not say in words that it is %v", f, on, emails, line, words, want)
					}
				}
				p.has(t, "PAY-R17", says)
				p.hasNot(t, "PAY-R17", `(?i)emails (for new messages|to waitlists)`)
			}
		}
	}
}

// settingsOf is small with every feature or none.
func settingsOf(on bool) plan.Change {
	c := small(5, 3, 1000)
	for _, f := range plan.AllFeatures {
		c = support.Switch(c, f, on)
	}
	return c
}

// wordFor is the word by which a line, or a sentence, about a feature is found: how it is called there
// is drawn for agents alone. A feature that is added later has to be said on the pages too.
func wordFor(t *testing.T, f plan.Feature) string {
	t.Helper()
	word := map[plan.Feature]string{plan.Agents: "agents", plan.Twenty: "twenty", plan.Freebie: "freebie", plan.OwnName: "name"}[f]
	if word == "" {
		t.Fatalf("ACT-R23 no test looks for %q on the pages of a plan", f)
	}
	return word
}

// TestAFeatureThatWasAgreedOnIsNamed, given or taken away, until its last day and not after. Whoever
// has the same plan sees nothing of it.
func TestAFeatureThatWasAgreedOnIsNamed(t *testing.T) { // ACT-R23, ORG-D6, plan.usage.exception
	t.Parallel()
	sentence := regexp.MustCompile(`You have ([^.]*), agreed with us until March 31\.`)
	for _, f := range plan.AllFeatures {
		for _, gives := range []bool{true, false} {
			t.Run(fmt.Sprint(f, " ", gives), func(t *testing.T) {
				t.Parallel()
				o := newTeam(t)
				o.on("2027-03-31T23:30:00Z")
				o.has("Small", settingsOf(!gives))
				other, err := o.main.CreateOrganization("Boxworks", o.mia.ID)
				o.must(err)
				o.excepts("2027-03-31", support.Switch(plan.Change{}, f, gives))
				p := o.planPage()
				said := sentence.FindStringSubmatch(p.words)
				if said == nil {
					t.Fatalf("ACT-R23 the page does not say what was agreed: %s", p.words)
				}
				agreed := strings.ToLower(said[1])
				for _, one := range plan.AllFeatures {
					if strings.Contains(agreed, wordFor(t, one)) != (one == f) {
						t.Errorf("ACT-R23 agreed is %s %v, and the page says %q", f, gives, said[1])
					}
				}
				if strings.HasPrefix(agreed, "no ") == gives {
					t.Errorf("ACT-R23 agreed is %s %v, and the page says %q, want it to begin with \"no\" where it is taken away, as with agents", f, gives, said[1])
				}
				line := p.line(t, wordFor(t, f))
				if not := regexp.MustCompile(`(?i)\bnot\b`).MatchString(line); not == gives || strings.Contains(line, "agreed") != gives {
					t.Errorf("ACT-R23 agreed is %s %v, and its line reads %q", f, gives, line)
				}

				here := o.id
				o.as(o.mia)
				o.id = other.ID
				o.planPage().hasNot(t, "ACT-R23 of another organization with the plan", `(?i)\bagreed\b`)
				o.id = here
				o.on("2027-04-01T00:30:00Z")
				p = o.planPage()
				p.hasNot(t, "ACT-R23 the day after", `(?i)\bagreed\b`)
				if line := p.line(t, wordFor(t, f)); regexp.MustCompile(`(?i)\bnot\b`).MatchString(line) != gives {
					t.Errorf("ACT-R23 the day after the line of %s reads %q", f, line)
				}
			})
		}
	}
}

// TestFewAreLeft is said from four fifths on, of messages alone, and not when none is.
func TestFewAreLeft(t *testing.T) { // ORG-AC17, ORG-R13, plan.usage.near
	t.Parallel()
	o := newTeam(t)
	o.on("2026-12-22T09:00:00Z")
	o.makesForms(5) // all there are, which is no matter of a month
	for used, says := range map[int]string{0: "", 799: "", 800: "200 submissions left this month", 870: "130 submissions left this month", 999: "1 submission left this month", 1000: "", 1001: ""} {
		o.has("Small", small(5, 2, 1000))
		o.must(func() error { _, err := o.main.DB().Exec("DELETE FROM usage"); return err }()) // a copy only grows
		o.counted("2026-12", used)
		p := o.planPage()
		if said := regexp.MustCompile(`[\d,-]+ submissions? left this month`).FindString(p.words); said != says {
			t.Errorf("ORG-AC17 with %d of 1,000 used the page says %q, want %q", used, said, says)
		}
		p.hasNot(t, "ORG-AC17", `(?i)\b(?:forms?|users?) left\b`)
	}
	o.has("None", small(5, 2, 0))
	o.planPage().hasNot(t, "ORG-AC17 a plan without messages", `left this month`, `NaN`)
}

// TestFewAreLeftIsSaidBesideWhatWaits: the ones of December wait still, and January is nearly
// full too. Whoever reads that a new month frees none still wants to know how this one stands.
func TestFewAreLeftIsSaidBesideWhatWaits(t *testing.T) { // ORG-AC17, ORG-AC20, plan.usage.near, .waiting
	t.Parallel()
	o := newTeam(t)
	o.on("2026-12-22T09:00:00Z")
	o.has("Small", small(5, 3, 1000))
	o.counted("2026-12", 1000)
	o.waits("2026-12-20", 5)
	o.on("2027-01-10T09:00:00Z")
	for _, c := range []struct {
		used int
		says string
	}{{799, ""}, {870, "130 submissions left this month"}, {999, "1 submission left this month"}, {1000, ""}} {
		o.counted("2027-01", c.used)
		p := o.planPage()
		p.has(t, "ORG-AC20", "5 messages are waiting")
		if said := regexp.MustCompile(`[\d,-]+ submissions? left this month`).FindString(p.words); said != c.says {
			t.Errorf("ORG-AC17 with %d of 1,000 used in January, and five that wait since December, the page says %q, want %q", c.used, said, c.says)
		}
	}
}

// standsOut are the rows whose number is drawn as something to look at.
func (p planPage) standsOut() (rows []string) {
	for _, row := range strings.Split(mainOf.FindString(p.body), `class="signal-name">`)[1:] {
		name, rest, _ := strings.Cut(row, "<")
		head, _, _ := strings.Cut(rest, "</div>")
		if strings.Contains(head, "<strong") != strings.Contains(row, "meter-over") {
			rows = append(rows, name+" (its number or its bar alone)")
		} else if strings.Contains(head, "<strong") {
			rows = append(rows, name)
		}
	}
	return rows
}

// TestTheRowThatStandsOutIsTheOneToLookAt: messages as soon as the month is full, for the next
// one waits; forms and people only when there are more than the plan has.
func TestTheRowThatStandsOutIsTheOneToLookAt(t *testing.T) { // ORG-AC17, plan.usage.near, .over
	t.Parallel()
	o := newTeam(t) // two people
	o.on("2026-12-22T09:00:00Z")
	o.makesForms(2)
	o.counted("2026-12", 1000)
	for _, c := range []struct {
		forms, users, messages int
		want                   []string
	}{
		{3, 3, 1001, nil},
		{2, 2, 1001, nil}, // full, and nobody has to do anything
		{2, 2, 1000, []string{thisMonth}},
		{2, 2, 999, []string{thisMonth}},
		{1, 2, 1001, []string{"Forms"}},
		{2, 1, 1001, []string{"Users"}},
		{0, 0, 0, []string{thisMonth, "Forms", "Users"}},
	} {
		o.has("Small", small(c.forms, c.users, c.messages))
		if is := o.planPage().standsOut(); !slices.Equal(is, c.want) {
			t.Errorf("ORG-AC17 of 1,000 messages, 2 forms and 2 people, in a plan of %d, %d and %d, these stand out: %q, want %q", c.messages, c.forms, c.users, is, c.want)
		}
	}
}

// TestNoneOfSomethingIsNotIncluded: a line with a tick says that the plan has it.
func TestNoneOfSomethingIsNotIncluded(t *testing.T) { // ORG-AC17, plan.usage.small
	t.Parallel()
	o := newTeam(t)
	o.on("2026-12-22T09:00:00Z")
	lines := regexp.MustCompile(`(?s)<li\b.*?</li>`)
	for _, c := range []struct {
		has  plan.Change
		none string
		rest []string
	}{
		{small(0, 3, 1000), `\bforms?\b`, []string{"3 users", "1,000 submissions a month"}},
		{small(5, 0, 1000), `\busers?\b`, []string{"5 forms", "1,000 submissions a month"}},
		{small(5, 3, 0), `\bsubmissions?\b`, []string{"5 forms", "3 users"}},
	} {
		o.has("Small", c.has)
		p := o.planPage()
		ticked := 0
		for _, item := range lines.FindAllString(mainOf.FindString(p.body), -1) {
			tick := strings.Contains(item, "#ph-check") || !strings.Contains(readable(item), "not included")
			if tick {
				ticked++
			}
			if tick && regexp.MustCompile(c.none).MatchString(readable(item)) {
				t.Errorf("ORG-AC17 the plan has none, and a line with a tick reads %q", readable(item))
			}
		}
		if want := 3 + len(plan.AllFeatures); ticked != want { // two numbers, that of the emails, and each feature
			t.Errorf("ORG-AC17 %d lines have a tick, want %d: %s", ticked, want, p.words)
		}
		for _, one := range c.rest {
			if line := p.line(t, one); strings.Contains(line, "not included") {
				t.Errorf("ORG-AC17 the plan has %s, and its line reads %q", one, line)
			}
		}
	}
}

// TestOverTheLimitIsSaidAsItIs: a plan that got smaller, or none at all.
func TestOverTheLimitIsSaidAsItIs(t *testing.T) { // ORG-AC17, ORG-R11, plan.usage.over
	t.Parallel()
	o := newTeam(t)
	o.on("2026-12-22T09:00:00Z")
	o.makesForms(6)
	o.counted("2026-12", 1204)
	for _, c := range []struct {
		forms, users, messages int
		rows                   [3]string
	}{
		{5, 1, 1000, [3]string{"1,204 of 1,000", "6 of 5", "2 of 1"}},
		{0, 0, 0, [3]string{"1,204 of 0", "6 of 0", "2 of 0"}},
	} {
		o.has("Small", small(c.forms, c.users, c.messages))
		p := o.planPage()
		for i, of := range []string{thisMonth, "Forms", "Users"} {
			if is := p.row(of); is != c.rows[i] {
				t.Errorf("ORG-AC17 %s: %s, want %s", of, is, c.rows[i])
			}
		}
		if bars := p.bars(t); !slices.Equal(bars, []float64{100, 100, 100}) {
			t.Errorf("ORG-AC17 over the limit the bars are %v%% full, want all full", bars)
		}
		p.hasNot(t, "ORG-AC17", `-\d`, `NaN`, `Inf`, `left this month`)
	}
}

// TestThePlansPageSaysWhatWaits: how many, the last day of the oldest, and of which month each
// number is, when they wait since a month before this one.
func TestThePlansPageSaysWhatWaits(t *testing.T) { // ORG-AC17, ORG-AC20, ORG-R13, plan.usage.over, .waiting
	t.Parallel()
	o := newTeam(t)
	o.on("2026-12-22T09:00:00Z")
	o.has("Small", small(5, 3, 1000))
	o.counted("2026-12", 1000)
	o.waits("2026-12-20", 3)
	o.waits("2026-12-21", 2)
	p := o.planPage()
	p.has(t, "ORG-AC20", "5 messages are waiting", "1,000 submissions of December", "January 20", "Counts start again on January 1.")
	p.hasNot(t, "ORG-AC20", `January 21`)
	if is := p.row(thisMonth); is != "1,000 of 1,000" {
		t.Errorf("ORG-AC17 %s: %s, want only what counts, 1,000 of 1,000", thisMonth, is)
	}

	o.on("2027-01-02T09:00:00Z")
	o.counted("2027-01", 3)
	p = o.planPage()
	p.has(t, "ORG-AC17 in a new month", "5 messages are waiting", "1,000 submissions of December", "January 20", "Counts start again on February 1.")
	if is := p.row(thisMonth); is != "3 of 1,000" {
		t.Errorf("ORG-AC17 %s: %s, want 3 of 1,000", thisMonth, is)
	}
	if !regexp.MustCompile(`(?i)a new month (?:does not|doesn['’]t) free`).MatchString(p.words) {
		t.Errorf("ORG-AC17 in January it is not said that a new month frees none of December: %s", p.words)
	}
	o.on("2027-01-18T09:00:00Z")
	o.planPage().has(t, "ORG-D3 two days before", "3 messages are deleted in 2 days")
}

// TestAnExceptionIsNamed: what is different, and until when. What is more is marked as agreed,
// and never as an extra: that is something else, which is paid.
func TestAnExceptionIsNamed(t *testing.T) { // ORG-AC17, ORG-D6, plan.usage.exception
	t.Parallel()
	n := func(n int) *int { return &n }
	yes, no := true, false
	for what, c := range map[string]struct {
		change       plan.Change
		until, today string
		says, none   []string
		marked       int
	}{
		"more forms": {plan.Change{Forms: n(8)}, "2027-03-31", "2026-12-22", []string{"8 forms instead of 5", "March 31", "3 users"}, []string{`instead of 3\b`, `instead of 1,000`}, 1},
		"more of everything": {plan.Change{Forms: n(8), Users: n(7), Messages: n(2500), HeldDays: n(60)}, "2027-03-31", "2026-12-22",
			[]string{"8 forms instead of 5", "7 users instead of 3", "2,500 submissions a month instead of 1,000", "60 days instead of 14", "March 31"}, nil, 3},
		"fewer users, more forms": {plan.Change{Forms: n(8), Users: n(1)}, "2027-03-31", "2026-12-22", []string{"8 forms instead of 5", "1 user instead of 3"}, nil, 1},
		"fewer alone":             {plan.Change{Users: n(2)}, "2027-03-31", "2026-12-22", []string{"2 users instead of 3"}, nil, 0},
		"less of everything":      {plan.Change{Forms: n(2), Users: n(1), Messages: n(400), HeldDays: n(7), Emails: n(0)}, "2027-03-31", "2026-12-22", []string{"2 forms instead of 5", "400 submissions a month instead of 1,000", "7 days instead of 14", "0 emails a month instead of 80"}, nil, 0},
		"more emails":             {plan.Change{Emails: n(1200)}, "2027-03-31", "2026-12-22", []string{"1,200 emails a month instead of 80", "March 31"}, nil, 1},
		"agents too":              {plan.Change{Agents: &yes}, "2027-03-31", "2026-12-22", []string{"March 31"}, nil, 1},
		"the same as the plan":    {plan.Change{Forms: n(5), Emails: n(80)}, "2027-03-31", "2026-12-22", nil, []string{`instead of`, `March 31`}, 0},
		"part of it the same":     {plan.Change{Forms: n(5), Users: n(4)}, "2027-03-31", "2026-12-22", []string{"4 users instead of 3"}, []string{`forms instead`}, 1},
		"until next year but one": {plan.Change{Forms: n(8)}, "2028-03-31", "2026-12-22", []string{"March 31, 2028"}, nil, 1},
		"on its last day":         {plan.Change{Forms: n(8)}, "2026-12-22", "2026-12-22", []string{"8 forms instead of 5", "December 22"}, nil, 1},
		"the day after":           {plan.Change{Forms: n(8)}, "2026-12-21", "2026-12-22", []string{"5 forms"}, []string{`instead of`, `December 21`, `8 forms`}, 0},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			o := newTeam(t)
			o.on(c.today + "T23:30:00Z")
			has := small(5, 3, 1000)
			has.Agents, has.Emails = &no, n(80)
			o.has("Small", has)
			o.excepts(c.until, c.change)
			p := o.planPage()
			p.has(t, "ORG-D6", c.says...)
			p.hasNot(t, "ORG-D6", append(c.none, `(?i)\bagreed\b.*\bon December\b`)...)
			p.hasNot(t, "PAY-AC17, design §3", `(?i)\bextras?\b`)
			if is := len(regexp.MustCompile(`(?i)\bagreed\b`).FindAllString(p.words, -1)) - strings.Count(p.words, "agreed with us"); is != c.marked {
				t.Errorf("ORG-D6 %d things are marked as agreed, want %d: %s", is, c.marked, p.words)
			}
			if what == "agents too" {
				if line := p.line(t, "Agents"); !strings.Contains(line, "agreed") || regexp.MustCompile(`(?i)\bnot\b`).MatchString(line) {
					t.Errorf("ORG-D6 agents came with the exception, and their line reads %q", line)
				}
			}
			if is := p.row("Forms"); c.change.Forms != nil && what != "the day after" && is != fmt.Sprintf("0 of %d", *c.change.Forms) {
				t.Errorf("ORG-D6 forms: %s, want of %d", is, *c.change.Forms)
			}
		})
	}
}

// TestAChangeIsThereAtTheNextLook, of whoever's it is and of nobody else.
func TestAChangeIsThereAtTheNextLook(t *testing.T) { // ORG-AC17, ORG-D6
	t.Parallel()
	o := newTeam(t)
	o.on("2026-12-22T09:00:00Z")
	o.has("Small", small(5, 3, 1000))
	other, err := o.main.CreateOrganization("Boxworks", o.mia.ID)
	o.must(err)
	here, eight := o.id, 8
	forms := func(when, id, want string) {
		t.Helper()
		o.as(map[bool]access.User{true: o.ada, false: o.mia}[id == here])
		o.id = id
		defer func() { o.id = here }()
		if is := o.planPage().row("Forms"); is != want {
			t.Errorf("ORG-AC17 %s, the forms of %s: %s, want %s", when, id, is, want)
		}
	}
	forms("at first", here, "0 of 5")
	o.excepts("2027-03-31", plan.Change{Forms: &eight})
	forms("with an exception", here, "0 of 8")
	forms("with the exception of another", other.ID, "0 of 5")
	o.must(o.main.EndException(here))
	forms("with it ended", here, "0 of 5")
	big, first := "Big", small(50, 30, 9000)
	_, err = o.main.SetPlan("big", service.PlanChange{Name: &big, Change: first})
	o.must(err)
	o.must(o.main.PutOnPlan(here, "big"))
	forms("on another plan", here, "0 of 50")
	forms("while another is on another plan", other.ID, "0 of 5")
	o.must(o.main.RenameOrganization(here, "شركة الصناديق"))
	if code, body := o.asAda("/plan"); code != 200 || !regexp.MustCompile("(?:\u2068|<bdi>|dir=\"auto\">)\\s*شركة الصناديق").MatchString(mainOf.FindString(body)) {
		t.Errorf("ORG-AC17 %d, a name in Arabic is not set apart from the sentence it stands in", code)
	}
}

// TestANumberThatCantBeReadIsNoZero: it is a dash, the page says that something is missing,
// and what can be read stays. The page may break altogether, and never says what is not so.
func TestANumberThatCantBeReadIsNoZero(t *testing.T) { // ORG-AC17
	t.Parallel()
	const parts = 3 // of the many questions to the main database
	for part := range parts + 1 {
		where, of := "the main database", parts
		if part == parts {
			where, part, of = "the file of messages", 0, 1
		}
		t.Run(fmt.Sprintf("%s, part %d of %d", where, part+1, of), func(t *testing.T) {
			t.Parallel()
			if !ownprocess.Is(t) {
				return
			}
			right := map[string]string{thisMonth: "214 of 1,000", "Forms": "2 of 5", "Users": "2 of 3"}
			some := false
			o := newTeam(t)
			o.on("2026-12-22T09:00:00Z")
			o.has("Small", small(5, 3, 1000))
			o.makesForms(2)
			o.counted("2026-12", 214)
			o.waits("2026-12-20", 4)
			db := dbfail.Watch(t, map[string]*sql.DB{"the main database": o.main.DB(), "the file of messages": o.forms.DB()}[where])
			var code int
			var body string
			db.EachOf(t, part, of, func() { code, body = o.asAda("/plan") }, func(refused string) {
				if code == 500 {
					return
				}
				p, known, dashes := planPage{body, readable(mainOf.FindString(body))}, 0, 0
				for of, want := range right {
					switch is := p.row(of); {
					case is == want:
						known++
					case strings.HasPrefix(is, "—"):
						dashes++
					default:
						t.Errorf("ORG-AC17 %s, %s, %s: %s, want %s or a dash", where, refused, of, is, want)
					}
				}
				waits := strings.Contains(p.words, "4 messages are waiting")
				if (dashes > 0 || !waits) && !strings.Contains(readable(body), unsure) {
					t.Errorf("ORG-AC17 %s, %s: %d numbers are missing, what waits is said: %v, and nothing says so: %s", where, refused, dashes, waits, p.words)
				}
				// The box of what waits has the button, and the card of the plan has it too.
				if asks := strings.Count(p.body, `mailto:hello@forms.example?subject=Acme"`); asks != 2 && !strings.Contains(readable(body), unsure) {
					t.Errorf("ORG-R12 %s, %s: %d buttons lead to more, want 2, and nothing says that something is missing: %s", where, refused, asks, p.words)
				}
				if strings.Contains(p.words, " 0 ") {
					t.Errorf("ORG-AC17 %s, %s: the page says 0: %s", where, refused, p.words)
				}
				some = some || dashes > 0 && known > 0
				p.bars(t)
			})
			if !some {
				t.Errorf("ORG-AC17 %s: with one number that can't be read, the others are never shown", where)
			}
		})
	}
}

// asAda is a page for ada, whose session a refused question may have ended.
func (o *team) asAda(path string) (int, string) {
	o.t.Helper()
	return o.ask("GET", o.at(path), nil)
}

// An organization's name may be written from right to left, and the sentence it opens is
// English all the same. A paragraph that takes its direction from its first letter would
// take the name's: HTML looks past no isolate.
func TestThePlansSentenceReadsFromLeftToRight(t *testing.T) { // ORG-AC17, GRD-AC28
	t.Parallel()
	o := newTeam(t)
	o.on("2027-05-10T10:00:00Z")
	if p := o.planPage(); !regexp.MustCompile(`<p class="muted" dir="ltr">[^<]* is on the `).MatchString(p.body) {
		t.Errorf("GRD-AC28 the line under the heading takes its direction from the name: %.200s", mainOf.FindString(p.body))
	}
}
