package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
)

// How large the pages of Twenty get (T36; after-a-submit.md R9 and AC3): each has a row for a field
// of the form and in each row all places of Twenty, and visitors, whoever sends the page and
// whoever is at the address each choose how many there are and how long they are.

const (
	// mostOfAPage is more than a page needs that has the 50 fields a form can have at the most, and
	// a hundred places in each of its rows.
	mostOfAPage = 2 << 20
	// longestChoice is as long as the name of a field of a form can be.
	longestChoice = fields.MostOfAName
)

// fits fails unless a page is there and no larger than that. It is asked before anything reads it.
func fits(t *testing.T, what string, page answer) answer {
	t.Helper()
	if page.status >= 500 {
		t.Fatalf("ACT-AC3 %s: %s is answered %d", what, page.path, page.status)
	}
	if n := len(page.body); n > mostOfAPage {
		t.Fatalf("ACT-AC3 %s: %s has %d bytes, want %d at the most", what, page.path, n, mostOfAPage)
	}
	return plainly(page)
}

// newStep is the page of a new step to Twenty, as it came.
func (c *crm) newStep() answer { return c.v.at("/forms/f1/after/new/" + string(store.StepTwenty)) }

// offersOnly fails unless a page has one row at the most for each field that a form can have, none of
// its choices is longer than that, and each of these is there.
func offersOnly(t *testing.T, what string, page answer, rows int, from, to []string) {
	t.Helper()
	all := rowsOn(t, page)
	if len(all) > rows {
		t.Errorf("ACT-R9 %s: the page has %d rows, want %d at the most", what, len(all), rows)
	}
	for _, side := range []struct {
		where string
		has   pick
		want  []string
	}{{"the form", all[0].from, from}, {"Twenty", all[0].to, to}} {
		for i, one := range side.has.of {
			if utf8.RuneCountInString(one) > longestChoice || len(side.has.sends[i]) > 8*longestChoice {
				t.Errorf("ACT-AC3 %s: a choice of %s has %d signs and sends %d bytes: %.80q", what, side.where, utf8.RuneCountInString(one), len(side.has.sends[i]), one)
				break
			}
		}
		for _, one := range side.want {
			if !slices.Contains(side.has.of, one) {
				t.Errorf("ACT-R9 %s: %q of %s is not offered", what, one, side.where)
			}
		}
	}
}

var everyPlace = []string{"Name", "Email", "Company", "Note", doNotSave, "Job Title", "Phones"}

// manyNames are so many names.
func manyNames(name string, n int) (all []string) {
	for i := range n {
		all = append(all, fmt.Sprintf(name, i))
	}
	return all
}

// TestThePageOfWhatGoesWhereHasABound, whatever is in the form and in Twenty.
func TestThePageOfWhatGoesWhereHasABound(t *testing.T) { // ACT-R9, ACT-AC3
	t.Parallel()
	usual := []string{"name", "email", "company", "message"}
	for what, tt := range map[string]struct {
		does     func(*crm)
		from, to []string // that are offered all the same
	}{
		"messages with very many fields": {func(c *crm) {
			// Fifty messages with a few of their own each: a visitor can send thousands.
			for n := range 50 {
				data := map[string]string{"email": "ada@example.com"}
				for _, name := range manyNames(fmt.Sprintf("zz-%d-%%d-%s", n, strings.Repeat("x", 40)), 10) {
					data[name] = "x"
				}
				text, err := json.Marshal(data)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := c.s.TakeSubmission(store.Submission{ID: fmt.Sprint("m", n), FormID: "f1", RawData: string(text), CreatedAt: time.Now().Add(time.Duration(n-60) * time.Second)}, store.NoLimit()); err != nil {
					t.Fatal(err)
				}
			}
		}, usual, everyPlace},
		"a message with very long names": {func(c *crm) {
			c.comes("f1", strings.Repeat("a", 30_000)+"=x", strings.Repeat("é", 5_000)+"=x", "email=ada@example.com")
		}, usual, everyPlace},
		"a Twenty with very many fields": {func(c *crm) {
			c.accepts("f1", append([]string{"name", "email"}, manyNames("field %d", fields.Most-2)...)...)
			for _, name := range manyNames("zzField%d", 1900) {
				c.AddField(twentytest.Field{Name: name, Label: "Label of " + name, Type: "TEXT"})
			}
		}, append([]string{"name", "email"}, manyNames("field %d", fields.Most-2)...), everyPlace},
		"a Twenty with very long names": {func(c *crm) {
			for n := range 20 {
				c.AddField(twentytest.Field{Name: fmt.Sprintf("zzName%d%s", n, strings.Repeat("n", 100_000)), Label: "Zz", Type: "TEXT"})
				c.AddField(twentytest.Field{Name: fmt.Sprintf("zzLabel%d", n), Label: strings.Repeat("Zz é ", 20_000), Type: "PHONES"})
			}
		}, usual, everyPlace},
		// What an owner really has is all there, and whole.
		"as many as are usual": {func(c *crm) {
			c.accepts("f1", append([]string{"name", "email"}, manyNames("a field of the form, with a name that says a lot: %d", fields.Most-2)...)...)
			for i, name := range manyNames("own%d", 40) {
				c.AddField(twentytest.Field{Name: name, Label: fmt.Sprintf("How did you find us, in the words of the visitor, %d", i), Type: "TEXT"})
			}
		}, append([]string{"name", "email"}, manyNames("a field of the form, with a name that says a lot: %d", fields.Most-2)...),
			append(slices.Clone(everyPlace), manyNames("How did you find us, in the words of the visitor, %d", 40)...)},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := newCRM(t)
			c.t = t
			c.connects(c.Key)
			tt.does(c)
			page := fits(t, what, c.newStep())
			offersOnly(t, what, page, fields.Most, tt.from, tt.to)
			// As it came it can be saved, and is as large when it is opened again.
			c.sets(page)
			if !strings.Contains(flow(t, c.s, "f1"), "twenty") {
				t.Fatalf("ACT-R9 %s: saved as it stands there is no step", what)
			}
			steps, err := c.s.Steps("f1")
			if err != nil {
				t.Fatal(err)
			}
			offersOnly(t, what+", saved", fits(t, what+", saved", c.v.at("/forms/f1/after/"+steps[0].ID)), fields.Most, tt.from, tt.to)
		})
	}
}

// TestWhatIsMappedStaysAmongVeryManyFields: the one that was chosen is there and chosen, wherever in
// the list of Twenty it stands by now.
func TestWhatIsMappedStaysAmongVeryManyFields(t *testing.T) { // ACT-R9, E63
	t.Parallel()
	c := newCRM(t)
	budget := twentytest.Field{Name: "budget", Label: "Budget", Type: "TEXT"}
	c.AddField(budget)
	c.accepts("f1", "name", "email", "sum")
	c.aConnected("sum to Budget")
	c.RemoveField("budget")
	for _, name := range manyNames("zzField%d", 1900) {
		c.AddField(twentytest.Field{Name: name, Label: name, Type: "TEXT"})
	}
	c.AddField(budget) // the last one now
	const mapped = "name to Name, email to Email, sum to Budget"
	page := c.opensPeople("f1")
	if got := goes(t, page); got != mapped || saysGone("Budget").MatchString(mainOf(page).reads()) {
		t.Errorf("ACT-R9 among very many fields what goes where is %q, and the page says %q; want %q, and that nothing is gone", got, notices(page), mapped)
	}
	c.sets(page)
	c.saved("ACT-R9", c.tried("f1", "name=Ada Lovelace", "email=ada@example.com", "sum=4"))
	if all := c.Live(twentytest.People); len(all) != 1 || all[0].Text("budget") != "4" {
		t.Errorf("ACT-R9 saved again Twenty has %v, want the sum in Budget", all)
	}
}

// TestNoMoreRowsAreTakenThanTheFormHasFields: whoever sends the page chose how many it has.
func TestNoMoreRowsAreTakenThanTheFormHasFields(t *testing.T) { // ACT-R9, ACT-AC3
	t.Parallel()
	names := []string{"name", "email", "size"}
	for _, button := range []string{"Save", sendATest} {
		for what, to := range map[string]string{"to one place that takes several": "Note", "to the name": "Name", "to nowhere": doNotSave, "to a place that takes one": "Company"} {
			t.Run(button+", "+what, func(t *testing.T) {
				t.Parallel()
				c := newCRM(t)
				c.accepts("f1", names...)
				c.connects(c.Key)
				page := c.v.adds("f1", kindNamed(store.StepTwenty))
				path, form := c.maps(page, saveOf(page))
				if button == sendATest {
					form.Set("do", "test")
				}
				one := rowsOn(t, page)[0]
				at := slices.Index(one.to.of, to)
				for range 2000 {
					form.Add(one.from.name, "size")
					form.Add(one.to.name, one.to.sends[at])
				}
				a := c.v.post(path, url.Values(form))
				all, err := c.s.Steps("f1")
				if err != nil {
					t.Fatal(err)
				}
				if saved := a.status == http.StatusFound; saved != (len(all) == 1) || saved && button == sendATest {
					t.Fatalf("ACT-R9 of 2000 rows, answered %d, there are %d steps", a.status, len(all))
				}
				if len(all) == 1 {
					if n := len(all[0].Fields.Rows()); n > len(names) {
						t.Errorf("ACT-R9 of 2000 rows %d are saved, want %d at the most, one for each field of the form", n, len(names))
					}
					a = c.v.at("/forms/f1/after/" + all[0].ID)
				}
				a = fits(t, what, a)
				if n := len(rowsOn(t, a)); n > len(names) {
					t.Errorf("ACT-R9 of 2000 rows the page has %d, want %d at the most, one for each field of the form", n, len(names))
				}
			})
		}
	}
}

// TestAVersionOfAnyLengthMakesNoLargePage: it is a text of whoever is at the address too.
func TestAVersionOfAnyLengthMakesNoLargePage(t *testing.T) { // ACT-AC15, E61
	t.Parallel()
	tw := twentytest.New(t)
	tw.Before = func(r twentytest.Request) http.HandlerFunc {
		if r.Path != "/client-config" {
			return nil
		}
		return twentytest.Page(http.StatusOK, "application/json; charset=utf-8", `{"appVersion":"v1.16.`+strings.Repeat("7", 3<<20)+`"}`)
	}
	c := startCRM(t, tw, routerWith, serverDeps{})
	page := c.page()
	path, form := c.v.fills(page, connectIt, typing{addressOfTwenty: c.address, keyOfTwenty: c.Key})
	a := c.v.post(path, form)
	if a.status >= 500 || len(a.body) > 2*len(page.body) {
		t.Errorf("ACT-AC15 with a version of three million digits it is answered %d, in %d bytes, and the page before had %d", a.status, len(a.body), len(page.body))
	}
}
