package main

import (
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/savedform"
)

// cardOf is the part of the page of all forms that shows one of them: from the
// first link to it up to the first link to another.
func cardOf(t *testing.T, a answer, form string) answer {
	t.Helper()
	_, main, _ := strings.Cut(a.body, "<main")
	link := regexp.MustCompile(`<a\b[^>]*href="/admin/forms/([^/"]+)[/"]`)
	from, to := -1, len(main)
	for _, m := range link.FindAllStringSubmatchIndex(main, -1) {
		switch is := main[m[2]:m[3]]; {
		case is == form && from < 0:
			from = m[0]
		case is != form && from >= 0:
			to = m[0]
		}
		if to < len(main) {
			break
		}
	}
	if from < 0 {
		t.Fatalf("%s has no link to the form %s", a.path, form)
	}
	card := answer{path: a.path + ", the card of " + form, body: main[from:to]}
	card.elements, card.words = readHTML(card.body)
	return card
}

// cardNumbers are the figures of a card, each under its word, as in the picture.
var cardNumbers = regexp.MustCompile(`\btotal (\S+) unread (\S+) held (\S+)`)

// readForms reads the figures of the page of all forms: one line for each card,
// and what stands over them.
func readForms(t *testing.T, a answer, made amounts) numbers {
	t.Helper()
	got := numbers{}
	for name, id := range map[string]string{"Busy": made.busy, "Quiet": made.quiet, "Never": made.never} {
		words := cardOf(t, a, id).words
		if m := cardNumbers.FindStringSubmatch(words); m != nil {
			got[name] = strings.Join(m[1:], " ")
		}
		if got[name] == "" {
			t.Errorf("%s: the card of %s has no total, unread and held: %q", a.path, name, words)
		}
	}
	for name, pattern := range map[string]string{"forms": `(\S+) forms? ·`, "submissions": `· (\S+) submissions?\b`, "unread": `· (\S+) unread\b`} {
		if m := regexp.MustCompile(pattern).FindStringSubmatch(a.words); m != nil {
			got[name] = m[1]
		}
	}
	return got
}

var formsTruth = numbers{"Busy": "60 13 15", "Quiet": "4 1 6", "Never": "0 0 0", "forms": "3", "submissions": "64", "unread": "14"}

// line is the small chart of a card: the height of each day over the lowest, in
// percent of the highest. There is none when nothing is drawn.
func line(t *testing.T, card answer) []int {
	t.Helper()
	var ys []float64
	for _, el := range card.elements {
		text := el.attr("d") + el.attr("points")
		if text == "" || strings.Contains(strings.ToUpper(text), "Z") { // the area under a line is closed
			continue
		}
		if ys != nil {
			t.Fatalf("%s: two lines are drawn", card.path)
		}
		found := regexp.MustCompile(`-?\d+(?:\.\d+)?`).FindAllString(text, -1)
		for i := 1; i < len(found); i += 2 {
			y, _ := strconv.ParseFloat(found[i], 64)
			ys = append(ys, y)
		}
	}
	if ys == nil {
		return nil
	}
	top, bottom := slices.Min(ys), slices.Max(ys)
	out := make([]int, len(ys))
	for i, y := range ys {
		if bottom > top {
			out[i] = int((bottom-y)/(bottom-top)*100 + .5)
		}
	}
	return out
}

// linesOf are the accepted messages of the amounts on 30 days, by form.
func linesOf(made amounts) map[string][]int {
	busy, quiet, today := make([]int, 30), make([]int, 30), 29-made.passed()
	busy[today-3], busy[today-10] = 100, 50
	quiet[today-10], quiet[today-20] = 50, 100
	return map[string][]int{made.busy: busy, made.quiet: quiet}
}

func TestEachCardShowsItsOwnForm(t *testing.T) { // GRD-AC19, GRD-R16
	t.Parallel()
	r, s := testRouter(t)
	made := fillAmounts(t, s)
	a := must(t, admin(t, r).get("/admin/forms"), 200)
	got := readForms(t, a, made)
	for name, want := range formsTruth {
		if got[name] != want {
			t.Errorf("GRD-AC19 %s shows %q, want %q", name, got[name], want)
		}
	}
	for id, want := range linesOf(made) {
		if is := line(t, cardOf(t, a, id)); !slices.Equal(is, want) {
			t.Errorf("GRD-AC19 the small chart of %s is\n%v\nwant\n%v", id, is, want)
		}
	}
	for id, says := range map[string]string{made.busy: "hello@example.com", made.quiet: "sales@example.com", made.never: "no notification address"} {
		if card := cardOf(t, a, id); !strings.Contains(card.words, says) {
			t.Errorf("GRD-AC19 the card of %s does not say %q: %q", id, says, card.words)
		}
	}
	if strings.Contains(a.words, notAll) {
		t.Error("GRD-D22 the warning is there, and everything could be read")
	}
}

func TestTheFormsNeverShowAWrongNumberWhicheverQueryFails(t *testing.T) { // GRD-D22, GRD-AC19, design E9
	t.Parallel()
	r, s := testRouter(t)
	made := fillAmounts(t, s)
	v := admin(t, r)
	unknown := map[string]bool{}
	noLine := false
	watchQueries(t, s).eachRefused(v, func() answer { return v.get("/admin/forms") }, func(where string, a answer) {
		if a.status >= 500 && wentWrong(a) {
			return
		}
		if m := sayings.FindString(a.words); m != "" { // before the cards, which may not be there at all
			t.Errorf("GRD-D22 %s: says %q, which is not known", where, m)
			return
		}
		if !strings.Contains(a.body, `href="/admin/forms/`+made.busy) {
			t.Errorf("GRD-D22 %s: not a page in the look, and no forms: %d %.200q", where, a.status, a.body)
			return
		}
		got := readForms(t, a, made)
		neverFalse(t, where, a, got, formsTruth)
		for name, is := range got {
			for i, one := range strings.Fields(is) {
				unknown[name+" "+strconv.Itoa(i)] = unknown[name+" "+strconv.Itoa(i)] || one == dash
			}
		}
		for id, want := range linesOf(made) {
			switch is := line(t, cardOf(t, a, id)); {
			case is == nil:
				noLine = true
			case !slices.Equal(is, want):
				t.Errorf("GRD-AC19 %s: the small chart of %s is %v", where, id, is)
			}
		}
	})
	for i, name := range []string{"total", "unread", "held"} {
		if !unknown["Busy "+strconv.Itoa(i)] {
			t.Errorf("GRD-D22 %s on a card was never a dash, whichever query failed: the forms can still be listed", name)
		}
	}
	if !noLine {
		t.Error("GRD-D22 the small charts were always drawn, whichever query failed")
	}
}

// filled is what a browser sends for the form that goes to action, with nothing
// changed on the page: each field that has a name, and what is picked.
func filled(t *testing.T, a answer, action string) url.Values {
	t.Helper()
	which := 0
	for _, el := range a.elements {
		if el.name == "form" && el.attr("action") == action {
			which = el.form
		}
	}
	if which == 0 {
		t.Fatalf("%s has no form that goes to %s: %.300q", a.path, action, a.words)
	}
	return fieldsOf(a, which)
}

// fieldsOf is what stands in one form of a page, counted from 1.
func fieldsOf(a answer, which int) url.Values {
	out := url.Values{}
	for i, el := range a.elements {
		name := el.attr("name")
		if el.form != which || name == "" || el.has("disabled") {
			continue
		}
		switch {
		case el.name == "textarea":
			out.Add(name, el.text)
		case el.name == "select":
			if value, any := chosenIn(a.elements[i+1:]); any {
				out.Add(name, value)
			}
		case el.name == "input" && slices.Contains([]string{"radio", "checkbox"}, el.attr("type")):
			if el.has("checked") {
				out.Add(name, el.attr("value"))
			}
		case el.name == "input":
			out.Add(name, el.attr("value"))
		}
	}
	return out
}

func sameFields(t *testing.T, where string, got, want url.Values) {
	t.Helper()
	for name := range want {
		if got.Get(name) != want.Get(name) {
			t.Errorf("%s: %s is %q, want %q", where, name, got.Get(name), want.Get(name))
		}
	}
}

// onlyForm is the one form there is.
func onlyForm(t *testing.T, s *store.Store) store.Form {
	t.Helper()
	forms, err := s.ListForms(access.AllForms())
	if err != nil || len(forms) != 1 {
		t.Fatalf("there are %d forms, want 1 (%v)", len(forms), err)
	}
	return forms[0].Form
}

// example is the code to paste that a form's settings show.
var example = regexp.MustCompile(`<form method="POST" action="[^"]*/f/.*?</form>`)

func TestAFormMadeWithOnlyANameWorksWithItsExampleCode(t *testing.T) { // GRD-AC26
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	start := must(t, v.get("/admin/forms/new"), 200)
	form := filled(t, start, "/admin/forms/new")
	form.Set("name", "Contact")
	made := must(t, v.post("/admin/forms/new", form), 302)
	f := onlyForm(t, s)
	if want := (store.Form{ID: f.ID, Name: "Contact", CreatedAt: f.CreatedAt, Trap: "_honeypot"}); f != want {
		t.Errorf("GRD-AC26 the new form is %+v, want %+v", f, want)
	}
	if want := "/admin/forms/" + f.ID + "/connect"; made.to != want {
		t.Fatalf("GRD-AC26, ACT-AC51 after creating it the browser goes to %q, want its address and code, %q", made.to, want)
	}
	page := must(t, v.get(made.to), 200)
	if !strings.Contains(page.words, "https://example.com/f/"+f.ID) {
		t.Errorf("GRD-AC26 the settings do not show the address of the form")
	}

	code := example.FindString(page.words)
	fields, _ := readHTML(code)
	names := map[string]element{}
	for _, el := range fields {
		if el.has("name") {
			names[el.attr("name")] = el
		}
	}
	if got, want := slices.Sorted(maps.Keys(names)), []string{"_honeypot", "email", "message", "name"}; !slices.Equal(got, want) {
		t.Fatalf("GRD-AC26 with no landing page the example code has the fields %q, want %q: %q", got, want, code)
	}
	if fields[0].attr("action") != "https://example.com/f/"+f.ID {
		t.Errorf("GRD-AC26 the example code sends to %q", fields[0].attr("action"))
	}

	// A person fills it in, and then a program that fills in every field.
	stranger := newVisitor(t, r)
	send := func(trap string) {
		t.Helper()
		must(t, stranger.post(strings.TrimPrefix(fields[0].attr("action"), "https://example.com"), url.Values{
			"name": {"Jane"}, "email": {"jane@example.com"}, "message": {"Hello there"}, "_honeypot": {trap}}), 302)
	}
	send("")
	send("filled in")
	if n, err := s.CountSubmissions(f.ID); err != nil || n != 1 {
		t.Errorf("GRD-AC26 %d messages arrived, want the person's alone (%v)", n, err)
	}
}

func TestTheExampleCodeCarriesTheLandingPage(t *testing.T) { // GRD-AC26
	t.Parallel()
	r, s := testRouter(t)
	const landing = "https://shop.example/thanks?from=form&lang=en"
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact", Redirect: landing}); err != nil {
		t.Fatal(err)
	}
	page := must(t, admin(t, r).get("/admin/forms/f1/connect"), 200)
	fields, _ := readHTML(example.FindString(page.words))
	sent := url.Values{"name": {"Jane"}, "email": {"jane@example.com"}, "message": {"Hello"}}
	for _, el := range fields {
		if el.attr("type") == "hidden" {
			sent.Set(el.attr("name"), el.attr("value"))
		}
	}
	if sent.Get("_redirect") != landing {
		t.Errorf("GRD-AC26 the example code has the landing page %q, want %q", sent.Get("_redirect"), landing)
	}
	if a := newVisitor(t, r).post("/f/f1", sent); a.to != landing {
		t.Errorf("GRD-AC26 after the example is sent the visitor goes to %q (%d), want %q", a.to, a.status, landing)
	}
}

// noNameOfAForm is as drawn (form.new.errors).
const noNameOfAForm = "Type a name, so you can tell your forms apart."

// wrongForms are what can't be saved, each with the reason the page gives.
var wrongForms = []struct{ name, field, value, says string }{
	{"no name", "name", "", noNameOfAForm},
	{"a name of spaces", "name", "   ", noNameOfAForm},
	{"a name of other white space", "name", "\t\u00a0\u3000\r\n", noNameOfAForm},
	{"a landing page that is no web address", "redirect", "shop.example/thanks", "Redirect must be a full http(s) URL or a path starting with /."},
	{"a landing page that is a script", "redirect", "javascript:alert(1)", "Redirect must be a full http(s) URL or a path starting with /."},
	{"a chat address that is no web address", "webhook_url", "ftp://hooks.example/x", "Webhook URL must use http or https."},
	{"two notify addresses", "email_to", "a@x.example,b@x.example", oneAddress},
	{"a notify address that is none", "email_to", "sales", isNoAddress},
}

// typed is what a person filled in: something of their own in every field, and
// characters that a page could trip over.
func typed() url.Values {
	return url.Values{"name": {`Contact "us" <b>now</b> & later`}, "email_to": {"new@example.com"}, "redirect": {"https://shop.example/thanks?a=1&b=2"},
		"webhook_url": {"https://hooks.example/services/T0?x=1&y=2"}, "webhook_format": {"discord"}}
}

// typedNew is what of it a new form is made with: the rest can wait.
func typedNew() url.Values {
	all := typed()
	return url.Values{"name": all["name"], "email_to": all["email_to"]}
}

// kept is what of it has to be on the page again: all but a name of white
// space, which may be there or not.
func kept(sent url.Values) url.Values {
	kept := maps.Clone(sent)
	if strings.TrimSpace(kept.Get("name")) == "" {
		kept.Del("name")
	}
	return kept
}

// saysWhy fails unless the page gives each reason once, at the field it is
// about, and marks no other field. wrong is the reason by the name of the field.
func saysWhy(t *testing.T, where string, a answer, wrong map[string]string) {
	t.Helper()
	for field, says := range wrong {
		if n := strings.Count(a.words, says); n != 1 {
			t.Errorf("%s: %q is there %d times, want once", where, says, n)
		}
		if !slices.ContainsFunc(a.elements, func(el element) bool { return el.attr("name") == field }) {
			t.Errorf("%s: the page has no field %s", where, field)
		}
	}
	for _, el := range a.elements {
		says, is := wrong[el.attr("name")]
		if !is || el.name != "input" && el.name != "textarea" {
			if el.has("aria-invalid") {
				t.Errorf("%s: %s is marked as wrong, and is not", where, el.attr("name"))
			}
			continue
		}
		if el.attr("aria-invalid") != "true" {
			t.Errorf("%s: %s is not marked as wrong", where, el.attr("name"))
		}
		_, at, found := strings.Cut(a.body, ` id="`+el.attr("aria-describedby")+`"`)
		_, at, _ = strings.Cut(at, ">")
		if _, words := readHTML(at); !found || el.attr("aria-describedby") == "" || !strings.HasPrefix(words, says) {
			t.Errorf("%s: %s is tied to %.80q (aria-describedby=%q), want %q", where, el.attr("name"), words, el.attr("aria-describedby"), says)
		}
	}
}

func TestAFormThatCantBeMadeKeepsWhatWasTyped(t *testing.T) { // GRD-AC26
	t.Parallel()
	for _, tt := range wrongForms {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r, s := testRouter(t)
			sent := typedNew()
			today := sent.Has(tt.field) // or it comes from a page that was open since before the update
			sent.Set(tt.field, tt.value)
			a := admin(t, r).post("/admin/forms/new", sent)
			if a.to != "" {
				t.Fatalf("GRD-AC26 it sends the browser to %q", a.to)
			}
			if today {
				saysWhy(t, "GRD-AC26 "+tt.name, a, map[string]string{tt.field: tt.says})
			} else {
				if n := strings.Count(a.words, tt.says); n != 1 {
					t.Errorf("GRD-AC26 %s, of an old page: it says why %d times, want once: %q", tt.name, n, mainOf(a).words)
				}
				sent.Del(tt.field)
			}
			sameFields(t, "GRD-AC26 still on the page", filled(t, a, "/admin/forms/new"), kept(sent))
			if forms, err := s.ListForms(access.AllForms()); err != nil || len(forms) != 0 {
				t.Errorf("GRD-AC26 %d forms were made, want none (%v)", len(forms), err)
			}
		})
	}
}

func TestSettingsThatCantBeSavedKeepWhatWasTyped(t *testing.T) { // GRD-AC26
	t.Parallel()
	for _, tt := range wrongForms {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r, s := testRouter(t)
			if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact", EmailTo: "old@example.com", SpamThreshold: 9}); err != nil {
				t.Fatal(err)
			}
			before := onlyForm(t, s)
			sent := typed()
			sent.Set("spam_threshold", "4")
			sent.Set(tt.field, tt.value)
			at := ""
			for section, has := range inSections("f1", sent) {
				if has.Has(tt.field) {
					at, sent = section, has
				}
			}
			if at == "" {
				return // it is typed on the page of a step: form_steps_typed_test.go
			}
			a := admin(t, r).post(at, sent)
			if a.to != "" {
				t.Fatalf("GRD-AC26 it sends the browser to %q", a.to)
			}
			saysWhy(t, "GRD-AC26 "+tt.name, a, map[string]string{tt.field: tt.says})
			sameFields(t, "GRD-AC26 still on the page", filled(t, a, at), kept(sent))
			if after := onlyForm(t, s); after != before {
				t.Errorf("GRD-AC26 the form is %+v now, was %+v", after, before)
			}
			if strings.Contains(a.words, "Saved.") {
				t.Error("GRD-AC26 it says \"Saved.\"")
			}
		})
	}
}

func TestSettingsSavedUnchangedStayTheSame(t *testing.T) { // GRD-AC26 (owner, 2026-12-21)
	t.Parallel()
	const odd = `Contact "us" <b>now</b> & 'later' {{.Name}} ✓ 日本`
	for name, f := range map[string]store.Form{
		"only a name":                  {Name: "Contact"},
		"everything":                   {Name: odd, EmailTo: "o'neil+forms@example.com", Redirect: `https://shop.example/thanks?a=1&b="2"`, WebhookURL: "https://hooks.example/x?a=1&b=2", WebhookFormat: "slack", SpamThreshold: 9},
		"a page of the same site":      {Name: "Contact", Redirect: "/thanks", SpamThreshold: 6},
		"discord, strict":              {Name: "Contact", WebhookURL: "http://hooks.example/x", WebhookFormat: "discord", SpamThreshold: 4},
		"generic":                      {Name: "Contact", WebhookURL: "https://hooks.example/x", WebhookFormat: "generic"},
		"a strictness no button is of": {Name: "Contact", SpamThreshold: 7},
		"the strictest":                {Name: "Contact", SpamThreshold: 1},
		"spaces around the name":       {Name: "  Contact  "},
		"the most lenient":             {Name: "Contact", SpamThreshold: 20},
		"an address with a name to it": {Name: "Contact", EmailTo: "Ops <ops@example.com>"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, s := testRouter(t)
			f.ID = "f1"
			if err := s.CreateForm(f); err != nil {
				t.Fatal(err)
			}
			// One whose colours nobody picked is light, and is kept as light with the first save of them.
			if _, err := s.DB().Exec("UPDATE forms SET ready_colours = ?", colourLight); err != nil {
				t.Errorf("ACT-R14 the colours of a ready-made form: %v", err)
			}
			givesLink(t, s, "f1", "https://boxworks.example/guide?a=1&b=%22", odd)
			before, gives := onlyForm(t, s), givenBy(t, s, "f1")
			v := admin(t, r)
			for _, one := range theSections {
				if one.saves == nil {
					continue
				}
				at := "/admin/forms/f1" + one.path
				page := must(t, v.get(at), 200)
				if a := v.post(at, filled(t, page, at)); a.status != 302 {
					t.Errorf("GRD-AC26 saving %s answers %d: %.300q", one.name, a.status, a.words)
				}
				if after := onlyForm(t, s); after != before {
					t.Errorf("GRD-AC26 %s opened and saved, the form is\n%+v\nwas\n%+v", one.name, after, before)
				}
				if after := givenBy(t, s, "f1"); after != gives {
					t.Errorf("GRD-AC26 %s opened and saved, the form gives %q, and gave %q", one.name, after, gives)
				}
			}
			steps := flow(t, s, "f1")
			for n, one := range listOf(v.theList("f1")) { // and each of its steps
				page := v.opensStep("f1", n+1)
				if done := v.lands(v.press(page, saveAction, nil)); !strings.Contains(notices(done), "Saved.") || flow(t, s, "f1") != steps {
					t.Errorf("GRD-AC26 %q opened and saved, the steps are %q, were %q", one.title, flow(t, s, "f1"), steps)
				}
			}
			if n := len(listOf(v.theList("f1"))); (n == 0) != (steps == "") {
				t.Errorf("GRD-AC26 the list shows %d steps of %q", n, steps)
			}
		})
	}
}

func TestSavedSettingsAreSaidOnce(t *testing.T) { // GRD-AC26, form.settings, saved
	t.Parallel()
	r, s := testRouter(t)
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact"}); err != nil {
		t.Fatal(err)
	}
	v := admin(t, r)
	sent := typed()
	sent.Set("spam_threshold", "4")
	for at, sent := range inSections("f1", sent) {
		a := must(t, v.post(at, sent), 302)
		page := must(t, v.get(a.to), 200)
		if n := strings.Count(page.words, "Saved."); n != 1 {
			t.Errorf("GRD-AC26 the page after saving, %s, says \"Saved.\" %d times, want once", a.to, n)
		}
		sameFields(t, "GRD-AC26 shown after saving", filled(t, page, at), sent)
		if again := must(t, v.get(a.to), 200); strings.Contains(again.words, "Saved.") {
			t.Errorf("GRD-AC26 %s still says \"Saved.\" when it is opened again", a.to)
		}
	}
	want := store.Form{ID: "f1", Name: sent.Get("name"), EmailTo: sent.Get("email_to"), SpamThreshold: 4, Trap: "_honeypot"}
	f := onlyForm(t, s)
	want.CreatedAt = f.CreatedAt
	if f != want {
		t.Errorf("GRD-AC26 saved is\n%+v\nwant\n%+v", f, want)
	}
}

const notSaved = "Your changes were not saved. Try again."

func TestSettingsAreNeverSaidToBeSavedWhenTheyAreNot(t *testing.T) { // GRD-AC26, shell.nav.10
	t.Parallel()
	r, s := testRouter(t)
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact", SpamThreshold: 9}); err != nil {
		t.Fatal(err)
	}
	before := onlyForm(t, s)
	sent := typed()
	sent.Set("spam_threshold", "4")
	v := admin(t, r)
	q := watchQueries(t, s)
	for at, sent := range inSections("f1", sent) {
		q.eachRefused(v, func() answer { return v.post(at, sent) }, func(where string, a answer) {
			if f := onlyForm(t, s); f != before {
				if a.to == "" { // what was refused may be read beside the save, which then went well and says so
					t.Fatalf("GRD-AC26 %s: it was saved, and the answer is %d: %+v", where, a.status, f)
				}
				if err := savedform.Save(s, before); err != nil {
					t.Fatal(err)
				}
				return
			}
			if a.to != "" {
				t.Errorf("GRD-AC26 %s: nothing was saved, and it goes on to %q", where, a.to)
				return
			}
			if n := strings.Count(a.words, notSaved); n != 1 {
				t.Errorf("GRD-AC26 %s: %q is there %d times, want once: %d %.200q", where, notSaved, n, a.status, a.body)
				return
			}
			if a.status != 500 {
				t.Errorf("GRD-AC26 %s: nothing was saved, and the status is %d, want 500", where, a.status)
			}
			sameFields(t, "GRD-AC26 "+where, filled(t, a, at), sent)
		})
		// The last time none was refused, and it was saved.
		q.Unwatched(func() {
			if err := savedform.Save(s, before); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// inTheLook fails unless the answer is the page for what went wrong, or the one
// for what is gone, each with a way back.
func inTheLook(t *testing.T, where string, a answer, status int, says string) {
	t.Helper()
	back := slices.ContainsFunc(a.elements, func(el element) bool { return el.name == "a" && strings.HasPrefix(el.attr("href"), "/admin") })
	if a.status != status || !strings.Contains(a.words, says) || !back {
		t.Errorf("%s: %d %.120q (a way back: %v), want %d and the page %q", where, a.status, a.body, back, status, says)
	}
}

func TestAFormThatCantBeReadOrRemovedSaysSo(t *testing.T) { // GRD-AC26
	t.Parallel()
	r, s := testRouter(t)
	made := fillAmounts(t, s)
	v := admin(t, r)
	q := watchQueries(t, s)
	count := func() (forms, messages int) {
		t.Helper()
		if err := s.DB().QueryRow("SELECT (SELECT count(*) FROM forms), (SELECT count(*) FROM submissions)").Scan(&forms, &messages); err != nil {
			t.Fatal(err)
		}
		return forms, messages
	}
	hadForms, hadMessages := count()

	settings := "/admin/forms/" + made.busy + "/edit"
	q.eachRefused(v, func() answer { return v.get(settings) }, func(where string, a answer) {
		if a.status == 200 { // the form could be read, and something beside it not
			neverFalse(t, where, a, nil, nil)
			filled(t, a, settings)
			return
		}
		inTheLook(t, where, a, 500, "Something went wrong")
	})
	q.eachRefused(v, func() answer { return v.post("/admin/forms/new", typedNew()) }, func(where string, a answer) {
		if forms, _ := count(); forms != hadForms {
			t.Fatalf("GRD-AC26 %s: the form was made, and the answer is %d", where, a.status)
		}
		if !strings.Contains(a.words, "Something went wrong") {
			// The page may keep what was typed instead, when it says that nothing was made.
			if a.to != "" || !strings.Contains(a.words, "Try again.") || !strings.Contains(a.body, "</html>") {
				t.Errorf("GRD-AC26 %s: %d, to %q, %.200q", where, a.status, a.to, a.body)
				return
			}
			sameFields(t, "GRD-AC26 "+where, filled(t, a, "/admin/forms/new"), typedNew())
			if a.status != 500 {
				t.Errorf("GRD-AC26 %s: nothing was made, and the status is %d, want 500", where, a.status)
			}
		}
	})
	hadForms, hadMessages = count() // One was made at last.
	q.eachRefused(v, func() answer { return v.post("/admin/forms/"+made.quiet+"/delete", nil) }, func(where string, a answer) {
		if forms, messages := count(); forms != hadForms || messages != hadMessages {
			t.Fatalf("GRD-AC26 %s: %d forms and %d messages are left of %d and %d", where, forms, messages, hadForms, hadMessages)
		}
		inTheLook(t, where, a, 500, "Something went wrong")
	})
}

func TestAFormThatIsGoneSaysSo(t *testing.T) { // GRD-AC26
	t.Parallel()
	r, s := testRouter(t)
	made := fillAmounts(t, s)
	v := admin(t, r)
	must(t, v.post("/admin/forms/"+made.quiet+"/delete", nil), 302) // by another window
	var left int
	if err := s.DB().QueryRow("SELECT count(*) FROM submissions WHERE form_id = ?", made.quiet).Scan(&left); err != nil || left != 0 {
		t.Errorf("GRD-AC26 %d messages of the deleted form are left (%v)", left, err)
	}
	noName := typed()
	noName.Set("name", "")
	for _, id := range []string{made.quiet, "never-was", "%3Cb%3Ex%3C%2Fb%3E"} {
		at := "/admin/forms/" + id
		for what, a := range map[string]answer{
			"opened":                v.get(at + "/edit"),
			"saved":                 v.post(at+"/edit", typed()),
			"saved, with a mistake": v.post(at+"/edit", noName),
			"deleted":               v.post(at+"/delete", nil),
			"its steps":             v.get(at + "/after"),
			"a step added":          v.post(at+"/after/new/webhook", url.Values{"target": {"https://hooks.example/x"}}),
			"a new step tried":      v.post(at+"/after/new/webhook", url.Values{"target": {"https://hooks.example/x"}, "do": {"test"}}),
		} {
			inTheLook(t, id+" "+what, a, 404, "Page not found")
		}
	}
	forms, err := s.ListForms(access.AllForms())
	if err != nil || len(forms) != 2 {
		t.Errorf("GRD-AC26 %d forms are left, want the 2 others (%v)", len(forms), err)
	}
	for _, f := range forms {
		if f.Name != "Busy" && f.Name != "Never" {
			t.Errorf("GRD-AC26 another form was changed: %+v", f)
		}
	}
}

// asBrowser is what a browser sends when a button is pressed without a script.
func asBrowser(method, path string) *http.Request {
	req := httptest.NewRequest(method, site+path, nil)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	return req
}

// chat stands for the chat service: it notes what it is sent, and answers with err.
type chat struct {
	mu   sync.Mutex // a step is done while the test looks
	sent []store.Submission
	err  error
}

func (c *chat) Send(_ store.Form, sub store.Submission) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sent = append(c.sent, sub)
	return c.err
}

// got is all that it was sent, the oldest first.
func (c *chat) got() []store.Submission {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.sent)
}

func TestAChatAddressIsTriedWithoutAScript(t *testing.T) { // GRD-R13, GRD-AC26, ACT-R3
	t.Parallel()
	for name, tt := range map[string]struct {
		err  error
		says []string
	}{
		"it works":  {nil, []string{cameThrough}},
		"it is off": {errors.New("webhook returned status 410 <gone>"), []string{notArrived, "410"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			service := &chat{err: tt.err}
			r, s := routerWith(t, serverDeps{webhook: service})
			if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact", WebhookURL: "https://hooks.example/x", WebhookFormat: "slack"}); err != nil {
				t.Fatal(err)
			}
			v := admin(t, r)
			a := v.triesStep("f1", 1)
			for _, says := range tt.says {
				if !strings.Contains(notices(a), says) || !strings.Contains(a.body, "</html>") {
					t.Errorf("GRD-R13 the page does not say %q: %d %.300q", says, a.status, notices(a))
				}
			}
			if len(service.got()) != 1 {
				t.Fatalf("GRD-R13 %d messages were sent to try it, want 1", len(service.got()))
			}
			if at := service.got()[0].CreatedAt; time.Since(at) > time.Minute || time.Until(at) > time.Second {
				t.Errorf("GRD-AC26 the test message says it came at %v, want the time of the test", at)
			}
			if again := v.opensStep("f1", 1); notices(again) != "" || len(service.got()) != 1 {
				t.Errorf("GRD-R13 opened again, the step still says how it went, or it was sent again (%d)", len(service.got()))
			}
			if n, err := s.CountAllSubmissions(access.AllForms()); err != nil || n != 0 {
				t.Errorf("GRD-R13 trying it left %d messages in the inbox (%v)", n, err)
			}
		})
	}
}

func TestTheNamesOfFormsAreShownAsTyped(t *testing.T) { // GRD-AC19, GRD-AC26
	t.Parallel()
	r, s := testRouter(t)
	const name, email = `"><img src=x onerror=alert(1)>`, `<i>a</i>@example.com`
	if err := s.CreateForm(store.Form{ID: "f1", Name: name, EmailTo: email}); err != nil {
		t.Fatal(err)
	}
	v := admin(t, r)
	for _, path := range []string{"/admin/forms", "/admin/forms/f1/edit"} {
		a := must(t, v.get(path), 200)
		if !strings.Contains(a.words, name) {
			t.Errorf("GRD-AC19 %s does not show the name as typed", path)
		}
		for _, el := range a.elements {
			if el.name == "img" || el.name == "i" && el.attr("class") == "" {
				t.Errorf("GRD-AC19 %s: what was typed became <%s>", path, el.name)
			}
		}
	}
}
