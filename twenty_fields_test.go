package main

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
)

// What goes where: the page of a step that saves people in Twenty (T36 of phase 4; after-a-submit.md
// R9, AC2 and AC3, design E63, E64, E66 and E67; drawn as connect.twenty.fields and
// form.action.twenty). "Run it for" is of phase 5 and not there yet.

const allKnown = "name to Name, email to Email, company to Company, message to Note"

// accepts has a form accept these fields alone, each of which takes any text.
func (c *crm) accepts(form string, names ...string) {
	c.t.Helper()
	var list []fields.Field
	for _, name := range names {
		list = append(list, aField(name, fields.Long))
	}
	choose(c.t, c.s, form, usualTrap, list...)
}

// TestTwentyIsPickedConnectedAndSaysWhatGoesWhere: from the list of a form to the list again, as a
// browser without scripts goes.
func TestTwentyIsPickedConnectedAndSaysWhatGoesWhere(t *testing.T) { // ACT-AC2, ACT-R9, connect.twenty.fields, form.action.twenty
	t.Parallel()
	c := newCRM(t)
	c.accepts("f1", "name", "email", "company", "quantity", "message")

	off := c.v.adds("f1", kindNamed(store.StepTwenty))
	if off.buttonOf(connectIt) == nil || off.link(t, "All actions") != "/admin/forms/f1/after" {
		t.Fatalf("ACT-AC2 before it is connected %q leads to %s, whose \"All actions\" leads to %q: %.600s", "Save in Twenty", off.path, off.link(t, "All actions"), off.reads())
	}
	if got := flow(t, c.s, "f1"); got != "" {
		t.Errorf("ACT-AC2 only opening it makes the step %q", got)
	}
	page := c.types(off, twentytest.Address, c.Key)
	page.saysAll(t, "connect.twenty.fields", "Connected to Twenty.", whatGoesWhere, "We filled in the ones we know.", "In your form", "In Twenty")
	if page.buttonOf("Save") == nil || page.link(t, "All actions") != "/admin/forms/f1/after" {
		t.Fatalf("connect.twenty.fields the page has the buttons %q, want Save", buttonsOf(mainOf(page)))
	}
	if got := goes(t, page); got != allKnown || len(rowsOn(t, page)) != 5 {
		t.Errorf("connect.twenty.fields what goes where is %q in %d rows, want %q, and quantity not saved", got, len(rowsOn(t, page)), allKnown)
	}
	list := c.sets(page)
	rows := listOf(list)
	if len(rows) != 1 || rows[0].title != savePerson || rows[0].says != "4 fields" || !rows[0].on {
		t.Fatalf("form.actions.several the list is %+v on %s, want one that is on, %q and %q", rows, list.path, savePerson, "4 fields")
	}

	step := c.opensPeople("f1")
	step.saysAll(t, "form.action.twenty", "Quote request", savePerson, "Connected", "In your form", "In Twenty", saveAction, sendATest, "Remove")
	step.saysNone(t, "form.action.twenty", "Run it for", "Every message", "Only messages with a tag")
	if to := hrefs(step, "Change"); !slices.ContainsFunc(to, func(one string) bool { return strings.HasPrefix(one, "/admin/twenty") }) {
		t.Errorf("form.action.twenty \"Change\" leads to %q, want the page of Twenty", to)
	}
	if got := goes(t, step); got != allKnown {
		t.Errorf("ACT-R9 opened again, what goes where is %q, want %q", got, allKnown)
	}
	a := c.sets(step, "quantity to Job Title", "company to "+doNotSave)
	if got, want := goes(t, c.opensPeople("f1")), "name to Name, email to Email, quantity to Job Title, message to Note"; got != want {
		t.Errorf("ACT-R9 changed on %s, what goes where is %q, want %q", a.path, got, want)
	}

	// The next form asks for no key.
	aForm(t, c.s, "f2", "Contact")
	next := c.v.adds("f2", kindNamed(store.StepTwenty))
	if next.buttonOf(saveAction) == nil || next.buttonOf(connectIt) != nil {
		t.Errorf("ACT-AC2 with Twenty connected the page of a new step has the buttons %q", buttonsOf(mainOf(next)))
	}
	if n := c.writesThere(); n != 0 {
		t.Errorf("ACT-AC2 making the steps wrote %d times to Twenty", n)
	}
}

// TestAFormSavesPeopleOnce: the kind says that it is in the list, and who has the page of a second
// one open from before is refused, and finds what they chose.
func TestAFormSavesPeopleOnce(t *testing.T) { // ACT-AC2, ACT-R3, E66
	t.Parallel()
	c := newCRM(t)
	c.connects(c.Key)
	kind := kindNamed(store.StepTwenty)
	open := c.v.adds("f1", kind)
	c.savesPeople("f1")
	ofSteps(t, c.s, "f1", "slack https://hooks.example/a")
	pick := plainly(c.v.at("/forms/f1/after/new"))
	if strings.Count(pick.words, "Already in the list") != 1 || slices.Contains(offered(pick), "twenty") {
		t.Errorf("ACT-AC2 with one in the list these are offered: %q, and the page says %q", offered(pick), mainOf(pick).words)
	}
	a := c.sets(open, "message to Job Title")
	if got := flow(t, c.s, "f1"); strings.Count(got, "twenty") != 1 || !strings.Contains(notices(a)+reasonAt(a), "Already in the list") {
		t.Errorf("E66 after a second one the steps are %q, and %s says %q", got, a.path, notices(a)+reasonAt(a))
	}
	if got := goes(t, c.opensPeople("f1")); got != allKnown {
		t.Errorf("E66 the refused one changes the first: %q", got)
	}
	if got := goes(t, a); got != "name to Name, email to Email, company to Company, message to Job Title" {
		t.Errorf("ACT-AC3 of the refused one the page keeps %q", got)
	}
	c.v.lands(c.v.removesStep(c.opensPeople("f1")))
	if got := offered(plainly(c.v.at("/forms/f1/after/new"))); !slices.Contains(got, "twenty") {
		t.Errorf("ACT-AC2 once it is removed these are offered: %q", got)
	}
}

// fieldsFrom are the fields of the form that a page offers, in its order.
func fieldsFrom(t *testing.T, page answer) []string {
	t.Helper()
	return slices.DeleteFunc(slices.Clone(rowsOn(t, page)[0].from.of), func(s string) bool { return s == "" })
}

// TestWhichFieldsOfTheFormAreOffered: the chosen ones, or else the usual four and what the last 50
// messages that were let in have.
func TestWhichFieldsOfTheFormAreOffered(t *testing.T) { // ACT-R9, E67
	t.Parallel()
	usual := []string{"name", "email", "company", "message"}
	at := time.Now().UTC().Add(-time.Hour)
	has := func(c *crm, id string, n int, data string) {
		c.t.Helper()
		if _, err := c.s.TakeSubmission(store.Submission{ID: id, FormID: "f1", RawData: data, CreatedAt: at.Add(time.Duration(n) * time.Second)}, store.NoLimit()); err != nil {
			c.t.Fatal(err)
		}
	}
	for name, tt := range map[string]struct {
		does func(*crm)
		want []string // beyond which none is offered
	}{
		"nothing is known": {func(*crm) {}, usual},
		"chosen ones":      {func(c *crm) { c.accepts("f1", "Your name", "size") }, []string{"Your name", "size"}},
		"chosen ones, whatever was written": {func(c *crm) {
			has(c, "m1", 1, `{"colour":"blue"}`)
			c.accepts("f1", "email", "size")
		}, []string{"email", "size"}},
		"messages": {func(c *crm) {
			has(c, "m1", 1, `{"colour":"blue","email":"ada@example.com"}`)
			has(c, "m2", 2, `{"size":"4","<b>bold</b>":"x","\u202eemoc":"y"}`)
		}, append(slices.Clone(usual), "colour", "size", "<b>bold</b>", "\u202eemoc")},
		"a held message": {func(c *crm) {
			has(c, "m1", 1, `{"colour":"blue"}`)
			has(c, "m2", 2, `{"zz-spam":"x"}`)
			c.isSpam("m2")
		}, append(slices.Clone(usual), "colour")},
		"the 51st message back": {func(c *crm) {
			has(c, "m0", 0, `{"zz-old":"x"}`)
			has(c, "m1", 1, `{"fiftieth":"x"}`)
			for i := range 49 {
				has(c, fmt.Sprint("n", i), i+2, `{"colour":"blue"}`)
			}
		}, append(slices.Clone(usual), "fiftieth", "colour")},
		"another form's messages": {func(c *crm) {
			aForm(c.t, c.s, "f2", "Contact")
			if _, err := c.s.TakeSubmission(store.Submission{ID: "m1", FormID: "f2", RawData: `{"zz-theirs":"x"}`, CreatedAt: at}, store.NoLimit()); err != nil {
				c.t.Fatal(err)
			}
		}, usual},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newCRM(t)
			c.connects(c.Key)
			tt.does(c)
			page := c.v.adds("f1", kindNamed(store.StepTwenty))
			got, want := fieldsFrom(t, page), slices.Clone(tt.want)
			for i, one := range want { // as a page shows a sign that turns the line around
				want[i] = strings.TrimSpace(bare(one))
			}
			slices.Sort(want)
			if slices.Sort(got); !slices.Equal(got, want) {
				t.Errorf("ACT-R9 of the form these are offered: %q, want %q", got, want)
			}
			if strings.Contains(page.body, "<b>bold</b>") {
				t.Error("ACT-R9 the name of a field becomes a part of the page")
			}
		})
	}
}

// TestWhatIsMappedStays, where the form or its messages have the field no more, and the page says
// which it is.
func TestWhatIsMappedStays(t *testing.T) { // ACT-R9, E63
	t.Parallel()
	c := newCRM(t)
	c.accepts("f1", "name", "email", "colour")
	c.connects(c.Key)
	c.savesPeople("f1", "colour to Job Title")
	const mapped = "name to Name, email to Email, colour to Job Title"
	c.accepts("f1", "name", "email", "size")
	page := c.opensPeople("f1")
	if got := goes(t, page); got != mapped {
		t.Errorf("ACT-R9 after a field was removed in the form, what goes where is %q, want %q", got, mapped)
	}
	if !slices.Contains(fieldsFrom(t, page), "size") {
		t.Errorf("ACT-R9 the new field is not offered: %q", fieldsFrom(t, page))
	}
	if words := mainOf(page).reads(); !saysGone("colour").MatchString(words) || saysGone("email").MatchString(words) {
		t.Errorf("ACT-R9 the page does not say that colour is gone from the form: %.900s", words)
	}
	c.sets(page)
	if got := goes(t, c.opensPeople("f1")); got != mapped {
		t.Errorf("ACT-R9 saved as it stands it is %q, want %q", got, mapped)
	}
	id := c.tried("f1", "name=Ada Lovelace", "email=ada@example.com")
	c.saved("ACT-R9", id)
	c.hasPeople("ACT-R9 what the form still has is saved:", "Ada Lovelace <ada@example.com>")
}

// saysGone finds a sentence that says of a field that it is not there any more.
func saysGone(name string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)(?:^|[^\w])` + regexp.QuoteMeta(name) + `\b[^.]{0,30}\b(?:is gone|is no longer|no longer has|was removed|is not there|isn't there|has no)|(?:no longer has|has no)[^.]{0,20}\b` + regexp.QuoteMeta(name) + `\b`)
}

// TestWhichPlacesInTwentyAreOffered: the four, not to save it, and every text and phone of a
// person that is in use, by the name that Twenty's own pages have for it.
func TestWhichPlacesInTwentyAreOffered(t *testing.T) { // ACT-R9
	t.Parallel()
	for version, more := range map[twentytest.Version][]string{twentytest.Today: nil, twentytest.Old: {"City"}} {
		t.Run(string(version), func(t *testing.T) {
			t.Parallel()
			c := newCRM(t, version)
			for _, one := range []twentytest.Field{
				{Name: "budget", Label: "Budget <b>", Type: "TEXT"}, {Name: "mobile", Label: "Mobile", Type: "PHONES"},
				{Name: "zzOff", Label: "Switched off", Type: "TEXT", Off: true}, {Name: "score", Label: "Score", Type: "NUMBER"}, {Name: "born", Label: "Born", Type: "DATE"},
			} {
				c.AddField(one)
			}
			c.connects(c.Key)
			want := append([]string{"Name", "Email", "Company", "Note", doNotSave, "Job Title", "Phones", "Budget <b>", "Mobile"}, more...)
			slices.Sort(want)
			for _, one := range rowsOn(t, c.v.adds("f1", kindNamed(store.StepTwenty))) {
				if got := slices.Sorted(slices.Values(one.to.of)); !slices.Equal(got, want) {
					t.Errorf("ACT-R9 for %q these are offered: %q, want %q", one.from.chosen, got, want)
				}
			}
		})
	}
}

// TestOnePlaceIsChosenTwice: a name and a note are made of all their fields, in the order of the
// page. Any other place takes one, and the page says which.
func TestOnePlaceIsChosenTwice(t *testing.T) { // ACT-R9, ACT-AC3
	t.Parallel()
	t.Run("joined", func(t *testing.T) {
		t.Parallel()
		c := newCRM(t)
		c.accepts("f1", "first", "email", "last", "message", "wishes")
		c.connects(c.Key)
		c.savesPeople("f1", "nothing", "first to Name", "last to Name", "email to Email", "message to Note", "wishes to Note")
		// In another order than the page has them.
		c.saved("ACT-R9", c.tried("f1", "wishes=Soon.", "last=Lovelace", "message=Hello.", "first=Ada", "email=ada@example.com"))
		c.hasPeople("ACT-R9", "Ada Lovelace <ada@example.com>")
		if all := c.notes(); len(all) != 1 || !regexp.MustCompile(`^Quote request: Hello\.\s+Soon\. \(Ada`).MatchString(all[0]) {
			t.Errorf("ACT-R9 the note of two fields is %q, want both, in the order of the page", all)
		}
		// One of the two is empty.
		c.saved("ACT-R9", c.tried("f1", "last=Hopper", "wishes=Now.", "email=grace@example.com"))
		if all := c.notes(); len(c.people()) != 2 || c.people()[1] != "Hopper <grace@example.com>" || !strings.HasPrefix(all[1], "Quote request: Now. (") {
			t.Errorf("ACT-R9 of one that is empty Twenty has %q and %q", c.people(), all)
		}
	})
	for place, more := range map[string]twentytest.Field{"Email": {}, "Company": {}, "Phones": {}, "Job Title": {}, "Budget": {Name: "budget", Label: "Budget", Type: "TEXT"}} {
		t.Run(place, func(t *testing.T) {
			t.Parallel()
			c := newCRM(t)
			if more.Name != "" {
				c.AddField(more)
			}
			c.accepts("f1", "name", "one", "two", "three")
			c.connects(c.Key)
			page := c.v.adds("f1", kindNamed(store.StepTwenty))
			chosen := []string{"nothing", "name to Name", "one to " + place, "three to " + place}
			a := c.sets(page, chosen...)
			if got := flow(t, c.s, "f1"); got != "" {
				t.Errorf("ACT-R9 with %s chosen twice this is saved: %q", place, got)
			}
			if says := reasonAt(a) + notices(a); !strings.Contains(says, place) {
				t.Errorf("ACT-AC3 the page says %q, want that %s was chosen twice", says, place)
			}
			if marked := slices.ContainsFunc(rowsOn(t, a), func(r placed) bool { return r.to.wrong && r.to.chosen == place }); !marked {
				t.Errorf("ACT-AC3 no choice of %s is marked as wrong", place)
			}
			if got, want := goes(t, a), strings.Join(chosen[1:], ", "); got != want {
				t.Errorf("ACT-AC3 after the error the page has %q, want what was chosen, %q", got, want)
			}
			c.savesFrom(a, "three to "+doNotSave)
		})
	}
}

// savesFrom puts right what a page of a new step said, and fails unless the step is there after.
func (c *crm) savesFrom(page answer, pairs ...string) {
	c.t.Helper()
	a := c.sets(page, pairs...)
	if got := flow(c.t, c.s, "f1"); !strings.Contains(got, "twenty") {
		c.t.Errorf("ACT-AC3 put right on the page that said what is wrong, it is not saved: %q, and %s says %q", got, a.path, notices(a)+reasonAt(a))
	}
}

// TestNothingToSaveAndWhatWasNeverOffered: a page that saves nothing of a person, and choices that
// no page has.
func TestNothingToSaveAndWhatWasNeverOffered(t *testing.T) { // ACT-R9, ACT-AC3
	t.Parallel()
	c := newCRM(t)
	c.AddField(twentytest.Field{Name: "zzOff", Label: "Switched off", Type: "TEXT", Off: true})
	c.connects(c.Key)
	page := c.v.adds("f1", kindNamed(store.StepTwenty))
	if a := c.sets(page, "nothing"); flow(t, c.s, "f1") != "" || notices(a)+reasonAt(a) == "" {
		t.Errorf("ACT-R9 with nothing to save the steps are %q, and the page says %q", flow(t, c.s, "f1"), notices(a)+reasonAt(a))
	}
	for _, to := range []string{"zzOff", "id", "linkedinLink", "deletedAt", "zz nothing", `name"}`} {
		path, form := c.maps(page, saveOf(page))
		rows := rowsOn(t, page)
		all := form[rows[0].to.name]
		if len(all) > 1 { // the choices of all rows have one name
			all[len(all)-1] = to
		} else {
			form.Set(rows[len(rows)-1].to.name, to)
		}
		a := c.v.lands(c.v.post(path, form))
		if got := flow(t, c.s, "f1"); got != "" || a.status >= 500 || notices(a)+reasonAt(a) == "" {
			t.Errorf("ACT-R9 with %q as a place the steps are %q, and it is answered %d, %q; want an error", to, got, a.status, notices(a)+reasonAt(a))
		}
	}
	// One without any choice, and one cut off after a field of the form.
	path, form := c.maps(page, saveOf(page))
	for _, one := range rowsOn(t, page) {
		form.Del(one.to.name)
	}
	if a := c.v.lands(c.v.post(path, form)); flow(t, c.s, "f1") != "" || a.status >= 500 {
		t.Errorf("ACT-R9 without the choices the steps are %q, and it is answered %d", flow(t, c.s, "f1"), a.status)
	}
}

// TestAFieldIsGoneInTwenty: removed, or switched off. Its runs fail at once and name it, before
// anything is written, and work again once another is chosen.
func TestAFieldIsGoneInTwenty(t *testing.T) { // ACT-R9, E63
	t.Parallel()
	for how, goesAway := range map[string]func(*crm){
		"removed":      func(c *crm) { c.RemoveField("budget") },
		"switched off": func(c *crm) { c.SwitchField("budget", false) },
	} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			onAClockThatStands(t, func(t *testing.T) {
				c := newCRM(t)
				c.AddField(twentytest.Field{Name: "budget", Label: "Budget", Type: "TEXT"})
				c.accepts("f1", "name", "email", "sum", "message")
				c.aConnected("sum to Budget")
				goesAway(c)
				id := c.tried("f1", "name=Ada Lovelace", "email=ada@example.com", "sum=4", "message=Hello.")
				c.failed("ACT-R9", id, "Budget")
				if n := c.writesThere(); n != 0 || len(c.people()) != 0 {
					t.Errorf("ACT-R9 with a field gone %d requests asked for a change, and Twenty has %q; want nothing", n, c.people())
				}
				// Also of a message that has nothing in that field.
				c.failed("ACT-R9", c.tried("f1", "name=Grace Hopper", "email=grace@example.com"), "Budget")
				page := c.opensPeople("f1")
				if words := mainOf(page).reads(); !saysGone("Budget").MatchString(words) {
					t.Errorf("ACT-R9 the page of the step does not say that Budget is gone: %.900s", words)
				}
				if got := goes(t, page); got != "name to Name, email to Email, sum to Budget, message to Note" {
					t.Errorf("ACT-R9 what goes where is %q, want it as it was chosen", got)
				}
				c.sets(page, "sum to Job Title")
				c.triesAgain(id)
				c.saved("ACT-R9", id)
				if all := c.Live(twentytest.People); len(all) != 1 || all[0].Text("jobTitle") != "4" {
					t.Errorf("ACT-R9 with another field chosen Twenty has %v", all)
				}
			})
		})
	}
}

// TestThePageOfTheStepWhileTwentyIsAway: it says so, shows what is mapped, and loses none of it.
func TestThePageOfTheStepWhileTwentyIsAway(t *testing.T) { // ACT-AC3, E61, E64
	t.Parallel()
	for how, answers := range map[string]http.HandlerFunc{"lost": twentytest.Lost, "never": twentytest.Never, "a proxy": twentytest.Page(502, "text/html", "<h1>zz-proxy</h1>")} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			onAClockThatStands(t, func(t *testing.T) {
				tw, away := twentytest.New(t), new(atomic.Bool)
				tw.Before = func(twentytest.Request) http.HandlerFunc {
					if away.Load() {
						return answers
					}
					return nil
				}
				c := startCRM(t, tw, routerWith, serverDeps{})
				c.accepts("f1", "name", "email", "size", "message")
				c.connects(c.Key)
				c.savesPeople("f1", "size to Job Title")
				const mapped = "name to Name, email to Email, size to Job Title, message to Note"
				away.Store(true)
				page := c.opensPeople("f1")
				if got := goes(t, page); got != mapped || !didNotAnswer.MatchString(page.reads()) {
					t.Errorf("ACT-AC3 while Twenty is away the page has %q, and says %.600s", got, mainOf(page).reads())
				}
				page.saysNone(t, "ACT-AC3", "zz-proxy", noLongerTaken)
				if a := c.sets(page, "size to "+doNotSave); a.path != "/admin/forms/f1/after" {
					if got := goes(t, a); got != "name to Name, email to Email, message to Note" {
						t.Errorf("ACT-AC3 not saved while it is away, the page after has %q", got)
					}
				}
				away.Store(false)
				if got := goes(t, c.opensPeople("f1")); got != mapped && got != "name to Name, email to Email, message to Note" {
					t.Errorf("ACT-AC3 after it, what goes where is %q", got)
				}
			})
		})
	}
}

// TestATestAsksWhetherTheKeyAndTheFieldsHold, saves nobody, and keeps what is chosen.
func TestATestAsksWhetherTheKeyAndTheFieldsHold(t *testing.T) { // ACT-R3, ACT-AC3, E64
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		c := newCRM(t)
		c.AddField(twentytest.Field{Name: "budget", Label: "Budget", Type: "TEXT"})
		c.accepts("f1", "name", "email", "sum", "message")
		c.aConnected("sum to Budget")
		tests := func(page answer, pairs ...string) answer {
			t.Helper()
			c.Forget()
			before := goes(t, c.opensPeople("f1"))
			a := plainly(c.v.lands(c.v.post(c.maps(page, sendATest, pairs...))))
			if n := c.writesThere(); n != 0 || len(c.Requests()) == 0 || len(c.people())+len(c.notes()) != 0 {
				t.Errorf("E64 a test asked Twenty %d times, %d of them for a change, and it has %q; want questions alone", len(c.Requests()), n, c.people())
			}
			if notices(a) == "" || value(t, c.s.DB(), "SELECT count(*) FROM runs") != "0" {
				t.Errorf("E64 after a test %s says %q", a.path, notices(a))
			}
			if got := goes(t, c.opensPeople("f1")); got != before {
				t.Errorf("E64 a test saves %q, was %q", got, before)
			}
			return a
		}
		works := tests(c.opensPeople("f1"))
		if says := notices(works); strings.Contains(says, notArrived) || didNotAnswer.MatchString(says) {
			t.Errorf("E64 with all as it should be the page says %q", says)
		}
		a := tests(c.opensPeople("f1"), "sum to Job Title")
		if got := goes(t, a); got != "name to Name, email to Email, sum to Job Title, message to Note" || !isNotSaved.MatchString(mainOf(a).words) {
			t.Errorf("E64 after a test of what is not saved yet the page has %q, and says %.600s", got, mainOf(a).words)
		}
		page := c.opensPeople("f1")
		c.RemoveField("budget")
		if says := notices(tests(page)); !strings.Contains(says, "Budget") || !strings.Contains(says, notArrived) || testWorked.MatchString(says) {
			t.Errorf("E64 with a field gone the page says %q, want its name, and that the test did not arrive", says)
		}
		c.EndKey(c.Key)
		if says := notices(tests(page)); !strings.Contains(says, noLongerTaken) || testWorked.MatchString(says) {
			t.Errorf("E64 with a key that ended the page says %q", says)
		}
		c.isLost("ACT-AC19", "after a test that Twenty refused", c.Key)
	})
}

// TestThePagesOfTwentySayWhatTheRunSays: a message that is not saved has why beside it. Whoever then looks at
// the step, tests it or connects again is told the same, and not that Twenty did not answer when it did.
func TestThePagesOfTwentySayWhatTheRunSays(t *testing.T) { // ACT-R10, ACT-AC3, ACT-AC15, E14, E16, E61
	t.Parallel()
	for what, tc := range map[string]struct {
		before func(twentytest.Request) http.HandlerFunc
		wrong  func(c *crm)
		says   *regexp.Regexp // beside what the run says
		at     string         // the field that is marked where one connects, "" where it can be connected all the same
	}{
		"the key may not read the fields": {before: func(r twentytest.Request) http.HandlerFunc {
			if r.Path != "/metadata" {
				return nil
			}
			return twentytest.Page(http.StatusOK, "application/json; charset=utf-8", `{"errors":[{"message":"Entity performing the request does not have permission","extensions":{"code":"FORBIDDEN","subCode":"PERMISSION_DENIED"}}],"data":null}`)
		}, says: regexp.MustCompile(`(?i)\bmay not\b.*\bfields\b`)},
		"its address is one inside by now": {wrong: func(c *crm) { c.Net.Name("crm.example.com", "10.0.0.5") }, says: regexp.MustCompile(`(?i)\baddress\b`), at: addressOfTwenty},
		"the key ended":                    {wrong: func(c *crm) { c.EndKey(c.Key) }, says: regexp.MustCompile(noLongerTaken), at: keyOfTwenty},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			onAClockThatStands(t, func(t *testing.T) {
				var goesWrong atomic.Bool
				tw := twentytest.New(t)
				tw.Before = func(r twentytest.Request) http.HandlerFunc {
					if goesWrong.Load() && tc.before != nil {
						return tc.before(r)
					}
					return nil
				}
				c := startCRM(t, tw, routerWith, serverDeps{})
				c.AddField(twentytest.Field{Name: "budget", Label: "Budget", Type: "TEXT"})
				c.accepts("f1", "name", "email", "sum", "message")
				off := c.page()
				c.aConnected("sum to Budget")
				step, stored := c.opensPeople("f1"), flow(t, c.s, "f1")
				goesWrong.Store(true)
				if tc.wrong != nil {
					tc.wrong(c)
				}
				places := []struct {
					name string
					asks func() string
				}{
					{"a test", func() string {
						a := plainly(c.v.lands(c.v.post(c.maps(step, sendATest))))
						return notices(a)
					}},
					{"the step opened", func() string { return mainOf(c.opensPeople("f1")).reads() }},
				}
				if tc.at != "" {
					places = append(places, struct {
						name string
						asks func() string
					}{"connected on a page from before", func() string {
						a := c.types(off, twentytest.Address, c.Key)
						if at := wrongAt(a); at != tc.at {
							t.Errorf("ACT-AC15 connected while %s, the page marks %q, want %q", what, at, tc.at)
						}
						return reasonAt(a)
					}})
				}
				// The pages first: what the run learns of the key is told to all.
				said := map[string]string{}
				for _, place := range places {
					said[place.name] = strings.Join(strings.Fields(place.asks()), " ")
				}
				id := c.tried("f1", "name=Ada Lovelace", "email=ada@example.com", "sum=40", "message=Hello.")
				c.failed("ACT-R10", id)
				run := value(t, c.s.DB(), "SELECT said FROM runs WHERE submission_id = ? AND kind = 'twenty'", id)
				if !tc.says.MatchString(run) || didNotAnswer.MatchString(run) {
					t.Fatalf("ACT-R10 while %s the run says %q, want %v", what, run, tc.says)
				}
				for _, place := range places {
					says := said[place.name]
					if didNotAnswer.MatchString(says) {
						t.Errorf("E61 while %s, %s says that Twenty did not answer: %.400s", what, place.name, says)
					}
					if tc.at == keyOfTwenty && place.name == "connected on a page from before" {
						// There it is a key that somebody just typed (TestAConnectionThatDoesNotComeAboutChangesNothing).
						if says == "" {
							t.Errorf("ACT-AC15 while %s, %s says nothing", what, place.name)
						}
						continue
					}
					if !strings.Contains(strings.ToLower(says), strings.ToLower(run)) {
						t.Errorf("ACT-R10 while %s, %s says %.400q, want what the run says: %q", what, place.name, says, run)
					}
				}
				if got := flow(t, c.s, "f1"); got != stored {
					t.Errorf("ACT-AC3 while %s the steps are %q, want %q", what, got, stored)
				}
				if tc.at == keyOfTwenty {
					c.isLost("ACT-AC19", "after "+what, c.Key)
				} else {
					c.holds("ACT-AC19", "after "+what, c.Key)
				}
			})
		})
	}
}

// TestTheStepIsSwitchedMovedAndRemovedAsAnyOther, and its page is of its own form alone.
func TestTheStepIsSwitchedMovedAndRemovedAsAnyOther(t *testing.T) { // ACT-R3, ACT-AC4
	t.Parallel()
	c := newCRM(t)
	c.connects(c.Key)
	ofSteps(t, c.s, "f1", "email ada@example.com")
	c.savesPeople("f1")
	list := c.v.theList("f1")
	c.v.lands(c.v.turns(list, c.v.stepAt(list, 2)))
	list = c.v.theList("f1")
	c.v.lands(c.v.presses(list, c.v.stepAt(list, 2), "Move up"))
	if got := flow(t, c.s, "f1"); got != "-twenty , email ada@example.com" {
		t.Errorf("ACT-AC4 switched off and moved up the steps are %q", got)
	}
	if got := goes(t, c.opensPeople("f1")); got != allKnown {
		t.Errorf("ACT-R9 after it what goes where is %q", got)
	}
	at := c.v.stepAt(c.v.theList("f1"), 1).at
	aForm(t, c.s, "f2", "Contact")
	if a := c.v.get(strings.Replace(at, "/f1/", "/f2/", 1)); a.status == http.StatusOK && a.buttonOf(saveAction) != nil {
		t.Errorf("ACT-R3 the step of one form is opened as one of another: %d", a.status)
	}
}
