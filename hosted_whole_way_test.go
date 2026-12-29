package main

import (
	"cmp"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// A message goes all the way on the hosted service (T46 of phase 4; after-a-submit.md R23 and AC48,
// design §5 and E12): through a form that has every kind of step and a freebie, by a plan that comes
// from a Stripe that is made up. What each step does by itself is in the tests of its own task, and
// what is the same at an install in whole_way_test.go. Every number of a plan is made up.

// wayOfAll is the service where Acme and Boxworks each have a form with everything that a message can
// begin (beyond.everything), by the plan "start", which is free. "small" has the three too, and is on sale.
type wayOfAll struct {
	*counter
	o          *beyond
	acmes, his *sideOfAll // Acme's, and Ben's of Boxworks
	visitors   int        // who have written so far
	keys       int        // that Twenty has given out for them
}

// sideOfAll is what one organization has set up.
type sideOfAll struct {
	id, mark string
	owner    access.User
	form     string
	list     string
	file     []byte
}

const (
	itsFile = "Price list 2027.pdf"
	// ofAll is a plan as Stripe has it, but for its features.
	ofAll = "formward=plan first=yes place=1 forms=9 users=9 submissions=90 held_days=9 emails=90 agents=yes"
)

func agentsAlone(f plan.Feature) bool { return f == plan.Agents }

func newWayOfAll(t *testing.T) *wayOfAll {
	t.Helper()
	w := &wayOfAll{o: newBeyond(t)}
	w.counter = aCounter(t, aMarchDay, withAgents, func(d *hostedDeps) {
		d.guard = w.o.Guard()
		d.sendsTo(w.o.box)
	})
	for name, value := range stripeSettings(ofAll) {
		w.inStripe("POST", "products/"+w.product["start"], "metadata["+name+"]", value)
	}
	w.sets("small", withEach)
	w.sets("start", withEach)
	w.letterOfIsOver(w.acme)
	w.letterOfIsOver(w.box)
	w.acmes = w.setsUp(w.acme, "zz-acme", w.ada)
	w.his = w.setsUp(w.box, "zz-box", w.ben)
	return w
}

func (w *wayOfAll) setsUp(id, mark string, owner access.User) *sideOfAll {
	w.t.Helper()
	o := &sideOfAll{id: id, mark: mark, owner: owner, form: mark + "-all", list: mark + "-places", file: someBytes(30<<10 + len(mark))}
	w.addsWaitlist(id, confirmsWith(o.list, "Places "+mark))
	w.twentyOf(id, o.form, owner, w.o.Twenty, func(c *crm) {
		c.connects(w.newKey(o))
		w.o.everything(c, o.form, o.list, o.file)
	})
	w.anotherKey(o)
	w.must(support.HadBefore(w.main.DB(), id, theOwner))
	w.o.Forget()
	return o
}

// newKey is one more key of Twenty, for an organization.
func (w *wayOfAll) newKey(o *sideOfAll) string {
	w.keys++
	key := fmt.Sprintf("zz-made-up.key-%d.of-%s", w.keys, o.mark)
	w.o.AddKey(key)
	return key
}

// anotherKey has an organization go on with a new key. The calls with one key are a second or more apart by
// the computer's clock once there were ten (T36), which is not what these tests are about.
func (w *wayOfAll) anotherKey(o *sideOfAll) {
	w.t.Helper()
	key := w.newKey(o)
	w.in(o.id, func(s *store.Store) {
		_, err := s.DB().Exec("UPDATE connections SET api_key = ? WHERE kind = 'twenty'", key)
		w.must(err)
	})
}

// fills opens the ready-made form as somebody new and sends it, and waits until all that this begins was
// tried. It gives where they land.
func (w *wayOfAll) fills(o *sideOfAll, name, email string) (v *visitor, page answer, message string) {
	w.t.Helper()
	v, page = w.begins(o, name, email)
	w.settled()
	return v, page, w.messageOf(o, name)
}

func (w *wayOfAll) begins(o *sideOfAll, name, email string) (*visitor, answer) {
	w.t.Helper()
	w.visitors++
	typed := typedBy(name, email)
	typed.Set("message", "The price list, please. "+name)
	return fillsInThere(w.t, w, w.visitors, o.form, typed)
}

// messageOf is the id of the one message of somebody.
func (w *wayOfAll) messageOf(o *sideOfAll, name string) (id string) {
	w.t.Helper()
	w.in(o.id, func(s *store.Store) {
		id = value(w.t, s.DB(), "SELECT group_concat(id) FROM submissions WHERE form_id = ? AND is_held = 0 AND instr(data, ?) > 0", o.form, name)
	})
	if id == "" || strings.Contains(id, ",") {
		w.t.Fatalf("the messages of %s in the inbox are %q, want one", name, id)
	}
	return id
}

// went is what became of each step of a message: "done", or how it stands and why.
func (w *wayOfAll) went(o *sideOfAll, message string) (all map[string]string) {
	w.t.Helper()
	all = map[string]string{}
	w.in(o.id, func(s *store.Store) {
		for _, one := range strings.Split(value(w.t, s.DB(), "SELECT coalesce(group_concat(kind || ' ' || trim(state || ' ' || why), ';'), '') FROM runs WHERE submission_id = ?", message), ";") {
			kind, stands, _ := strings.Cut(one, " ")
			if all[kind] != "" {
				w.t.Errorf("ACT-AC48 a message has two runs of %s", kind)
			}
			all[kind] = stands
		}
	})
	return all
}

// isDone fails unless each step of a message is done but those in without, which say what is given there.
func (w *wayOfAll) isDone(item string, o *sideOfAll, message string, without map[string]string) {
	w.t.Helper()
	want := map[string]string{}
	for _, way := range theWholeWay {
		want[way] = cmp.Or(without[way], "done")
	}
	got := w.went(o, message)
	if without["freebie"] != "" { // TestAFreebieThatThePlanDoesNotHaveIsSaid has whether it says so
		delete(got, "freebie")
		delete(want, "freebie")
	}
	if !maps.Equal(got, want) {
		w.t.Errorf("%s the steps are %v, want %v", item, got, want)
	}
}

var (
	notInThePlan = map[string]string{"twenty": "left_out plan", "freebie": "left_out plan"}
	butTheThree  = []string{"email", "slack", "discord", "webhook", "waitlist"}
)

// lineAbout is the one line of an open message that has a word in it.
func lineAbout(t *testing.T, item string, h happened, word string) (line stepLine) {
	t.Helper()
	n := 0
	for _, one := range h.lines {
		if strings.Contains(strings.ToLower(one.words), word) {
			line, n = one, n+1
		}
	}
	if n != 1 {
		t.Fatalf("%s %d lines of the message are about %q, want one: %q", item, n, word, h.words)
	}
	return line
}

func (w *wayOfAll) opensMessage(o *sideOfAll, message string) happened {
	w.t.Helper()
	v := w.as(o.owner, o.id)
	return happenedOn(mainOf(must(w.t, v.get(v.root+"/admin/forms/"+o.form+"/submissions/"+message), http.StatusOK)))
}

// setUp is all that an organization has set up for its form and who got its freebie, in words.
func (w *wayOfAll) setUp(o *sideOfAll) (all string) {
	w.t.Helper()
	w.in(o.id, func(s *store.Store) {
		held, there, err := s.Connection(store.StepTwenty)
		w.must(err)
		all = fmt.Sprint(flow(w.t, s, o.form), "\n", held.Address, held.Key, there, "\n", givenBy(w.t, s, o.form), "\n",
			value(w.t, s.DB(), "SELECT coalesce(group_concat(fields), '') FROM steps WHERE form_id = ?", o.form))
	})
	return all
}

// TestThreeThingsThatAPlanLosesAndHasAgain: with them a message brings each step and the freebie.
// Without them every page says so, two steps are left out and all else is done. Nothing of what was set
// up goes, so with the plan of before the next message brings all of it again.
func TestThreeThingsThatAPlanLosesAndHasAgain(t *testing.T) { // ACT-AC48, ACT-R23, E12
	t.Parallel()
	w := newWayOfAll(t)
	o := w.acmes
	_, page, first := w.fills(o, "Ada Lovelace", "ada@visitors.example")
	w.isDone("ACT-AC48 with the three", o, first, nil)
	w.o.has("ACT-AC48 with the three", "ada@visitors.example", theWholeWay...)
	page.saysAll(t, "ACT-AC48 with the three", itsFile)
	before := w.setUp(o)
	given := newVisitor(t, w)
	ada := w.owner()
	w.becomes(w.mia, w.acme, roles.Admin)
	mia := w.as(w.mia, w.acme)

	w.sets("start", agentsAlone)
	for _, one := range []struct{ path, says string }{
		{"/twenty", noTwenty},
		{strings.TrimPrefix(ada.stepNamed(o.form, savePerson), ada.root+"/admin"), noTwenty},
		{"/forms/" + o.form + "/freebie", "A freebie is not in your plan"},
	} {
		for _, v := range []*visitor{ada, mia} {
			page := v.at(one.path)
			page.saysAll(t, "ACT-AC48", one.says)
			notice(t, page, one.says).showsPlans(t, "ACT-AC48 "+one.path, v == ada, ada.root)
		}
	}
	ada.theList(o.form).saysAll(t, "ACT-AC48", "Not in your plan")
	w.is("E12 without them there still is", w.setUp(o), before)
	w.gotIt("E12 without it", o, "Ada Lovelace")
	isDownload(t, "E12 what was given before", given.get(page.path+"/file"), itsFile, o.file)

	w.o.Forget()
	_, page, second := w.fills(o, "Grace Hopper", "grace@visitors.example")
	isPlain(t, "ACT-AC48 without the freebie", page, true)
	w.isDone("ACT-AC48 without them", o, second, notInThePlan)
	w.o.has("ACT-AC48 without them", "grace@visitors.example", butTheThree...)
	if n := len(w.o.Requests()); n != 0 {
		t.Errorf("ACT-AC48 without it Twenty was asked %d times", n)
	}
	if line := lineAbout(t, "ACT-AC48", w.opensMessage(o, second), "twenty"); line.done || line.again != nil || !lacksIt.MatchString(line.words) {
		t.Errorf("ACT-AC48 the message says %q (done: %v, a button: %v), want that it is not in the plan", line.words, line.done, line.again != nil)
	}

	w.sets("start", withEach)
	for range 2 {
		w.passes(25 * time.Hour)
		w.behind.Round(context.Background())
		w.settled()
	}
	w.isDone("E12 with them again", o, second, notInThePlan)
	w.o.has("E12 with them again", "grace@visitors.example", butTheThree...)
	_, page, third := w.fills(o, "Mary Somerville", "mary@visitors.example")
	page.saysAll(t, "ACT-AC48 with them again", itsFile)
	w.isDone("ACT-AC48 with them again", o, third, nil)
	w.o.has("ACT-AC48 with them again", "mary@visitors.example", theWholeWay...)
	w.is("ACT-AC48 with them again there is", w.setUp(o), before)
	w.gotIt("ACT-AC48 with them again", o, "Ada Lovelace", "Mary Somerville")
}

// gotIt fails unless "Who got it" names these, and nobody else.
func (w *wayOfAll) gotIt(item string, o *sideOfAll, names ...string) {
	w.t.Helper()
	lines := linesOn(w.as(o.owner, o.id).at("/forms/" + o.form + "/freebie/recipients"))
	for _, name := range names {
		lineFor(w.t, item, lines, name)
	}
	if len(lines) != len(names) {
		w.t.Errorf("%s the page says that %d people got it, want %q", item, len(lines), names)
	}
}

// TestAFreebieThatThePlanDoesNotHaveIsSaid of the message that came without it, to its owner and to an
// agent, as it is of Twenty.
func TestAFreebieThatThePlanDoesNotHaveIsSaid(t *testing.T) { // ACT-AC48, E12
	t.Parallel()
	w := newWayOfAll(t)
	o := w.acmes
	w.sets("start", agentsAlone)
	_, _, message := w.fills(o, "Grace Hopper", "grace@visitors.example")
	if stands := w.went(o, message)["freebie"]; stands != "left_out plan" {
		t.Errorf("E12 the freebie of the message is %q, want it left out for the plan", stands)
	}
	said := w.asks(w.token(w.ada, w.acme), "get_submission", map[string]any{"submission_id": message})
	if n := len(lacksIt.FindAllString(said, -1)); n != 2 {
		t.Errorf("ACT-AC48 an agent is told %d times that something is not in the plan, want of Twenty and of the freebie: %.900s", n, said)
	}
	saysTheWay(t, "ACT-AC48", w.opensMessage(o, message), map[string]string{"twenty": lacksIt.String(), "freebie": lacksIt.String()})
}

// TestTheFormwardNameGoesByThePlanToo, on the page of thanks and in the emails that a whole message brings:
// off as its owner chose, there again while the plan has no such thing, and off again without a click.
//
// until T44: the page of the switch and the name itself come with it. What each place says is tested there.
func TestTheFormwardNameGoesByThePlanToo(t *testing.T) { // ACT-AC48, E12
	t.Parallel()
	const branding, name, notIn = "/settings/branding", "Made with Formward", "Taking the name off is not in your plan"
	w := newWayOfAll(t)
	o, ada := w.acmes, w.owner()
	page := ada.at(branding)
	at := slices.IndexFunc(buttonsOf(mainOf(page)), func(one string) bool { return strings.Contains(one, name) })
	if at < 0 {
		t.Fatalf("ACT-AC48 %s has the buttons %q, want the switch of the name", page.path, buttonsOf(mainOf(page)))
	}
	must(t, ada.lands(ada.press(page, buttonsOf(mainOf(page))[at], nil)), http.StatusOK)
	shows := func(when, who string, want int) {
		t.Helper()
		_, thanks, _ := w.fills(o, "Elif "+when, who)
		w.is("ACT-AC48 "+when+" the page of thanks has the name", fmt.Sprint(strings.Count(thanks.words, name)), fmt.Sprint(want))
		letters := lettersTo(w.o.box, who)
		if len(letters) == 0 {
			t.Errorf("ACT-AC48 %s there is no email to the visitor", when)
		}
		for _, m := range letters {
			w.is("ACT-AC48 "+when+" an email to the visitor has the name", fmt.Sprint(strings.Count(m.Open(t).Text, name)), fmt.Sprint(want))
		}
	}
	shows("switched off", "elif-1-x@visitors.example", 0)
	w.sets("start", agentsAlone)
	notice(t, ada.at(branding), notIn).showsPlans(t, "ACT-AC48 "+branding, true, ada.root)
	shows("without it in the plan", "elif-2-x@visitors.example", 1)
	w.sets("start", withEach)
	shows("with it again", "elif-3-x@visitors.example", 0)
}

// stepNamed is the address of the page of a step of a form, by its title in the list.
func (v *visitor) stepNamed(form, title string) string {
	v.t.Helper()
	page := v.theList(form)
	for _, one := range listOf(page) {
		if one.title == title {
			return one.at
		}
	}
	v.t.Fatalf("the list of %s has no step %q: %.600s", form, title, page.reads())
	return ""
}

// TestTwoOrganizationsWithTheSameVisitor: the plan of one has the three, that of the other has not, and
// somebody writes to both at once. Each gives what its own plan says, and nothing at the one tells what
// the other gave.
func TestTwoOrganizationsWithTheSameVisitor(t *testing.T) { // ACT-AC48, ORG-AC9
	t.Parallel()
	w := newWayOfAll(t)
	const who = "ada@visitors.example"
	w.must(w.main.PutOnPlan(w.acme, w.product["small"]))
	w.sets("start", agentsAlone)
	// Neither waits for what the other begins.
	_, ours := w.begins(w.acmes, "Ada for zz-acme", who)
	_, theirs := w.begins(w.his, "Ada for zz-box", who)
	w.settled()
	w.isDone("ACT-AC48 where the plan has the three", w.acmes, w.messageOf(w.acmes, "Ada for"), nil)
	w.isDone("ACT-AC48 where it has not", w.his, w.messageOf(w.his, "Ada for"), notInThePlan)
	ours.saysAll(t, "ACT-AC48 where the plan has the freebie", itsFile)
	isPlain(t, "ACT-AC48 where the plan has no freebie", theirs, true)
	came := w.o.reached(who)
	for _, way := range theWholeWay {
		want := 2 // of each organization one
		if notInThePlan[way] != "" {
			want = 1
		}
		if len(came[way]) != want {
			t.Errorf("ACT-AC48 by %s there are %d, want %d: %.300q", way, len(came[way]), want, came[way])
		}
	}
	key := freebieKeyOf(t, "ACT-AC48", ours.path)
	if all := strings.Join(came["freebie"], ""); !strings.Contains(all, "/f/"+w.acmes.form+"/thanks/") {
		t.Errorf("ACT-AC48 the email with the freebie is not of Acme's form: %q", all)
	}
	if all := strings.Join(came["twenty"], ""); !strings.Contains(all, "Ada for zz-acme") || strings.Contains(all, "zz-box") {
		t.Errorf("ACT-AC48 Twenty has %q, want the message to Acme", all)
	}
	for _, side := range [][2]*sideOfAll{{w.acmes, w.his}, {w.his, w.acmes}} {
		o, other := side[0], side[1]
		v := w.as(o.owner, o.id)
		message := w.messageOf(o, "Ada for")
		for what, text := range map[string]string{
			"the message":         v.at("/forms/" + o.form + "/submissions/" + message).body,
			"the inbox":           v.at("/forms/" + o.form).body,
			"who got the freebie": v.at("/forms/" + o.form + "/freebie/recipients").body,
			"the waitlist":        v.at("/waitlists/" + o.list).body,
			"an agent's answer":   w.asks(w.token(o.owner, o.id), "get_submission", map[string]any{"submission_id": message}),
		} {
			if !strings.Contains(text, o.form) && !strings.Contains(text, o.list) {
				t.Errorf("ACT-AC48 to %s %s is not of its own form: %.300s", o.mark, what, text)
			}
			for _, not := range []string{other.mark, other.id, key} {
				if strings.Contains(text, not) && (not != key || o == w.his) {
					t.Errorf("ACT-AC48 to %s %s has %q in it, which is the other's", o.mark, what, not)
				}
			}
		}
	}
	w.gotIt("ACT-AC48 where the plan has it", w.acmes, "Ada for")
	w.gotIt("ACT-AC48 where the plan has none", w.his)
}

// ---- all of it, on the service ----

// TestAMessageGoesAllTheWayOnTheService: from the ready-made form on another site through each kind of step
// to the freebie. The message shows each, and what is counted of the month is what went out.
func TestAMessageGoesAllTheWayOnTheService(t *testing.T) { // ACT-AC48, R23, PAY-AC18
	t.Parallel()
	w := newWayOfAll(t)
	o := w.acmes
	const who = "elif@visitors.example"
	used, had := w.emails(), len(w.o.box.Got())
	v, page, message := w.fills(o, "Elif Demir", who)
	w.o.has("ACT-AC48", who, theWholeWay...)
	w.isDone("ACT-AC48", o, message, nil)
	saysTheWay(t, "ACT-AC48", w.opensMessage(o, message), nil)
	page = v.get(page.path)
	page.saysAll(t, "ACT-AC48", hereItIs, itsFile, alsoSent+who)
	isDownload(t, "ACT-AC48 from the page", v.get(page.path+"/file"), itsFile, o.file)
	for _, m := range w.o.box.Got() {
		if e := m.Open(t); m.To[0] == who && strings.Contains(e.Text, "/thanks/") {
			givesTheFile(t, w, "ACT-AC48 from the email", e, itsFile, o.file)
		}
	}
	w.in(o.id, func(s *store.Store) {
		if got := peopleOf(t, s, o.list); !slices.Equal(got, []string{"1 " + who + " Elif Demir"}) {
			t.Errorf("ACT-AC48 on the waitlist there are %q", got)
		}
	})
	w.countsWhatWent("PAY-AC18", used, had)
}

// emails is how many of Acme's are counted this month.
func (w *wayOfAll) emails() int {
	w.t.Helper()
	n, err := w.main.EmailsUsed(w.acme)
	w.must(err)
	return n
}

// countsWhatWent fails unless three emails went out since then, and as many are counted: to the owner, that
// the person is on the list, and the freebie.
func (w *wayOfAll) countsWhatWent(item string, used, had int) {
	w.t.Helper()
	if counted, went := w.emails()-used, len(w.o.box.Got())-had; counted != went || went != 3 {
		w.t.Errorf("%s %d emails went out and %d are counted, want three", item, went, counted)
	}
}

// TestOneSideIsAwayWhileAllElseIsDone: its step alone fails, says so and has the one button, which does it
// and nothing else. Whoever then leaves the waitlist with one click gets no more of its emails, and still
// has their freebie. (Without the mail server three of the ways fail: happened_again_test.go.)
func TestOneSideIsAwayWhileAllElseIsDone(t *testing.T) { // ACT-AC48, ACT-R6, ACT-AC13, ACT-AC45
	t.Parallel()
	for _, away := range []string{"slack", "discord", "webhook", "twenty"} {
		t.Run(away, func(t *testing.T) {
			t.Parallel()
			w := newWayOfAll(t)
			o := w.acmes
			const who = "elif@visitors.example"
			others := slices.DeleteFunc(slices.Clone(theWholeWay), func(way string) bool { return way == away })
			w.o.answers(away, http.StatusNotFound)
			v, page, message := w.fills(o, "Elif Demir", who)
			for n := 0; strings.HasPrefix(w.went(o, message)[away], "waits"); n++ { // of some it is tried once more
				if n == 6 {
					t.Fatalf("ACT-AC48 after two days the step is %q", w.went(o, message)[away])
				}
				w.passes(8 * time.Hour)
				w.behind.Round(context.Background())
				w.settled()
			}
			w.o.has("ACT-AC48 with "+away+" away", who, others...)
			if stands := w.went(o, message)[away]; !strings.HasPrefix(stands, "failed") {
				t.Errorf("ACT-AC48 with %s away its step is %q, want that it failed", away, stands)
			}
			h := w.opensMessage(o, message)
			saysTheWay(t, "ACT-AC48", h, map[string]string{away: hasFailedWords.String()})
			at := slices.Index(theWholeWay, away)
			for n, way := range theWholeWay {
				if line := h.lineOf(t, "ACT-AC48", n+1, len(theWholeWay)); (line.again != nil) != (n == at) {
					t.Errorf("ACT-AC48 with %s away the line of %s has a button: %v", away, way, line.again != nil)
				}
			}
			ada := w.owner()
			if button := missedIn(ada.at("/twenty")); (button != "") != (away == "twenty") {
				t.Errorf("ACT-AC48 with %s away the page of Twenty has the button %q", away, button)
			}
			for n, one := range listOf(ada.theList(o.form)) {
				if failed := hasFailedWords.MatchString(one.part.reads()); failed != (n == at) {
					t.Errorf("ACT-AC48 with %s away the page of the form's steps says of %q %q", away, one.title, one.part.reads())
				}
			}

			w.o.answers(away, 0)
			w.passes(2 * time.Minute)
			again := h.lineOf(t, "ACT-AC13", at+1, len(theWholeWay)).again
			if again == nil {
				t.Fatal("ACT-AC13 the step that failed has no button")
			}
			must(t, ada.lands(ada.post(again.action, again.values)), http.StatusOK)
			w.settled()
			w.o.has("ACT-AC13 tried again", who, theWholeWay...)
			w.isDone("ACT-AC13 tried again", o, message, nil)

			w.in(o.id, func(s *store.Store) {
				_, err := s.TakeEntry(store.WaitlistEntry{ID: "zz-stays", WaitlistID: o.list, Email: "stays@visitors.example", RawData: "{}", CreatedAt: w.now()}, store.NoLimit())
				w.must(err)
			})
			var link string
			w.in(o.id, func(s *store.Store) { link = leaveLink(t, s, o.list, who) })
			all := lettersTo(w.o.box, who)
			if !slices.ContainsFunc(all, func(m postbox.Mail) bool { return strings.Contains(m.Open(t).Text, w.site+link) }) {
				t.Errorf("ACT-R20 none of the %d emails to the person has their way out", len(all))
			}
			leavesByMail(t, "ACT-AC44", w, link)
			had := len(all)
			must(t, sendsLetter(t, ada, ada.at("/waitlists/"+o.list+"/broadcast"), url.Values{"subject": {"zz-doors"}, "body": {"They are open."}}), http.StatusFound)
			w.behind.SendMail(context.Background())
			mailTo(t, w.o.box, "stays@visitors.example", 1)
			w.settled()
			if n := len(lettersTo(w.o.box, who)); n != had {
				t.Errorf("ACT-AC45 whoever left gets %d more emails, want none", n-had)
			}
			isDownload(t, "ACT-AC48 whoever left the list still has the freebie", v.get(page.path+"/file"), itsFile, o.file)
		})
	}
}

// hasFailedWords are of a step that failed, on its message and in the list of its form.
var hasFailedWords = regexp.MustCompile(`(?i)\bnot (?:sent|posted|saved)\b|\bfail`)

// ---- the plan changes meanwhile ----

// TestNothingIsHalfDoneWhenThePlanLosesTheThree, at whichever request to Twenty it does: that person is
// there with their note, or not at all, and what comes after it is left out for the plan. Nothing fails.
func TestNothingIsHalfDoneWhenThePlanLosesTheThree(t *testing.T) { // ACT-AC48, E12
	t.Parallel()
	w := newWayOfAll(t)
	o := w.acmes
	const most = 30
	n := 1
	for ; n <= most; n++ {
		who, name := fmt.Sprintf("elif-%d-x@visitors.example", n), fmt.Sprintf("Elif Demir%d.", n)
		g, asked := newGate(t), new(atomic.Int64)
		w.o.meets("twenty", func(string) {
			if asked.Add(1) == int64(n) {
				g.wait()
			}
		})
		_, page := w.begins(o, name, who)
		message := w.messageOf(o, name)
		support.Comes(t, fmt.Sprintf("request %d to Twenty, or the end of that step", n), func() (any, bool) {
			stands := w.went(o, message)["twenty"]
			return stands, g.came.Load() == 1 || stands == "done"
		})
		w.sets("start", agentsAlone)
		g.letGo()
		w.settled()
		w.o.meets("twenty", nil)
		went, came := w.went(o, message), w.o.reached(who)
		where := fmt.Sprintf("ACT-AC48 the plan loses them at request %d to Twenty:", n)
		for _, way := range theWholeWay {
			stands := went[way]
			if stands != "done" && (stands != "left_out plan" || notInThePlan[way] == "") {
				t.Errorf("%s the step %s is %q, want it done, or left out for the plan", where, way, stands)
			}
			if want := map[bool]int{true: 1}[stands == "done"]; len(came[way]) != want {
				t.Errorf("%s the step %s is %q, and of it came %d", where, way, stands, len(came[way]))
			}
		}
		if g.came.Load() == 1 && went["freebie"] != "left_out plan" {
			t.Errorf("%s the freebie's email, whose turn is after Twenty's, is %q, want it left out for the plan", where, went["freebie"])
		}
		people := 0
		for _, one := range w.o.Live(twentytest.People) {
			if one.Text("emails.primaryEmail") == who {
				people++
			}
		}
		if people != len(came["twenty"]) {
			t.Errorf("%s in Twenty there are %d of the person and %d notes of theirs", where, people, len(came["twenty"]))
		}
		// The page was given while the plan had it, and holds.
		isDownload(t, where+" the freebie of the page", newVisitor(t, w).get(page.path+"/file"), itsFile, o.file)
		w.sets("start", withEach)
		w.passes(2 * time.Minute)
		w.anotherKey(o)
		if asked.Load() < int64(n) {
			break
		}
	}
	if n < 4 || n > most {
		t.Errorf("ACT-AC48 the plan lost them at %d requests, so this tests little", n-1)
	}
}

// TestAnEmailAndADownloadAreWholeWhenThePlanLosesTheThree: the email that is being handed over arrives and
// is counted, and a file that somebody is taking comes to its end.
func TestAnEmailAndADownloadAreWholeWhenThePlanLosesTheThree(t *testing.T) { // ACT-AC48, E12, PAY-AC18
	t.Parallel()
	w := newWayOfAll(t)
	o := w.acmes
	large := someBytes(tenMegabytes)
	w.hosted.gives(o.id, o.form, itsFile, large)
	g := newGate(t)
	w.o.meets("mail", func(text string) {
		if strings.Contains(text, "/thanks/") {
			g.wait()
		}
	})
	used, had := w.emails(), len(w.o.box.Got())
	_, page := w.begins(o, "Elif Demir", "elif@visitors.example")
	support.Comes(t, "the email with the freebie to be handed over", func() (any, bool) { return g.came.Load(), g.came.Load() == 1 })
	srv := httptest.NewServer(w)
	t.Cleanup(srv.Close)
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	w.must(err)
	d := asksForFile(t, conn, page.path+"/file", "2001:db8:47::1")
	d.isUnderWay("the file on the page")

	w.sets("start", agentsAlone)
	g.letGo()
	w.settled()
	got, err := d.rest()
	w.must(err)
	isDownload(t, "ACT-AC48 the file that was under way", got, itsFile, large)
	w.isDone("ACT-AC48", o, w.messageOf(o, "Elif Demir"), nil)
	w.o.has("ACT-AC48", "elif@visitors.example", theWholeWay...)
	w.countsWhatWent("PAY-AC18", used, had)
}

// ---- after an update ----

//go:embed testdata/hosted-phase-3/service.sql
var servicePhase3 string

//go:embed testdata/hosted-phase-3/organization.sql
var organizationPhase3 string

// asPhase3 makes a data file of the service one that the version before had: its tables, made by its own
// statements (read from its own files), with all that they have a column for.
func asPhase3(t *testing.T, path, schema string, then ...string) {
	t.Helper()
	db, err := support.Open(path + ".old")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	does := func(statement string, with ...any) {
		t.Helper()
		if _, err := db.Exec(statement, with...); err != nil {
			t.Fatalf("%.200s: %v", statement, err)
		}
	}
	tables, rules, _ := strings.Cut(schema, "CREATE TRIGGER")
	does("PRAGMA foreign_keys = OFF")
	does(tables)
	does("ATTACH ? AS today", path)
	for _, table := range strings.Split(value(t, db, "SELECT group_concat(name) FROM main.sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name NOT LIKE '%_fts%'"), ",") {
		both := value(t, db, "SELECT coalesce(group_concat(name), '') FROM pragma_table_info(?, 'main') WHERE name IN (SELECT name FROM pragma_table_info(?, 'today'))", table, table)
		if both == "" {
			t.Fatalf("today there is nothing of the table %s", table)
		}
		does("INSERT OR REPLACE INTO main." + table + " (" + both + ") SELECT " + both + " FROM today." + table)
	}
	for _, number := range []string{"application_id", "user_version"} { // which say whose file it is
		does("PRAGMA main." + number + " = " + value(t, db, "PRAGMA today."+number))
	}
	does("DETACH today")
	if strings.Contains(tables, "submissions_fts") {
		does("INSERT INTO submissions_fts(submissions_fts) VALUES ('rebuild')")
	}
	if rules != "" {
		does("CREATE TRIGGER" + rules)
	}
	for _, one := range then {
		does(one)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for _, end := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(path + end); err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
	}
	if err := os.Rename(path+".old", path); err != nil {
		t.Fatal(err)
	}
}

// ends stops the service whole, with its main database.
func (c *counter) ends() {
	c.t.Helper()
	c.work.Stop()
	c.settled()
	c.must(c.orgs.Close())
	c.must(c.main.Close())
}

// beginsAnew is the next start of the program on the folder. It has not asked Stripe yet.
func (c *counter) beginsAnew(change func(*hostedDeps)) {
	c.t.Helper()
	main, err := service.Open(c.dir)
	c.must(err)
	c.main = main
	c.main.Now, c.work = c.now, new(underway.Work)
	c.starts(func(d *hostedDeps) { c.asBefore(d); change(d) })
}

// TestTheServiceIsUpdatedWithWhatTheVersionBeforeLeft: it starts, whoever pays keeps their plan, its limits
// and its price, and each form does what it did. The products in Stripe say nothing of the three, so nobody
// has them until they are set there, and then without a restart.
func TestTheServiceIsUpdatedWithWhatTheVersionBeforeLeft(t *testing.T) { // ACT-AC48, ACT-AC8, design §3, E72
	t.Parallel()
	o := newBeyond(t)
	more := func(d *hostedDeps) {
		d.guard = o.Guard()
		d.sendsTo(o.box)
	}
	c := aPayerAt(t, midMarch(), more, "big")
	c.except(c.box, plan.Change{Forms: number(12)})
	c.addsForm(c.acme, store.Form{ID: "old", Name: "Old"})
	c.must(support.HadBefore(c.main.DB(), c.acme, theOwner))
	c.letterOfIsOver(c.acme) // the plan of the other has no emails, so its letter waits over the update
	stands := func() string {
		c.t.Helper()
		var all []string
		for id, who := range map[string]access.User{c.acme: c.ada, c.box: c.ben} {
			may, err := c.main.InForce(id)
			c.must(err)
			all = append(all, fmt.Sprintf("%s has %+v, and its page says %s", c.markOf(id), may, mainOf(plainly(c.as(who, id).at("/plan"))).words))
		}
		slices.Sort(all)
		now, next, at := c.stands()
		return strings.Join(append(all, fmt.Sprint("Stripe has ", now, next, at, c.paidAll())), "\n")
	}
	before := stands()

	c.ends()
	asPhase3(t, filepath.Join(c.dir, "service.db"), servicePhase3)
	asPhase3(t, c.file(c.box), organizationPhase3)
	asPhase3(t, c.file(c.acme), organizationPhase3,
		"UPDATE forms SET email_to = '"+theOwner+"', webhook_url = '"+o.at["slack"]+"', webhook_format = 'slack', redirect = 'https://shop.example/thanks' WHERE id = 'old'")
	for start := range 2 {
		if start > 0 {
			c.ends()
		}
		c.beginsAnew(more)
		c.is("ACT-R23 before Stripe is asked, of what is on or off Acme has", c.hasNow(c.acme), "agents")
		c.takesOver()
		c.is(fmt.Sprintf("ACT-AC48 after start %d", start+1), stands(), before)
		c.is("ACT-R23 of what is on or off Acme has", c.hasNow(c.acme), "agents")
		c.in(c.acme, func(s *store.Store) {
			c.is("ACT-AC8 the steps of a form are", flow(t, s, "old"), "email "+theOwner+", slack "+o.at["slack"]+", page https://shop.example/thanks")
		})
	}
	a := writes(t, c, 1, "/f/old", chrome, typedBy("Elif Demir", "elif@visitors.example").Encode())
	c.settled()
	if a.status != http.StatusFound || a.to != "https://shop.example/thanks" {
		t.Errorf("ACT-AC8 the visitor is answered %d, to %q", a.status, a.to)
	}
	o.has("ACT-AC8", "elif@visitors.example", "email", "slack")

	ada := c.owner()
	ada.at("/twenty").saysAll(t, "ACT-AC48", noTwenty)
	c.sets("big", withEach)
	c.is("ACT-AC48 once they are set in Stripe Acme has", c.hasNow(c.acme), every)
	page := ada.at("/twenty")
	page.saysNone(t, "ACT-AC48", noTwenty)
	if page.buttonOf(connectIt) == nil {
		t.Errorf("ACT-AC48 once Twenty is set in Stripe it can't be connected: %.600s", mainOf(page).reads())
	}
}
