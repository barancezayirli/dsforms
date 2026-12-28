package main

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/store"
)

// The list of what happens after a submit (T34 of phase 4; after-a-submit.md R3, R5, AC1, AC2,
// AC4, AC9, design E8, E9, E43, E66, E68). The driver is in form_steps_driver_test.go; what is typed
// on the page of a step in form_steps_typed_test.go, the tests of one in form_steps_tried_test.go,
// the hosted service in hosted_form_steps_test.go, and what only a browser shows in e2e/steps.spec.ts.

// TestEachKindOfAStepHasOnePage: one that the store knows and no page does could be neither seen
// nor changed.
func TestEachKindOfAStepHasOnePage(t *testing.T) { // ACT-R3, T34 one list of kinds
	t.Parallel()
	for _, kind := range store.StepKinds {
		page, there := handler.StepPage(kind)
		at := slices.IndexFunc(theKinds, func(k anAction) bool { return k.kind == kind })
		if !there || at < 0 {
			t.Errorf("ACT-R3 the kind %q has a page: %v, and is tested here: %v", kind, there, at >= 0)
			continue
		}
		if want := (handler.KindPage{Kind: kind, Title: theKinds[at].pick, Hint: theKinds[at].hint, Tested: theKinds[at].tried}); page != want {
			t.Errorf("ACT-R3 the page of %q is %+v, want %+v", kind, page, want)
		}
	}
	for _, kind := range []store.StepKind{"", "generic", "sheet", "Email"} {
		if page, there := handler.StepPage(kind); there {
			t.Errorf("ACT-R3 %q, which is no kind, has the page %+v", kind, page)
		}
	}
}

// TestTheListShowsWhatHappens from top to bottom, with none and with several, one of them off.
func TestTheListShowsWhatHappens(t *testing.T) { // ACT-AC1, ACT-R3, form.actions.none, several, off
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	drawn := []string{"What happens after a submit", "From top to bottom. If one fails, the next ones still run.",
		"A message passes the spam check", `Held ones wait. Their actions run if you press "Not spam".`}
	page := v.theList("f1")
	page.saysAll(t, "ACT-AC1", append(drawn, waitsInbox, addAction)...)
	if all := listOf(page); len(all) != 0 {
		t.Errorf("ACT-AC1 a form with no action shows %+v", all)
	}

	const slack, discord, crm, landing = "https://hooks.slack.example/services/T0/B0/zzsecret-9f3k", "https://discord.example/api/webhooks/1/zzsecret-7w2q",
		"https://crm.example:8443/in/zzsecret?key=zzsecret-5m1x", "https://shop.example/thanks"
	ids := ofSteps(t, s, "f1", "email sales@example.com", "slack "+slack, "-discord "+discord, "webhook "+crm, "page "+landing, "email second@example.com")
	page = v.theList("f1")
	page.saysAll(t, "ACT-AC1", append(drawn, addAction)...)
	if strings.Contains(page.words, waitsInbox) {
		t.Errorf("ACT-AC1 a form with actions says %q", waitsInbox)
	}
	if at := strings.Index(page.words, "A message passes the spam check"); at > strings.Index(page.words, "sales@example.com") {
		t.Error("ACT-AC1 the spam check does not stand first")
	}
	all := listOf(page)
	if len(all) != len(ids) {
		t.Fatalf("ACT-AC1 the list shows %d steps, want %d: %.900q", len(all), len(ids), page.words)
	}
	for i, want := range []struct {
		title string   // "" where nobody drew it
		says  []string // the server's name and the last four signs
		whole string   // what stands there whole, or not at all
	}{
		{"Send me an email", []string{"sales@example.com"}, ""},
		{"Post to Slack", []string{"hooks.slack.example", "9f3k"}, slack},
		{"", []string{"discord.example", "7w2q"}, discord},
		{"", []string{"crm.example", "5m1x"}, crm},
		{"Show a page", []string{landing}, ""},
		{"Send me an email", []string{"second@example.com"}, ""},
	} {
		one, off := all[i], i == 2
		if want.title != "" && one.title != want.title || one.title == "" {
			t.Errorf("ACT-AC1 step %d is called %q, want %q", i+1, one.title, want.title)
		}
		for _, part := range want.says {
			if !strings.Contains(one.says, part) {
				t.Errorf("ACT-AC1 step %d says %q, want %q in it", i+1, one.says, part)
			}
		}
		if want.whole != "" && (strings.Contains(one.part.body, want.whole) || strings.Contains(one.part.body, "zzsecret")) {
			t.Errorf("ACT-AC1 step %d shows more of its address than the server and its end: %.500q", i+1, one.part.body)
		}
		if one.at != "/admin/forms/f1/after/"+ids[i] {
			t.Errorf("ACT-R3 step %d leads to %q, want the page of %s", i+1, one.at, ids[i])
		}
		if one.on == off || one.off != off || slices.Contains(one.tags, "off") != off || slices.Contains(one.tags, "failing") {
			t.Errorf("ACT-AC1 step %d is on: %v, off: %v, with the tags %q; want off: %v", i+1, one.on, one.off, one.tags, off)
		}
		for _, move := range []string{"Move up", "Move down"} {
			if n := len(slices.DeleteFunc(buttonsOf(one.part), func(name string) bool { return !strings.HasPrefix(name, move) })); n != 1 {
				t.Errorf("ACT-R3 step %d has %d buttons %q, want one: %q", i+1, n, move, buttonsOf(one.part))
			}
		}
	}
	names := map[string]int{}
	for _, one := range all { // whoever hears the page has to know which step a button is of
		for _, name := range buttonsOf(one.part) {
			if names[name]++; names[name] > 1 {
				t.Errorf("ACT-R3 two steps have a button of the same name, %q", name)
			}
		}
	}
	for _, words := range []string{"#new-messages", "only with the tag", "Run it for"} {
		if strings.Contains(page.words, words) {
			t.Errorf("ACT-AC1 the list says %q, which this version does not know", words)
		}
	}
}

// TestEachKindIsPickedAndAdded, without a script. What is typed stands on the page of the step, whole.
func TestEachKindIsPickedAndAdded(t *testing.T) { // ACT-R3, ACT-AC1, form.action.pick and each kind's
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	want := ""
	for i, kind := range theKinds {
		pick := plainly(must(t, v.get(v.theList("f1").link(t, addAction)), http.StatusOK))
		pick.saysAll(t, "form.action.pick", addAction, "What should happen after a submit?")
		at := 0
		for _, k := range theKinds { // each with its line, in the order drawn
			next := strings.Index(pick.words[at:], k.pick+" "+k.hint)
			if next < 0 {
				t.Errorf("form.action.pick %q does not stand there after the others: %q", k.pick+" "+k.hint, mainOf(pick).words)
				break
			}
			at += next
		}
		notSaid(t, "form.action.pick", "the page", pick.words, "sheet", "Twenty", "waitlist")

		page := v.adds("f1", kind)
		page.saysAll(t, "form.action", kind.pick, "All actions", saveAction)
		notSaid(t, "form.action", "the page of "+kind.pick, page.words, "Run it for", "Every message", "Only messages with a tag")
		if has := page.buttonOf(sendATest) != nil; has != kind.tried {
			t.Errorf("ACT-R3 the page of %q has a test: %v, want %v", kind.pick, has, kind.tried)
		}
		if page.buttonOf("Remove") != nil {
			t.Errorf("ACT-R3 the page of a new step, %q, offers to remove it", kind.pick)
		}
		if got := flow(t, s, "f1"); got != want {
			t.Fatalf("ACT-R3 the page of a new step was opened, and the steps are %q, were %q", got, want)
		}
		path, form := v.fills(page, saveAction, typing{kind.field: "  " + kind.good + " \t"}) // blanks at the ends are cut
		if kind.kind == store.StepPage {
			path, form = v.chooses(page, saveAction, landsOwn, typing{kind.field: "  " + kind.good + " "})
		}
		done := v.lands(v.post(path, form))
		if i > 0 {
			want += ", "
		}
		want += string(kind.kind) + " " + kind.good
		if got := flow(t, s, "f1"); got != want {
			t.Fatalf("ACT-R3 the steps are %q, want %q", got, want)
		}
		if len(listOf(done)) != i+1 || !strings.Contains(notices(done), "Saved.") {
			t.Errorf("ACT-R3 after %q is added the browser is at %s, which says %q", kind.pick, done.path, notices(done))
		}
		open := v.opensStep("f1", i+1)
		if got, wrong := stands(t, open, kind.field); got != kind.good || wrong {
			t.Errorf("ACT-R5 the page of %q shows %q (marked as wrong: %v), want all of %q", kind.pick, got, wrong, kind.good)
		}
		if kind.kind != store.StepPage && open.buttonOf("Remove") == nil { // a page's is not drawn with one
			t.Errorf("ACT-R3 the page of %q can't remove it: %q", kind.pick, buttonsOf(open))
		}
	}
	for hint, kind := range map[string]store.StepKind{eachAsJSON: store.StepWebhook, "In Discord: channel settings, then Integrations.": store.StepDiscord,
		"Other pages of the same site are allowed too, with _redirect in your form.": store.StepPage, "Simple, and it fits your visitor's light or dark setting.": store.StepPage} {
		at := slices.IndexFunc(theKinds, func(k anAction) bool { return k.kind == kind })
		v.opensStep("f1", at+1).saysAll(t, "form.action."+string(kind), hint)
	}
	if page := v.opensStep("f1", len(theKinds)); page.link(t, seeOurPage) != "/success" {
		t.Errorf("ACT-R3 %q leads to %q", seeOurPage, page.link(t, seeOurPage))
	}
	for _, kind := range []string{"sheet", "generic", "zz", "Email"} { // nor do those that come later
		if a := v.get("/admin/forms/f1/after/new/" + kind); a.status != http.StatusNotFound {
			t.Errorf("ACT-R3 the page of a new %q: %d, want 404", kind, a.status)
		}
		if a := v.post("/admin/forms/f1/after/new/"+kind, nil); a.status != http.StatusNotFound || flow(t, s, "f1") != want {
			t.Errorf("ACT-R3 a new %q is sent: %d, want 404 and nothing added", kind, a.status)
		}
	}
	if a := v.get("/admin/forms/gone/after/new"); a.status != http.StatusNotFound {
		t.Errorf("ACT-R3 an action for a form that is gone: %d, want 404", a.status)
	}
}

// offered is which kinds a page to pick from leads to.
func offered(page answer) (names []string) {
	for _, kind := range theKinds {
		if len(hrefs(mainOf(page), kind.pick)) > 0 {
			names = append(names, string(kind.kind))
		}
	}
	return names
}

// TestWhatCanNotBeAddedIsNotOffered: a second page, and an eleventh step. Who has the page of it
// open from before is refused, and finds what they typed.
func TestWhatCanNotBeAddedIsNotOffered(t *testing.T) { // ACT-AC2, E43, E66
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	pages := map[string]answer{}
	for _, kind := range theKinds {
		pages[string(kind.kind)] = v.adds("f1", kind)
	}
	// refused presses "Save action" on the page of a new step that was opened when there was room.
	refused := func(kind anAction, target string) (page answer) {
		t.Helper()
		before := flow(t, s, "f1")
		path, form := v.fills(pages[string(kind.kind)], saveAction, typing{kind.field: target})
		if kind.kind == store.StepPage {
			path, form = v.chooses(pages[string(kind.kind)], saveAction, landsOwn, typing{kind.field: target})
		}
		a := plainly(v.lands(v.post(path, form)))
		if got := flow(t, s, "f1"); got != before {
			t.Errorf("ACT-AC2 a %s too many is added: %q, was %q", kind.kind, got, before)
		}
		if got, _ := stands(t, a, kind.field); got != target || strings.Contains(notices(a), "Saved.") || notices(a)+reasonAt(a) == "" {
			t.Errorf("ACT-AC2 a %s too many: in the field stands %q, want %q, and the page says %q", kind.kind, got, target, notices(a)+reasonAt(a))
		}
		return a
	}

	ids := ofSteps(t, s, "f1", "-page /first") // off, and in the list all the same
	pick := plainly(v.at("/forms/f1/after/new"))
	pick.saysAll(t, "ACT-AC2", "Already in the list")
	if got := offered(pick); !slices.Equal(got, []string{"email", "slack", "discord", "webhook"}) || strings.Count(pick.words, "Already in the list") != 1 {
		t.Errorf("ACT-AC2 with a page in the list these are offered: %q, and the page says %q", got, mainOf(pick).words)
	}
	refused(kindNamed(store.StepPage), "/second?a=<1>&b=2")
	if a := v.get("/admin/forms/f1/after/new/page"); a.status == http.StatusOK && a.buttonOf(saveAction) != nil {
		t.Error("ACT-AC2 the page of a second page, opened by its address, can be filled in")
	}

	for i := range 9 {
		ofSteps(t, s, "f1", fmt.Sprintf("webhook https://crm.example/%d", i))
	}
	pick = plainly(v.at("/forms/f1/after/new"))
	if got := offered(pick); len(got) != 0 || !regexp.MustCompile(`(?i)\b(10|ten)\b`).MatchString(mainOf(pick).words) {
		t.Errorf("ACT-AC2 with ten steps these are offered: %q, and the page says %q; want none, and why", got, mainOf(pick).words)
	}
	for _, kind := range theKinds {
		target := "https://typed.example/zz?a=1&b=2"
		if kind.kind == store.StepEmail {
			target = "typed@example.com"
		}
		refused(kind, target)
	}
	if err := s.RemoveStep(ids[0]); err != nil {
		t.Fatal(err)
	}
	if got := offered(plainly(v.at("/forms/f1/after/new"))); len(got) != len(theKinds) {
		t.Errorf("ACT-AC2 with nine steps these are offered: %q, want all", got)
	}
}

// TestTwoTabsAddTheTenth at the same moment, whichever query of the one the other comes before.
func TestTwoTabsAddTheTenth(t *testing.T) { // ACT-AC2, E43
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	forms := func(n int) string { return fmt.Sprint("f", n) }
	kind := kindNamed(store.StepWebhook)
	typed := map[int]answer{}
	for n := 1; n <= 50; n++ {
		aForm(t, s, forms(n), "Quote request")
		for i := range 9 {
			ofSteps(t, s, forms(n), fmt.Sprintf("email p%d@example.com", i))
		}
	}
	for n := range 50 {
		typed[n+1] = v.adds(forms(n+1), kind)
	}
	both := map[bool]int{}
	theirs := colleagueOf(t, s)
	q := watchQueries(t, s)
	q.eachTime(t, func(n int) answer {
		return v.press(typed[n], saveAction, typing{kind.field: "https://mine.example/zz"})
	},
		func(n int) { ofSteps(t, theirs, forms(n), "webhook https://theirs.example/zz") },
		func(where string, n int, a answer) {
			got := ""
			q.Unwatched(func() { got = flow(t, s, forms(n)) })
			added := strings.HasSuffix(got, "webhook https://mine.example/zz")
			both[added]++
			if strings.Count(got, ", ") > 9 {
				t.Errorf("ACT-AC2 %s: there are eleven steps: %q", where, got)
			}
			page := a
			if a.to != "" {
				q.Unwatched(func() { page = v.lands(a) })
			}
			if said := strings.Contains(notices(page), "Saved."); said != added {
				t.Errorf("ACT-AC2 %s: added: %v, and the page says %q", where, added, notices(page))
			}
			if added || page.buttonOf(saveAction) == nil {
				return
			}
			if left, _ := stands(t, page, kind.field); left != "https://mine.example/zz" {
				t.Errorf("ACT-AC2 %s: refused, and in the field stands %q", where, left)
			}
		})
	if both[false] == 0 {
		t.Error("ACT-AC2 nobody was ever refused, so this tests nothing")
	}
}

// TestASwitchIsWhatItSaid: it says which way it was pressed, so an older tab turns nothing round.
func TestASwitchIsWhatItSaid(t *testing.T) { // ACT-R3, ACT-AC4, ACT-AC9, E8, E9
	t.Parallel()
	v, s, server, at := aChat(t)
	aForm(t, s, "f1", "Quote request")
	ofSteps(t, s, "f1", "slack "+at+"/a/zz1", "webhook "+at+"/b/zz2")
	comes := func(id string) { accepted(t, s, "f1", id, 0, map[string]string{"name": "Ada"}) }
	runsOf := func(id string) (all []string) {
		runs, err := s.Runs(id)
		if err != nil {
			t.Fatal(err)
		}
		for _, one := range runs {
			all = append(all, strings.TrimSpace(fmt.Sprint(one.Kind, " ", one.State, " ", one.Why)))
		}
		return all
	}
	comes("m1") // nobody is at its runs: they wait
	open := v.theList("f1")
	off := v.lands(v.turns(open, v.stepAt(open, 1)))
	if got := v.stepAt(off, 1); !got.off || !slices.Contains(got.tags, "off") || flow(t, s, "f1") != "-slack "+at+"/a/zz1, webhook "+at+"/b/zz2" {
		t.Errorf("ACT-R3 switched off, the step is off: %v, with the tags %q, and the steps are %q", got.off, got.tags, flow(t, s, "f1"))
	}
	v.lands(v.turns(open, v.stepAt(open, 1))) // the same press in another tab
	if got := flow(t, s, "f1"); got != "-slack "+at+"/a/zz1, webhook "+at+"/b/zz2" {
		t.Errorf("ACT-AC4 switched off in two tabs, the steps are %q", got)
	}
	comes("m2")
	on := v.lands(v.turns(off, v.stepAt(off, 1)))
	if got := v.stepAt(on, 1); !got.on || slices.Contains(got.tags, "off") {
		t.Errorf("ACT-R3 switched on, the step is on: %v, with the tags %q", got.on, got.tags)
	}
	comes("m3")
	for id, want := range map[string][]string{"m1": {"slack left_out off", "webhook waits"}, "m2": {"webhook waits"}, "m3": {"slack waits", "webhook waits"}} {
		if got := runsOf(id); !slices.Equal(got, want) {
			t.Errorf("ACT-AC9 of %s there is %q, want %q", id, got, want)
		}
	}
	if sent := server.got(); len(sent) != 0 {
		t.Errorf("ACT-AC9 a switch sends %q", sent)
	}
}

// TestEachPressMovesOneStep within the list as it is now, also from a tab that shows an older one.
func TestEachPressMovesOneStep(t *testing.T) { // ACT-AC4, ACT-R3
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	ids := ofSteps(t, s, "f1", "email a@example.com", "email b@example.com", "-email c@example.com", "email d@example.com")
	is := func(what, want string) {
		t.Helper()
		got := strings.ReplaceAll(strings.ReplaceAll(flow(t, s, "f1"), "email ", ""), "@example.com", "")
		if got != want {
			t.Fatalf("ACT-AC4 %s: the steps are %q, want %q", what, got, want)
		}
	}
	first, second := v.theList("f1"), v.theList("f1") // two tabs
	press := func(page answer, n int, words string) answer {
		t.Helper()
		return v.lands(v.presses(page, v.stepAt(page, n), words))
	}
	if after := press(first, 1, "Move down"); len(listOf(after)) != 4 || !strings.Contains(listOf(after)[1].says, "a@example.com") {
		t.Errorf("ACT-AC4 the page after a press does not show the new order: %.600q", after.words)
	}
	is("a down", "b, a, -c, d")
	press(second, 1, "Move down") // which still shows a at the top
	is("a down again, from a tab that shows it first", "b, -c, a, d")
	press(second, 4, "Move up")
	is("d up", "b, -c, d, a")
	press(second, 2, "Move up") // b is the first by now
	is("b up, which is the first", "b, -c, d, a")
	press(second, 1, "Move down")
	is("a down, which is the last", "b, -c, d, a")
	if err := s.RemoveStep(ids[1]); err != nil {
		t.Fatal(err)
	}
	ofSteps(t, s, "f1", "email e@example.com")
	press(second, 4, "Move up")
	is("d up, with b removed and e added elsewhere", "d, -c, a, e")
	if at := listOf(v.theList("f1"))[0].at; at != "/admin/forms/f1/after/"+ids[3] {
		t.Errorf("ACT-AC4 a step that was moved is at %q, want its own address", at)
	}
}

// TestAStepIsMovedWhileAnotherIs: it ends as if the one had come after the other.
func TestAStepIsMovedWhileAnotherIs(t *testing.T) { // ACT-AC4
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	names := []string{"email a@x.example", "email b@x.example", "email c@x.example", "email d@x.example"}
	ids := ofSteps(t, s, "f1", names...)
	page := v.theList("f1")
	order := func(all ...int) string {
		var out []string
		for _, n := range all {
			out = append(out, names[n])
		}
		return strings.Join(out, ", ")
	}
	// "b" goes one down here, and elsewhere to the end: whichever is first, it ends there.
	want := order(0, 2, 3, 1)
	theirs := colleagueOf(t, s)
	q := watchQueries(t, s)
	q.eachTime(t, func(int) answer {
		q.Unwatched(func() {
			for place, id := range ids {
				if err := s.MoveStep(id, place+1); err != nil {
					t.Fatal(err)
				}
			}
		})
		return v.presses(page, v.stepAt(page, 2), "Move down")
	}, func(int) {
		if err := theirs.MoveStep(ids[1], 4); err != nil {
			t.Error(err)
		}
	}, func(where string, _ int, a answer) {
		q.Unwatched(func() {
			if got := flow(t, s, "f1"); got != want {
				t.Errorf("ACT-AC4 %s: the steps are %q, want %q", where, got, want)
			}
		})
	})
}

// TestAStepIsRemovedOnceItIsAsked, without a script too.
func TestAStepIsRemovedOnceItIsAsked(t *testing.T) { // ACT-R3
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	ofSteps(t, s, "f1", "email a@example.com", "slack https://hooks.example/zz1", "email b@example.com")
	before := flow(t, s, "f1")
	page := v.opensStep("f1", 2)
	asks := mainOf(plainly(must(t, v.press(page, "Remove", nil), http.StatusOK)))
	if got := flow(t, s, "f1"); got != before || !strings.Contains(asks.words, "?") {
		t.Fatalf("ACT-R3 before anybody said yes the steps are %q, and the page asks %q", got, asks.words)
	}
	if back := asks.link(t, "Cancel"); must(t, v.get(back), http.StatusOK).buttonOf(saveAction) == nil {
		t.Errorf("ACT-R3 %q leads to %q, want the page it was asked from", "Cancel", back)
	}
	done := v.lands(v.removesStep(page))
	if got := flow(t, s, "f1"); got != "email a@example.com, email b@example.com" || len(listOf(done)) != 2 {
		t.Errorf("ACT-R3 the second is removed, and the steps are %q, on the page %s", got, done.path)
	}
	// With a script the same words are asked over the page.
	el := page.formTo("/remove")
	if el == nil || !el.has("data-confirm") || !strings.Contains(asks.words, bare(el.attr("data-confirm-title"))) || el.attr("data-confirm-title") == "" {
		t.Errorf("ACT-R3 a script asks %+v, and without one it is %q", el, asks.words)
	}
}

// TestNothingComesBackThatIsGone: a step is removed here, and another tab still shows it.
func TestNothingComesBackThatIsGone(t *testing.T) { // ACT-R3, ACT-AC4
	t.Parallel()
	v, s, server, at := aChat(t)
	aForm(t, s, "f1", "Quote request")
	gone := ofSteps(t, s, "f1", "email a@example.com", "webhook "+at+"/zz-gone", "email b@example.com")[1]
	list, page := v.theList("f1"), v.opensStep("f1", 2)
	asks := mainOf(plainly(must(t, v.press(page, "Remove", nil), http.StatusOK)))
	if err := s.RemoveStep(gone); err != nil {
		t.Fatal(err)
	}
	row := v.stepAt(list, 2)
	for what, do := range map[string]func() answer{
		"saved":           func() answer { return v.press(page, saveAction, typing{"Address": at + "/zz-new"}) },
		"tested":          func() answer { return v.press(page, sendATest, nil) },
		"switched":        func() answer { return v.turns(list, row) },
		"moved up":        func() answer { return v.presses(list, row, "Move up") },
		"moved down":      func() answer { return v.presses(list, row, "Move down") },
		"removed":         func() answer { return v.press(page, "Remove", nil) },
		"removed, on yes": func() answer { return v.press(asks, buttonsOf(asks)[0], nil) },
		"opened":          func() answer { return v.get(row.at) },
	} {
		a := plainly(v.lands(do()))
		if !strings.Contains(a.reads(), goneAction) || strings.Contains(notices(a), "Saved.") || !strings.Contains(a.body, "</html>") {
			t.Errorf("ACT-R3 a step that is gone is %s: %d, and the page says %.400q, want %q", what, a.status, mainOf(a).words, goneAction)
		}
		if got := flow(t, s, "f1"); got != "email a@example.com, email b@example.com" {
			t.Fatalf("ACT-R3 a step that is gone is %s, and the steps are %q", what, got)
		}
	}
	if sent := server.got(); len(sent) != 0 {
		t.Errorf("ACT-R3 of a step that is gone this was sent: %q", sent)
	}
}

// TestTwoWhoSaveOneStep: the later holds, and what was done to the list meanwhile stays.
func TestTwoWhoSaveOneStep(t *testing.T) { // ACT-AC4
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	ids := ofSteps(t, s, "f1", "email a@example.com", "email b@example.com")
	mine, theirs := v.opensStep("f1", 1), v.opensStep("f1", 1)
	v.lands(v.press(theirs, saveAction, typing{"To": "theirs@example.com"}))
	if err := s.MoveStep(ids[0], 2); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveStep(store.Step{ID: ids[0], FormID: "f1", Kind: store.StepEmail, On: false, Target: "theirs@example.com"}); err != nil {
		t.Fatal(err)
	}
	ofSteps(t, s, "f1", "page /thanks")
	v.lands(v.press(mine, saveAction, typing{"To": "mine@example.com"}))
	if got := flow(t, s, "f1"); got != "email b@example.com, -email mine@example.com, page /thanks" {
		t.Errorf("ACT-AC4 the later save leaves %q, want its address alone changed: still off, and where it was moved", got)
	}
}

// TestAStepFailsWhileItsNewestRunHas: the notice counts those since the last that worked.
func TestAStepFailsWhileItsNewestRunHas(t *testing.T) { // ACT-AC1, E65, form.actions.failing
	t.Parallel()
	now := time.Now().UTC().Truncate(time.Second)
	for name, tc := range map[string]struct {
		ends  []string // of a message each, from the oldest
		tells string   // how many the notice counts, "" where the step is not failing
	}{
		"none came":                         {nil, ""},
		"all work":                          {[]string{"works", "works"}, ""},
		"one is still tried":                {[]string{"works", "waits"}, ""},
		"the newest failed":                 {[]string{"works", "fails"}, "1"},
		"three failed since one worked":     {[]string{"fails", "works", "fails", "fails", "fails"}, "3"},
		"failed, with some still tried":     {[]string{"works", "fails", "waits", "fails", "waits"}, "2"},
		"one worked after it had failed":    {[]string{"fails", "fails", "works"}, ""},
		"it worked, and one is still tried": {[]string{"fails", "works", "waits"}, ""},
		"none has ever worked":              {[]string{"fails", "fails"}, "2"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, s := testRouter(t)
			v := admin(t, r)
			aForm(t, s, "f1", "Quote request")
			ids := ofSteps(t, s, "f1", "email a@example.com", "slack https://hooks.slack.example/zzsecret-9f3k")
			for i, how := range tc.ends {
				ended := now.Add(time.Duration(i-10) * time.Minute)
				ranAs(t, s, "f1", fmt.Sprint("m", i), ids[1], how, ended)
				endsAs(t, s, fmt.Sprint("m", i), ids[0], "works", ended)
			}
			page := v.theList("f1")
			said := notices(page)
			if tag := slices.Contains(v.stepAt(page, 2).tags, "failing"); tag != (tc.tells != "") || (said != "") != (tc.tells != "") {
				t.Fatalf("ACT-AC1 the step is failing: %v, and the notice is %q; want %q", tag, said, tc.tells)
			}
			if slices.Contains(listOf(page)[0].tags, "failing") {
				t.Error("ACT-AC1 the step beside it, which works, is said to fail")
			}
			if tc.tells != "" && (!strings.Contains(said, "You can try") || tc.tells != "1" && !strings.Contains(said, tc.tells+" messages")) {
				t.Errorf("ACT-AC1 the notice is %q, want that it counts %s messages, and that they can be tried again", said, tc.tells)
			}
			showsNoPart(t, "ACT-AC10", "the notice", said, "zzsecret")
			ranAs(t, s, "f1", "next", ids[1], "works", now) // which takes it away
			if page := v.theList("f1"); notices(page) != "" || slices.Contains(v.stepAt(page, 2).tags, "failing") {
				t.Errorf("ACT-AC1 after one worked the page says %q", notices(page))
			}
		})
	}
}

// TestTheNewestIsTheOneThatEndedLast, not the one whose message came last.
func TestTheNewestIsTheOneThatEndedLast(t *testing.T) { // ACT-AC1, E65
	t.Parallel()
	now := time.Now().UTC().Truncate(time.Second)
	for first, want := range map[string]bool{"works": true, "fails": false} {
		r, s := testRouter(t)
		v := admin(t, r)
		aForm(t, s, "f1", "Quote request")
		id := ofSteps(t, s, "f1", "slack https://hooks.slack.example/zz1")[0]
		for _, m := range []string{"old", "new"} {
			accepted(t, s, "f1", m, time.Duration(len(m))*time.Minute, map[string]string{"name": "Ada"})
		}
		last := map[string]string{"works": "fails", "fails": "works"}[first]
		endsAs(t, s, "new", id, first, now.Add(-time.Minute))
		endsAs(t, s, "old", id, last, now)
		if tag := slices.Contains(v.stepAt(v.theList("f1"), 1).tags, "failing"); tag != want {
			t.Errorf("ACT-AC1 the last that ended %s, and the step is failing: %v", last, tag)
		}
	}
}

// TestBasicsAndTheFirstEmailAreOne: saved in one place, seen in both.
func TestBasicsAndTheFirstEmailAreOne(t *testing.T) { // ACT-AC1, E68, form.settings.basics
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	ofSteps(t, s, "f1", "slack https://hooks.example/zz1", "-page /thanks")
	const others = "slack https://hooks.example/zz1, -page /thanks"
	saves := func(address string) {
		t.Helper()
		done := v.lands(v.press(v.at("/forms/f1/edit"), "Save changes", typing{"Send an email to": address}))
		if !strings.Contains(notices(done), "Saved.") {
			t.Errorf("E68 with %q in Basics the page says %q", address, notices(done))
		}
	}
	both := func(what, basics, steps string) {
		t.Helper()
		if got := flow(t, s, "f1"); got != steps {
			t.Fatalf("E68 %s: the steps are %q, want %q", what, got, steps)
		}
		if got := filled(t, v.at("/forms/f1/edit"), "/admin/forms/f1/edit").Get("email_to"); got != basics {
			t.Errorf("E68 %s: Basics shows %q, want %q", what, got, basics)
		}
		var shown []string
		for _, one := range listOf(v.theList("f1")) {
			if one.title == "Send me an email" {
				shown = append(shown, one.says)
			}
		}
		if len(shown) != strings.Count(steps, "email ") || basics != "" && (len(shown) == 0 || shown[0] != basics) {
			t.Errorf("E68 %s: the list shows the addresses %q, and Basics %q", what, shown, basics)
		}
	}
	saves("ada@example.com")
	both("typed where there was none", "ada@example.com", "email ada@example.com, "+others)
	ofSteps(t, s, "f1", "email second@example.com")
	saves("new@example.com")
	both("changed", "new@example.com", "email new@example.com, "+others+", email second@example.com")
	v.lands(v.press(v.opensStep("f1", 1), saveAction, typing{"To": "typed@example.com"}))
	both("changed on the page of the step", "typed@example.com", "email typed@example.com, "+others+", email second@example.com")
	saves("")
	both("emptied", "second@example.com", others+", email second@example.com")
	saves("")
	both("emptied again", "", others)
}
