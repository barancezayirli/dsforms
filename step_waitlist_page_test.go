package main

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

// The page of a step that puts people on a waitlist (T37 of phase 4; AC2, AC3, R11; drawn in
// planning/design/batch-3, form.action.waitlist). What each kind's page has in common is in
// form_steps_test.go, which walks through theKinds. That there is no waitlist yet, that one is gone
// and that an id is of none was not drawn: these tests ask for what the page has to say.

const (
	joinsHint   = "The person gets a position, and that list's confirmation email."
	listIsGone  = "This waitlist is gone. Choose another"
	theWaitlist = "Waitlist" // the label of the field
	// looksFailing is the tag in the list of a step that does not work (form.actions.failing).
	looksFailing = "failing"
)

var noListYet = regexp.MustCompile(`(?i)\bno waitlists? yet\b`)

// offers are the waitlists that the page of a step has to choose from: each id with its name.
func offers(page answer) map[string]string {
	all := map[string]string{}
	_, field, _ := strings.Cut(plainly(page).body, "<select")
	field, _, _ = strings.Cut(field, "</select")
	for _, one := range strings.Split(field, "<option")[1:] {
		one, _, _ = strings.Cut("<option"+one, "</option")
		els, name := readHTML(one + "</option>")
		if id := els[0].attr("value"); id != "" {
			all[id] = name
		}
	}
	return all
}

// leadsToANewOne fails unless a page says that there is no waitlist, leads to where one is made, and has
// nothing to save.
func leadsToANewOne(t *testing.T, item string, page answer, root string) {
	t.Helper()
	inside := mainOf(page)
	if page.status != http.StatusOK || !noListYet.MatchString(page.reads()) {
		t.Errorf("%s without a waitlist the page (%d) says %.400q, want that there is none yet", item, page.status, inside.words)
	}
	leads := false
	for _, el := range inside.elements {
		leads = leads || el.name == "a" && el.attr("href") == root+"/admin/waitlists/new"
	}
	if !leads || page.buttonOf(saveAction) != nil {
		t.Errorf("%s without a waitlist the page leads to a new one: %v, and has something to save: %v", item, leads, page.buttonOf(saveAction) != nil)
	}
}

// TestAWaitlistIsChosenByItsName, on the page as it is drawn, and stands in the list by the name that
// it has now.
func TestAWaitlistIsChosenByItsName(t *testing.T) { // ACT-AC2, ACT-AC3, ACT-R11, form.action.waitlist
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	names := map[string]string{"w1": "Workshop places", "w2": "Spring open day 2027", "w3": `Tea & <b>"cake"</b>`}
	for id, name := range names {
		aWaitlist(t, s, id, name, 0)
	}
	page := v.adds("f1", kindNamed(store.StepWaitlist))
	page.saysAll(t, "form.action.waitlist", "Add to a waitlist", "All actions", joinsHint, saveAction)
	if page.buttonOf(sendATest) != nil {
		t.Error("E64 the page of a waitlist has a test")
	}
	if got := offers(page); !maps.Equal(got, names) {
		t.Errorf("form.action.waitlist these are to choose from: %q, want %q", got, names)
	}
	done := v.lands(v.press(page, saveAction, typing{theWaitlist: "w2"}))
	if got := flow(t, s, "f1"); got != "waitlist w2" || !strings.Contains(notices(done), "Saved.") {
		t.Fatalf("ACT-R11 the second is chosen: the steps are %q, and the page says %q", got, notices(done))
	}
	row := v.stepAt(done, 1)
	if row.title != "Add to a waitlist" || row.says != names["w2"] || !row.on {
		t.Errorf("ACT-AC1 the list shows %q, %q (on: %v), want the waitlist by its name", row.title, row.says, row.on)
	}
	for _, next := range []string{"w3", "w1"} {
		open := v.opensStep("f1", 1)
		if got := offers(open); !maps.Equal(got, names) {
			t.Errorf("ACT-AC3 of a step that is there these are to choose from: %q, want %q", got, names)
		}
		v.lands(v.press(open, saveAction, typing{theWaitlist: next}))
		if got := flow(t, s, "f1"); got != "waitlist "+next {
			t.Errorf("ACT-R11 %s is chosen instead, and the steps are %q", next, got)
		}
		if got, wrong := stands(t, v.opensStep("f1", 1), theWaitlist); got != next || wrong {
			t.Errorf("ACT-AC3 opened again %q is chosen (marked as wrong: %v), want %s", got, wrong, next)
		}
	}
	if _, err := s.DB().Exec("UPDATE waitlists SET name = 'Autumn' WHERE id = 'w1'"); err != nil {
		t.Fatal(err)
	}
	if says := v.stepAt(v.theList("f1"), 1).says; says != "Autumn" {
		t.Errorf("ACT-AC1 the waitlist is called Autumn now, and the list says %q", says)
	}
	// It has no test, so none is made, and none is saved in its place.
	before := flow(t, s, "f1")
	if a := v.post("/admin/forms/f1/after/new/waitlist", url.Values{"target": {"w2"}, "do": {"test"}}); a.status != http.StatusOK || flow(t, s, "f1") != before {
		t.Errorf("E64 a test of a waitlist is answered %d, and the steps are %q, were %q", a.status, flow(t, s, "f1"), before)
	}
	if got := everythingOf(t, s, "w2"); got != "" {
		t.Errorf("E64 a test puts somebody on the list: %s", got)
	}
}

// TestWithoutAWaitlistThePageLeadsToMakingOne. The kind is offered all the same, and once there is
// one it can be chosen.
func TestWithoutAWaitlistThePageLeadsToMakingOne(t *testing.T) { // ACT-AC2, ACT-R11, default
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	kind := kindNamed(store.StepWaitlist)
	page := v.adds("f1", kind)
	page.saysAll(t, "ACT-AC2", kind.pick, "All actions")
	leadsToANewOne(t, "ACT-AC2", page, "")
	for what, target := range map[string]string{"nothing": "", "an id of none": "zz-none", "a name": "Workshop places"} {
		a := plainly(v.post("/admin/forms/f1/after/new/waitlist", url.Values{"target": {target}}))
		if got := flow(t, s, "f1"); got != "" || strings.Contains(notices(a), "Saved.") {
			t.Fatalf("ACT-R11 %s is sent: the steps are %q, and the page says %q", what, got, notices(a))
		}
		leadsToANewOne(t, "ACT-R11 "+what+" is sent:", a, "")
	}
	made := v.lands(v.post("/admin/waitlists/new", url.Values{"name": {"Workshop places"}}))
	if made.status != http.StatusOK {
		t.Fatalf("a waitlist is made, and it is answered %d", made.status)
	}
	page = v.adds("f1", kind)
	if noListYet.MatchString(page.words) || !slices.Equal(slices.Collect(maps.Values(offers(page))), []string{"Workshop places"}) {
		t.Errorf("ACT-AC2 once there is one these are to choose from: %q", offers(page))
	}
}

// TestAWaitlistThatThereIsNotIsRefusedAtItsField, of a new step and of one that is there, whether it
// never was, is a name, or was deleted since the page was opened. Nothing is saved.
func TestAWaitlistThatThereIsNotIsRefusedAtItsField(t *testing.T) { // ACT-AC3, ACT-R11, default
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	aWaitlist(t, s, "w1", "Workshop places", 0)
	aWaitlist(t, s, "w2", "Spring open day", 0)
	ofSteps(t, s, "f1", "waitlist w1")
	pages := map[string]answer{"a new step": v.adds("f1", kindNamed(store.StepWaitlist)), "a step that is there": v.opensStep("f1", 1)}
	if err := s.DeleteWaitlist("w2"); err != nil {
		t.Fatal(err)
	}
	for of, page := range pages {
		for what, target := range map[string]string{"nothing": "", "blanks": "  ", "one that never was": "zz-never", "a name": "Workshop places", "one deleted since": "w2", "an address": "https://crm.example/in"} {
			where := "ACT-AC3 " + of + ", " + what
			a := plainly(v.press(page, saveAction, typing{theWaitlist: target}))
			if got := flow(t, s, "f1"); got != "waitlist w1" {
				t.Fatalf("%s: the steps are %q, want them as they were", where, got)
			}
			if a.status != http.StatusOK || strings.Contains(notices(a), "Saved.") {
				t.Errorf("%s: it is answered %d and says %q", where, a.status, notices(a))
				continue
			}
			if _, wrong := stands(t, a, theWaitlist); !wrong || reasonAt(a) == "" {
				t.Errorf("%s: the field is marked as wrong: %v, and under it stands %q", where, wrong, reasonAt(a))
			}
			if at := slices.IndexFunc(a.elements, func(el element) bool { return el.attr("aria-invalid") == "true" }); at < 0 || !a.elements[at].has("autofocus") {
				t.Errorf("%s: the field that is wrong does not have the focus", where)
			}
			if got := offers(a); len(got) != 1 || got["w1"] == "" {
				t.Errorf("%s: these are to choose from now: %q, want what is there", where, got)
			}
		}
	}
}

// TestAStepSaysThatItsWaitlistIsGone, on its page and in the list. Pressing "Save action" there
// without choosing takes no other list in its place.
func TestAStepSaysThatItsWaitlistIsGone(t *testing.T) { // ACT-R11, ACT-AC3, default
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	aWaitlist(t, s, "w1", "Workshop places", 3)
	aWaitlist(t, s, "w2", "Spring open day", 3)
	ofSteps(t, s, "f1", "waitlist w1")
	v.lands(v.post("/admin/waitlists/w1/delete", nil))

	row := v.stepAt(v.theList("f1"), 1)
	if row.title != "Add to a waitlist" || !strings.Contains(row.says, "gone") || strings.Contains(row.part.words, "Spring") {
		t.Errorf("ACT-R11 the list shows %q, %q, want that its waitlist is gone", row.title, row.says)
	}
	page := v.opensStep("f1", 1)
	if !strings.Contains(page.reads(), listIsGone) {
		t.Errorf("ACT-R11 the page of the step says %.500q, want %q", mainOf(page).words, listIsGone)
	}
	if got := offers(page); !maps.Equal(got, map[string]string{"w2": "Spring open day"}) {
		t.Errorf("ACT-R11 these are to choose from: %q, want the one that is left", got)
	}
	a := plainly(v.press(page, saveAction, nil))
	if got := flow(t, s, "f1"); got != "waitlist w1" || strings.Contains(notices(a), "Saved.") {
		t.Fatalf("ACT-R11 nothing is chosen and it is saved: the steps are %q, and the page says %q", got, notices(a))
	}
	if _, wrong := stands(t, a, theWaitlist); !wrong {
		t.Error("ACT-AC3 nothing is chosen and it is saved: the field is not marked as wrong")
	}
	v.lands(v.press(page, saveAction, typing{theWaitlist: "w2"}))
	if got := flow(t, s, "f1"); got != "waitlist w2" {
		t.Errorf("ACT-R11 the other is chosen, and the steps are %q", got)
	}
	v.lands(v.post("/admin/waitlists/w2/delete", nil))
	page = v.opensStep("f1", 1)
	if !strings.Contains(page.reads(), "This waitlist is gone") {
		t.Errorf("ACT-R11 with no waitlist left the page says %.500q", mainOf(page).words)
	}
	if !strings.Contains(mainOf(page).body, `href="/admin/waitlists/new"`) {
		t.Errorf("ACT-R11 with no waitlist left the page does not lead to a new one: %.500q", mainOf(page).words)
	}
	if page.buttonOf("Remove") == nil {
		t.Error("ACT-R3 a step whose waitlist is gone can't be removed on its page")
	}
}

// TestAStepWhoseWaitlistIsGoneLooksLikeOneThatFails in the list, on or beside others, until another is
// chosen. What can't be read is not said to be gone.
func TestAStepWhoseWaitlistIsGoneLooksLikeOneThatFails(t *testing.T) { // ACT-R11, ACT-AC1, S9 of the QA round
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	aWaitlist(t, s, "w1", "Workshop places", 3)
	aWaitlist(t, s, "w2", "Spring open day", 3)
	ofSteps(t, s, "f1", "waitlist w1", "waitlist w2")
	stand := func(when, first string, fails bool) {
		t.Helper()
		page := v.theList("f1")
		for n, want := range []struct {
			says  string
			fails bool
		}{{first, fails}, {"Spring open day", false}} {
			if row := v.stepAt(page, n+1); row.says != want.says || slices.Contains(row.tags, looksFailing) != want.fails {
				t.Errorf("S9 %s step %d says %q with the tags %q, want %q (failing: %v)", when, n+1, row.says, row.tags, want.says, want.fails)
			}
		}
	}
	stand("with both there", "Workshop places", false)
	if err := s.DeleteWaitlist("w1"); err != nil {
		t.Fatal(err)
	}
	stand("with one gone", "This waitlist is gone", true)
	v.lands(v.press(v.opensStep("f1", 1), saveAction, typing{theWaitlist: "w2"}))
	stand("with another chosen", "Spring open day", false)
	if _, err := s.DB().Exec("ALTER TABLE waitlists RENAME TO away"); err != nil {
		t.Fatal(err)
	}
	for n, row := range listOf(v.theList("f1")) {
		if strings.Contains(row.says, "gone") || slices.Contains(row.tags, looksFailing) {
			t.Errorf("S9 the waitlists can't be read, and step %d says %q with the tags %q", n+1, row.says, row.tags)
		}
	}
}

// TestAStepThatIsOffIsNotSaidToFail: whatever is wrong with it, nothing is sent there. It is said to
// fail once it is on again.
func TestAStepThatIsOffIsNotSaidToFail(t *testing.T) { // ACT-AC1, form.actions.off, S9 and Q2 of the QA round
	t.Parallel()
	turnsOn := func(t *testing.T, v *visitor, form string) {
		t.Helper()
		for _, on := range []bool{false, true} {
			page := v.theList(form)
			row := v.stepAt(page, 1)
			if row.on == on {
				t.Fatalf("the switch says on: %v before it is pressed", row.on)
			}
			v.lands(v.turns(page, row))
			row = v.stepAt(v.theList(form), 1)
			if row.on != on || slices.Contains(row.tags, "off") == on || slices.Contains(row.tags, looksFailing) != on {
				t.Errorf("ACT-AC1 with its switch on: %v the step says %q with the tags %q, want %q only while it is on", on, row.says, row.tags, looksFailing)
			}
		}
	}
	t.Run("its waitlist is gone", func(t *testing.T) {
		t.Parallel()
		r, s := testRouter(t)
		aForm(t, s, "f1", "Quote request")
		aWaitlist(t, s, "w1", "Workshop places", 0)
		ofSteps(t, s, "f1", "waitlist w1")
		if err := s.DeleteWaitlist("w1"); err != nil {
			t.Fatal(err)
		}
		turnsOn(t, admin(t, r), "f1")
	})
	t.Run("its newest message failed", func(t *testing.T) {
		t.Parallel()
		r, s := testRouterWith(t, func(d *serverDeps) { d.work = noRounds() })
		aForm(t, s, "f1", "Quote request")
		id := ofSteps(t, s, "f1", "slack https://hooks.slack.example/zz1")[0]
		ranAs(t, s, "f1", "m1", id, "fails", time.Now().UTC().Truncate(time.Second))
		turnsOn(t, admin(t, r), "f1")
	})
	t.Run("its address said no", func(t *testing.T) {
		t.Parallel()
		w := newWritesTo(t)
		ada := w.as(w.ada, w.acme)
		w.agreed(ada, stranger, "one")
		w.message("one", "zz-first.")
		w.ends(w.newest(stranger))
		turnsOn(t, ada, "one")
	})
}

// TestTheQuestionBeforeAWaitlistIsDeletedNamesItsForms: those with a step for it, on or off, each
// once, and no other.
func TestTheQuestionBeforeAWaitlistIsDeletedNamesItsForms(t *testing.T) { // ACT-R11, default
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	for id, name := range map[string]string{"w1": "Workshop places", "w2": "Spring open day", "w3": "Autumn"} {
		aWaitlist(t, s, id, name, 2)
	}
	for id, name := range map[string]string{"f1": "Quote request", "f2": `Tea & <b>cake</b>`, "f3": "Press", "f4": "Jobs"} {
		aForm(t, s, id, name)
	}
	ofSteps(t, s, "f1", "waitlist w1", "waitlist w1", "email me@example.com")
	ofSteps(t, s, "f2", "waitlist w2", "-waitlist w1")
	ofSteps(t, s, "f3", "webhook https://crm.example/w1", "page /w1")
	for id, want := range map[string][]string{"w1": {"Quote request", "Tea & <b>cake</b>"}, "w2": {"Tea & <b>cake</b>"}, "w3": nil} {
		page := must(t, v.get("/admin/waitlists/"+id+"/edit"), http.StatusOK)
		_, text := questionBefore(page, "/admin/waitlists/"+id+"/delete")
		if !strings.Contains(text, "Its 2 signups and their positions are deleted.") || !strings.Contains(text, "This can't be undone.") {
			t.Errorf("ACT-R11 before %s is deleted it is asked %q, want what it said before too", id, text)
		}
		for _, name := range []string{"Quote request", "Tea & <b>cake</b>", "Press", "Jobs"} {
			times := 0
			if slices.Contains(want, name) {
				times = 1
			}
			if got := strings.Count(text, name); got != times {
				t.Errorf("ACT-R11 before %s is deleted it names %q %d times, want %d: %q", id, name, got, times, text)
			}
		}
		if len(want) == 0 && regexp.MustCompile(`(?i)\bforms?\b`).MatchString(text) {
			t.Errorf("ACT-R11 no form uses %s, and it is asked %q", id, text)
		}
	}
}

// TestWhatCanNotBeReadIsNotSaidToBeGone: with any query refused, no page says that there is no
// waitlist, or that the one of the step is gone, and nothing is saved but where it says so.
func TestWhatCanNotBeReadIsNotSaidToBeGone(t *testing.T) { // ACT-AC3, GRD-AC26, GRD-D22
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	aWaitlist(t, s, "w1", "Workshop places", 0)
	aWaitlist(t, s, "w2", "Spring open day", 0)
	id := ofSteps(t, s, "f1", "waitlist w1")[0]
	pages := map[string]answer{"a new step": v.adds("f1", kindNamed(store.StepWaitlist)), "a step that is there": v.opensStep("f1", 1)}
	untrue := func(where string, a answer) {
		t.Helper()
		if noListYet.MatchString(a.words) || strings.Contains(a.words, "waitlist is gone") {
			t.Errorf("ACT-AC3 %s: it says %.400q, and both waitlists are there", where, mainOf(a).words)
		}
	}
	q := watchQueries(t, s)
	for _, path := range []string{"", "/new/waitlist", "/" + id} {
		at, whole := "/admin/forms/f1/after"+path, ""
		q.Unwatched(func() { whole = mainOf(must(t, v.get(at), http.StatusOK)).words })
		q.eachRefused(v, func() answer { return v.get(at) }, func(where string, a answer) {
			untrue(where, a)
			if a.status != http.StatusOK {
				inTheLook(t, "ACT-AC3 "+where, a, http.StatusInternalServerError, "Something went wrong")
			} else if !strings.Contains(a.words, notAll) && !cantBeRead.MatchString(a.words) && mainOf(a).words != whole {
				t.Errorf("GRD-D22 %s: something else stands there, and nothing says that it could not be read: %.400q, was %.400q", where, mainOf(a).words, whole)
			}
		})
	}
	for what, page := range pages {
		q.eachRefused(v, func() answer { return v.press(page, saveAction, typing{theWaitlist: "w2"}) }, func(where string, a answer) {
			saved := false
			q.Unwatched(func() {
				if saved = flow(t, s, "f1") != "waitlist w1"; saved {
					if _, err := s.DB().Exec("DELETE FROM steps WHERE id <> ?; UPDATE steps SET target = 'w1'", id); err != nil {
						t.Fatal(err)
					}
				}
			})
			untrue(what+", "+where, a)
			if saved != (a.to != "") {
				t.Errorf("GRD-AC26 %s, %s: saved: %v, and it is answered %d, to %q", what, where, saved, a.status, a.to)
			}
			if saved || a.buttonOf(saveAction) == nil {
				return
			}
			if got, _ := stands(t, a, theWaitlist); got != "w2" || a.status < 500 {
				t.Errorf("GRD-AC26 %s, %s: %d, and %q is chosen, want w2 still", what, where, a.status, got)
			}
		})
		if _, err := s.DB().Exec("DELETE FROM steps WHERE id <> ?; UPDATE steps SET target = 'w1'", id); err != nil {
			t.Fatal(err)
		}
	}
}

// TestTheListAsksOnceForAllItsWaitlists, however many of its steps have one.
func TestTheListAsksOnceForAllItsWaitlists(t *testing.T) { // ACT-AC1, T7
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	for form, n := range map[string]int{"few": 1, "many": 9} {
		aForm(t, s, form, "Quote request")
		for i := range n {
			list := fmt.Sprint(form, i)
			aWaitlist(t, s, list, "List "+list, 0)
			ofSteps(t, s, form, "waitlist "+list)
		}
	}
	q, asked := watchQueries(t, s), map[string]int{}
	for _, form := range []string{"few", "many"} {
		var page answer
		asked[form] = q.During(nil, func() { page = must(t, v.get("/admin/forms/"+form+"/after"), http.StatusOK) })
		page.saysAll(t, "ACT-AC1", "List "+form+"0")
	}
	page := v.theList("many")
	page.saysAll(t, "ACT-AC1", "List many8")
	if asked["few"] != asked["many"] {
		t.Errorf("T7 the list with one waitlist asks %d times, and with nine %d", asked["few"], asked["many"])
	}
}
