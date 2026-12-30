package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
)

// The ready-made form (T39 of phase 4): a page of ours that a script puts into a frame on any
// site. How it looks, and what its scripts do, is in e2e/ready*.spec.ts.

const (
	isClosed    = "This form is closed"
	notShownNow = "can't be shown right now" // design E51
	usualThanks = "Thanks, that came through"
	colourLight = "light"
	colourDark  = "dark"
	asVisitor   = "visitor" // as the visitor has it
)

// readyWords are the words and the colours of a ready-made form, as its section sends them.
func readyWords(title, button, thanks, colours string) url.Values {
	return url.Values{"title": {title}, "button": {button}, "thanks": {thanks}, "colours": {colours}}
}

// saysReady saves them, signed in as v.
func saysReady(t *testing.T, v *visitor, form string, words url.Values) {
	t.Helper()
	at := v.root + "/admin/forms/" + form + "/ready"
	if a := must(t, v.post(at, words), http.StatusFound); a.to != at {
		t.Fatalf("ACT-AC27 the ready-made form is saved, and the browser goes to %q, want %q", a.to, at)
	}
}

// readyForm opens the ready-made form of a form: the page, and what a browser sends for it as it
// stands there, with nothing typed.
func readyForm(t *testing.T, v *visitor, id string) (answer, url.Values) {
	t.Helper()
	a := must(t, v.get("/f/"+id+"/form"), http.StatusOK)
	return a, filled(t, a, "/f/"+url.PathEscape(id))
}

// aControl is one field of a ready-made form, as its page has it.
type aControl struct {
	name, label string // the label as it is read
	shape       string // what a browser makes of it: text, email, decimal or lines
	needed      bool
}

// controls are the fields of the page that a person sees, in its order: all but what is hidden and
// the trap. Each has to have a label of its own.
func controls(t *testing.T, a answer, trap string) (all []aControl) {
	t.Helper()
	page, err := postbox.Parse(a.body)
	if err != nil {
		t.Fatalf("%s: %v", a.path, err)
	}
	ids := map[string]int{}
	for _, el := range page.All() {
		if id, has := el.Attrs["id"]; has {
			ids[id]++
		}
	}
	labels := map[string]string{}
	for _, l := range page.All("label") {
		labels[l.Attrs["for"]] = strings.Join(strings.Fields(l.Text()), " ")
	}
	for _, el := range page.All("input", "textarea", "select") {
		name := el.Attrs["name"]
		if el.Attrs["type"] == "hidden" || name == trap {
			continue
		}
		id := el.Attrs["id"]
		if ids[id] != 1 || labels[id] == "" {
			t.Errorf("ACT-AC31 the field %q has the id %q, which %d elements have, and the label %q", name, id, ids[id], labels[id])
		}
		_, required := el.Attrs["required"]
		one := aControl{name: name, label: labels[id], needed: required || el.Attrs["aria-required"] == "true"}
		switch kind := el.Attrs["type"]; {
		case el.Name == "textarea":
			one.shape = "lines"
		case el.Attrs["inputmode"] == "decimal" && kind != "number": // one of that type takes no comma
			one.shape = "decimal"
		case kind == "" || kind == "text":
			one.shape = "text"
		default:
			one.shape = kind
		}
		all = append(all, one)
	}
	return all
}

func TestAReadyMadeFormAsksForWhatItsFormAccepts(t *testing.T) { // ACT-R14, D13, D14
	t.Parallel()
	r, s := testRouter(t)
	v := newVisitor(t, r)
	usual := []aControl{{"name", "Name", "text", true}, {"email", "Email", "email", true}, {"message", "Message", "lines", true}}
	for id, tc := range map[string]struct {
		rules *fields.Rules // nil for a form as it is made
		trap  string
		want  []aControl
	}{
		"any":         {nil, usualTrap, usual},
		"any-trap":    {&fields.Rules{Any: true}, "website", usual},
		"any-by-list": {&fields.Rules{Any: true, List: []fields.Field{aField("zz-unused", fields.Number)}}, usualTrap, usual},
		"list": {&fields.Rules{List: []fields.Field{
			needed("message", fields.Long), aField("how_many", fields.Number), needed("full_name", fields.Text), aField("email", fields.Email), needed("größe", fields.Number),
		}}, "website", []aControl{
			{"message", "Message", "lines", true}, {"how_many", "How many (optional)", "decimal", false}, {"full_name", "Full name", "text", true},
			{"email", "Email (optional)", "email", false}, {"größe", "Größe", "decimal", true},
		}},
		"one": {&fields.Rules{List: []fields.Field{aField("company", fields.Text)}}, usualTrap, []aControl{{"company", "Company (optional)", "text", false}}},
	} {
		aForm(t, s, id, "zz-private")
		if tc.rules != nil {
			if err := s.SaveFields(id, *tc.rules, tc.trap); err != nil {
				t.Fatal(err)
			}
		}
		a, sends := readyForm(t, v, id)
		if got := controls(t, a, tc.trap); !slices.Equal(got, tc.want) {
			t.Errorf("ACT-R14 %s: it asks for\n%+v, want\n%+v", id, got, tc.want)
		}
		if values, there := sends[tc.trap]; !there || !slices.Equal(values, []string{""}) {
			t.Errorf("ACT-R14 %s: the trap %q is in it as %q, want once and empty", id, tc.trap, values)
		}
	}
	// A field that is taken in is there the next time that somebody looks.
	choose(t, s, "one", usualTrap, aField("company", fields.Text), needed("city", fields.Text))
	a, _ := readyForm(t, v, "one")
	if got := controls(t, a, usualTrap); len(got) != 2 || got[1].name != "city" {
		t.Errorf("ACT-R14 after a field was added it asks for %+v", got)
	}
}

// TestTheTrapOfAReadyMadeFormIsForNobody: neither a keyboard nor a browser that fills forms in
// comes to it. That it can't be seen, with the style sheet and without, is in e2e.
func TestTheTrapOfAReadyMadeFormIsForNobody(t *testing.T) { // ACT-R14, ACT-R15
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	choose(t, s, "f1", "website", needed("message", fields.Long))
	a, _ := readyForm(t, newVisitor(t, r), "f1")
	at := slices.IndexFunc(a.elements, func(el element) bool { return el.attr("name") == "website" })
	if at < 0 {
		t.Fatal("ACT-R14 the trap is not in it")
	}
	if trap := a.elements[at]; trap.attr("tabindex") != "-1" || trap.attr("autocomplete") != "off" || trap.attr("type") == "hidden" || trap.has("required") {
		t.Errorf("ACT-R14 the trap is %+v, want tabindex -1, autocomplete off, not needed, and none of the type that every bot leaves alone", trap.attrs)
	}
}

func TestTheWordsOfAReadyMadeFormStandAsTheyWereTyped(t *testing.T) { // ACT-R14
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	stranger := newVisitor(t, r)
	most := strings.Repeat("ß", 200) // letters, not bytes
	hostile := `<img src=x onerror=alert(1)> "&amp;" </h1></button></script><b>`
	for i, tc := range []struct {
		what, title, button string
		heading, says       string // on the page
	}{
		{"nothing", "", "", "", "Send"},
		{"blanks", " \t\u00a0", "  ", "", "Send"},
		{"words", "Ask for a quote", "Ask now", "Ask for a quote", "Ask now"},
		{"what looks like HTML", hostile, hostile, hostile, hostile},
		{"200 letters", most, most, most, most},
		{"words from right to left", "בקשה להצעת מחיר", "שלח", "בקשה להצעת מחיר", "שלח"},
	} {
		id := fmt.Sprint("w", i)
		aForm(t, s, id, "zz-private")
		saysReady(t, v, id, readyWords(tc.title, tc.button, "", colourLight))
		a, _ := readyForm(t, stranger, id)
		page, err := postbox.Parse(a.body)
		if err != nil {
			t.Fatalf("ACT-R14 %s: %v", tc.what, err)
		}
		// What waits hidden for a script, as the thank-you may, is no heading yet.
		hidden := map[*postbox.Page]bool{}
		for _, el := range page.All() {
			if _, is := el.Attrs["hidden"]; is {
				for _, h := range el.All("h1") {
					hidden[h] = true
				}
			}
		}
		heading, headings := "", slices.DeleteFunc(page.All("h1"), func(h *postbox.Page) bool { return hidden[h] })
		for _, h := range headings {
			heading += h.Text()
			if h.Attrs["dir"] != "auto" {
				t.Errorf("ACT-R14 %s: the heading has the direction %q, want its own", tc.what, h.Attrs["dir"])
			}
		}
		if heading != tc.heading || tc.heading == "" && len(headings) > 0 {
			t.Errorf("ACT-R14 %s: the heading is %q (of %d), want %q", tc.what, heading, len(headings), tc.heading)
		}
		buttons := page.All("button")
		if len(buttons) != 1 || buttons[0].Text() != tc.says {
			t.Errorf("ACT-R14 %s: %d buttons, want one that says %q", tc.what, len(buttons), tc.says)
		}
		if n := len(page.All("img", "b")); n > 0 {
			t.Errorf("ACT-R14 %s: what was typed became %d elements", tc.what, n)
		}
		if title := page.All("title"); len(title) != 1 || strings.TrimSpace(title[0].Text()) == "" {
			t.Errorf("ACT-AC31 %s: the page has no title for a screen reader", tc.what)
		}
		if strings.Contains(a.body, "zz-private") {
			t.Errorf("ACT-R14 %s: the page has the name that only the owner sees", tc.what)
		}
	}
}

// TestAReadyMadeFormTellsNothingOfItsOwner: what is in it is for whoever looks at the site.
func TestAReadyMadeFormTellsNothingOfItsOwner(t *testing.T) { // ACT-R14, ACT-AC28
	t.Parallel()
	r, s := testRouter(t)
	if err := s.CreateForm(store.Form{ID: "f1", Name: "zz-name", EmailTo: "zz-owner@example.com", WebhookURL: "https://zz-hook.example/x", WebhookFormat: "slack", SpamThreshold: 7}); err != nil {
		t.Fatal(err)
	}
	many(t, s, "f1", 2)
	a, sends := readyForm(t, newVisitor(t, r), "f1")
	for _, private := range []string{"zz-name", "zz-owner", "zz-hook", "Person 0", "slack", "/admin"} {
		if strings.Contains(a.body, private) {
			t.Errorf("ACT-R14 the page has %q", private)
		}
	}
	for name := range sends {
		if name == "_redirect" {
			t.Error("ACT-AC28 the page names where to go in a field that whoever sends it can change")
		}
	}
	publicHeaders(t, "ACT-AC28 the ready-made form", a)
}

// TestAReadyMadeFormThatIsNotThereIsClosed: one that is deleted, and one that never was, are
// answered the same to the letter, whatever stands in the address.
func TestAReadyMadeFormThatIsNotThereIsClosed(t *testing.T) { // ACT-AC29, E35
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := newVisitor(t, r)
	readyForm(t, v, "f1")
	if err := s.DeleteForm("f1"); err != nil {
		t.Fatal(err)
	}
	gone := v.get("/f/f1/form")
	if gone.status != http.StatusNotFound || !strings.Contains(gone.words, isClosed) || !strings.Contains(gone.words, "It does not accept messages right now.") {
		t.Errorf("ACT-AC29 a deleted one: %d %q, want 404 and that it is closed, as drawn", gone.status, gone.words)
	}
	publicHeaders(t, "ACT-AC29 a deleted one", gone)
	if slices.ContainsFunc(gone.elements, func(el element) bool {
		return slices.Contains([]string{"form", "input", "textarea", "button", "a"}, el.name)
	}) {
		t.Error("ACT-AC29 one that is closed has something to fill in or to press")
	}
	for _, id := range []string{"never", "%22%3E%3Cimg%20src=x%3E", "zz%2F..", strings.Repeat("a", 3000), "f1%00", "%D7%A9"} {
		a := v.get("/f/" + id + "/form")
		if differs := sameAnswer(a, gone); differs != "" {
			t.Errorf("ACT-AC29 %.40s, that never was, is answered in another way than a deleted one: %s", id, differs)
		}
	}
}

// TestAReadyMadeFormWhoseDataCanNotBeReadIsNotClosed: whichever of its queries is refused, it is
// whole, or says that it can't be shown. It never says that it is closed, and never asks for less.
func TestAReadyMadeFormWhoseDataCanNotBeReadIsNotClosed(t *testing.T) { // ACT-AC29, E51
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	choose(t, s, "f1", "website", needed("topic", fields.Text), aField("size", fields.Number))
	saysReady(t, admin(t, r), "f1", readyWords("Ask us", "Ask", "", colourDark))
	v := newVisitor(t, r)
	whole, _ := readyForm(t, v, "f1")
	wants := controls(t, whole, "website")
	said := 0
	watchQueries(t, s).eachRefused(v, func() answer { return v.get("/f/f1/form") }, func(where string, a answer) {
		if a.status == http.StatusOK {
			if !slices.Equal(controls(t, a, "website"), wants) || !strings.Contains(a.words, "Ask us") {
				t.Errorf("ACT-AC29 %s: it is shown with something missing: %q", where, a.words)
			}
			return
		}
		said++
		if a.status < 500 || !strings.Contains(a.words, notShownNow) || strings.Contains(strings.ToLower(a.words), "closed") {
			t.Errorf("ACT-AC29 %s: %d %q, want that it %s", where, a.status, a.words, notShownNow)
		}
		publicHeaders(t, "ACT-AC29 "+where, a)
	})
	if said == 0 {
		t.Error("ACT-AC29 it never said that it can't be shown, so this tests nothing")
	}
	if a, _ := readyForm(t, v, "f1"); !strings.Contains(a.words, "Ask us") {
		t.Error("ACT-AC29 afterwards it is not shown again")
	}
}

// TestLookingAtAReadyMadeFormTakesNothingFromSendingIt: whoever looks ten times in a minute can
// still send as often as before, and looking has a limit of its own, which a script that asks
// again and again comes to.
func TestLookingAtAReadyMadeFormTakesNothingFromSendingIt(t *testing.T) { // ACT-AC28, design §2
	onAClockThatStands(t, func(t *testing.T) {
		r, s := testRouterWith(t, func(d *serverDeps) { d.cfg.RateBurst, d.cfg.RatePerMinute = 2, 1 })
		aForm(t, s, "f1", "Contact")
		v := newVisitor(t, r)
		for range 10 {
			must(t, v.get("/f/f1/form"), http.StatusOK)
			must(t, v.get("/embed.js"), http.StatusOK)
		}
		for n := range 2 {
			thanked(t, "after ten looks", v.sends("/f/f1", chrome, urlencoded, fmt.Sprint("message=hello+", n)))
		}
		if a := v.sends("/f/f1", chrome, urlencoded, "message=third"); a.status != http.StatusTooManyRequests {
			t.Errorf("ACT-AC28 the third message is answered %d, want the limit of today", a.status)
		}
		must(t, v.get("/f/f1/form"), http.StatusOK) // nor does sending take from looking
		var a answer
		for looks := 0; a.status != http.StatusTooManyRequests; looks++ {
			if looks == 5000 {
				t.Fatal("ACT-AC28 looking 5000 times in no time comes to no limit")
			}
			a = v.get("/f/f1/form")
		}
		if !strings.Contains(a.words, notShownNow) || strings.Contains(strings.ToLower(a.words), "closed") {
			t.Errorf("ACT-AC29 whoever looks too often reads %q, want that it %s", a.words, notShownNow)
		}
		publicHeaders(t, "ACT-AC28 looked at too often", a)
		must(t, v.get("/embed.js"), http.StatusOK) // it has no limit
	})
}

// TestTheScriptOfAReadyMadeFormIsForEverySite: kept for an hour at most, so that a changed one
// reaches every site by then, and with no cookie.
func TestTheScriptOfAReadyMadeFormIsForEverySite(t *testing.T) { // ACT-AC28, design §2
	t.Parallel()
	r, _ := testRouter(t)
	a := must(t, newVisitor(t, r).get("/embed.js"), http.StatusOK)
	if kind := a.header.Get("Content-Type"); !regexp.MustCompile(`^(text|application)/javascript\b`).MatchString(kind) || strings.TrimSpace(a.body) == "" {
		t.Errorf("ACT-AC28 it is %q with %d bytes, want a script", kind, len(a.body))
	}
	kept := a.header.Get("Cache-Control")
	m := regexp.MustCompile(`^(?:public, ?)?max-age=(\d+)(?:, ?must-revalidate)?$`).FindStringSubmatch(kept)
	if m == nil {
		t.Fatalf("ACT-AC28 a browser is told to keep it %q, want for a time", kept)
	}
	if seconds, err := strconv.Atoi(m[1]); err != nil || seconds < 1 || seconds > 3600 {
		t.Errorf("ACT-AC28 it is kept for %s seconds, want an hour at most", m[1])
	}
	if policy := a.header.Get("Cross-Origin-Resource-Policy"); policy != "" && policy != "cross-origin" {
		t.Errorf("ACT-AC28 no other site can load it: %q", policy)
	}
	if len(a.cookies) > 0 || a.header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("ACT-AC28 it comes with %d cookies and %q", len(a.cookies), a.header.Get("X-Content-Type-Options"))
	}
	if strings.Contains(a.body, "example.com") { // it goes by where it was loaded from, and is the same on every install
		t.Error("ACT-AC28 the script has the address of this install in it")
	}
}

// TestAReadyMadeFormIsSentWithoutAScript: as any form, and answered as any.
func TestAReadyMadeFormIsSentWithoutAScript(t *testing.T) { // ACT-AC28, ACT-AC30, E36
	t.Parallel()
	r, s := testRouter(t)
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact"}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateForm(store.Form{ID: "f2", Name: "Shop", Redirect: "https://shop.example/thanks?from=form"}); err != nil {
		t.Fatal(err)
	}
	for id, to := range map[string]string{"f1": thanksAfter("/f/f1"), "f2": "https://shop.example/thanks?from=form"} {
		v := newVisitor(t, r)
		_, form := readyForm(t, v, id)
		typed := map[string]string{"name": "Ada", "email": "ada@example.com", "message": "Two lines\nof it"}
		for name, value := range typed {
			form.Set(name, value)
		}
		a := v.sends("/f/"+id, chrome, urlencoded, form.Encode())
		if a.status != http.StatusFound || !strings.HasSuffix(a.to, to) {
			t.Errorf("ACT-AC28 %s, sent without a script: %d to %q, want %q", id, a.status, a.to, to)
		}
		if got, n := lastOf(t, s, "/f/"+id); n != 1 || !maps.Equal(got.fields, typed) {
			t.Errorf("ACT-AC28 of %d messages the last is %q, want what was typed and nothing beside it", n, got.fields)
		}
	}
	choose(t, s, "f1", usualTrap, needed("topic", fields.Text), aField("size", fields.Number))
	v := newVisitor(t, r)
	_, form := readyForm(t, v, "f1")
	form.Set("size", "zz-large")
	saysTheFields(t, "ACT-AC28 without a script, two wrong", chrome, v.sends("/f/f1", chrome, urlencoded, form.Encode()),
		aWrong{"topic", "Topic", isMissing}, aWrong{"size", "Size", isNoNumber})
}

// TestNoNameOfAFieldBreaksAReadyMadeForm: each is sent and kept, by the name its owner gave it.
func TestNoNameOfAFieldBreaksAReadyMadeForm(t *testing.T) { // ACT-R15, ACT-AC31
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	odd := []string{"action", "submit", "name", "__proto__", `"><b>`, "constructor", "elements", "length", "title", "button", "thanks", "key", "size in cm", "שם", "_x", "id=1&b"}
	var list []fields.Field
	want := map[string]string{}
	for i, name := range odd {
		list = append(list, needed(name, fields.Text))
		want[name] = fmt.Sprint("typed ", i)
	}
	choose(t, s, "f1", "zz-trap", list...)
	v := newVisitor(t, r)
	a, form := readyForm(t, v, "f1")
	var names []string
	for _, one := range controls(t, a, "zz-trap") {
		names = append(names, one.name)
	}
	if !slices.Equal(names, odd) {
		t.Fatalf("ACT-R15 it asks for %q, want %q", names, odd)
	}
	var wrong []aWrong
	for _, name := range odd {
		wrong = append(wrong, aWrong{name, fields.Label(name), isMissing})
	}
	saysTheFields(t, "ACT-R15 nothing typed", asJSON, v.sends("/f/f1", asJSON, urlencoded, form.Encode()), wrong...)
	for name, value := range want {
		if values := form[name]; len(values) != 1 {
			t.Errorf("ACT-R15 %q is in it %d times", name, len(values))
		}
		form.Set(name, value)
	}
	thanked(t, "a form with odd names", v.sends("/f/f1", chrome, urlencoded, form.Encode()))
	if got, n := lastOf(t, s, "/f/f1"); n != 1 || !maps.Equal(got.fields, want) {
		t.Errorf("ACT-R15 of %d messages the last is %q, want %q", n, got.fields, want)
	}
}

// TestTheReadyMadeFormIsToldTheLabelsInTheAnswerItself: a header has no room for them, and what stands between a
// browser and us may turn away an answer whose headers are long. A program is told what it always was.
func TestTheReadyMadeFormIsToldTheLabelsInTheAnswerItself(t *testing.T) { // ACT-R15, ACT-AC30
	t.Parallel()
	r, s := testRouter(t)
	odd := []string{"phone_number", "__proto__", "constructor", "labels", "fields", "error", `"><b>&amp;`, "שם_מלא", "お名前", "id=1&b=2", "a: b\\c", "😀 how_many", strings.Repeat("ж", 200)}
	var many []string
	for n := range fields.Most {
		many = append(many, fmt.Sprintf("%d_%s", n, strings.Repeat("длинное_имя_", 15)))
	}
	size := map[string]int{}
	for form, names := range map[string][]string{"one": {"phone_number"}, "odd": odd, "many": many} {
		aForm(t, s, form, "Contact")
		var list []fields.Field
		for _, name := range names {
			list = append(list, needed(name, fields.Text))
		}
		choose(t, s, form, "zz-trap", list...)
		v := newVisitor(t, r)
		page, typed := readyForm(t, v, form)
		want := map[string]string{} // as they are read on the form itself
		var wrong []aWrong
		for _, one := range controls(t, page, "zz-trap") {
			want[one.name] = one.label
			wrong = append(wrong, aWrong{one.name, one.label, isMissing})
		}
		if len(want) != len(names) {
			t.Fatalf("ACT-R15 %s: the form asks for %d fields, want %d", form, len(want), len(names))
		}

		a := v.postSaying(map[string]string{"Accept": asJSON, "Formward-Form": "1"}, "/f/"+form, typed)
		var said struct {
			Error          string
			Fields, Labels map[string]string
		}
		if err := json.Unmarshal([]byte(a.body), &said); err != nil || a.status != http.StatusUnprocessableEntity || said.Error == "" || len(said.Fields) != len(names) {
			t.Errorf("ACT-R15 %s: it is answered %d %.300q, %v; want 422 with %d fields", form, a.status, a.body, err, len(names))
		}
		for name, label := range want {
			// Blanks are read as one on a page.
			if got := strings.Join(strings.Fields(said.Labels[name]), " "); got != label || said.Fields[name] != isMissing {
				t.Errorf("ACT-R15 %s: of %.40q it is told %q and the label %.60q, want %q and %.60q as on the form", form, name, said.Fields[name], got, isMissing, label)
			}
		}
		if len(said.Labels) != len(names) {
			t.Errorf("ACT-R15 %s: it is told %d labels, want %d", form, len(said.Labels), len(names))
		}
		for name, values := range a.header {
			for _, one := range values {
				size[form] += len(name) + len(one)
			}
		}
		if got := a.header.Values("Formward-Labels"); len(got) != 0 {
			t.Errorf("ACT-R15 %s: the labels are in a header, of %d bytes", form, len(got[0]))
		}
		saysTheFields(t, "ACT-R15 "+form+", a program", asJSON, v.sends("/f/"+form, asJSON, urlencoded, typed.Encode()), wrong...)
	}
	for form, n := range size {
		if n > size["one"]+20 { // how long the answer is has more digits
			t.Errorf("ACT-R15 the headers of %q are %d bytes, and with one field %d: they grow with the names", form, n, size["one"])
		}
	}
}

// TestEveryFilledInFormHasAKeyOfItsOwn, which nobody can guess, and which no browser, nor what
// stands between it and us, gives to a second person.
func TestEveryFilledInFormHasAKeyOfItsOwn(t *testing.T) { // ACT-AC30, E50
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := newVisitor(t, r)
	seen := map[string]bool{}
	for range 20 {
		a, _ := readyForm(t, v, "f1")
		if !says(a.header, "Cache-Control", "no-store") && !says(a.header, "Cache-Control", "no-cache") {
			t.Fatalf("ACT-AC30 the page may be kept, and its key with it: %q", a.header.Values("Cache-Control"))
		}
		_, key := keyOf(t, a)
		if seen[key] || utf8.RuneCountInString(key) < 16 {
			t.Fatalf("ACT-AC30 the key %q was given before, or can be guessed", key)
		}
		seen[key] = true
	}
}

// keyOf is the hidden field with the key of one filled-in form, whatever it is called.
func keyOf(t *testing.T, a answer) (name, key string) {
	t.Helper()
	for _, el := range a.elements {
		if el.name == "input" && el.attr("type") == "hidden" {
			if key != "" {
				t.Fatalf("ACT-AC30 %s has more than one hidden field: %q and %q", a.path, name, el.attr("name"))
			}
			name, key = el.attr("name"), el.attr("value")
		}
	}
	if key == "" {
		t.Fatalf("ACT-AC30 %s has no hidden field with a key", a.path)
	}
	return name, key
}
