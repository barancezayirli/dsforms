package main

import (
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
)

// Where an owner sets up the ready-made form (T39 of phase 4, drawn as form.embed), and where a
// new form is given one (form.new).

// lineToPaste is the line for a site as the page shows it.
var lineToPaste = regexp.MustCompile(`<script src=.*?></script>`)

// theLine is what a site gets that pastes it: where the script is, and the form it is for.
func theLine(t *testing.T, a answer) (src, form string) {
	t.Helper()
	line := lineToPaste.FindString(a.words)
	elements, _ := readHTML(line)
	if len(elements) != 1 || elements[0].name != "script" || len(elements[0].attrs) != 3 || !elements[0].has("async") {
		t.Fatalf("ACT-AC27 %s shows no line to paste, with src, data-form and async: %q", a.path, line)
	}
	return elements[0].attr("src"), elements[0].attr("data-form")
}

// TestTheReadyMadeFormIsSetUpInASectionOfItsOwn, with the words of the picture.
func TestTheReadyMadeFormIsSetUpInASectionOfItsOwn(t *testing.T) { // ACT-AC27, ACT-R14
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Quote request")
	v := admin(t, r)
	const at = "/admin/forms/f1/ready"
	first := must(t, v.get(at), http.StatusOK)
	shown := filled(t, first, at)
	sameFields(t, "ACT-R14 before anything is typed", shown, url.Values{"title": {""}, "thanks": {""}})
	if shown.Get("colours") != colourLight { // form.embed.light (default)
		t.Errorf("ACT-R14 before anything is picked the colours are %q, want light", shown.Get("colours"))
	}

	saysReady(t, v, "f1", readyWords("Ask for a quote", "Send", "Thanks, we answer within a day.", colourDark))
	a := must(t, v.get(at), http.StatusOK)
	sameFields(t, "ACT-AC27 saved", filled(t, a, at), readyWords("Ask for a quote", "Send", "Thanks, we answer within a day.", colourDark))
	for _, words := range []string{"Your form", "The fields come from", "Title", "Button", "Thank-you text", "Colours", "Light", "Dark", "As the visitor",
		"Put it on your site", "Paste this where the form should be.", "Copy the code", "Preview", "Open it"} {
		if !strings.Contains(a.words, words) {
			t.Errorf("ACT-AC27 the page does not say %q, as drawn", words)
		}
	}
	page, err := postbox.Parse(a.body)
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	ids := map[string]string{}
	for _, el := range page.All() {
		if id := el.Attrs["id"]; id != "" {
			ids[id] = el.Text()
		}
	}
	for _, el := range page.All() {
		says := el.Attrs["aria-label"] + ids[el.Attrs["aria-labelledby"]]
		if el.Name == "label" || el.Name == "legend" {
			says = el.Text()
		}
		texts = append(texts, strings.Join(strings.Fields(says), " "))
	}
	for _, label := range []string{"Title", "Button", "Thank-you text", "Colours", "Light", "Dark", "As the visitor"} {
		if !slices.Contains(texts, label) {
			t.Errorf("ACT-AC27 nothing on the page is labelled %q", label)
		}
	}
	if src, form := theLine(t, a); src != "https://example.com/embed.js" || form != "f1" {
		t.Errorf("ACT-AC27 the line loads %q for the form %q", src, form)
	}

	// The preview is the form itself, and can be opened alone.
	frames := page.All("iframe")
	if len(frames) != 1 || !samePlace(frames[0].Attrs["src"], "/f/f1/form") || frames[0].Attrs["title"] != "Preview" {
		t.Errorf("ACT-AC27 the page has %d frames, want one, named Preview, with the form itself", len(frames))
	}
	if open := hrefs(mainOf(a), "Open it"); len(open) != 1 || !samePlace(open[0], "/f/f1/form") {
		t.Errorf("ACT-AC28 \"Open it\" leads to %q, want the form alone", open)
	}
	if to := hrefs(mainOf(a), "Fields"); !slices.Contains(to, "/admin/forms/f1/fields") {
		t.Errorf("ACT-AC27 \"The fields come from Fields\" leads to %q", to)
	}
}

// samePlace says that an address of the app is this path, with this service's host or without one.
func samePlace(address, path string) bool { return strings.TrimPrefix(address, site) == path }

// TestTheLineToPasteIsRightForAnyAddressOfTheApp, whatever stands in it.
func TestTheLineToPasteIsRightForAnyAddressOfTheApp(t *testing.T) { // ACT-AC27, GRD-AC26
	t.Parallel()
	for _, base := range []string{`https://forms.example`, `https://forms.example/a?b=1&copy=2`, `https://forms.example/"a"`, `https://forms.example/"><img src=x>`} {
		r, s := oauthRouter(t, base, false)
		aForm(t, s, "f1", "Contact")
		a := must(t, admin(t, r).get("/admin/forms/f1/ready"), http.StatusOK)
		if src, form := theLine(t, a); src != base+"/embed.js" || form != "f1" {
			t.Errorf("ACT-AC27 at %s the line loads %q for the form %q", base, src, form)
		}
		if slices.ContainsFunc(a.elements, func(el element) bool { return el.name == "img" }) {
			t.Errorf("ACT-AC27 the address %s became an element of our own page", base)
		}
	}
}

// TestWordsThatAreTooLongAreRefused: 200 letters are taken, one more is not, and neither is a
// colour that there is none of. What was typed stays, and nothing of it is saved.
func TestWordsThatAreTooLongAreRefused(t *testing.T) { // ACT-R14 (default)
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	const at = "/admin/forms/f1/ready"
	before := readyWords("Ask us", "Ask", "Thank you", colourDark)
	saysReady(t, v, "f1", before)
	was := ofTheForm(t, s.DB(), "f1")
	const tooMuch = "At most 200 characters." // as for the name of a field
	long, longest := strings.Repeat("ü", 201), strings.Repeat("a <b> ", 50)
	for what, sent := range map[string]url.Values{
		"the title": readyWords(long, "Send", "Thanks", colourLight), "the button": readyWords("Title", long, "Thanks", colourLight),
		"the thank-you text": readyWords("Title", "Send", long, colourLight), "all three": readyWords(longest, longest, longest, asVisitor),
	} {
		a := must(t, v.post(at, sent), http.StatusOK)
		wrong := map[string]string{}
		for _, field := range []string{"title", "button", "thanks"} {
			if len(sent.Get(field)) > 200 {
				wrong[field] = tooMuch
			}
		}
		if n := strings.Count(a.words, tooMuch); n != len(wrong) {
			t.Errorf("ACT-R14 %s too long: it is said %d times, want %d", what, n, len(wrong))
		}
		if len(wrong) == 1 {
			saysWhy(t, "ACT-R14 "+what+" too long", a, wrong)
		}
		sameFields(t, "ACT-R14 "+what+" too long, still on the page", filled(t, a, at), sent)
		if after := ofTheForm(t, s.DB(), "f1"); !slices.Equal(changedIn(was, after), nil) {
			t.Errorf("ACT-R14 %s too long, and %q changed", what, changedIn(was, after))
		}
	}
	v.post(at, readyWords("Ask us", "Ask", "Thank you", `zz"><b>`))
	if after := ofTheForm(t, s.DB(), "f1"); strings.Contains(strings.Join(valuesOf(after), " "), "zz") {
		t.Errorf("ACT-R14 a colour that there is none of was saved: %v", after)
	}
	for _, path := range []string{at, "/f/f1/form"} {
		if a := must(t, v.get(path), http.StatusOK); strings.Contains(a.body, `zz"`) || strings.Contains(a.body, "zz&") {
			t.Errorf("ACT-R14 %s has the colour that there is none of", path)
		}
	}
	most := strings.Repeat("ü", 200)
	saysReady(t, v, "f1", readyWords(most, most, most, asVisitor))
	sameFields(t, "ACT-R14 200 letters", filled(t, must(t, v.get(at), http.StatusOK), at), readyWords(most, most, most, asVisitor))
}

// changedIn are the columns in which two rows differ, by name.
func changedIn(a, b map[string]string) (names []string) {
	for name := range b {
		if a[name] != b[name] {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

func valuesOf(row map[string]string) (all []string) {
	for _, v := range row {
		all = append(all, v)
	}
	return all
}

// TestThePreviewIsTheFormAsItIsSaved: what is typed and refused is not in it, and a message that is
// sent in it is one as any.
func TestThePreviewIsTheFormAsItIsSaved(t *testing.T) { // ACT-AC27 (default)
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	choose(t, s, "f1", "website", needed("topic", fields.Text))
	v := admin(t, r)
	saysReady(t, v, "f1", readyWords("Ask us", "Ask", "", colourLight))
	a := must(t, v.post("/admin/forms/f1/ready", readyWords("Typed only", strings.Repeat("x", 300), "", colourDark)), http.StatusOK)
	framed(t, "ACT-AC28 the settings", a, false)
	src := ""
	for _, el := range a.elements {
		if el.name == "iframe" {
			src = strings.TrimPrefix(el.attr("src"), site)
		}
	}
	if src == "" {
		t.Fatal("ACT-AC27 after a mistake there is no preview")
	}
	seen := must(t, v.get(src), http.StatusOK)
	if !strings.Contains(seen.words, "Ask us") || strings.Contains(seen.body, "Typed only") {
		t.Errorf("ACT-AC27 the preview shows %q, want what is saved", seen.words)
	}
	form := filled(t, seen, "/f/f1")
	form.Set("topic", "zz from the preview")
	thanked(t, "ACT-AC27 a message from the preview", v.post("/f/f1", form))
	if got, n := lastOf(t, s, "/f/f1"); n != 1 || got.fields["topic"] != "zz from the preview" {
		t.Errorf("ACT-AC27 of %d messages the last is %q", n, got.fields)
	}
}

// ownHTML and readyMade are the two choices of a new form (AC51).
const (
	ownHTML   = "html"
	readyMade = "ready"
)

func TestANewFormOpensOnWhatWasChosen(t *testing.T) { // ACT-AC51, ACT-R14
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	const at = "/admin/forms/new"
	page := must(t, v.get(at), http.StatusOK)
	for _, words := range []string{"New form", "A name is all it needs. The rest can wait.", "Send an email to", "Leave it empty to only keep messages here.",
		"Your form", "I have my own HTML", "You get an address to put in it.", "Give me a ready-made form", "You paste one line into your site.", "Create form", "Cancel"} {
		if !strings.Contains(page.words, words) {
			t.Errorf("ACT-AC51 the page does not say %q, as drawn", words)
		}
	}
	sends := filled(t, page, at)
	if len(sends) != 3 || !sends.Has("name") || !sends.Has("email_to") || sends.Get("start") != ownHTML {
		t.Errorf("ACT-AC51 it asks for %v, want a name, an address, and the choice with one's own HTML picked, as drawn", sends)
	}
	for choice, opens := range map[string]string{ownHTML: "/connect", readyMade: "/ready", "": "/connect", `zz"><b>`: "/connect"} {
		had := countOf(t, s)
		// With an error first, after which the choice still stands.
		sent := url.Values{"name": {" "}, "email_to": {"sales@boxworks.example"}, "start": {choice}}
		a := must(t, v.post(at, sent), http.StatusOK)
		saysWhy(t, "ACT-AC51 without a name", a, map[string]string{"name": noNameOfAForm})
		again := filled(t, a, at)
		want := choice
		if opens == "/connect" {
			want = ownHTML
		}
		if again.Get("start") != want || again.Get("email_to") != "sales@boxworks.example" || strings.Contains(a.body, "zz") {
			t.Errorf("ACT-AC51 after a mistake there is %v, want the choice %q and what was typed", again, want)
		}
		if n := countOf(t, s); n != had {
			t.Errorf("ACT-AC51 without a name %d forms were made", n-had)
		}
		again.Set("name", "Quote request")
		made := must(t, v.post(at, again), http.StatusFound)
		if id := newID(t, made, `^/admin/forms/([^/]+)`+opens+`$`); id == "" {
			t.Errorf("ACT-AC51 with %q chosen it opens on %q, want %s", choice, made.to, opens)
		}
		if next := must(t, v.get(made.to), http.StatusOK); !strings.Contains(next.words, "Form created.") {
			t.Errorf("ACT-AC51 with %q chosen the page it opens on does not say that it was made", choice)
		}
	}
	// Whatever sends no choice, as a page that was open since before the update.
	newID(t, v.post(at, url.Values{"name": {"No choice"}}), `^/admin/forms/([^/]+)/connect$`)
}

func countOf(t *testing.T, s *store.Store) int {
	t.Helper()
	all, err := s.ListForms(access.AllForms())
	if err != nil {
		t.Fatal(err)
	}
	return len(all)
}
