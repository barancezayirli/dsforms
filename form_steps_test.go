package main

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

// The list of what happens after a submit (T34 of phase 4; after-a-submit.md R3, R5, AC1, AC2,
// AC4, AC9, design E8, E9, E43, E66, E68). The driver is in form_steps_driver_test.go; what is typed
// on the page of a step in form_steps_typed_test.go, the tests of one in form_steps_tried_test.go,
// the hosted service in hosted_form_steps_test.go, and what only a browser shows in e2e/steps.spec.ts.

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
func TestEachKindIsPickedAndAdded(t *testing.T) { // ACT-R3, ACT-AC1, ACT-AC3, form.action.pick and each kind's
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	hasPlaces(t, s)
	want := ""
	for i, kind := range typedKinds() {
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
		notSaid(t, "form.action.pick", "the page", pick.words, "sheet")

		page := v.adds("f1", kind)
		page.saysAll(t, "form.action", kind.pick, "All actions", saveAction)
		if asks := strings.Contains(page.words, runItFor); asks != (kind.kind != store.StepPage) {
			t.Errorf("TAG-R3 the page of %q asks which messages it runs for: %v", kind.pick, asks)
		}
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
		switch kind.kind {
		case store.StepPage:
			path, form = v.chooses(page, saveAction, landsOwn, typing{kind.field: "  " + kind.good + " "})
		case store.StepWaitlist: // nobody types it
			path, form = v.fills(page, saveAction, typing{kind.field: kind.good})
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
	for hint, kind := range map[string]store.StepKind{
		eachAsJSON: store.StepWebhook,
		"In Discord: channel settings, then Integrations.": store.StepDiscord,
		// Where its address comes from (AC3): the app, the switch, the channel, and then the copy.
		"In Slack: make an app at api.slack.com/apps, turn on Incoming Webhooks, add one to a channel, and copy its address.": store.StepSlack,
		"Other pages of the same site are allowed too, with _redirect in your form.":                                          store.StepPage,
		"Simple, and it fits your visitor's light or dark setting.":                                                           store.StepPage,
	} {
		at := slices.IndexFunc(typedKinds(), func(k anAction) bool { return k.kind == kind })
		v.opensStep("f1", at+1).saysAll(t, "form.action."+string(kind), hint)
	}
	if page := v.opensStep("f1", len(typedKinds())); page.link(t, seeOurPage) != "/f/f1/thanks" {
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
	hasPlaces(t, s)
	pages := map[string]answer{}
	for _, kind := range typedKinds() {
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
	if got := offered(pick); !slices.Equal(got, []string{"email", "twenty", "slack", "discord", "waitlist", "webhook"}) || strings.Count(pick.words, "Already in the list") != 1 {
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
	for _, kind := range typedKinds() {
		target := "https://typed.example/zz?a=1&b=2"
		switch kind.kind {
		case store.StepEmail:
			target = "typed@example.com"
		case store.StepWaitlist:
			target = kind.good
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
	v, s, server, at := aChatOf(t, noRounds())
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
			r, s := testRouterWith(t, func(d *serverDeps) { d.work = noRounds() })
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
		r, s := testRouterWith(t, func(d *serverDeps) { d.work = noRounds() })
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

// tabOfBasics is the page of Basics that somebody has open while others change the list of the form.
type tabOfBasics struct {
	t    *testing.T
	v    *visitor
	in   func(do func(s *store.Store))
	form string
	ids  []string
	page answer
}

// eachTab has one open on an install and one on the service, of a form with these steps.
func eachTab(t *testing.T, list []string, do func(t *testing.T, b *tabOfBasics)) {
	t.Helper()
	opens := func(t *testing.T, v *visitor, in func(func(*store.Store))) {
		b := &tabOfBasics{t: t, v: v, in: in, form: "zz-old"}
		in(func(s *store.Store) { b.ids = ofSteps(t, s, b.form, list...) })
		b.page = v.at("/forms/" + b.form + "/edit")
		do(t, b)
	}
	t.Run("an install", func(t *testing.T) {
		t.Parallel()
		r, s := testRouter(t)
		aForm(t, s, "zz-old", "Quote request")
		opens(t, admin(t, r), func(do func(*store.Store)) { do(s) })
	})
	t.Run("the service", func(t *testing.T) {
		t.Parallel()
		h, _, _ := goesOut(t, 100)
		h.addsForm(h.acme, store.Form{ID: "zz-old", Name: "Quote request"})
		opens(t, h.as(h.ada, h.acme), func(do func(*store.Store)) { h.in(h.acme, do) })
	})
}

// is the name of the form and its steps, as they are stored.
func (b *tabOfBasics) is() (name, steps string) {
	b.t.Helper()
	b.in(func(s *store.Store) {
		f, err := s.GetForm(b.form)
		if err != nil {
			b.t.Fatal(err)
		}
		name, steps = f.Name, flow(b.t, s, b.form)
	})
	return name, steps
}

// saves presses "Save changes" on a page of Basics.
func (b *tabOfBasics) saves(page answer, what typing) answer {
	b.t.Helper()
	return b.v.lands(b.v.press(page, "Save changes", what))
}

const (
	basicsName, basicsTo = "Name", "Send an email to"
	oneAt, twoAt, mineAt = "email one@people.example", "email two@people.example", "mine@people.example"
	aSlack               = "slack http://hook.example/zz1"
)

// isNow is what a page says once somebody else has changed the address, and to which: "" is to none.
// An address is set apart, as each is that stands in a sentence.
func isNow(address string) string {
	if address == "" {
		return "It is empty now."
	}
	return "It is \u2068" + address + "\u2069 now."
}

// toldOf says whether a page that saved nothing says so, with the address that is stored now.
func (b *tabOfBasics) toldOf(page answer) error {
	b.t.Helper()
	first := ""
	b.in(func(s *store.Store) {
		f, err := s.GetForm(b.form) // whose address is that of the first email step that is on (E68)
		if err != nil {
			b.t.Fatal(err)
		}
		first = f.EmailTo
	})
	want := isNow(first) + " Nothing was saved. Press Save changes again to use what you typed."
	if says := strings.TrimSpace(notices(page) + " " + reasonAt(page)); !strings.Contains(says, want) || strings.Contains(says, "Saved.") {
		return fmt.Errorf("the page says %q, want %q", says, want)
	}
	return nil
}

// sinceOpened is what others did to the list while a page of Basics was open, and what the steps are
// once another address, or none, is saved over that, which is then the first address (E68).
var sinceOpened = map[string]struct {
	list           []string
	change         func(s *store.Store, form string, ids []string) error
	saved, emptied string
}{
	"moved behind another": {[]string{oneAt, aSlack, twoAt}, func(s *store.Store, _ string, ids []string) error { return s.MoveStep(ids[0], 3) },
		aSlack + ", email " + mineAt + ", " + oneAt, aSlack + ", " + oneAt},
	"switched off": {[]string{oneAt, aSlack, twoAt}, func(s *store.Store, _ string, ids []string) error { return s.SwitchOffStep(ids[0]) },
		"-" + oneAt + ", " + aSlack + ", email " + mineAt, "-" + oneAt + ", " + aSlack},
	"removed": {[]string{oneAt, aSlack, twoAt}, func(s *store.Store, _ string, ids []string) error { return s.RemoveStep(ids[0]) },
		aSlack + ", email " + mineAt, aSlack},
	"changed": {[]string{oneAt, aSlack, twoAt}, func(s *store.Store, _ string, ids []string) error {
		return goesTo(s, ids[0], "theirs@people.example")
	}, "email " + mineAt + ", " + aSlack + ", " + twoAt, aSlack + ", " + twoAt},
	"the only one, removed": {[]string{oneAt, aSlack}, func(s *store.Store, _ string, ids []string) error { return s.RemoveStep(ids[0]) },
		"email " + mineAt + ", " + aSlack, aSlack},
	"the only one, off": {[]string{oneAt, aSlack}, func(s *store.Store, _ string, ids []string) error { return s.SwitchOffStep(ids[0]) },
		"email " + mineAt + ", -" + oneAt + ", " + aSlack, "-" + oneAt + ", " + aSlack},
	"added, where none was": {[]string{aSlack}, func(s *store.Store, form string, _ []string) error {
		_, err := s.AddStep(store.Step{FormID: form, Kind: store.StepEmail, On: true, Target: "theirs@people.example"})
		return err
	}, aSlack + ", email " + mineAt, ""},
}

// changes does to its list what others did.
func (b *tabOfBasics) changes(how func(s *store.Store, form string, ids []string) error) {
	b.t.Helper()
	b.in(func(s *store.Store) {
		if err := how(s, b.form, b.ids); err != nil {
			b.t.Fatal(err)
		}
	})
}

// TestAnOldBasicsOverwritesNoOtherAddress: the list was changed since the page was opened, so that
// the first address is no longer the one that it shows. A save of the name alone leaves the steps as
// they are; one of another address saves nothing, keeps what was typed and says why.
func TestAnOldBasicsOverwritesNoOtherAddress(t *testing.T) { // ACT-AC4, ACT-AC1, E68
	t.Parallel()
	for since, tc := range sinceOpened {
		t.Run(since, func(t *testing.T) {
			t.Parallel()
			eachTab(t, tc.list, func(t *testing.T, b *tabOfBasics) {
				b.changes(tc.change)
				_, others := b.is()
				shown := filled(t, b.page, b.v.root+"/admin/forms/"+b.form+"/edit").Get("email_to")

				typed := []string{mineAt}
				if shown != "" {
					typed = append(typed, "") // emptied, which would remove the step
				}
				for _, address := range typed {
					a := b.saves(b.page, typing{basicsName: "zz-new", basicsTo: address})
					if name, steps := b.is(); name != "Quote request" || steps != others {
						t.Errorf("ACT-AC4 with the address %q typed too, the form is %q and the steps are %q; want nothing saved, %q", address, name, steps, others)
					}
					if err := b.toldOf(a); err != nil {
						t.Errorf("ACT-AC4 with the address %q typed too: %v", address, err)
					}
					if a.buttonOf("Save changes") == nil {
						t.Fatalf("ACT-AC4 what was typed can't be saved again: %d %.300s", a.status, a.reads())
					}
					if left := filled(t, a, b.v.root+"/admin/forms/"+b.form+"/edit"); left.Get("name") != "zz-new" || left.Get("email_to") != address {
						t.Errorf("ACT-AC4 in the fields stand %q and %q, want all that was typed", left.Get("name"), left.Get("email_to"))
					}
				}

				// A mistake first: the page that says so still shows the address of before.
				wrong := b.saves(b.page, typing{basicsName: ""})
				if name, steps := b.is(); name != "Quote request" || steps != others || wrong.buttonOf("Save changes") == nil {
					t.Fatalf("ACT-AC4 without a name the form is %q, and the steps are %q", name, steps)
				}
				for what, page := range map[string]answer{"the old page": b.page, "the page after a mistake": wrong} {
					a := b.saves(page, typing{basicsName: "zz-" + what})
					if name, steps := b.is(); name != "zz-"+what || steps != others || !strings.Contains(notices(a), "Saved.") {
						t.Errorf("ACT-AC4 %s saves the name alone: it is %q, the steps are %q, and the page says %q; want the name, and %q", what, name, steps, notices(a), others)
					}
				}
			})
		})
	}
}

// TestAfterTheWarningASecondPressSaves what was typed, by somebody who was told. Whoever changes the
// address once more in between is not overwritten either: it is said again.
func TestAfterTheWarningASecondPressSaves(t *testing.T) { // ACT-AC4, ACT-AC1, E68, review b
	t.Parallel()
	for since, tc := range sinceOpened {
		for address, want := range map[string]string{mineAt: tc.saved, "": tc.emptied} {
			if address == "" && tc.list[0] == aSlack {
				continue // it was empty when it was opened
			}
			t.Run(since+", and typed "+address, func(t *testing.T) {
				t.Parallel()
				eachTab(t, tc.list, func(t *testing.T, b *tabOfBasics) {
					b.changes(tc.change)
					told := b.saves(b.page, typing{basicsName: "zz-new", basicsTo: address})
					if err := b.toldOf(told); err != nil {
						t.Errorf("ACT-AC4 the first press: %v", err)
					}
					// A mistake on the page that told them, which makes them no stranger to it.
					wrong := b.saves(told, typing{basicsName: ""})
					if name, _ := b.is(); name != "Quote request" || wrong.buttonOf("Save changes") == nil {
						t.Fatalf("ACT-AC4 without a name the form is %q", name)
					}
					a := b.saves(wrong, typing{basicsName: "zz-new"})
					if name, steps := b.is(); name != "zz-new" || steps != want || !strings.Contains(notices(a), "Saved.") {
						t.Errorf("ACT-AC4 pressed again, the form is %q, the steps are %q, and the page says %q; want what was typed, %q", name, steps, notices(a)+reasonAt(a), want)
					}
				})
			})
		}
	}
	t.Run("and changed once more", func(t *testing.T) {
		t.Parallel()
		eachTab(t, []string{oneAt, aSlack}, func(t *testing.T, b *tabOfBasics) {
			page, typed := b.page, typing{basicsName: "zz-new", basicsTo: mineAt}
			for _, theirs := range []string{"theirs@people.example", "again@people.example"} {
				b.changes(func(s *store.Store, _ string, ids []string) error { return goesTo(s, ids[0], theirs) })
				page = b.saves(page, typed)
				if name, steps := b.is(); name != "Quote request" || steps != "email "+theirs+", "+aSlack {
					t.Fatalf("ACT-AC4 over %s the form is %q, and the steps are %q", theirs, name, steps)
				}
				if err := b.toldOf(page); err != nil {
					t.Errorf("ACT-AC4 over %s: %v", theirs, err)
				}
				typed = nil // it stands there
			}
			b.saves(page, nil)
			if name, steps := b.is(); name != "zz-new" || steps != "email "+mineAt+", "+aSlack {
				t.Errorf("ACT-AC4 after the last word the form is %q, and the steps are %q", name, steps)
			}
		})
	})
}

// TestAnOldEditPageNamesTheAddressThatIsStored: a page of 1.3.0 doesn't say what it showed, and saves
// nothing. Where another address is stored than the one it sends, the next page names that one, since
// "Save changes" there writes over it.
func TestAnOldEditPageNamesTheAddressThatIsStored(t *testing.T) { // ACT-AC4, ACT-AC52, E68
	t.Parallel()
	for is, list := range map[string][]string{"one@people.example": {oneAt, aSlack}, "": {aSlack}} {
		eachTab(t, list, func(t *testing.T, b *tabOfBasics) {
			at := b.v.root + "/admin/forms/" + b.form + "/edit"
			old := func(address string) answer {
				return b.v.post(at, url.Values{"name": {"zz-new"}, "email_to": {address}, "redirect": {""}, "webhook_url": {""}, "webhook_format": {"generic"}, "spam_threshold": {"0"}})
			}
			_, before := b.is()
			a := old(mineAt)
			if name, steps := b.is(); name != "Quote request" || steps != before || !strings.Contains(mainOf(a).words, isNow(is)) {
				t.Errorf("ACT-AC4 stored is %q and %s is sent: the form is %q, the steps are %q, and the page says %q; want %q", is, mineAt, name, steps, mainOf(a).words, isNow(is))
			}
			if same := mainOf(old(is)).words; strings.Contains(same, "It is ") {
				t.Errorf("ACT-AC4 stored is %q, which is sent, and the page says %q; want nothing of the address", is, same)
			}
			b.saves(a, nil)
			if name, steps := b.is(); name != "zz-new" || !strings.HasPrefix(steps, "email "+mineAt) {
				t.Errorf("ACT-AC4 pressed again the form is %q, and the steps are %q; want what was typed", name, steps)
			}
		})
	}
}

// TestOnlyAPageThatSaysWhatItShowedIsToldOfAChange: of a page of 1.3.0 nobody knows whether the address
// was changed since, or only typed anew, so it is told which one is stored, and no more. The page that
// it is given next says what it showed.
func TestOnlyAPageThatSaysWhatItShowedIsToldOfAChange(t *testing.T) { // ACT-AC4, ACT-AC52, E68
	t.Parallel()
	const since, nothing = "This address was changed in the meantime.", " Nothing was saved. Press Save changes again to use what you typed."
	for is, list := range map[string][]string{"one@people.example": {oneAt, aSlack}, "": {aSlack}} {
		eachTab(t, list, func(t *testing.T, b *tabOfBasics) {
			old := b.v.post(b.v.root+"/admin/forms/"+b.form+"/edit", url.Values{"name": {"zz-new"}, "email_to": {mineAt}, "redirect": {""}, "webhook_url": {""}, "webhook_format": {"generic"}, "spam_threshold": {"0"}})
			if says, want := reasonAt(old), isNow(is)+nothing; says != want || strings.Contains(old.words, "in the meantime") {
				t.Errorf("ACT-AC4 stored is %q, and an old page sends another: it is told %q, want %q and nothing of a change", is, says, want)
			}
			b.changes(func(s *store.Store, form string, _ []string) error {
				return s.SaveBasics(form, "Quote request", "theirs@people.example")
			})
			_, before := b.is()
			next := b.saves(old, nil)
			if says, want := reasonAt(next), since+" "+isNow("theirs@people.example")+nothing; says != want {
				t.Errorf("ACT-AC4 changed while the next page was open, that one is told %q, want %q", says, want)
			}
			if name, steps := b.is(); name != "Quote request" || steps != before {
				t.Errorf("ACT-AC4 the form is %q, and the steps are %q, want %q: nothing was to be saved", name, steps, before)
			}
		})
	}
}

// TestAnOldBasicsStillSavesItsAddress where the step that it shows is the first address all the same.
// A save that does not say what was shown is taken as before.
func TestAnOldBasicsStillSavesItsAddress(t *testing.T) { // ACT-AC1, ACT-AC4, E68
	t.Parallel()
	eachTab(t, []string{oneAt, aSlack, twoAt}, func(t *testing.T, b *tabOfBasics) {
		b.in(func(s *store.Store) {
			if err := s.MoveStep(b.ids[0], 2); err != nil { // it is still the first email
				t.Fatal(err)
			}
		})
		a := b.saves(b.page, typing{basicsName: "zz-new", basicsTo: mineAt})
		if name, steps := b.is(); name != "zz-new" || steps != aSlack+", email "+mineAt+", "+twoAt || !strings.Contains(notices(a), "Saved.") {
			t.Errorf("ACT-AC4 a new address is typed: the form is %q, the steps are %q, and the page says %q", name, steps, notices(a))
		}
		b.v.lands(b.v.post(b.v.root+"/admin/forms/"+b.form+"/edit", url.Values{"name": {"zz-more"}, "email_to": {"more@people.example"}}))
		if name, steps := b.is(); name != "zz-more" || steps != aSlack+", email more@people.example, "+twoAt {
			t.Errorf("E68 sent without what was shown: the form is %q, and the steps are %q", name, steps)
		}
	})
}

// TestBasicsIsSavedWhileItsAddressIsChanged elsewhere, whichever query the other comes before: what
// they typed is never lost without a word.
func TestBasicsIsSavedWhileItsAddressIsChanged(t *testing.T) { // ACT-AC4, E68
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	id := ofSteps(t, s, "f1", oneAt)[0]
	page := v.at("/forms/f1/edit")
	theirs := colleagueOf(t, s)
	q := watchQueries(t, s)
	for what, typed := range map[string]typing{"the name alone": {basicsName: "zz-new"}, "a new address too": {basicsName: "zz-new", basicsTo: mineAt}} {
		q.eachTime(t, func(int) answer {
			q.Unwatched(func() {
				v.theList("f1") // which takes what an earlier save had to say
				if _, err := s.DB().Exec("UPDATE forms SET name = 'Quote request' WHERE id = 'f1'"); err != nil {
					t.Fatal(err)
				}
				if err := goesTo(s, id, "one@people.example"); err != nil {
					t.Fatal(err)
				}
			})
			return v.press(page, "Save changes", typed)
		}, func(int) {
			if err := goesTo(theirs, id, "theirs@people.example"); err != nil {
				t.Error(err)
			}
		}, func(where string, _ int, a answer) {
			q.Unwatched(func() {
				f, err := s.GetForm("f1")
				if err != nil {
					t.Fatal(err)
				}
				a = plainly(v.lands(a))
				saved := strings.Contains(notices(a), "Saved.")
				if got := flow(t, s, "f1"); got != "email theirs@people.example" || saved != (f.Name == "zz-new") || !saved && what == "the name alone" {
					t.Errorf("ACT-AC4 %s, %s: the form is %q, the steps are %q, and the page says %q", what, where, f.Name, got, notices(a)+reasonAt(a))
				}
			})
		})
	}
}

// TestTheNoticeHoldsForEachWayOfFailing: an address that answers with an error did answer.
func TestTheNoticeHoldsForEachWayOfFailing(t *testing.T) { // ACT-AC1, E65, form.actions.failing
	t.Parallel()
	r, s := testRouterWith(t, func(d *serverDeps) { d.work = noRounds() })
	v := admin(t, r)
	now := time.Now().UTC().Truncate(time.Second)
	for n, kind := range goOut() {
		form := "f" + string(kind.kind)
		aForm(t, s, form, "Quote request")
		id := ofSteps(t, s, form, string(kind.kind)+" "+kind.good)[0]
		for i := range 2 {
			ranAs(t, s, form, fmt.Sprint("m", n, i), id, "fails", now.Add(time.Duration(i-5)*time.Minute))
			says := notices(v.theList(form))
			if says == "" || regexp.MustCompile(`(?i)\banswer|\breach`).MatchString(says) {
				t.Errorf("ACT-AC1 of %s, which failed %d times, the notice is %q; want what holds however it failed", kind.kind, i+1, says)
			}
			if kind.kind == store.StepEmail && !strings.Contains(says, "was not sent") {
				t.Errorf("ACT-AC1 of an email the notice is %q, want that it was not sent", says)
			}
		}
	}
}

// TestTheNoticeStandsWhereAMessageHasTheButton, and only there: it says that the message can be tried again.
func TestTheNoticeStandsWhereAMessageHasTheButton(t *testing.T) { // P5E-1, ACT-AC1, ACT-AC13, TAG-R3
	t.Parallel()
	const says = "You can try it again on that message."
	for what, does := range map[string]func(s *store.Store, step store.Step) error{
		"nothing happened since": nil,
		"the tag was taken off": func(s *store.Store, _ store.Step) error {
			_, err := s.Untag("m1", "Sales lead", time.Now())
			return err
		},
		"the step is for another tag": func(s *store.Store, step store.Step) error {
			step.OnlyTag = "big order"
			return s.ChangeStep(step)
		},
		"it was marked as spam": func(s *store.Store, _ store.Step) error {
			_, err := s.HoldByHand("m1", "ada", store.NoLimit())
			return err
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			r, s := testRouterWith(t, func(d *serverDeps) { d.work = noRounds() })
			v, now := admin(t, r), time.Now().UTC().Truncate(time.Second)
			aForm(t, s, "f1", "Quote request")
			step, err := s.AddStep(store.Step{FormID: "f1", Kind: store.StepWebhook, On: true, Target: "https://hooks.example/zz", OnlyTag: "sales lead", AddedAt: now.Add(-time.Hour)})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.TakeSubmission(store.Submission{ID: "m1", FormID: "f1", RawData: `{"name":"Ada"}`, CreatedAt: now.Add(-time.Minute)}, store.NoLimit()); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Tag("m1", "Sales lead", false, now); err != nil {
				t.Fatal(err)
			}
			endsAs(t, s, "m1", step.ID, "fails", now)
			if does != nil {
				if err := does(s, step); err != nil {
					t.Fatal(err)
				}
			}
			list, message := v.theList("f1"), must(t, v.lands(v.get("/admin/forms/f1/submissions/m1")), http.StatusOK)
			missed, err := s.Missed(store.StepWebhook)
			if err != nil {
				t.Fatal(err)
			}
			button := message.buttonOf("Try again") != nil
			if want := does == nil; button != want || (missed == 1) != want || strings.Contains(notices(list), says) != want || strings.Contains(list.reads(), "failing") != want {
				t.Errorf("P5E-1 %s: the message has the button: %v, %d can be tried again, and the list says %q, and its steps are %.300s; want all of it: %v",
					what, button, missed, notices(list), list.reads(), want)
			}
		})
	}
}
