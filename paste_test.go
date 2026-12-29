package main

import (
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/store"
)

// The code to paste that the settings of a form and of a waitlist show (lead,
// 2026-12-21, on the second look at T7).

// pasted is one kind of settings that show code to paste.
type pasted struct {
	settings string // where the landing page is saved
	field    string // its name there
	code     string // where the code is, which may be the same page
	make     func(s *store.Store, landing string) error
	// sent is what is typed: every field, and a landing page that is refused.
	sent url.Values
}

var pastes = map[string]pasted{
	"form": {
		"/admin/forms/f1/after/new/page", "target", "/admin/forms/f1/connect",
		func(s *store.Store, landing string) error {
			return s.CreateForm(store.Form{ID: "f1", Name: "Contact", Redirect: landing})
		},
		url.Values{"show": {"own"}, "target": {"shop.example/typed"}},
	},
	"waitlist": {
		"/admin/waitlists/f1/edit", "redirect", "/admin/waitlists/f1/edit",
		func(s *store.Store, landing string) error {
			return s.CreateWaitlist(store.Waitlist{ID: "f1", Name: "Launch", Redirect: landing})
		},
		url.Values{"name": {`Typed "now" & <b>`}, "redirect": {"shop.example/typed"},
			"confirm_subject": {`You "are" in & <b>`}, "confirm_body": {"Hello {{name}},\nyou are {{position}} & <b>"}},
	},
}

// saved is the page where the landing page that is there is changed: that of a form has the address
// of its step.
func (p pasted) saved(v *visitor) string {
	if p.sent.Has("show") {
		return v.opensStep("f1", 1).path
	}
	return p.settings
}

// paste is the code to paste, as "Copy" gives it.
var paste = regexp.MustCompile(`(?s)<form method="POST" action="[^"]*/[fw]/f1".*?</form>`)

func TestTheCodeToPasteIsRightForAnyLandingPage(t *testing.T) { // GRD-AC26
	t.Parallel()
	for kind, p := range pastes {
		r, s := testRouter(t)
		if err := p.make(s, ""); err != nil {
			t.Fatal(err)
		}
		v := admin(t, r)
		names := func(a answer) (names []string, landings []string) {
			t.Helper()
			code := paste.FindString(a.words)
			if code == "" {
				t.Fatalf("GRD-AC26 the settings of a %s show no code to paste: %.300q", kind, a.words)
			}
			elements, _ := readHTML(code)
			for _, el := range elements {
				if el.attr("name") == "_redirect" {
					landings = append(landings, el.attr("value"))
					if len(el.attrs) != 3 {
						t.Errorf("GRD-AC26 %s: the landing page became attributes of the code: %q", kind, el.attrs)
					}
					continue
				}
				names = append(names, el.name)
			}
			return names, landings
		}
		without, none := names(must(t, v.get(p.code), 200))
		if len(none) != 0 {
			t.Errorf("GRD-AC26 %s: with no landing page the code names %q", kind, none)
		}
		for _, landing := range []string{
			`https://shop.example/thanks?q="a"`,
			`https://shop.example/thanks?q='a'`,
			`https://shop.example/thanks?q=<a>`,
			`https://shop.example/thanks?a=1&copy=2`,
			`https://shop.example/thanks?a=1&amp;b=2&quot;`,
			`https://shop.example/thanks?q="><img src=x onerror='alert(1)'>&lt;`,
		} {
			sent := url.Values{p.field: {landing}}
			if p.sent.Has("name") {
				sent.Set("name", "Contact")
			}
			at := p.settings
			if p.sent.Has("show") {
				sent.Set("show", "own")
				if all := listOf(v.theList("f1")); len(all) > 0 {
					at = all[0].at
				}
			}
			a := v.post(at, sent)
			if a.status != 302 && a.status != 303 { // it can be saved
				t.Fatalf("GRD-AC26 %s: %q can't be saved: %d %.300q", kind, landing, a.status, a.words)
			}
			if p.sent.Has("show") {
				at = v.opensStep("f1", 1).path
			}
			sameFields(t, "GRD-AC26 saved", filled(t, must(t, v.get(at), 200), at), sent)
			a = must(t, v.get(p.code), 200)
			got, landings := names(a)
			if !slices.Equal(landings, []string{landing}) {
				t.Errorf("GRD-AC26 %s: pasted, the code sends people to %q, want %q", kind, landings, landing)
			}
			if !slices.Equal(got, without) {
				t.Errorf("GRD-AC26 %s with %s: the code has the elements %q, want %q", kind, landing, got, without)
			}
			if slices.ContainsFunc(a.elements, func(el element) bool { return el.name == "img" }) {
				t.Errorf("GRD-AC26 %s: the landing page became an element of our own page", kind)
			}
		}
	}
}

func TestTheCodeToPasteIsRightForAnyAddressOfTheApp(t *testing.T) { // GRD-AC26
	t.Parallel()
	for _, base := range []string{
		`https://forms.example`,
		`https://forms.example/a?b=1&copy=2`,
		`https://forms.example/a?b=1&amp;b=2`,
		`https://forms.example/"a"`,
		`https://forms.example/'a'`,
		`https://forms.example/"><img src=x>`,
	} {
		r, s := oauthRouter(t, base, false)
		v := admin(t, r)
		for kind, p := range pastes {
			if err := p.make(s, ""); err != nil {
				t.Fatal(err)
			}
			a := must(t, v.get(p.code), 200)
			_, code, found := strings.Cut(a.words, `<form method="POST"`)
			if !found {
				t.Fatalf("GRD-AC26 the settings of a %s show no code to paste: %.300q", kind, a.words)
			}
			elements, _ := readHTML(`<form method="POST"` + code)
			form, want := elements[0], base+map[string]string{"form": "/f/f1", "waitlist": "/w/f1"}[kind]
			if got := form.attr("action"); got != want || len(form.attrs) != 2 {
				t.Errorf("GRD-AC26 %s: pasted, the code sends to %q, with the attributes %q; want only to %q", kind, got, form.attrs, want)
			}
			if slices.ContainsFunc(a.elements, func(el element) bool { return el.name == "img" }) {
				t.Errorf("GRD-AC26 %s: the address became an element of our own page", kind)
			}
		}
	}
}

// The part escapes what it is given by itself, so that no page has to remember it.
func TestThePartWithTheCodeToPasteEscapesWhatItIsGiven(t *testing.T) { // GRD-AC26
	t.Parallel()
	templates := shippedTemplates(t)
	const base, path, landing = `https://forms.example/"a"?b=1&copy=2`, `/f/"b"&copy=3`, `https://shop.example/?q="c"&copy=4`
	for _, page := range []string{"form_edit.html", "waitlist_edit.html"} {
		var body strings.Builder
		given := map[string]any{"ID": "x", "Copy": "Copy", "BaseURL": base, "Path": path, "Redirect": landing, "Signup": false, "Unread": false}
		if err := templates[page].ExecuteTemplate(&body, "code", given); err != nil {
			t.Fatal(err)
		}
		_, words := readHTML(body.String())
		_, code, found := strings.Cut(words, `<form method="POST"`)
		if !found {
			t.Fatalf("GRD-AC26 the part shows no code: %q", words)
		}
		elements, _ := readHTML(`<form method="POST"` + code)
		if got := elements[0].attr("action"); got != base+path {
			t.Errorf("GRD-AC26 %s: pasted, the code sends to %q, want %q", page, got, base+path)
		}
		if !slices.ContainsFunc(elements, func(el element) bool { return el.attr("name") == "_redirect" && el.attr("value") == landing }) {
			t.Errorf("GRD-AC26 %s: pasted, the code does not have the landing page %q: %q", page, landing, code)
		}
	}
}

var noCode = regexp.MustCompile(`(?i)\bcode can['’]t be shown right now\b`)

// codeOrWhy fails unless the page shows the code of the saved form or waitlist,
// or says once that it can't be shown. It returns whether the code is there.
func codeOrWhy(t *testing.T, where string, a answer, landing string) bool {
	t.Helper()
	code, said := paste.FindString(a.words), len(noCode.FindAllString(a.words, -1))
	switch {
	case code == "" && said != 1:
		t.Errorf("GRD-AC26 %s: no code, and it is said %d times that it can't be shown, want once", where, said)
	case code != "" && said != 0:
		t.Errorf("GRD-AC26 %s: the code is there, and it is said that it can't be shown", where)
	case code != "" && !strings.Contains(code, landing):
		t.Errorf("GRD-AC26 %s: the code is not the saved one, with its landing page: %q", where, code)
	}
	if strings.Contains(a.words, "Set a redirect above") {
		t.Errorf("GRD-AC26 %s: it is said that there is no landing page, and one is saved", where)
	}
	for _, el := range a.elements {
		from, copies := strings.CutPrefix(el.attr("data-copy"), "#")
		if copies && !slices.ContainsFunc(a.elements, func(el element) bool { return el.attr("id") == from }) {
			t.Errorf("GRD-AC26 %s: a button copies %q, which is not on the page", where, from)
		}
	}
	return code != ""
}

// codeByItself asks for the page with the code, where it is another than that of the save, with
// each query refused, and notes in shown whether the code was there.
func (p pasted) codeByItself(t *testing.T, v *visitor, q *queries, landing string, shown map[bool]bool) {
	t.Helper()
	if p.code == p.settings {
		return
	}
	q.eachRefused(v, func() answer { return v.get(p.code) }, func(where string, a answer) {
		if a.status != 200 {
			inTheLook(t, "GRD-AC26 "+where, a, 500, "Something went wrong")
			return
		}
		there := codeOrWhy(t, where, a, landing)
		if !there && !strings.Contains(a.words, notAll) {
			t.Errorf("GRD-D22 %s: no warning", where)
		}
		shown[there] = true
	})
}

func TestWhenWhatIsSavedCantBeReadTheCodeIsNotShown(t *testing.T) { // GRD-AC26, GRD-D22
	t.Parallel()
	const landing = "https://old.example/thanks"
	for kind, p := range pastes {
		r, s := testRouter(t)
		if err := p.make(s, landing); err != nil {
			t.Fatal(err)
		}
		v := admin(t, r)
		shown := map[bool]bool{}
		if p.code != p.settings { // what is said there is in form_steps_typed_test.go
			if a := v.post(p.saved(v), p.sent); a.status != 200 {
				t.Errorf("GRD-AC26 a %s with a mistake: %d, want the page with what was typed", kind, a.status)
			}
		}
		q := watchQueries(t, s)
		mistaken := func(where string, a answer) {
			if a.status != 200 || a.to != "" || !strings.Contains(a.body, "</html>") || strings.Contains(a.words, "Something went wrong") {
				t.Errorf("GRD-AC26 a %s with a mistake, %s: %d, to %q: %.200q, want the page with what was typed", kind, where, a.status, a.to, a.words)
				return
			}
			if n := strings.Count(a.words, "Redirect must be a full http(s) URL or a path starting with /."); n != 1 {
				t.Errorf("GRD-AC26 %s: the mistake is said %d times, want once", where, n)
			}
			sameFields(t, "GRD-AC26 "+where, filled(t, a, p.settings), p.sent)
			if !strings.Contains(a.words, notAll) {
				t.Errorf("GRD-D22 %s: no warning", where)
			}
			if strings.Contains(beside(a, "redirect"), "shop.example/typed") {
				t.Errorf("GRD-AC26 %s: a refused address stands beside its field", where)
			}
			if p.code == p.settings {
				shown[codeOrWhy(t, where, a, landing)] = true
			}
		}
		if p.code == p.settings {
			q.eachRefused(v, func() answer { return v.post(p.settings, p.sent) }, mistaken)
		}
		p.codeByItself(t, v, q, landing, shown)
		if !shown[true] || !shown[false] {
			t.Errorf("GRD-AC26 a %s: the code was there: %v, and it was not: %v; want both, by the query that is refused", kind, shown[true], shown[false])
		}
		if a := v.post(strings.Replace(p.settings, "f1", "gone", 1), p.sent); a.status != 404 {
			t.Errorf("GRD-AC26 a %s that is gone, with a mistake: %d, want 404", kind, a.status)
		}
	}
}

func TestAfterAFailedSaveThePageKeepsWhatWasTypedAndTheSavedCode(t *testing.T) { // GRD-AC26, GRD-D22
	t.Parallel()
	const landing = "https://old.example/thanks"
	for kind, p := range pastes {
		r, s := testRouter(t)
		if err := p.make(s, landing); err != nil {
			t.Fatal(err)
		}
		noSaves(t, s)
		v := admin(t, r)
		sent := maps.Clone(p.sent)
		sent.Set(p.field, "https://new.example/typed")
		at := p.saved(v)
		shown := map[bool]bool{}
		check := func(where string, a answer) {
			t.Helper()
			if a.status != 500 || strings.Count(a.words, notSaved) != 1 || !strings.Contains(a.body, "</html>") {
				t.Errorf("GRD-AC26 a %s, %s: %d, %.200q, want 500 and the page with %q", kind, where, a.status, a.words, notSaved)
				return
			}
			sameFields(t, "GRD-AC26 "+where, filled(t, a, at), sent)
			if strings.Contains(beside(a, p.field), "new.example") {
				t.Errorf("GRD-AC26 %s: an address that was not saved stands beside its field", where)
			}
			if p.code != p.settings {
				return
			}
			there := codeOrWhy(t, where, a, landing)
			if !there && !strings.Contains(a.words, notAll) {
				t.Errorf("GRD-D22 %s: no warning", where)
			}
			shown[there] = true
		}
		check("with everything read", v.post(at, sent))
		q := watchQueries(t, s)
		if p.code == p.settings { // the page of a step, with any query refused, is in form_steps_typed_test.go
			q.eachRefused(v, func() answer { return v.post(at, sent) }, check)
		}
		p.codeByItself(t, v, q, landing, shown)
		if !shown[true] || !shown[false] {
			t.Errorf("GRD-AC26 a %s: the code was there: %v, and it was not: %v; want both, by the query that is refused", kind, shown[true], shown[false])
		}
		if a := v.post(strings.Replace(p.settings, "f1", "gone", 1), sent); a.status != 404 {
			t.Errorf("GRD-AC26 a %s that is gone: %d, want 404", kind, a.status)
		}
	}
}

func TestTheKeyboardReachesTheCodeToPaste(t *testing.T) { // T7: scrolled without a mouse
	t.Parallel()
	for kind, p := range pastes {
		r, s := testRouter(t)
		if err := p.make(s, ""); err != nil {
			t.Fatal(err)
		}
		boxes := 0
		for _, el := range must(t, admin(t, r).get(p.code), 200).elements {
			if el.name != "pre" {
				continue
			}
			boxes++
			if el.attr("tabindex") != "0" {
				t.Errorf("the keyboard does not stop at the box %q of a %s", el.attr("id"), kind)
			}
		}
		if boxes == 0 {
			t.Errorf("the settings of a %s have no box of code", kind)
		}
	}
}
