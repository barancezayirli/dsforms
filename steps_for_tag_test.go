package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/tags"
)

// "Run it for" on the page of a step (T52 of phase 5; TAG-R3, TAG-AC4, design E4 and E7; drawn in
// planning/design/batch-9, form.action.tag and form.action.tag.errors). The driver is in
// form_steps_driver_test.go, and a step that waits for a person in steps_waiting_test.go.

const (
	runItFor    = "Run it for"
	everyOne    = "Every message"
	onlyTagged  = "Only messages with a tag"
	whenTagged  = "It runs when the tag is added."
	itsTag      = "Tag"
	usedHere    = "Used on this form: "
	noTagTyped  = `Type a tag, or choose "Every message".`
	withTheTag  = "only with the tag"
	notSavedYet = "Not saved yet. Press Save action to keep it."
)

// theStepOf is a step as the store has it.
func theStepOf(t *testing.T, s *store.Store, form, id string) store.Step {
	t.Helper()
	all := theStepsOf(t, s, form)
	at := slices.IndexFunc(all, func(o store.Step) bool { return o.ID == id })
	if at < 0 {
		t.Fatalf("%s has no step %s, but %+v", form, id, all)
	}
	return all[at]
}

// goesTo has a step that waits for nobody go somewhere else, as somebody who saves its page.
func goesTo(s *store.Store, id, target string) error {
	var tag string
	if err := s.DB().QueryRow("SELECT only_tag FROM steps WHERE id = ?", id).Scan(&tag); err != nil {
		return err
	}
	return s.ChangeStep(store.Step{ID: id, Target: target, OnlyTag: tag})
}

// theStepsOf are all steps of a form.
func theStepsOf(t *testing.T, s *store.Store, form string) []store.Step {
	t.Helper()
	all, err := s.Steps(form)
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// forTag gives a form a step for a tag alone, as "slack https://…".
func forTag(t *testing.T, s *store.Store, form, tag, one string) (id string) {
	t.Helper()
	kind, target, _ := strings.Cut(one, " ")
	made, err := s.AddStep(store.Step{FormID: form, Kind: store.StepKind(kind), On: true, Target: target, OnlyTag: tag, AddedAt: time.Now().Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	return made.ID
}

// tagged gives a form a message with these tags.
func tagged(t *testing.T, s *store.Store, form, id string, names ...string) {
	t.Helper()
	accepted(t, s, form, id, 0, map[string]string{"name": "Ada"})
	for _, name := range names {
		if _, err := s.Tag(id, name, false, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
}

// runsFor is which messages the page of a step says it runs for: the words of what is picked, and
// what stands in the field of the tag. Both are "" where the page does not ask.
func runsFor(t *testing.T, page answer) (picked, tag string) {
	t.Helper()
	for _, l := range strings.Split(page.body, "<label")[1:] {
		l, _, _ = strings.Cut("<label"+l, "</label")
		els, says := readHTML(l + "</label>")
		for _, el := range els {
			for _, choice := range []string{everyOne, onlyTagged} {
				if el.attr("type") == "radio" && strings.HasPrefix(says, choice) && el.has("checked") {
					if picked != "" {
						t.Errorf("TAG-R3 %s has both picked, %q and %q", page.path, picked, choice)
					}
					picked = choice
				}
			}
		}
	}
	if picked != "" {
		tag, _ = stands(t, page, itsTag)
	}
	return picked, tag
}

// runFor is what a page sends once it is chosen which messages the step runs for.
func (v *visitor) runFor(page answer, button, choice, tag string, what typing) (path string, form url.Values) {
	v.t.Helper()
	all := typing{itsTag: tag}
	for label, text := range what {
		all[label] = text
	}
	return v.chooses(page, button, choice, all)
}

// TestEachKindButThePageCanBeForATag: new, there, changed, and for every message again. A tag that
// nobody used yet is as good as another.
func TestEachKindButThePageCanBeForATag(t *testing.T) { // TAG-AC4, TAG-R3, form.action.tag
	t.Parallel()
	for _, kind := range typedKinds() {
		if kind.kind == store.StepPage {
			continue
		}
		t.Run(string(kind.kind), func(t *testing.T) {
			t.Parallel()
			r, s := testRouter(t)
			v := admin(t, r)
			aForm(t, s, "f1", "Quote request")
			hasPlaces(t, s)
			page := v.adds("f1", kind)
			page.saysAll(t, "form.action.tag", runItFor, everyOne, onlyTagged, whenTagged)
			page.saysNone(t, "form.action.tag", usedHere)
			if picked, tag := runsFor(t, page); picked != everyOne || tag != "" {
				t.Errorf("TAG-R3 a new step is for %q, with the tag %q; want %q", picked, tag, everyOne)
			}
			done := v.lands(v.post(v.runFor(page, saveAction, onlyTagged, "  Sales   LEAD ", typing{kind.field: kind.good})))
			all, err := s.Steps("f1")
			if err != nil || len(all) != 1 || all[0].OnlyTag != "sales lead" || !all[0].On || all[0].Waits || all[0].Target != kind.good {
				t.Fatalf("TAG-AC4 added for a tag, the steps are %+v, %v; the page says %q", all, err, notices(done)+reasonAt(done))
			}
			id := all[0].ID
			row := v.stepAt(plainly(done), 1)
			if !strings.Contains(row.part.reads(), withTheTag+" sales lead") || !slices.Contains(row.tags, "sales lead") || !row.on {
				t.Errorf("TAG-AC4 the list says %q, with the tags %q; want %q and the tag", row.part.reads(), row.tags, withTheTag)
			}

			for _, tc := range []struct {
				what, choice, tag, want string
			}{
				{"another tag", onlyTagged, "Big order", "big order"},
				{"every message", everyOne, "Big order", ""}, // what is left in the field counts for nothing
				{"a tag again", onlyTagged, "größe", "größe"},
			} {
				open := v.opensStep("f1", 1)
				a := v.lands(v.post(v.runFor(open, saveAction, tc.choice, tc.tag, nil)))
				now := theStepOf(t, s, "f1", id)
				if now.OnlyTag != tc.want || !now.On || now.Target != kind.good || !strings.Contains(notices(a), "Saved.") {
					t.Errorf("TAG-AC4 saved for %s it is %+v, and the page says %q", tc.what, now, notices(a)+reasonAt(a))
				}
				says := v.stepAt(v.theList("f1"), 1)
				if strings.Contains(says.part.reads(), withTheTag) != (tc.want != "") {
					t.Errorf("TAG-AC4 saved for %s the list says %q", tc.what, says.part.reads())
				}
				want := map[bool]string{true: everyOne, false: onlyTagged}[tc.want == ""]
				if picked, tag := runsFor(t, v.opensStep("f1", 1)); picked != want || tag != tc.want {
					t.Errorf("TAG-AC4 opened again after %s it is for %q %q, want %q %q", tc.what, picked, tag, want, tc.want)
				}
			}

			// Saved again as it stands, and while it is off.
			if err := s.SwitchOffStep(id); err != nil {
				t.Fatal(err)
			}
			v.lands(v.press(v.opensStep("f1", 1), saveAction, nil))
			if now := theStepOf(t, s, "f1", id); now.OnlyTag != "größe" || now.On || now.Target != kind.good {
				t.Errorf("TAG-R3 saved again, off and as it stands, it is %+v", now)
			}
		})
	}
}

// TestThePageAVisitorLandsOnIsForEverybody: it is not asked, and whoever sends a tag all the same
// changes nothing by it.
func TestThePageAVisitorLandsOnIsForEverybody(t *testing.T) { // TAG-R3, E7
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	kind := kindNamed(store.StepPage)
	// The names of the fields are those of a kind that asks.
	_, names := v.runFor(v.adds("f1", kindNamed(store.StepEmail)), saveAction, onlyTagged, "sales lead", nil)
	for _, what := range []string{"a new one", "one that is there"} {
		var page answer
		if what == "a new one" {
			page = v.adds("f1", kind)
		} else {
			page = v.opensStep("f1", 1)
		}
		page.saysNone(t, "TAG-R3 "+what, runItFor, onlyTagged)
		path, form := v.chooses(page, saveAction, landsOwn, typing{kind.field: "https://shop.example/" + url.PathEscape(what)})
		for name, value := range names {
			if !form.Has(name) {
				form[name] = value
			}
		}
		a := v.lands(v.post(path, form))
		all, err := s.Steps("f1")
		if err != nil || len(all) != 1 || all[0].OnlyTag != "" || !all[0].On || a.status != http.StatusOK {
			t.Fatalf("E7 %s sent with a tag: the steps are %+v, %v, and the page is %d", what, all, err, a.status)
		}
	}
}

// TestATagThatIsNone stands at its field with why, and everything typed stays.
func TestATagThatIsNone(t *testing.T) { // TAG-AC4, TAG-R2, form.action.tag.errors
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	kind := kindNamed(store.StepEmail)
	ofSteps(t, s, "f1", "email sales@example.com")
	why := func(typed string) string {
		_, err := tags.Clean(typed)
		if err == nil {
			t.Fatalf("%q is a tag", typed)
		}
		return err.Error()
	}
	for _, tc := range []struct{ typed, says string }{
		{"", noTagTyped},
		{" \t ", noTagTyped},
		{strings.Repeat("a", 41), why(strings.Repeat("a", 41))},
		{"sales, big", why("sales, big")},
		{"...", why("...")},
		{`<b>"zz"</b>` + "\x00", why(`<b>"zz"</b>` + "\x00")},
	} {
		for what, page := range map[string]answer{"new": v.adds("f1", kind), "there": v.opensStep("f1", 1)} {
			before, err := s.Steps("f1")
			if err != nil {
				t.Fatal(err)
			}
			a := plainly(v.post(v.runFor(page, saveAction, onlyTagged, tc.typed, typing{kind.field: "other@example.com"})))
			where := fmt.Sprintf("TAG-AC4 %s, with the tag %q", what, tc.typed)
			after, err := s.Steps("f1")
			if err != nil || fmt.Sprint(after) != fmt.Sprint(before) || a.to != "" || a.status != http.StatusOK {
				t.Fatalf("%s: %d to %q, and the steps are %+v, were %+v", where, a.status, a.to, after, before)
			}
			if got := reasonAt(a); got != tc.says {
				t.Errorf("%s: at the field stands %q, want %q", where, got, tc.says)
			}
			picked, _ := runsFor(t, a)
			_, wrong := stands(t, a, itsTag)
			to, toWrong := stands(t, a, kind.field)
			if picked != onlyTagged || !wrong || toWrong || to != "other@example.com" {
				t.Errorf("%s: picked is %q, wrong is the tag: %v, the address: %v, which holds %q", where, picked, wrong, toWrong, to)
			}
			focused := slices.ContainsFunc(a.elements, func(el element) bool { return el.has("autofocus") && el.attr("aria-invalid") == "true" })
			if !focused {
				t.Errorf("%s: the field is not the one to type in next", where)
			}
		}
	}
	// Two mistakes at once: both are said.
	a := v.post(v.runFor(v.opensStep("f1", 1), saveAction, onlyTagged, "", typing{kind.field: "zz"}))
	_, tagWrong := stands(t, a, itsTag)
	if to, wrong := stands(t, a, kind.field); !wrong || !tagWrong || to != "zz" {
		t.Errorf("TAG-AC4 with a wrong address and no tag, wrong are the address: %v, and the tag: %v", wrong, tagWrong)
	}
}

// TestTheTagsOfTheFormStandUnderTheField, the most used first, and none of another form or of a
// message that is held alone.
func TestTheTagsOfTheFormStandUnderTheField(t *testing.T) { // TAG-AC4, form.action.tag
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	aForm(t, s, "f2", "Contact")
	tagged(t, s, "f1", "m1", "Sales lead", "support")
	tagged(t, s, "f1", "m2", "sales lead", "support")
	tagged(t, s, "f1", "m3", "sales lead", "R&D / old")
	tagged(t, s, "f2", "m4", "zz-theirs")
	tagged(t, s, "f1", "m5", "zz-held")
	if _, err := s.HoldByHand("m5", "ada", store.NoLimit()); err != nil {
		t.Fatal(err)
	}
	forTag(t, s, "f1", "zz-only-the-step", "email sales@example.com")
	for what, page := range map[string]answer{"new": v.adds("f1", kindNamed(store.StepSlack)), "there": v.opensStep("f1", 1)} {
		page.saysAll(t, "TAG-AC4 "+what, usedHere+"Sales lead, support, R&D / old.")
		notSaid(t, "TAG-AC4", "the page of a step, "+what, page.reads(), "zz-theirs", "zz-held")
	}
}

// TestOnlyTheTagsMostUsedStandUnderTheField, twelve of them, and how many others there are: the field takes any.
func TestOnlyTheTagsMostUsedStandUnderTheField(t *testing.T) { // F3 of the check of phase 5, TAG-AC4, form.action.tag
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	many(t, s, "f1", 60)
	names := make([]string, 12)
	for i := range names {
		names[i] = fmt.Sprintf("tag %03d", i+1)
	}
	for _, tt := range []struct {
		tags int
		says string
	}{
		{1, "tag 001."},
		{12, strings.Join(names, ", ") + "."},
		{13, strings.Join(names, ", ") + " and 1 more."},
		{15, strings.Join(names, ", ") + " and 3 more."},
		{250, strings.Join(names, ", ") + " and 238 more."}, // more than are ever listed
	} {
		// The first ones are on more messages, so that they are the most used.
		if _, err := s.DB().Exec(`DELETE FROM tags`); err != nil {
			t.Fatal(err)
		}
		if _, err := s.DB().Exec(`WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < ?), m(k) AS (SELECT 1 UNION ALL SELECT k + 1 FROM m WHERE k < 20)
			INSERT INTO tags (submission_id, form_id, key, name) SELECT 'f1-' || (1 + (n + k) % 60), 'f1', printf('tag %03d', n), printf('tag %03d', n) FROM i, m WHERE k <= max(1, 20 - n)`, tt.tags); err != nil {
			t.Fatal(err)
		}
		page := v.adds("f1", kindNamed(store.StepSlack))
		_, says, there := strings.Cut(page.reads(), usedHere)
		if !there || !strings.HasPrefix(strings.Replace(says, ", and ", " and ", 1), tt.says) {
			t.Errorf("F3 of %d tags the page says %q%.300q, want %q", tt.tags, usedHere, says, tt.says)
		}
	}
}

// TestATestOfAStepForATag sends what is typed at once, saves nothing, and keeps what was chosen.
func TestATestOfAStepForATag(t *testing.T) { // TAG-AC4, ACT-R3
	t.Parallel()
	v, s, server, at := aChat(t)
	aForm(t, s, "f1", "Quote request")
	id := ofSteps(t, s, "f1", "slack "+at+"/a/zz1")[0]
	a := plainly(v.lands(v.post(v.runFor(v.opensStep("f1", 1), sendATest, onlyTagged, "Sales lead", nil))))
	if got := server.got(); len(got) != 1 {
		t.Errorf("TAG-AC4 the test sent %q, want one message", got)
	}
	if picked, tag := runsFor(t, a); picked != onlyTagged || tag != "Sales lead" {
		t.Errorf("TAG-AC4 after a test the page has %q with the tag %q", picked, tag)
	}
	a.saysAll(t, "TAG-AC4 the tag alone is not saved", notSavedYet)
	if now := theStepOf(t, s, "f1", id); now.OnlyTag != "" {
		t.Errorf("TAG-AC4 a test saves the tag %q", now.OnlyTag)
	}
	v.lands(v.press(a, saveAction, nil))
	if now := theStepOf(t, s, "f1", id); now.OnlyTag != "sales lead" || now.Target != at+"/a/zz1" {
		t.Errorf("TAG-AC4 saved after the test it is %+v", now)
	}
	a = plainly(v.lands(v.press(v.opensStep("f1", 1), sendATest, nil)))
	a.saysNone(t, "TAG-AC4 nothing is changed", notSavedYet)
}

// TestWhatWaitsStillGoesOutOnceThePageSaysForATag: the message came first. Later ones wait for the tag.
func TestWhatWaitsStillGoesOutOnceThePageSaysForATag(t *testing.T) { // TAG-R3
	t.Parallel()
	v, s, _, at := aChatOf(t, noRounds())
	aForm(t, s, "f1", "Quote request")
	ofSteps(t, s, "f1", "slack "+at+"/a/zz1")
	accepted(t, s, "f1", "old", time.Minute, map[string]string{"name": "Ada"})
	v.lands(v.post(v.runFor(v.opensStep("f1", 1), saveAction, onlyTagged, "sales lead", nil)))
	accepted(t, s, "f1", "new", 0, map[string]string{"name": "Bea"})
	due, _, err := s.DueRuns(time.Now(), 0)
	if err != nil || len(due) != 1 || due[0].SubmissionID != "old" {
		t.Errorf("TAG-R3 to be sent are %+v, %v; want the message from before alone", due, err)
	}
}

// TestATagIsSavedWithItsAddressOrNotAtAll, whichever query of the page is refused.
func TestATagIsSavedWithItsAddressOrNotAtAll(t *testing.T) { // TAG-R3, TAG-AC4
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	id := ofSteps(t, s, "f1", "email sales@example.com")[0]
	tagged(t, s, "f1", "m1", "support")
	path, form := v.runFor(v.opensStep("f1", 1), saveAction, onlyTagged, "sales lead", typing{"To": "new@example.com"})
	open := "/admin/forms/f1/after/" + id
	q := watchQueries(t, s)
	q.eachRefused(v, func() answer { return v.post(path, form) }, func(where string, a answer) {
		var now store.Step
		q.Unwatched(func() { now = theStepOf(t, s, "f1", id) })
		saved := now.OnlyTag == "sales lead" && now.Target == "new@example.com"
		if !saved && (now.OnlyTag != "" || now.Target != "sales@example.com") {
			t.Errorf("TAG-R3 %s: half of it is saved: %+v", where, now)
		}
		if !saved && a.to != "" && a.status == http.StatusFound {
			t.Errorf("TAG-R3 %s: nothing is saved, and the browser is sent to %q", where, a.to)
		}
	})
	// The page itself: what can't be read is not said to be none.
	q.eachRefused(v, func() answer { return v.get(open) }, func(where string, a answer) {
		if a.status == http.StatusOK && !strings.Contains(a.body, usedHere) && !strings.Contains(a.words, notAll) && !cantBeRead.MatchString(a.words) {
			t.Errorf("TAG-AC4 %s: the page looks whole, without the tags: %.300q", where, mainOf(a).words)
		}
	})
}

// TestSavingInTwentyForATag keeps what goes where, and the other way round.
func TestSavingInTwentyForATag(t *testing.T) { // TAG-AC4, form.action.tag, form.action.twenty
	t.Parallel()
	c := newCRM(t).aConnected()
	id := value(t, c.s.DB(), "SELECT id FROM steps WHERE form_id = 'f1'")
	was := theStepOf(t, c.s, "f1", id)
	// sends is what the page sends with this chosen, as c.maps gives it.
	sends := func(page answer, button, choice, tag string, pairs ...string) (path string, form url.Values) {
		path, form = c.maps(page, button, pairs...)
		_, chosen := c.v.runFor(page, button, choice, tag, nil)
		for name, value := range chosen {
			if !slices.ContainsFunc(rowsOn(t, page), func(r placed) bool { return r.from.name == name || r.to.name == name }) {
				form[name] = value
			}
		}
		return path, form
	}
	page := c.opensPeople("f1")
	page.saysAll(t, "form.action.tag", runItFor, everyOne, onlyTagged, whenTagged)
	if picked, _ := runsFor(t, page); picked != everyOne {
		t.Errorf("TAG-AC4 the step in Twenty is for %q, want %q", picked, everyOne)
	}

	a := plainly(c.v.post(sends(page, saveAction, onlyTagged, "")))
	if got := reasonAt(a); got != noTagTyped || theStepOf(t, c.s, "f1", id).OnlyTag != "" {
		t.Errorf("form.action.tag.errors without a tag the page says %q, want %q", got, noTagTyped)
	}
	if got := goes(t, a); got != goes(t, page) {
		t.Errorf("TAG-AC4 without a tag, what goes where is %q, was %q", got, goes(t, page))
	}

	c.v.lands(c.v.post(sends(c.opensPeople("f1"), saveAction, onlyTagged, "Sales lead")))
	now := theStepOf(t, c.s, "f1", id)
	if now.OnlyTag != "sales lead" || !slices.Equal(now.Fields.Rows(), was.Fields.Rows()) || !now.On {
		t.Errorf("TAG-AC4 saved for a tag it is %+v, was %+v", now, was)
	}
	row := c.v.stepAt(c.v.theList("f1"), 1)
	if !strings.Contains(row.part.reads(), withTheTag+" sales lead") || !strings.Contains(row.says, "field") {
		t.Errorf("TAG-AC4 the list says %q of it", row.part.reads())
	}
	c.v.lands(c.v.post(sends(c.opensPeople("f1"), saveAction, onlyTagged, "sales lead", "company to "+doNotSave)))
	if now := theStepOf(t, c.s, "f1", id); now.OnlyTag != "sales lead" || slices.Equal(now.Fields.Rows(), was.Fields.Rows()) {
		t.Errorf("TAG-AC4 with another choice of fields it is %+v", now)
	}
	c.v.lands(c.v.post(sends(c.opensPeople("f1"), saveAction, everyOne, "sales lead")))
	if now := theStepOf(t, c.s, "f1", id); now.OnlyTag != "" {
		t.Errorf("TAG-AC4 for every message again it is %+v", now)
	}

	// A new one, which is another way to save.
	aForm(t, c.s, "zz-new", "Another")
	fresh := plainly(must(t, c.v.at("/forms/zz-new/after/new/twenty"), http.StatusOK))
	c.v.lands(c.v.post(sends(fresh, saveAction, onlyTagged, "Sales lead")))
	if all, err := c.s.Steps("zz-new"); err != nil || len(all) != 1 || all[0].OnlyTag != "sales lead" || !all[0].On {
		t.Errorf("TAG-AC4 a new one in Twenty for a tag is %+v, %v", all, err)
	}
}

// TestTryAgainIsOfferedWhereItIsDone: of a step that failed for a tag as long as the message has that tag, and of one
// that failed as one for every message whatever tag the step has since. A page that is still open is told that nothing was sent.
func TestTryAgainIsOfferedWhereItIsDone(t *testing.T) { // TAG-R3, ACT-AC13, E3, E9
	t.Parallel()
	changes := func(s *store.Store, id, tag string) error {
		var target string
		if err := s.DB().QueryRow("SELECT target FROM steps WHERE id = ?", id).Scan(&target); err != nil {
			return err
		}
		return s.ChangeStep(store.Step{ID: id, Target: target, OnlyTag: tag})
	}
	untags := func(s *store.Store, message, tag string) error {
		_, err := s.Untag(message, tag, time.Now())
		return err
	}
	for where, begins := range oldPages {
		for what, tc := range map[string]struct {
			tag   string // of the step at first
			since func(s *store.Store, message, step string) error
			done  bool
		}{
			"for a tag that it has":      {"sales lead", func(*store.Store, string, string) error { return nil }, true},
			"for a tag that it lost":     {"sales lead", func(s *store.Store, m, _ string) error { return untags(s, m, "sales lead") }, false},
			"for another tag since":      {"sales lead", func(s *store.Store, _, id string) error { return changes(s, id, "big order") }, false},
			"for every message":          {"", func(*store.Store, string, string) error { return nil }, true},
			"for every message at first": {"", func(s *store.Store, _, id string) error { return changes(s, id, "sales lead") }, true},
			"for every message at first, and its tag came and went": {"", func(s *store.Store, m, id string) error {
				_, err := s.Tag(m, "sales lead", false, time.Now())
				return errors.Join(changes(s, id, "sales lead"), err, untags(s, m, "sales lead"), changes(s, id, "big order"))
			}, true},
		} {
			t.Run(where+", "+what, func(t *testing.T) {
				t.Parallel()
				p := begins(t)
				p.form("zz-form")
				var step string
				p.in(func(s *store.Store) {
					step = forTag(t, s, "zz-form", tc.tag, "slack "+p.at+"/zz")
					tagged(t, s, "zz-form", "m1", slices.DeleteFunc([]string{tc.tag}, func(one string) bool { return one == "" })...)
					if n := value(t, s.DB(), "UPDATE runs SET state = 'failed', why = 'refused', tries = 1, said = 'It was not taken', ended_at = '2026-12-21 04:20:00' WHERE submission_id = 'm1' RETURNING 'one'"); n != "one" {
						t.Fatalf("the message has %q runs", n)
					}
				})
				old := p.opens(t, "zz-form", "m1")
				if old.again == nil {
					t.Fatalf("ACT-AC13 one that failed has no button: %q", old.words)
				}
				p.in(func(s *store.Store) {
					if err := tc.since(s, "m1", step); err != nil {
						t.Fatal(err)
					}
				})
				if now := p.opens(t, "zz-form", "m1"); (now.again != nil) != tc.done || !strings.Contains(now.words, "It was not taken") {
					t.Errorf("TAG-R3 the line reads %q, with a button: %v; want one: %v", now.words, now.again != nil, tc.done)
				}
				done := p.v.lands(p.v.post(old.again.action, old.again.values))
				if says := notices(done); tc.done != strings.Contains(says, itIsTried) || !tc.done && !strings.Contains(says, nothingSent) || strings.Contains(says, "just now") {
					t.Errorf("ACT-AC13 pressed on the page of before, it says %q; want it tried: %v", says, tc.done)
				}
				if !tc.done && p.times("/zz") != 0 {
					t.Errorf("TAG-R3 it went out all the same")
				}
			})
		}
	}
}
