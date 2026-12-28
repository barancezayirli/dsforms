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

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/store"
)

// The page where the fields of a form are chosen and its trap is named (T38 of phase 4, drawn in
// planning/design/batch-3/form.fields.*), as the server has it: everything here works without a
// script. What a script adds is in e2e/fields.spec.ts.

const theFields = "/admin/forms/f1/fields"

// Why a name can't be saved.
const (
	whyNoName    = "Type a name."
	whySameName  = "There is already a field with this name." // drawn
	whyOneLine   = "A name has to be one line."
	whyOwnName   = "The form uses this name itself."
	whyTrapsName = "This is the name of the trap field."
	whyTooMany   = "A form can have 50 fields."
	whyNoRows    = "Choose at least one field."
	whyRealName  = "Real messages have a field with this name."
)

func rulesAre(t *testing.T, where string, s *store.Store, want fields.Rules, trap string) {
	t.Helper()
	got, err := s.FieldRules("f1")
	f, formErr := s.GetForm("f1")
	if err != nil || formErr != nil || got.Any != want.Any || !slices.Equal(got.List, want.List) || f.Trap != trap {
		t.Errorf("%s: it accepts %+v with the trap %q (%v, %v), want %+v with %q", where, got, f.Trap, err, formErr, want, trap)
	}
}

// TestTheFieldsAreChosenAndKept: any, a list, any again, and the list is there still.
func TestTheFieldsAreChosenAndKept(t *testing.T) { // ACT-AC23, ACT-R12, ACT-R13
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	shows := func(where string, a answer, accept, trap string, rows ...aRow) {
		t.Helper()
		if gotAccept, gotTrap, gotRows := shownFields(t, a, theFields); gotAccept != accept || gotTrap != trap || !slices.Equal(gotRows, rows) {
			t.Errorf("ACT-AC23 %s: the page has %q, the trap %q and %+v; want %q, %q and %+v", where, gotAccept, gotTrap, gotRows, accept, trap, rows)
		}
	}
	shows("a new form", must(t, v.get(theFields), 200), acceptsAny, usualTrap)

	rows := []aRow{{"name", "text", true}, {"Größe", "number", false}, {`<b> "x"`, "long", false}, {"email", "email", true}}
	list := []fields.Field{needed("name", fields.Text), aField("Größe", fields.Number), aField(`<b> "x"`, fields.Long), needed("email", fields.Email)}
	saves := func(where string, sent url.Values) answer {
		t.Helper()
		a := must(t, v.post(theFields, sent), http.StatusFound)
		page := must(t, v.get(a.to), 200)
		if a.to != theFields || !strings.Contains(page.words, "Saved.") {
			t.Errorf("ACT-AC23 %s: it goes to %q, where it says %q", where, a.to, mainOf(page).words)
		}
		return page
	}
	shows("saved", saves("a list", typedFields(acceptsList, " website ", rows...)), acceptsList, "website", rows...)
	rulesAre(t, "ACT-AC23 a list", s, fields.Rules{List: list}, "website")

	// The page is sent as it stands, with one thing changed.
	any := filled(t, must(t, v.get(theFields), 200), theFields)
	any.Set("accept", acceptsAny)
	shows("any again", saves("any again", any), acceptsAny, "website", rows...)
	rulesAre(t, "ACT-AC23 any again", s, fields.Rules{Any: true, List: list}, "website")
	back := filled(t, must(t, v.get(theFields), 200), theFields)
	back.Set("accept", acceptsList)
	saves("the list again", back)
	rulesAre(t, "ACT-AC23 the list again", s, fields.Rules{List: list}, "website")

	// The order is that of the rows, whatever their keys are.
	moved := filled(t, must(t, v.get(theFields), 200), theFields)
	moved["row"] = []string{moved["row"][3], moved["row"][0], moved["row"][2]}
	saves("another order, and one less", moved)
	rulesAre(t, "ACT-AC23 another order, and one less", s, fields.Rules{List: []fields.Field{list[3], list[0], list[2]}}, "website")
}

// TestTheRowsAreChangedWithoutAScript: each press gives the page again with the rows as they are
// then, and saves nothing.
func TestTheRowsAreChangedWithoutAScript(t *testing.T) { // ACT-AC23
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	choose(t, s, "f1", "website", needed("kept", fields.Text))
	v := admin(t, r)
	a, b, c := aRow{"a", "text", true}, aRow{"", "number", false}, aRow{"a", "long", true} // which could not be saved
	press := func(page answer, name string) answer {
		t.Helper()
		sent := filled(t, page, theFields)
		accept, trap, _ := shownFields(t, page, theFields)
		button := ""
		for _, el := range page.elements {
			if el.name == "button" && el.attr("name") == "do" && strings.HasPrefix(el.attr("value"), name) {
				button = el.attr("value")
			}
		}
		if button == "" {
			t.Fatalf("ACT-AC23 the page has no button %q", name)
		}
		sent.Set("do", button)
		after := must(t, v.post(theFields, sent), http.StatusOK)
		if isAccept, isTrap, _ := shownFields(t, after, theFields); isAccept != accept || isTrap != trap {
			t.Errorf("ACT-AC23 after %q the page has %q and the trap %q, want %q and %q", name, isAccept, isTrap, accept, trap)
		}
		return after
	}
	start := func() answer {
		sent := typedFields(acceptsList, "zz-typed", a, b, c)
		sent.Set("do", "down-3") // the last one: nothing moves
		return must(t, v.post(theFields, sent), http.StatusOK)
	}
	key := func(page answer, row int) string { return filled(t, page, theFields)["row"][row] }
	is := func(what string, page answer, want ...aRow) {
		t.Helper()
		if _, _, got := shownFields(t, page, theFields); !slices.Equal(got, want) {
			t.Errorf("ACT-AC23 %s the rows are %+v, want %+v", what, got, want)
		}
	}
	page := start()
	is("after the last one was moved down", page, a, b, c)
	is("after the first one was moved up", press(page, "up-"+key(page, 0)), a, b, c)
	is("after the second one was moved up", press(page, "up-"+key(page, 1)), b, a, c)
	is("after the second one was moved down", press(page, "down-"+key(page, 1)), a, c, b)
	is("after the second one was taken out", press(page, "remove-"+key(page, 1)), a, c)
	more := press(page, "add")
	is("after one was added", more, a, b, c, aRow{"", "text", false})
	keys := filled(t, more, theFields)["row"]
	if slices.Sort(keys); len(slices.Compact(keys)) != 4 {
		t.Errorf("ACT-AC23 two rows have one key: %q", keys)
	}
	for range 3 {
		page = press(page, "remove-"+key(page, 0))
	}
	is("after all were taken out", page)
	is("after one was added to none", press(page, "add"), aRow{"", "text", false})

	// Whoever hears the page is told which row a button is of.
	named := map[string]int{}
	for _, el := range start().elements {
		for _, begins := range []string{"Remove", "Move up", "Move down"} {
			if el.name == "button" && strings.HasPrefix(el.attr("aria-label"), begins) {
				named[begins]++
			}
		}
	}
	if !maps.Equal(named, map[string]int{"Remove": 3, "Move up": 3, "Move down": 3}) {
		t.Errorf("ACT-AC23 of 3 rows there are the buttons %v", named)
	}
	rulesAre(t, "ACT-AC23 after presses that save nothing", s, fields.Rules{List: []fields.Field{needed("kept", fields.Text)}}, "website")
}

// TestFieldsThatCanNotBeSavedSaySoAtTheirRow, and everything typed is there still.
func TestFieldsThatCanNotBeSavedSaySoAtTheirRow(t *testing.T) { // ACT-AC23, ACT-R13, design E43
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	choose(t, s, "f1", usualTrap, needed("kept", fields.Text))
	accepted(t, s, "f1", "m1", 0, map[string]string{"company": "Boxworks", "empty": ""})
	held(t, s, "f1", "m2", 0, map[string]string{"fax": "1"}) // a program filled it in, not a person
	v := admin(t, r)

	ok := aRow{"name", "text", true}
	list := func(n int) (all []aRow) {
		for i := range n {
			all = append(all, aRow{fmt.Sprint("field ", i+1), "text", i%2 == 0})
		}
		return all
	}
	type wrong = map[string]string
	for _, tc := range []struct {
		what, trap string
		rows       []aRow
		wrong      wrong
	}{
		{"a name twice", "website", []aRow{ok, {"email", "email", true}, {"name", "long", false}}, wrong{"name-3": whySameName}},
		{"a name twice in other capitals and with blanks", "website", []aRow{ok, {" NAME ", "text", false}}, wrong{"name-2": whySameName}},
		{"no name", "website", []aRow{{"", "text", false}, ok}, wrong{"name-1": whyNoName}},
		{"a name of blanks", "website", []aRow{ok, {" \u00a0 ", "number", true}}, wrong{"name-2": whyNoName}},
		{"a line break", "website", []aRow{{"two\nlines", "text", false}, ok}, wrong{"name-1": whyOneLine}},
		{"_redirect", "website", []aRow{ok, {"_redirect", "text", false}}, wrong{"name-2": whyOwnName}},
		{"_subject, in capitals", "website", []aRow{ok, {"_SUBJECT", "text", false}}, wrong{"name-2": whyOwnName}},
		{"_honeypot, which is the trap no more", "website", []aRow{ok, {"_honeypot", "text", false}}, wrong{"name-2": whyOwnName}},
		{"the trap's name", "website", []aRow{ok, {"Website", "text", false}}, wrong{"name-2": whyTrapsName}},
		{"a 51st", "website", list(51), wrong{"name-51": whyTooMany}},
		{"several", "", []aRow{ok, {"", "text", false}, {"name", "text", false}}, wrong{"name-2": whyNoName, "name-3": whySameName, "trap": ""}},
		{"no trap", " ", []aRow{ok}, wrong{"trap": whyNoName}},
		{"a trap of two lines", "two\nlines", []aRow{ok}, wrong{"trap": whyOneLine}},
		{"_redirect for a trap", "_Redirect", []aRow{ok}, wrong{"trap": whyOwnName}},
		{"_subject for a trap", "_subject", []aRow{ok}, wrong{"trap": whyOwnName}},
		{"name for a trap", "Name", []aRow{{"size", "text", false}}, wrong{"trap": whyRealName}},
		{"email for a trap", " EMAIL", []aRow{ok}, wrong{"trap": whyRealName}},
		{"message for a trap", "message", []aRow{ok}, wrong{"trap": whyRealName}},
		{"a trap that messages have filled in", "Company", []aRow{ok}, wrong{"trap": whyRealName}},
	} {
		sent := typedFields(acceptsList, tc.trap, tc.rows...)
		a := v.post(theFields, sent)
		where := "ACT-AC23 " + tc.what
		if a.status != http.StatusOK || a.to != "" {
			t.Errorf("%s: %d, to %q, want the page again", where, a.status, a.to)
			continue
		}
		if tc.what == "several" { // the same words twice, which saysWhy counts as one too many
			for _, el := range a.elements {
				if _, is := tc.wrong[el.attr("name")]; is != (el.attr("aria-invalid") == "true") && el.name == "input" {
					t.Errorf("%s: %s is marked as wrong: %v", where, el.attr("name"), !is)
				}
			}
			if n := strings.Count(a.words, whyNoName); n != 2 || !strings.Contains(a.words, whySameName) {
				t.Errorf("%s: of a row and a trap without a name the page says so %d times", where, n)
			}
		} else {
			saysWhy(t, where, a, tc.wrong)
		}
		accept, trap, rows := shownFields(t, a, theFields)
		inOneLine := strings.NewReplacer("\n", "") // as a browser has it in a field of one line
		for i := range tc.rows {
			tc.rows[i].name = inOneLine.Replace(tc.rows[i].name)
		}
		for i := range rows {
			rows[i].name = inOneLine.Replace(rows[i].name)
		}
		if accept != acceptsList || inOneLine.Replace(trap) != inOneLine.Replace(tc.trap) || !slices.Equal(rows, tc.rows) {
			t.Errorf("%s: of what was typed the page has %q, %q and %+v; want %q, %q and %+v", where, accept, trap, rows, acceptsList, tc.trap, tc.rows)
		}
		rulesAre(t, where, s, fields.Rules{List: []fields.Field{needed("kept", fields.Text)}}, usualTrap)
	}

	if a := v.post(theFields, typedFields(acceptsList, "website")); a.status != http.StatusOK || !strings.Contains(a.words, whyNoRows) {
		t.Errorf("ACT-AC23 a list of none: %d %q, want that it says %q", a.status, mainOf(a).words, whyNoRows)
	}
	rulesAre(t, "ACT-AC23 a list of none", s, fields.Rules{List: []fields.Field{needed("kept", fields.Text)}}, usualTrap)
	sent := typedFields(acceptsList, "website", ok)
	sent.Set("kind-1", "zz")
	if a := v.post(theFields, sent); a.status >= 500 {
		t.Errorf("ACT-AC23 a kind that is none: %d", a.status)
	}
	if got, err := s.FieldRules("f1"); err != nil || slices.ContainsFunc(got.List, func(f fields.Field) bool { return f.Kind == "zz" }) {
		t.Errorf("ACT-AC23 a kind that is none is kept: %+v, %v", got, err)
	}

	// While any field is accepted the rows are not looked at: the list stays the one that was saved.
	for what, rows := range map[string][]aRow{
		"no name": {{"", "text", false}, ok}, "a name twice": {ok, ok}, "a line break": {{"two\nlines", "text", false}},
		"a name of our own": {{"_redirect", "text", true}}, "the trap's name": {ok, {"website", "text", false}}, "a 51st": list(51),
	} {
		where := "ACT-AC23 any field, with a mistake in the rows, " + what
		choose(t, s, "f1", usualTrap, needed("kept", fields.Text))
		a := v.post(theFields, typedFields(acceptsAny, "website", rows...))
		if a.status != http.StatusFound {
			t.Errorf("%s: %d %.300q, want it saved", where, a.status, mainOf(a).words)
			continue
		}
		rulesAre(t, where, s, fields.Rules{Any: true, List: []fields.Field{needed("kept", fields.Text)}}, "website")
		if _, _, shown := shownFields(t, must(t, v.get(a.to), http.StatusOK), theFields); !slices.Equal(shown, []aRow{{"kept", "text", true}}) {
			t.Errorf("%s: the page has the rows %+v, want the saved one", where, shown)
		}
	}

	for what, sent := range map[string]url.Values{
		"50 fields": typedFields(acceptsList, "website", list(50)...),
		"a trap that only a held message has filled in": typedFields(acceptsList, "fax", ok),
		"a trap that a message has empty":               typedFields(acceptsList, "empty", ok),
		"the usual trap":                                typedFields(acceptsList, usualTrap, ok),
		"no list where any is accepted":                 typedFields(acceptsAny, "website"),
	} {
		if a := v.post(theFields, sent); a.status != http.StatusFound {
			t.Errorf("ACT-AC23 %s: %d %.300q, want it saved", what, a.status, mainOf(a).words)
		}
	}
}

// TestARequiredFieldThatTheLastMessageDidNotHaveIsSaid once it is saved: the form of the website
// may not have it, and then every message is refused.
func TestARequiredFieldThatTheLastMessageDidNotHaveIsSaid(t *testing.T) { // ACT-AC25
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	rows := []aRow{{"name", "text", true}, {"phone_number", "text", true}, {"more", "long", false}, {"Größe", "number", true}, {"company", "text", true}}
	save := func() answer {
		t.Helper()
		return must(t, v.get(must(t, v.post(theFields, typedFields(acceptsList, "website", rows...)), http.StatusFound).to), 200)
	}
	warns := regexp.MustCompile(`(?i)\blast message\b`)
	if a := save(); warns.MatchString(a.words) {
		t.Errorf("ACT-AC25 without any message the page speaks of the last one: %q", mainOf(a).words)
	}
	accepted(t, s, "f1", "m1", 2*3600e9, map[string]string{"name": "Ada", "phone_number": "1", "Größe": "2", "company": "x"})
	accepted(t, s, "f1", "m2", 1*3600e9, map[string]string{"NAME": "Ada", "company": ""})
	a := save()
	said := notices(a)
	if !warns.MatchString(said) {
		t.Errorf("ACT-AC25 no notice speaks of the last message: %q", said)
	}
	for name, want := range map[string]bool{"phone_number": true, "Größe": true, "more": false, "company": false} {
		if strings.Contains(said, name) != want {
			t.Errorf("ACT-AC25 the last message had the name in other capitals, an empty company, and no more; the page warns %q, of %s: want %v", said, name, want)
		}
	}
	rulesAre(t, "ACT-AC25 with the warning", s, fields.Rules{List: []fields.Field{needed("name", fields.Text), needed("phone_number", fields.Text), aField("more", fields.Long), needed("Größe", fields.Number), needed("company", fields.Text)}}, "website")
	accepted(t, s, "f1", "m3", 0, map[string]string{"name": "Ada", "phone_number": "1", "Größe": "2", "company": "x"})
	if a := save(); warns.MatchString(a.words) {
		t.Errorf("ACT-AC25 the last message had them all, and the page warns: %q", mainOf(a).words)
	}
}

// TestFieldsAreSavedWholeOrTheirPageSaysNot: each query of a save is refused in turn.
func TestFieldsAreSavedWholeOrTheirPageSaysNot(t *testing.T) { // ACT-AC23, ACT-R12
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	choose(t, s, "f1", "website", needed("kept", fields.Text))
	accepted(t, s, "f1", "m1", 0, map[string]string{"company": "Boxworks"})
	v := admin(t, r)
	q := watchQueries(t, s)
	was := ofTheForm(t, s.DB(), "f1")
	for _, tc := range []struct {
		what       string
		sent       url.Values
		trap, list string // that it has then
	}{
		{"what can be saved", typedFields(acceptsList, "new trap", aRow{"size", "number", true}, aRow{"more", "long", false}), "new trap", "1 size number 1; 2 more long 0"},
		{"a trap that messages have filled in", typedFields(acceptsList, "company", aRow{"size", "number", true}), "website", "1 kept text 1"},
	} {
		of := func() (is map[string]string) {
			q.Unwatched(func() { is = ofTheForm(t, s.DB(), "f1") })
			return is
		}
		q.eachRefused(v, func() answer { return v.post(theFields, tc.sent) }, func(where string, a answer) {
			where = "ACT-AC23 " + tc.what + ": " + where
			is := of()
			if saved := a.status == http.StatusFound; saved && (is["trap"] != tc.trap || is["form_fields"] != tc.list) || !saved && !maps.Equal(is, was) {
				t.Errorf("%s: answered %d, and it is %v, was %v", where, a.status, is, was)
			} else if saved {
				q.Unwatched(func() { choose(t, s, "f1", "website", needed("kept", fields.Text)) })
				return
			}
			if _, trap, rows := shownFields(t, a, theFields); trap != tc.sent.Get("trap") || len(rows) != len(tc.sent["row"]) {
				t.Errorf("%s: of what was typed the page has the trap %q and %+v", where, trap, rows)
			}
		})
		// The last time none was refused.
		if is := of(); is["trap"] != tc.trap || is["form_fields"] != tc.list {
			t.Errorf("ACT-AC23 %s: with nothing refused it is %v, want the trap %q and the fields %q", tc.what, is, tc.trap, tc.list)
		}
		q.Unwatched(func() { choose(t, s, "f1", "website", needed("kept", fields.Text)) })
	}
}

// TestTwoPeopleSaveTheFieldsAtOnce: one of them saves all of it before any query of the other's
// save. Whoever wrote last has all of theirs, and no part of the other's.
func TestTwoPeopleSaveTheFieldsAtOnce(t *testing.T) { // ACT-AC23, ACT-R12
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	other := another(t, s)
	do := func(statements string) {
		t.Helper()
		if _, err := other.ExecContext(t.Context(), statements); err != nil {
			t.Fatal(err)
		}
	}
	const (
		first  = `BEGIN; DELETE FROM form_fields; INSERT INTO form_fields (form_id, place, name, kind, required) VALUES ('f1', 1, 'first', 'text', 0); UPDATE forms SET trap = 'at first', chosen_fields = 1; COMMIT`
		theirs = `BEGIN; DELETE FROM form_fields; INSERT INTO form_fields (form_id, place, name, kind, required) VALUES ('f1', 1, 'theirs', 'long', 1), ('f1', 2, 'too', 'text', 0), ('f1', 3, 'also', 'text', 0); UPDATE forms SET trap = 'their trap', chosen_fields = 0; COMMIT`
	)
	q := watchQueries(t, s)
	is := func() string {
		var of map[string]string
		q.Unwatched(func() { of = ofTheForm(t, s.DB(), "f1") })
		return of["chosen_fields"] + ", " + of["trap"] + ", " + of["form_fields"]
	}
	const mine, their = "1, my trap, 1 mine number 1; 2 more text 0", "0, their trap, 1 theirs long 1; 2 too text 0; 3 also text 0"
	met := map[string]bool{}
	for n := 1; n < 60; n++ {
		do(first)
		var a answer
		asked := q.During(func(at int) bool {
			if at == n {
				do(theirs)
			}
			return false
		}, func() {
			a = v.post(theFields, typedFields(acceptsList, "my trap", aRow{"mine", "number", true}, aRow{"more", "text", false}))
		})
		got := is()
		if a.status != http.StatusFound || got != mine && got != their {
			t.Errorf("ACT-AC23 with theirs saved before query %d of %d: %d, and it accepts %q; want %q or %q", n, asked, a.status, got, mine, their)
		}
		met[got] = true
		if asked < n {
			break
		}
	}
	if !met[mine] {
		t.Errorf("ACT-AC23 what was saved last never stood: %v", met)
	}
}

// TestFiftyFieldsWork, which is the most: on their page, in the code to copy, in a message that
// has them all and in one that has none.
func TestFiftyFieldsWork(t *testing.T) { // ACT-AC23, ACT-AC24, ACT-AC25, design E43
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	var rows []aRow
	var names []string
	filledIn, want := url.Values{}, map[string]string{}
	var wrong []aWrong
	for i := range 50 {
		name := fmt.Sprintf("%s %02d", strings.Repeat("ö", 60), i+1) // which are long, and in an address three times as long
		rows, names = append(rows, aRow{name, "text", true}), append(names, name)
		filledIn.Set(name, fmt.Sprint("zz-", i))
		want[name] = fmt.Sprint("zz-", i)
		wrong = append(wrong, aWrong{name, name, isMissing})
	}
	must(t, v.post(theFields, typedFields(acceptsList, "website", rows...)), http.StatusFound)
	if _, trap, got := shownFields(t, must(t, v.get(theFields), http.StatusOK), theFields); trap != "website" || !slices.Equal(got, rows) {
		t.Errorf("ACT-AC23 the page has the trap %q and %d rows, want the 50", trap, len(got))
	}
	if _, got := codeToCopy(t, must(t, v.get("/admin/forms/f1/connect"), http.StatusOK)); !slices.Equal(got, append(slices.Clone(names), "website")) {
		t.Errorf("ACT-R12 the code to copy has %d fields, want the 50 and the trap", len(got))
	}
	filledIn.Set("more", "zz-more")
	must(t, newVisitor(t, r).post("/f/f1", filledIn), http.StatusFound)
	if got, n := lastOf(t, s, "/f/f1"); n != 1 || !maps.Equal(got.fields, want) {
		t.Errorf("ACT-AC24 %d messages are kept, the last with %d fields; want one with the 50", n, len(got.fields))
	}
	saysTheFields(t, "ACT-AC25 with none of 50", asJSON, newVisitor(t, r).sends("/f/f1", asJSON, urlencoded, "more=zz"), wrong...)
	// One more is typed: the page is there with all 51, and says so.
	a := must(t, v.post(theFields, typedFields(acceptsList, "website", append(slices.Clone(rows), aRow{"one more", "text", false})...)), http.StatusOK)
	if _, _, got := shownFields(t, a, theFields); len(got) != 51 || !strings.Contains(a.words, whyTooMany) {
		t.Errorf("ACT-AC23 with a 51st the page has %d rows, and says %q: %v", len(got), whyTooMany, strings.Contains(a.words, whyTooMany))
	}
}
