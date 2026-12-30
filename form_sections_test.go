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
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/savedform"
)

// The settings of a form are in sections, each a page with an address and a save of its own (T38
// of phase 4, drawn in planning/design/batch-3).

// aSection is one of them: what it is called, where it is, and what it saves.
type aSection struct {
	name, path string
	saves      url.Values
	columns    []string // that a save changes
}

// theSections are those of this version, in the order of the tabs.
var theSections = []aSection{
	{"Basics", "/edit", url.Values{"name": {"zz-new"}, "email_to": {"new@example.com"}}, []string{"email_to", "name"}},
	{"Connect", "/connect", nil, nil},
	{"Fields", "/fields", typedFields(acceptsList, "zz-new", aRow{"address", "email", false}, aRow{"size", "number", true}), []string{"chosen_fields", "form_fields", "trap"}},
	{"Spam", "/spam", url.Values{"spam_threshold": {"4"}}, []string{"spam_threshold"}},
	{"After a submit", "/after", nil, nil}, // a list, each step of which has a page (form_steps_test.go)
	{"Freebie", "/freebie", url.Values{"give": {"link"}, "link": {"https://new.example/guide"}, "link_name": {"zz-guide"}, "subject": {"zz-yours"}, "text": {"zz-here"}}, []string{"freebies"}},
	{"Ready-made form", "/ready", readyWords("zz-title", "zz-button", "zz-thanks", colourDark), []string{"ready_button", "ready_colours", "ready_thanks", "ready_title"}},
}

// inSections is what was typed about a form, by the address of the section that saves it.
func inSections(form string, typed url.Values) map[string]url.Values {
	out := map[string]url.Values{}
	for _, one := range theSections {
		at := "/admin/forms/" + form + one.path
		for field := range one.saves {
			if typed.Has(field) {
				if out[at] == nil {
					out[at] = url.Values{}
				}
				out[at][field] = typed[field]
			}
		}
	}
	return out
}

// settled is a form with something of its own in every section.
func settled(t *testing.T, s *store.Store, id string) {
	t.Helper()
	if err := s.CreateForm(store.Form{ID: id, Name: "Quote request", EmailTo: "old@example.com", Redirect: "https://old.example/thanks", WebhookURL: "https://old.example/hook", WebhookFormat: "slack", SpamThreshold: 9}); err != nil {
		t.Fatal(err)
	}
	choose(t, s, id, "website", needed("name", fields.Text), aField("message", fields.Long))
}

func TestTheSettingsOfAFormAreInSections(t *testing.T) { // ACT-AC52, ACT-R12
	t.Parallel()
	var named []handler.FormSection
	var tabs []string
	for _, one := range theSections {
		named = append(named, handler.FormSection{Name: one.name, Path: one.path})
		tabs = append(tabs, "/admin/forms/f1"+one.path)
	}
	if got := handler.FormSections(); !slices.Equal(got, named) {
		t.Errorf("ACT-AC52 the sections are %+v, want %+v", got, named)
	}
	r, s := testRouter(t)
	settled(t, s, "f1")
	givesFile(t, s, "f1", "Price list 2027.pdf", []byte("a list"))
	many(t, s, "f1", 3)
	v := admin(t, r)
	says := map[string][]string{ // as drawn
		"Basics":          {"Name", "Send an email to", "Leave it empty to only keep messages here.", "Delete this form", "Its 3 messages go with it, and the address stops working.", "Export messages", "Delete form"},
		"Connect":         {"Address", "Put it in the action of any HTML form.", "https://example.com/f/f1", "Or start from this form", "It works", "Last message", "In all"},
		"Fields":          {"Which fields", "Accept any field", "Every field your form sends is kept.", "Only the fields I choose", "Other fields are dropped. A message without a required one is refused.", "Add a field", "Trap for bots", "Name of the trap field", "People never see it. A bot that fills it is caught. Change the name if bots learn it. Never use the name of a field that your form has."},
		"Spam":            {"How strict", "Messages at or over this score wait in quarantine for 30 days. Nothing is thrown away.", "As for every form", "Lenient · 9", "Balanced · 6", "Strict · 4", "One suspicious link gets through.", "One suspicious link is held. One spam word is not.", "One spam word is enough to be held."},
		"After a submit":  {"What happens after a submit", "From top to bottom. If one fails, the next ones still run.", "A message passes the spam check", "Send me an email", "old@example.com", "Post to Slack", "Show a page", "https://old.example/thanks", "Add an action"},
		"Freebie":         {"The freebie", "A file", "A link", "Price list 2027.pdf", "Replace", "Remove", "The email", "You can use {{name}} and {{email}}.", "What they see", "See the page"},
		"Ready-made form": {"Your form", "Put it on your site", "Paste this where the form should be.", "Preview"}, // more in ready_settings_test.go
	}
	for _, one := range theSections {
		at := "/admin/forms/f1" + one.path
		a := must(t, v.get(at), http.StatusOK)
		for i, other := range theSections {
			// The ready-made form names Fields in its text too, as drawn.
			if !slices.Equal(slices.Compact(hrefs(a, other.name)), tabs[i:i+1]) {
				t.Errorf("ACT-AC52 %s leads to %s at %q, want %q", at, other.name, hrefs(a, other.name), tabs[i])
			}
		}
		var links, open []string
		for _, el := range a.elements {
			if el.name == "a" && slices.Contains(tabs, el.attr("href")) {
				if links = append(links, el.attr("href")); el.attr("aria-current") == "page" {
					open = append(open, el.attr("href"))
				}
			}
		}
		if len(links) < len(tabs) || !slices.Equal(links[:len(tabs)], tabs) || !slices.Equal(open, []string{at}) {
			t.Errorf("ACT-AC52 %s has the tabs %q with %q as the open one, want %q", at, links, open, tabs)
		}
		for _, words := range says[one.name] {
			if !strings.Contains(a.words, words) {
				t.Errorf("ACT-AC52 %s does not say %q: %q", at, words, mainOf(a).words)
			}
		}
		if !strings.Contains(a.words, "Quote request") || !strings.Contains(a.words, "/f/f1") {
			t.Errorf("ACT-AC52 %s does not say which form it is of", at)
		}
		for _, other := range theSections { // and asks for nothing of another
			for _, el := range a.elements {
				if name := el.attr("name"); other.name != one.name && name != "" && (el.name == "input" || el.name == "select" || el.name == "textarea") && other.saves.Has(name) {
					t.Errorf("ACT-AC52 %s has the field %q of %s", at, name, other.name)
				}
			}
		}
		if one.saves != nil {
			saves := strings.Count(a.words, "Save changes")
			if saves != 1 {
				t.Errorf("ACT-AC52 %s has %d buttons that save, want 1", at, saves)
			}
		}
	}
	aForm(t, s, "none", "Nothing yet")
	aForm(t, s, "one", "One")
	many(t, s, "one", 1)
	for id, want := range map[string]string{"none": "The address stops working.", "one": "Its 1 message goes with it, and the address stops working."} {
		if a := must(t, v.get("/admin/forms/"+id+"/edit"), http.StatusOK); !strings.Contains(a.words, want) || strings.Contains(a.words, "Its 0") {
			t.Errorf("ACT-AC52 the card that deletes the form %q does not say %q: %q", id, want, mainOf(a).words)
		}
	}
	for _, path := range tabs {
		if a := v.get(strings.Replace(path, "/f1/", "/gone/", 1)); a.status != http.StatusNotFound {
			t.Errorf("ACT-AC52 %s of a form that is not there: %d, want 404", path, a.status)
		}
	}
}

// TestASectionIsWholeOrSaysThatItIsNot: with any query refused, a page has what it had, or says
// that something is missing.
func TestASectionIsWholeOrSaysThatItIsNot(t *testing.T) { // ACT-AC52, GRD-D22
	t.Parallel()
	r, s := testRouter(t)
	settled(t, s, "f1")
	givesFile(t, s, "f1", "Price list 2027.pdf", []byte("a list"))
	many(t, s, "f1", 3)
	v := admin(t, r)
	q := watchQueries(t, s)
	for _, one := range theSections {
		at, whole := "/admin/forms/f1"+one.path, ""
		q.Unwatched(func() { whole = mainOf(must(t, v.get(at), http.StatusOK)).words })
		q.eachRefused(v, func() answer { return v.get(at) }, func(where string, a answer) {
			if a.status != http.StatusOK {
				inTheLook(t, "ACT-AC52 "+where, a, http.StatusInternalServerError, "Something went wrong")
			} else if !strings.Contains(a.words, notAll) && !cantBeRead.MatchString(a.words) && mainOf(a).words != whole {
				t.Errorf("GRD-D22 %s: something else stands there, and nothing says that it could not be read: %.400q, was %.400q", where, mainOf(a).words, whole)
			}
		})
	}
}

// TestSavingASectionChangesNothingOfAnother, also when what is sent has the fields of all. What the
// first section had before the update is refused there: TestAPageFromBeforeTheSectionsSavesNothing.
func TestSavingASectionChangesNothingOfAnother(t *testing.T) { // ACT-AC52, ACT-R12
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	for i, one := range theSections {
		if one.saves == nil {
			continue
		}
		id := fmt.Sprint("f", i)
		settled(t, s, id)
		at := "/admin/forms/" + id + one.path
		// and those that one page had for what is a list of steps now
		sent := url.Values{"redirect": {"https://new.example/thanks"}, "webhook_url": {"https://new.example/hook"}, "webhook_format": {"discord"}}
		for _, other := range theSections {
			maps.Copy(sent, other.saves)
		}
		if one.name == "Basics" {
			for _, old := range []string{"redirect", "webhook_url", "webhook_format", "spam_threshold"} {
				sent.Del(old)
			}
		}
		maps.Copy(sent, one.saves)
		before := ofTheForm(t, s.DB(), id)
		a := must(t, v.post(at, sent), http.StatusFound)
		if a.to != at {
			t.Errorf("ACT-AC52 %s is saved, and the browser goes to %q", at, a.to)
		}
		if page := must(t, v.get(a.to), http.StatusOK); !strings.Contains(page.words, "Saved.") {
			t.Errorf("ACT-AC52 %s is saved, and the page does not say so", at)
		}
		after := ofTheForm(t, s.DB(), id)
		var changed []string
		for _, column := range slices.Sorted(maps.Keys(after)) {
			if after[column] != before[column] {
				changed = append(changed, column)
			}
		}
		want := one.columns
		if one.name == "Fields" { // a list was chosen before
			want = []string{"form_fields", "trap"}
		}
		if !slices.Equal(changed, want) {
			t.Errorf("ACT-AC52 saving %s changes %q, want %q", one.name, changed, want)
		}
	}
}

// TestTwoSectionsSavedAtOnceBothStand: somebody saves all the others before any query of a save. The
// steps of the form say the same as what an older version reads.
func TestTwoSectionsSavedAtOnceBothStand(t *testing.T) { // ACT-AC52, ACT-R12, ACT-R4
	t.Parallel()
	r, s := testRouter(t)
	settled(t, s, "f1")
	v := admin(t, r)
	other := another(t, s)
	do := func(statements string) {
		t.Helper()
		if _, err := other.ExecContext(t.Context(), statements); err != nil {
			t.Fatal(err)
		}
	}
	colleague := colleagueOf(t, s)
	theirsAre := map[string]string{"name": "zz-theirs", "email_to": "theirs@example.com", "trap": "zz-theirs", "chosen_fields": "0", "form_fields": "1 theirs number 0",
		"spam_threshold": "6", "redirect": "/theirs", "webhook_url": "https://theirs.example/x", "webhook_format": "generic",
		"freebies":    "https://theirs.example/guide zz-theirs zz-theirs zz-theirs",
		"ready_title": "zz-theirs", "ready_button": "zz-theirs", "ready_thanks": "zz-theirs", "ready_colours": colourLight}
	saves := map[string]func() error{ // by another person, in each section
		"Basics": func() error { return colleague.SaveBasics("f1", "zz-theirs", "theirs@example.com") },
		"Fields": func() error {
			return colleague.SaveFields("f1", fields.Rules{Any: true, List: []fields.Field{aField("theirs", fields.Number)}}, "zz-theirs")
		},
		"Spam": func() error { return colleague.SaveStrictness("f1", 6) },
		"After a submit": func() error {
			return savedform.After(colleague, store.Form{ID: "f1", Redirect: "/theirs", WebhookURL: "https://theirs.example/x", WebhookFormat: "generic"})
		},
		"Freebie": func() error {
			return colleague.SaveFreebie(store.Freebie{FormID: "f1", Link: "https://theirs.example/guide", Name: "zz-theirs", Subject: "zz-theirs", Text: "zz-theirs"}, nil)
		},
		"Ready-made form": func() error {
			_, err := colleague.DB().Exec("UPDATE forms SET ready_title = 'zz-theirs', ready_button = 'zz-theirs', ready_thanks = 'zz-theirs', ready_colours = ? WHERE id = 'f1'", colourLight)
			return err
		},
	}
	var again []string
	for _, table := range []string{"forms", "form_fields", "steps", "freebies"} {
		do("CREATE TEMP TABLE kept_" + table + " AS SELECT * FROM main." + table)
		again = append(again, "DELETE FROM main."+table+"; INSERT INTO main."+table+" SELECT * FROM temp.kept_"+table)
	}
	q := watchQueries(t, s)
	for _, one := range theSections {
		if one.saves == nil {
			continue
		}
		met := 0
		for n := 1; n < 60; n++ {
			do(strings.Join(again, "; "))
			var a answer
			asked := q.During(func(at int) bool {
				if at == n {
					for name, save := range saves {
						if name == one.name {
							continue
						}
						if err := save(); err != nil {
							t.Errorf("ACT-AC52 the other person saves %s: %v", name, err)
						}
					}
				}
				return false
			}, func() { a = v.post("/admin/forms/f1"+one.path, one.saves) })
			if asked < n {
				break
			}
			var got map[string]string
			var steps store.Form
			q.Unwatched(func() {
				got = ofTheForm(t, s.DB(), "f1")
				var err error
				if steps, err = s.GetForm("f1"); err != nil {
					t.Fatal(err)
				}
			})
			where := fmt.Sprintf("ACT-AC52 %s is saved while somebody saves the others, before query %d of %d", one.name, n, asked)
			for column, want := range theirsAre {
				if mine := slices.Contains(one.columns, column); a.status == http.StatusFound && !mine && got[column] != want {
					t.Errorf("%s: %s is %q, want theirs, %q", where, column, got[column], want)
				}
			}
			if a.status == http.StatusFound {
				met++
			}
			for field, typed := range one.saves {
				if got, is := got[field]; is && got != typed[0] {
					t.Errorf("%s: %s is %q, want what was typed, %q", where, field, got, typed[0])
				}
			}
			for column, is := range map[string]string{"email_to": steps.EmailTo, "redirect": steps.Redirect, "webhook_url": steps.WebhookURL, "webhook_format": steps.WebhookFormat} {
				if is != got[column] {
					t.Errorf("%s: by the steps %s is %q, and an older version reads %q", where, column, is, got[column])
				}
			}
		}
		if met == 0 {
			t.Errorf("ACT-AC52 %s was never saved beside the others", one.name)
		}
	}
}

// codeToCopy is the form to copy that a page has, as a browser reads it once it is pasted.
func codeToCopy(t *testing.T, page answer) (all []element, names []string) {
	t.Helper()
	all, _ = readHTML(example.FindString(page.words))
	for _, el := range all {
		if el.has("name") {
			names = append(names, el.attr("name"))
		}
	}
	return all, names
}

// TestTheCodeToCopyFollowsTheFields: a person who pastes it can send it, and a program that fills
// in everything is caught.
func TestTheCodeToCopyFollowsTheFields(t *testing.T) { // ACT-AC26, ACT-R12, ACT-R13
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	const everyField, onlyThese = "Every field is kept, whatever its name.", "Only the fields you chose are kept."
	for i, tc := range []struct {
		what  string
		rules fields.Rules
		trap  string
		names []string
		says  string
	}{
		{"any field", fields.Rules{Any: true}, "_honeypot", []string{"name", "email", "message", "_honeypot"}, everyField},
		{"any field, and another trap", fields.Rules{Any: true}, `web "site" <2>`, []string{"name", "email", "message", `web "site" <2>`}, everyField},
		{"any field, with a list kept beside it", fields.Rules{Any: true, List: []fields.Field{aField("size", fields.Number)}}, "website", []string{"name", "email", "message", "website"}, everyField},
		{"chosen ones", fields.Rules{List: []fields.Field{needed("your_name", fields.Text), aField("Größe", fields.Number), needed("E-mail", fields.Email), aField(`<b>"&`, fields.Long)}}, "website",
			[]string{"your_name", "Größe", "E-mail", `<b>"&`, "website"}, onlyThese},
	} {
		id := fmt.Sprint("f", i)
		if err := s.CreateForm(store.Form{ID: id, Name: "Contact"}); err != nil {
			t.Fatal(err)
		}
		if err := s.SaveFields(id, tc.rules, tc.trap); err != nil {
			t.Fatal(err)
		}
		page := must(t, v.get("/admin/forms/"+id+"/connect"), http.StatusOK)
		code, names := codeToCopy(t, page)
		if !slices.Equal(names, tc.names) {
			t.Errorf("ACT-AC26 with %s the code to copy has the fields %q, want %q", tc.what, names, tc.names)
			continue
		}
		if other := strings.Replace(everyField+onlyThese, tc.says, "", 1); !strings.Contains(page.words, tc.says) || strings.Contains(page.words, other) {
			t.Errorf("ACT-R12 with %s the page does not say %q, or says %q", tc.what, tc.says, other)
		}
		sent, values := url.Values{}, map[fields.Kind]string{fields.Text: "Ada", fields.Email: "ada@example.com", fields.Number: "3", fields.Long: "one\ntwo"}
		for _, el := range code {
			at := slices.IndexFunc(tc.rules.List, func(f fields.Field) bool { return f.Name == el.attr("name") })
			if tc.rules.Any || at < 0 {
				continue
			}
			f := tc.rules.List[at]
			sent.Set(f.Name, values[f.Kind])
			if el.has("required") != f.Required || (el.name == "textarea") != (f.Kind == fields.Long) || (el.attr("type") == "email") != (f.Kind == fields.Email) {
				t.Errorf("ACT-R12 in the code to copy %+v is <%s type=%q>, required %v", f, el.name, el.attr("type"), el.has("required"))
			}
		}
		if tc.rules.Any {
			sent = url.Values{"name": {"Ada"}, "email": {"ada@example.com"}, "message": {"one"}}
		} else if !strings.Contains(example.FindString(page.words), "Your name") {
			t.Errorf("ACT-R12 the code to copy names no field for people: %q", example.FindString(page.words))
		}
		sent.Set(tc.trap, "")
		must(t, newVisitor(t, r).post("/f/"+id, sent), http.StatusFound)
		sent.Set(tc.trap, "x")
		must(t, newVisitor(t, r).post("/f/"+id, sent), http.StatusFound)
		if got, n := lastOf(t, s, "/f/"+id); n != 1 || got.fields[tc.names[0]] != "Ada" {
			t.Errorf("ACT-AC26 with %s, of a person and a program %d messages are kept, the last one %q", tc.what, n, got.fields)
		}
	}
}

// TestTheConnectPageSaysWhetherItWorks: with a message, and with none.
func TestTheConnectPageSaysWhetherItWorks(t *testing.T) { // ACT-AC52, drawn: form.connect.html
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Contact")
	receives := regexp.MustCompile(`(?s)It works\W+receiving.*Last message.*In all\W+(\d+)`)
	if a := must(t, v.get("/admin/forms/f1/connect"), http.StatusOK); receives.MatchString(a.words) {
		t.Errorf("ACT-AC52 a form that never had a message works: %q", mainOf(a).words)
	}
	many(t, s, "f1", 3)
	a := must(t, v.get("/admin/forms/f1/connect"), http.StatusOK)
	if m := receives.FindStringSubmatch(a.words); m == nil || m[1] != "3" {
		t.Errorf("ACT-AC52 with 3 messages the page says %q", mainOf(a).words)
	}
}

// TestASectionThatThereIsNot: an address beside those of the sections is a page that is not there,
// whoever asks, and one that saves nothing takes nothing.
func TestASectionThatThereIsNot(t *testing.T) { // ACT-AC52
	t.Parallel()
	r, s := testRouter(t)
	settled(t, s, "f1")
	v := admin(t, r)
	before := ofTheForm(t, s.DB(), "f1")
	all := url.Values{}
	for _, one := range theSections {
		maps.Copy(all, one.saves)
	}
	for _, path := range []string{"/zz", "/Fields", "/fields/", "/fields/zz", "/basics", "/settings", "/edit/fields", "/%66ields%2f", "/ready-made", "/Freebie", "/freebie/zz"} {
		at := "/admin/forms/f1" + path
		if a := v.get(at); a.status != http.StatusNotFound || !strings.Contains(a.body, "</html>") {
			t.Errorf("ACT-AC52 %s: %d %.200q, want the page that says there is none", at, a.status, a.words)
		}
		if a := v.post(at, all); a.status != http.StatusNotFound {
			t.Errorf("ACT-AC52 %s is sent something: %d, want 404", at, a.status)
		}
	}
	for _, path := range []string{"/connect", "/after"} {
		if a := v.post("/admin/forms/f1"+path, all); a.status != http.StatusNotFound && a.status != http.StatusMethodNotAllowed {
			t.Errorf("ACT-AC52 %s, which saves nothing, is sent something: %d", path, a.status)
		}
	}
	for _, one := range theSections { // whoever is not signed in is told nothing of the form
		at := "/admin/forms/f1" + one.path
		for how, a := range map[string]answer{"asked": newVisitor(t, r).get(at), "sent something": newVisitor(t, r).post(at, all)} {
			if one.saves == nil && how != "asked" {
				continue
			}
			if a.status != http.StatusFound || !strings.HasPrefix(a.to, "/admin/login") || strings.Contains(a.body, "Quote request") {
				t.Errorf("ACT-AC52 %s, %s by whoever is not signed in: %d to %q", at, how, a.status, a.to)
			}
		}
	}
	if after := ofTheForm(t, s.DB(), "f1"); !maps.Equal(after, before) {
		t.Errorf("ACT-AC52 the form is %v, was %v", after, before)
	}
}

// TestAPageFromBeforeTheSectionsSavesNothing: it sends what other sections save now, filled in or
// not. Whoever has it open is never told that it is saved, and nothing of it is.
func TestAPageFromBeforeTheSectionsSavesNothing(t *testing.T) { // ACT-AC52
	t.Parallel()
	const says = "This page was open since before an update. Nothing was saved. Look at each section and save it there."
	r, s := testRouter(t)
	settled(t, s, "f1")
	v := admin(t, r)
	const at = "/admin/forms/f1/edit"
	before := ofTheForm(t, s.DB(), "f1")
	whole := url.Values{"redirect": {"https://new.example/t"}, "webhook_url": {"https://new.example/h"}, "webhook_format": {"discord"}, "spam_threshold": {"4"}}
	var page answer
	for what, sent := range map[string]url.Values{
		"all of it": whole, "all of it, and empty": {"redirect": {""}, "webhook_url": {""}, "webhook_format": {"slack"}, "spam_threshold": {"0"}},
		"where it leads": {"redirect": {"https://new.example/t"}}, "where it leads, empty": {"redirect": {""}},
		"the chat address": {"webhook_url": {"https://new.example/h"}}, "the chat address, empty": {"webhook_url": {""}},
		"how strict": {"spam_threshold": {"4"}}, "how strict, empty": {"spam_threshold": {""}}, "a landing page that is none": {"redirect": {"javascript:alert(1)"}},
	} {
		a := must(t, v.post(at, merged(sent, url.Values{"name": {`Typed "now" <b>`}, "email_to": {"typed@example.com"}})), http.StatusOK)
		if n := strings.Count(a.words, says); n != 1 || strings.Contains(a.words, "Saved.") {
			t.Errorf("ACT-AC52 an old page that sends %s: it says %d times that nothing was saved, want once: %q", what, n, mainOf(a).words)
		}
		if shown := filled(t, a, at); shown.Get("name") != `Typed "now" <b>` || shown.Get("email_to") != "typed@example.com" {
			t.Errorf("ACT-AC52 an old page that sends %s: of what was typed there is %q", what, shown)
		}
		if after := ofTheForm(t, s.DB(), "f1"); !maps.Equal(after, before) {
			t.Errorf("ACT-AC52 an old page that sends %s: the form is %v, was %v", what, after, before)
		}
		if next := must(t, v.get(at), http.StatusOK); strings.Contains(next.words, "Saved.") {
			t.Errorf("ACT-AC52 an old page that sends %s: the next page says that it is saved", what)
		}
		page = a
	}
	if a := v.post("/admin/forms/gone/edit", merged(whole, url.Values{"name": {"x"}})); a.status != http.StatusNotFound {
		t.Errorf("ACT-AC52 an old page of a form that is gone: %d, want 404", a.status)
	}
	// What it is answered with is a page of today, which saves.
	if a := v.post(at, filled(t, page, at)); a.status != http.StatusFound || a.to != at {
		t.Errorf("ACT-AC52 the page after it is saved: %d to %q", a.status, a.to)
	}
	if after := ofTheForm(t, s.DB(), "f1"); after["name"] != `Typed "now" <b>` || after["redirect"] != before["redirect"] || after["spam_threshold"] != before["spam_threshold"] {
		t.Errorf("ACT-AC52 the page after it saves %v, want the name and the address alone", after)
	}
}
