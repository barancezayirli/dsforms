package main

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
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
	// mostRowsOfAPage has room for each field in both of the places that take several.
	mostRowsOfAPage = 2 * fields.Most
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
		"messages with very many fields": {(*crm).manyInMessages, usual, everyPlace},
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
		// A quotation mark takes more on a page than the one sign that it is, and so does a letter that is
		// not of the English ones.
		"messages whose names are quotation marks": {func(c *crm) {
			data := map[string]string{"email": "ada@example.com"}
			for _, name := range manyNames(strings.Repeat(`"`, 120)+"%d", fields.Most-4) {
				data[name] = "x"
			}
			text, err := json.Marshal(data)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := c.s.TakeSubmission(store.Submission{ID: "m1", FormID: "f1", RawData: string(text), CreatedAt: time.Now()}, store.NoLimit()); err != nil {
				t.Fatal(err)
			}
		}, usual, everyPlace},
		"a form whose fields have long names in Japanese": {func(c *crm) {
			c.accepts("f1", append([]string{"name", "email"}, manyNames(strings.Repeat("日", 138)+"%d", fields.Most-2)...)...)
		}, []string{"name", "email"}, everyPlace},
		"a form and a Twenty with long names in Japanese": {func(c *crm) {
			c.accepts("f1", append([]string{"name", "email"}, manyNames(strings.Repeat("日", 138)+"%d", fields.Most-2)...)...)
			for _, name := range manyNames("zzField%d", 100) {
				c.AddField(twentytest.Field{Name: name, Label: strings.Repeat("日", 180) + name, Type: "TEXT"})
			}
		}, []string{"name", "email"}, everyPlace},
		"a form whose fields have names of quotation marks": {func(c *crm) {
			c.accepts("f1", append([]string{"name", "email"}, manyNames(strings.Repeat(`"`, 190)+"%d", fields.Most-2)...)...)
		}, []string{"name", "email"}, everyPlace},
		"a Twenty whose fields have names of quotation marks": {func(c *crm) {
			c.accepts("f1", append([]string{"name", "email"}, manyNames("field %d", fields.Most-2)...)...)
			for _, name := range manyNames("zzField%d", 100) {
				c.AddField(twentytest.Field{Name: name, Label: strings.Repeat(`"`, 100) + name, Type: "TEXT"})
			}
		}, append([]string{"name", "email"}, manyNames("field %d", fields.Most-2)...), everyPlace},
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

// manyInMessages has fifty messages with ten fields of their own each: a visitor can send thousands.
func (c *crm) manyInMessages() {
	c.t.Helper()
	for n := range 50 {
		data := map[string]string{"email": "ada@example.com"}
		for _, name := range manyNames(fmt.Sprintf("zz-%d-%%d-%s", n, strings.Repeat("x", 40)), 10) {
			data[name] = "x"
		}
		text, err := json.Marshal(data)
		if err != nil {
			c.t.Fatal(err)
		}
		if _, err := c.s.TakeSubmission(store.Submission{ID: fmt.Sprint("m", n), FormID: "f1", RawData: string(text), CreatedAt: time.Now().Add(time.Duration(n-60) * time.Second)}, store.NoLimit()); err != nil {
			c.t.Fatal(err)
		}
	}
}

var (
	twentyHasMore = regexp.MustCompile(`Your Twenty has more fields than fit here\. The first (\d+) are shown\.`)
	someHasMore   = regexp.MustCompile(`(?i)more \w+ than fit`)
)

// TestThePageSaysThatSomeAreLeftOut: whoever looks for a field that is not offered reads at the choices
// that there are more, and whose. Where all are there, nothing says so.
func TestThePageSaysThatSomeAreLeftOut(t *testing.T) { // ACT-R9, ACT-AC3
	t.Parallel()
	for what, tt := range map[string]struct {
		does         func(*crm)
		twenty, form bool // has more
	}{
		"a Twenty with very many fields": {func(c *crm) {
			for _, name := range manyNames("zzField%d", 300) {
				c.AddField(twentytest.Field{Name: name, Label: name, Type: "TEXT"})
			}
		}, true, false},
		"a Twenty with a field of a very long name": {func(c *crm) {
			c.AddField(twentytest.Field{Name: "zz", Label: strings.Repeat("z", 100_000), Type: "TEXT"})
		}, true, false},
		"messages with very many fields": {(*crm).manyInMessages, false, true},
		"a message with a very long name": {func(c *crm) {
			c.comes("f1", strings.Repeat("a", 5_000)+"=x", "email=ada@example.com")
		}, false, true},
		"both": {func(c *crm) {
			c.manyInMessages()
			for _, name := range manyNames("zzField%d", 300) {
				c.AddField(twentytest.Field{Name: name, Label: name, Type: "TEXT"})
			}
		}, true, true},
		"as many as are usual": {func(c *crm) {
			c.accepts("f1", append([]string{"name", "email"}, manyNames("field %d", 20)...)...)
			for _, name := range manyNames("own%d", 40) {
				c.AddField(twentytest.Field{Name: name, Label: name, Type: "TEXT"})
			}
			c.AddField(twentytest.Field{Name: "zzNumber", Label: "A number, which takes no text", Type: "NUMBER"})
		}, false, false},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := newCRM(t)
			c.t = t
			c.connects(c.Key)
			tt.does(c)
			page := c.newStep()
			c.sets(page)
			for when, page := range map[string]answer{"new": page, "saved": c.stepOfF1("saved")} {
				_, after, _ := strings.Cut(page.body, `<div class="map">`)
				at, _, _ := strings.Cut(after, "</form>") // where the choices are
				words := strings.Join(strings.Fields(bare(html.UnescapeString(at))), " ")
				says := twentyHasMore.FindStringSubmatch(words)
				own := len(rowsOn(t, plainly(page))[0].to.of) - 5 // beside those of every Twenty, and not to save it
				if (says != nil) != tt.twenty || says != nil && says[1] != fmt.Sprint(own) {
					t.Errorf("ACT-R9 %s, %s: that Twenty has more fields is said: %q, want %v, and with %d", what, when, says, tt.twenty, own)
				}
				rest := someHasMore.FindString(twentyHasMore.ReplaceAllString(words, ""))
				if (rest != "") != tt.form {
					t.Errorf("ACT-R9 %s, %s: that the form has more fields is said: %q, want %v", what, when, rest, tt.form)
				}
			}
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

// TestAMappedFieldWithALongNameIsCutBetweenSigns: a field that was called something else in Twenty since
// stays a choice, whose name is cut where a reader sees a sign end.
func TestAMappedFieldWithALongNameIsCutBetweenSigns(t *testing.T) { // T58, ACT-R9
	t.Parallel()
	for what, tt := range map[string]struct {
		shown, on string // what is offered, and what comes after it in Twenty
	}{
		"plain letters":     {strings.Repeat("w", longestChoice), "www"},
		"an accent":         {strings.Repeat("w", longestChoice-1), "e\u0301 and more"},
		"an emoji of three": {strings.Repeat("w", longestChoice-3), "👩\u200d👩\u200d👧 and more"},
		"a flag":            {strings.Repeat("w", longestChoice-1), "🇩🇪 and more"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := newCRM(t)
			c.AddField(twentytest.Field{Name: "budget", Label: "Budget", Type: "TEXT"})
			c.accepts("f1", "name", "email", "sum")
			c.aConnected("sum to Budget")
			c.RemoveField("budget")
			c.AddField(twentytest.Field{Name: "budget", Label: tt.shown + tt.on, Type: "TEXT"})
			if got, want := goes(t, c.opensPeople("f1")), "name to Name, email to Email, sum to "+tt.shown; got != want {
				t.Errorf("T58 what goes where is %+q, want %+q", got, want)
			}
		})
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

// fillsEach sends a page of the step with what is chosen in each of its rows, and gives the page of the
// step after it, and whether it was saved.
func (c *crm) fillsEach(page answer, chosen func(row int) (from, to string)) (after answer, saved bool) {
	c.t.Helper()
	path, form := c.v.fills(page, saveOf(page), nil)
	rows := rowsOn(c.t, page)
	form.Del(rows[0].from.name)
	form.Del(rows[0].to.name)
	for i, row := range rows {
		from, to := chosen(i)
		form.Add(row.from.name, row.from.sends[slices.Index(row.from.of, from)])
		form.Add(row.to.name, row.to.sends[slices.Index(row.to.of, to)])
	}
	a := c.v.post(path, form)
	if a.status >= 500 {
		c.t.Fatalf("ACT-AC3 with each row chosen it is answered %d", a.status)
	}
	return c.stepOfF1("saved"), a.status == http.StatusFound
}

// stepOfF1 is the page of the step of the form, which is no larger and has no more rows than one may.
func (c *crm) stepOfF1(when string) answer {
	c.t.Helper()
	page := fits(c.t, when, c.v.at("/forms/f1/after/"+c.mapsOfF1().ID))
	if n := len(rowsOn(c.t, page)); n > mostRowsOfAPage {
		c.t.Errorf("ACT-R9 %s: the page has %d rows, want %d at the most", when, n, mostRowsOfAPage)
	}
	return page
}

func (c *crm) mapsOfF1() store.Step {
	c.t.Helper()
	all, err := c.s.Steps("f1")
	if err != nil || len(all) != 1 {
		c.t.Fatalf("ACT-R9 the form has the steps %+v, %v, want the one to Twenty", all, err)
	}
	return all[0]
}

// eachOnce fails where a field goes to the same place twice, on a page or as it is stored.
func (c *crm) eachOnce(when string, page answer) {
	c.t.Helper()
	seen := map[[2]string]bool{}
	for _, row := range rowsOn(c.t, page) {
		one := [2]string{row.from.chosen, row.to.chosen}
		if seen[one] {
			c.t.Errorf("ACT-R9 %s: the page has %q to %q more than once", when, one[0], one[1])
			break
		}
		seen[one] = true
	}
	stored := map[store.Mapped]bool{}
	for _, one := range c.mapsOfF1().Fields.Rows() {
		if stored[one] {
			c.t.Errorf("ACT-R9 %s: %s to %s is stored more than once", when, one.From, one.To)
			break
		}
		stored[one] = true
	}
}

// TestThePageGrowsByNoSave: what is shown comes from what was saved, so whoever fills each row and saves
// it again and again finds the same field at the same place once, and never a longer page than there
// may be.
func TestThePageGrowsByNoSave(t *testing.T) { // ACT-R9, ACT-AC3
	t.Parallel()
	all := append([]string{"name", "message"}, manyNames("field %d", fields.Most-2)...)
	nameOnce := func(row int) (string, string) {
		if row == 0 {
			return "name", "Name"
		}
		return "message", "Note"
	}
	for what, tt := range map[string]struct {
		has    int // fields of the form
		chosen func(row int) (from, to string)
		some   bool // so many that a page may refuse them
	}{
		"the name in each row, of five":       {5, func(int) (string, string) { return "name", "Name" }, false},
		"the name in each row, of fifty":      {fields.Most, func(int) (string, string) { return "name", "Name" }, false},
		"the message in each other, of five":  {5, nameOnce, false},
		"the message in each other, of fifty": {fields.Most, nameOnce, false},
		"one field to two places":             {fields.Most, func(row int) (string, string) { return "message", []string{"Note", "Name"}[row%2] }, false},
		"every field to two places": {fields.Most, func(row int) (string, string) {
			return all[row/2%fields.Most], []string{"Note", "Name"}[row%2]
		}, true},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			onAClockThatStands(t, func(t *testing.T) { // each page asks Twenty, which has its pace
				c := newCRM(t)
				c.accepts("f1", all[:tt.has]...)
				c.connects(c.Key)
				c.savesPeople("f1")
				page := c.stepOfF1("as it was made")
				for n := range 6 {
					saved := false
					if page, saved = c.fillsEach(page, tt.chosen); !saved && !tt.some {
						t.Fatalf("ACT-R9 filled %d times it is not saved, so this tests nothing", n+1)
					}
					c.eachOnce(fmt.Sprintf("filled and saved %d times", n+1), page)
					if t.Failed() {
						return
					}
				}
			})
		})
	}
}

// TestAMappingThatIsStoredTooLargeIsShownAndSaved, within what a page may have, and does what one that
// has each of its rows once does.
func TestAMappingThatIsStoredTooLargeIsShownAndSaved(t *testing.T) { // ACT-R9, ACT-AC16
	t.Parallel()
	usual := []store.Mapped{{From: "name", To: store.ToName}, {From: "email", To: store.ToEmail}, {From: "message", To: store.ToNote}}
	many := func(n int, of func(n int) store.Mapped) (all []store.Mapped) {
		all = slices.Clone(usual)
		for i := range n {
			all = append(all, of(i))
		}
		return all
	}
	for what, stored := range map[string][]store.Mapped{
		"the note again and again":  many(3000, func(int) store.Mapped { return usual[2] }),
		"all three again and again": many(3000, func(n int) store.Mapped { return usual[n%3] }),
		"names of quotation marks": many(fields.Most-3, func(n int) store.Mapped {
			return store.Mapped{From: strings.Repeat(`"`, 190) + fmt.Sprint(n), To: store.ToNote}
		}),
		"fields that are gone by now": many(600, func(n int) store.Mapped {
			return store.Mapped{From: fmt.Sprint("a field that was there once ", n), To: store.ToNote}
		}),
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			onAClockThatStands(t, func(t *testing.T) {
				c := newCRM(t)
				c.accepts("f1", "name", "email", "message")
				c.aConnected()
				if _, err := c.s.DB().Exec("UPDATE steps SET fields = ? WHERE id = ?", string(store.MapTo(stored)), c.mapsOfF1().ID); err != nil {
					t.Fatal(err)
				}
				page := c.stepOfF1("stored so")
				if got := goes(t, page); !strings.HasPrefix(got, "name to Name, email to Email, message to Note") {
					t.Errorf("ACT-R9 of what the form has what goes where is %.200q, want each of the three", got)
				}
				c.saved("ACT-AC16", c.tried("f1", "name=Ada Lovelace", "email=ada@example.com", "message=Hello."))
				c.hasPeople("ACT-AC16", "Ada Lovelace <ada@example.com>")
				c.hasNotes("ACT-AC16", "Quote request: Hello. (Ada Lovelace <ada@example.com>)")
				if a := c.sets(page); a.path != "/admin/forms/f1/after" {
					t.Errorf("ACT-R9 as it is shown it can't be saved: %s says %q", a.path, notices(a))
				}
				c.eachOnce("saved as it was shown", c.stepOfF1("saved as it was shown"))
			})
		})
	}
}

// TestOneFieldGoesToTwoPlaces, also where the form has as many fields as it can, and the page is saved
// again as it stands.
func TestOneFieldGoesToTwoPlaces(t *testing.T) { // ACT-R9
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		c := newCRM(t)
		all := append([]string{"name", "email"}, manyNames("field %d", fields.Most-2)...)
		c.accepts("f1", all...)
		c.connects(c.Key)
		c.savesPeople("f1")
		// The row of the last field is given to the first one, for a second place.
		page := c.stepOfF1("as it was made")
		page, _ = c.fillsEach(page, func(row int) (string, string) {
			switch row {
			case 0, 1:
				return all[row], []string{"Name", "Email"}[row]
			case fields.Most - 1:
				return "name", "Note"
			}
			return all[row], "Note"
		})
		// Which leaves the last field a row of its own, after all the others.
		c.sets(page, all[fields.Most-1]+" to Note")
		page = c.stepOfF1("with a place for each field")
		want := goes(t, page)
		if n := strings.Count(want, " to "); n != fields.Most+1 || !strings.Contains(want, "name to Name") || !strings.Contains(want, "name to Note") {
			t.Fatalf("ACT-R9 with the name in two places %d go somewhere: %.300q", n, want)
		}
		stored := func() (all []string) {
			for _, one := range c.mapsOfF1().Fields.Rows() {
				all = append(all, one.From+" to "+one.To)
			}
			slices.Sort(all)
			return all
		}
		before := stored()
		for range 3 {
			a := c.sets(page)
			if a.path != "/admin/forms/f1/after" || !slices.Equal(stored(), before) {
				t.Fatalf("ACT-R9 saved again as it stands, %s says %q, and %.300q is stored, want %.300q", a.path, notices(a), stored(), before)
			}
			page = c.stepOfF1("saved again")
			if got := goes(t, page); got != want {
				t.Errorf("ACT-R9 saved again as it stands the page has %.300q, want %.300q", got, want)
			}
		}
	})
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
