package main

import (
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
)

// A form's settings after a mistake, after a save that failed, and before the
// form is deleted (lead, 2026-12-21, on the review of T7).

// noSaves makes every change of a form, or of a waitlist, fail. What is stored
// can still be read.
func noSaves(t *testing.T, s *store.Store) {
	t.Helper()
	for _, table := range []string{"forms", "waitlists"} {
		if _, err := s.DB().Exec("CREATE TRIGGER no_" + table + " BEFORE UPDATE ON " + table + " BEGIN SELECT RAISE(ABORT, 'zz-disk'); END"); err != nil {
			t.Fatal(err)
		}
	}
}

const triesSaved = "This tries the saved address."

// canTry says whether the page has a button that tries the chat address, and
// fails unless the sentence beside it is there exactly when the button is.
func canTry(t *testing.T, where string, a answer) bool {
	t.Helper()
	button := slices.ContainsFunc(a.elements, func(el element) bool {
		return el.name == "form" && strings.HasSuffix(el.attr("action"), "/test-webhook")
	})
	if n := strings.Count(a.words, triesSaved); (n == 1) != button || n > 1 {
		t.Errorf("GRD-AC26 %s: a button that tries the address: %v, and %q is there %d times", where, button, triesSaved, n)
	}
	return button
}

func TestTheChatAddressIsTriedOnlyWhileItIsTheSavedOne(t *testing.T) { // GRD-AC26, GRD-R13
	t.Parallel()
	const settings, kept, other = "/admin/forms/f1/after", "https://hooks.example/kept", "https://hooks.example/other"
	for _, tt := range []struct {
		name, saved, typed string
		mistake, fails     bool
	}{
		{"another address, with a mistake elsewhere", kept, other, true, false},
		{"an address that can't be saved", kept, "ftp://hooks.example/x", false, false},
		{"no address, with a mistake elsewhere", kept, "", true, false},
		{"a first address, with a mistake elsewhere", "", other, true, false},
		{"another address, and saving fails", kept, other, false, true},
		{"a first address, and saving fails", "", other, false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r, s := testRouter(t)
			if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact", WebhookURL: tt.saved, WebhookFormat: "slack"}); err != nil {
				t.Fatal(err)
			}
			v := admin(t, r)
			if has := canTry(t, "opened", must(t, v.get(settings), 200)); has != (tt.saved != "") {
				t.Errorf("GRD-AC26 the saved address is %q, and there is a button that tries it: %v", tt.saved, has)
			}
			if tt.fails {
				noSaves(t, s)
			}
			sent := url.Values{"webhook_url": {tt.typed}, "webhook_format": {"slack"}}
			if tt.mistake {
				sent.Set("redirect", "shop.example/thanks")
			}
			a := v.post(settings, sent)
			sameFields(t, "GRD-AC26 still on the page", filled(t, a, settings), sent)
			if canTry(t, tt.name, a) {
				t.Errorf("GRD-AC26 the page shows %q, and its button tries %q", tt.typed, tt.saved)
			}
		})
	}
	t.Run("another address, saved", func(t *testing.T) {
		t.Parallel()
		r, s := testRouter(t)
		if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact", WebhookURL: kept, WebhookFormat: "slack"}); err != nil {
			t.Fatal(err)
		}
		v := admin(t, r)
		a := must(t, v.post(settings, url.Values{"webhook_url": {other}, "webhook_format": {"slack"}}), 302)
		if !canTry(t, "saved", must(t, v.get(a.to), 200)) {
			t.Error("GRD-AC26 a new address is saved, and no button tries it")
		}
	})
}

func TestAMistakeIsStillSaidWhenTheDatabaseFails(t *testing.T) { // GRD-AC26, GRD-D22
	t.Parallel()
	r, s := testRouter(t)
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact", SpamThreshold: 9}); err != nil {
		t.Fatal(err)
	}
	before := onlyForm(t, s)
	sent := typed()
	sent.Set("spam_threshold", "4")
	sent.Set("redirect", "javascript:alert(1)")
	const at = "/admin/forms/f1/after"
	sent = inSections("f1", sent)[at]
	v := admin(t, r)
	watchQueries(t, s).eachRefused(v, func() answer { return v.post(at, sent) }, func(where string, a answer) {
		if a.status != 200 || a.to != "" || !strings.Contains(a.body, "</html>") || strings.Contains(a.words, "Something went wrong") {
			t.Errorf("GRD-AC26 %s: %d, to %q: %.200q, want the page with what was typed", where, a.status, a.to, a.words)
			return
		}
		saysWhy(t, "GRD-AC26 "+where, a, map[string]string{"redirect": "Redirect must be a full http(s) URL or a path starting with /."})
		sameFields(t, "GRD-AC26 "+where, filled(t, a, at), sent)
		if !strings.Contains(a.words, notAll) {
			t.Errorf("GRD-D22 %s: no warning", where)
		}
		if strings.Contains(beside(a, "redirect"), "javascript:alert") {
			t.Errorf("GRD-AC26 %s: a refused address stands beside its field", where)
		}
	})
	if after := onlyForm(t, s); after != before {
		t.Errorf("GRD-AC26 the form is %+v now, was %+v", after, before)
	}
}

func TestAfterASaveThatDidNotWorkOnlyTheFieldsShowWhatWasTyped(t *testing.T) { // GRD-AC26
	t.Parallel()
	const name, landing = "Spring open day", "https://old.example/thanks"
	for _, tt := range []struct {
		what, typedLanding string
		status             int
	}{
		{"rejected", "javascript:zztyped", 200},
		{"failed", "https://zztyped.example/thanks", 500},
	} {
		t.Run(tt.what, func(t *testing.T) {
			t.Parallel()
			r, s := testRouter(t)
			if err := s.CreateForm(store.Form{ID: "f1", Name: name, Redirect: landing}); err != nil {
				t.Fatal(err)
			}
			if tt.what == "failed" {
				noSaves(t, s)
			}
			sent := url.Values{"name": {"zztyped name"}, "email_to": {"zztyped@example.com"}, "redirect": {tt.typedLanding}, "webhook_url": {"https://zztyped.example/hook"}, "webhook_format": {"slack"}}
			v := admin(t, r)
			for at, sent := range inSections("f1", sent) {
				if tt.what == "rejected" && !sent.Has("redirect") {
					continue // nothing is wrong there
				}
				a := must(t, v.post(at, sent), tt.status)
				sameFields(t, "GRD-AC26 still on the page", filled(t, a, at), sent)
				for _, line := range strings.Split(beside(a, slices.Collect(maps.Keys(sent))...), "\n") {
					if at := strings.Index(line, "zztyped"); at >= 0 {
						t.Errorf("GRD-AC26 %s: what was typed stands beside the fields: %q", tt.what, line[max(0, at-60):min(len(line), at+40)])
					}
				}
				_, heading, _ := strings.Cut(a.body, "<h1")
				if _, words := readHTML("<h1" + heading); !strings.HasPrefix(words, name) {
					t.Errorf("GRD-AC26 %s: the heading is %.60q, want %q", tt.what, words, name)
				}
			}
			if code := example.FindString(must(t, v.get("/admin/forms/f1/connect"), 200).words); !strings.Contains(code, "/f/f1") || !strings.Contains(code, landing) {
				t.Errorf("GRD-AC26 %s: the example code is not the saved form's: %q", tt.what, code)
			}
		})
	}
}

func TestAFailedSaveKeepsThePickedFormatWithoutAnAddress(t *testing.T) { // GRD-AC26 (lead, 2026-12-21)
	t.Parallel()
	for _, format := range []string{"generic", "slack", "discord"} {
		r, s := testRouter(t)
		if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact"}); err != nil {
			t.Fatal(err)
		}
		noSaves(t, s)
		sent := url.Values{"name": {"  Contact  "}, "email_to": {"new@example.com"}, "redirect": {"/thanks"}, "webhook_url": {""}, "webhook_format": {format}, "spam_threshold": {"4"}}
		v := admin(t, r)
		for at, sent := range inSections("f1", sent) {
			sameFields(t, "GRD-AC26 still on the page", filled(t, must(t, v.post(at, sent), 500), at), sent)
		}
	}
}

// The same shape elsewhere: a waitlist's settings show its name and code too.
func TestAfterAMistakeAWaitlistsSettingsShowWhatIsSaved(t *testing.T) { // T7, decided for forms on 2026-12-21
	t.Parallel()
	r, s := testRouter(t)
	const name, landing = "Launch list", "https://old.example/joined"
	if err := s.CreateWaitlist(store.Waitlist{ID: "w1", Name: name, Redirect: landing}); err != nil {
		t.Fatal(err)
	}
	sent := url.Values{"name": {"zztyped name"}, "redirect": {"javascript:zztyped"}, "confirm_subject": {"zztyped subject"}, "confirm_body": {"zztyped body"}}
	a := must(t, admin(t, r).post("/admin/waitlists/w1/edit", sent), 200)
	sameFields(t, "still on the page", filled(t, a, "/admin/waitlists/w1/edit"), sent)
	if strings.Contains(beside(a, slices.Collect(maps.Keys(sent))...), "zztyped") {
		t.Error("what was typed and refused stands beside the fields, in the heading or in the code to copy")
	}
	if !strings.Contains(a.words, name) || !strings.Contains(a.words, `name="_redirect" value="`+landing+`"`) {
		t.Errorf("the page does not show the saved name and code: %.900q", a.words)
	}
}

func TestAllMistakesAreSaidAtOnce(t *testing.T) { // GRD-AC26
	t.Parallel()
	mistakes := []struct{ field, value, says string }{
		{"name", "   ", "Form name is required."},
		{"email_to", "a@x.example,b@x.example", oneAddress},
		{"redirect", "shop.example/thanks", "Redirect must be a full http(s) URL or a path starting with /."},
		{"webhook_url", "ftp://hooks.example/x", "Webhook URL must use http or https."},
	}
	r, s := testRouter(t)
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact"}); err != nil {
		t.Fatal(err)
	}
	before := onlyForm(t, s)
	v := admin(t, r)
	pages := inSections("f1", typed())
	pages["/admin/forms/new"] = typed()
	for path, fields := range pages {
		for which := 1; which < 1<<len(mistakes); which++ {
			sent, wrong := maps.Clone(fields), map[string]string{}
			for i, m := range mistakes {
				if which&(1<<i) != 0 && fields.Has(m.field) {
					sent.Set(m.field, m.value)
					wrong[m.field] = m.says
				}
			}
			if len(wrong) == 0 {
				continue // they are in another section
			}
			where := fmt.Sprintf("GRD-AC26 %s with mistakes in %v", path, slices.Sorted(maps.Keys(wrong)))
			a := must(t, v.post(path, sent), 200)
			saysWhy(t, where, a, wrong)
			sameFields(t, where+", still on the page", filled(t, a, path), kept(sent))
			// The mark of a mistake is the picture's, a circle, and it is on the page to be drawn.
			if n := strings.Count(a.body, `href="#ph-warning-circle"`); n != len(wrong) || !strings.Contains(a.body, `id="ph-warning-circle"`) {
				t.Errorf("%s: %d circled marks, want %d, and the icon itself: %v", where, n, len(wrong), strings.Contains(a.body, `id="ph-warning-circle"`))
			}
		}
	}
	if after := onlyForm(t, s); after != before {
		t.Errorf("GRD-AC26 the form is %+v now, was %+v", after, before)
	}
}

func TestAllMistakesOfAWaitlistAreSaidAtOnce(t *testing.T) { // T7, decided for forms on 2026-12-21
	t.Parallel()
	r, s := testRouter(t)
	if err := s.CreateWaitlist(store.Waitlist{ID: "w1", Name: "Launch"}); err != nil {
		t.Fatal(err)
	}
	v := admin(t, r)
	for _, path := range []string{"/admin/waitlists/new", "/admin/waitlists/w1/edit"} {
		a := must(t, v.post(path, url.Values{"name": {""}, "redirect": {"shop.example/thanks"}}), 200)
		saysWhy(t, path+" with two mistakes", a, map[string]string{"name": typeAName, "redirect": badRedirect})
	}
}

func TestSavedAndNotSavedStandAboveTheHeading(t *testing.T) { // GRD-AC26
	t.Parallel()
	r, s := testRouter(t)
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact"}); err != nil {
		t.Fatal(err)
	}
	v := admin(t, r)
	above := func(a answer, says string) {
		t.Helper()
		_, main, _ := strings.Cut(a.body, "<main")
		before, _, found := strings.Cut(main, "<h1")
		if _, words := readHTML("<main" + before); !found || !strings.Contains(words, says) {
			t.Errorf("GRD-AC26 %q does not stand above the heading: %q", says, words)
		}
	}
	const at = "/admin/forms/f1/edit"
	its := inSections("f1", typed())[at]
	a := must(t, v.post(at, its), 302)
	above(must(t, v.get(a.to), 200), "Saved.")
	noSaves(t, s)
	above(v.post(at, its), notSaved)
}

// asked is the question before a form is deleted: whether it has this title, and
// its text.
func asked(a answer, id, title string) (hasTitle bool, text string) {
	is, text := questionBefore(a, "/admin/forms/"+id+"/delete")
	return is == title, text
}

func TestDeletingAFormSaysWhatGoesWithIt(t *testing.T) { // GRD-AC26, form.settings, delete confirm
	t.Parallel()
	const end = " with it, and the address stops working. This cannot be undone."
	r, s := testRouter(t)
	made := fillAmounts(t, s)
	const odd = `Contact "us" <b>now</b>`
	if err := s.CreateForm(store.Form{ID: "one", Name: odd}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TakeHeldSubmission(store.Submission{ID: "alone", FormID: "one", RawData: `{"name":"A seller"}`, CreatedAt: time.Now()}, 6, 6,
		[]store.SpamSignal{{Check: screen.CheckMarkup, Weight: 6}}, store.NoLimit()); err != nil {
		t.Fatal(err)
	}
	v := admin(t, r)
	for _, tt := range []struct{ id, title, text string }{
		{made.busy, "Delete Busy?", "Its 75 submissions go" + end}, // 60 in the inbox and 15 held
		{made.quiet, "Delete Quiet?", "Its 10 submissions go" + end},
		{"one", "Delete " + odd + "?", "Its 1 submission goes" + end},
	} {
		title, text := asked(must(t, v.get("/admin/forms/"+tt.id+"/edit"), 200), tt.id, tt.title)
		if !title || text != tt.text {
			t.Errorf("GRD-AC26 before %s is deleted it is asked %q, with the title %q: %v; want %q", tt.id, text, tt.title, title, tt.text)
		}
	}

	path, unknown := "/admin/forms/"+made.busy+"/edit", false
	watchQueries(t, s).eachRefused(v, func() answer { return v.get(path) }, func(where string, a answer) {
		if a.status != 200 {
			return
		}
		switch title, text := asked(a, made.busy, "Delete Busy?"); {
		case !title:
			t.Errorf("GRD-AC26 %s: the question has no title", where)
		case text == "Its submissions go"+end:
			unknown = true
		case text != "Its 75 submissions go"+end:
			t.Errorf("GRD-D22 %s: it is asked %q", where, text)
		}
	})
	if !unknown {
		t.Error("GRD-D22 the number of submissions was always there, whichever query failed")
	}
}

func TestPercentagesOfRealMessagesAreRoundedDown(t *testing.T) { // GRD-R16
	t.Parallel()
	r, s := testRouter(t)
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact"}); err != nil {
		t.Fatal(err)
	}
	// 71 accepted and 29 held in 30 days: 29% is held. With 29 older ones that
	// were read, 29 of 100 received are read.
	for i := range 129 {
		m := store.Submission{ID: fmt.Sprintf("m%d", i), FormID: "f1", RawData: `{"name":"Jane"}`, CreatedAt: time.Now().AddDate(0, 0, -3)}
		var err error
		switch {
		case i < 71:
			_, err = s.TakeSubmission(m, store.NoLimit())
		case i < 100:
			_, err = s.TakeHeldSubmission(m, 6, 6, []store.SpamSignal{{Check: screen.CheckMarkup, Weight: 6}}, store.NoLimit())
		default:
			m.CreatedAt = time.Now().AddDate(0, 0, -200)
			if _, err = s.TakeSubmission(m, store.NoLimit()); err == nil {
				err = s.MarkRead(m.ID)
			}
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	v := admin(t, r)
	home := must(t, v.get("/admin"), 200)
	if got := readOverview(t, home, 30)["share held"]; got != "29%" {
		t.Errorf("GRD-R16 of 100 messages 29 are held, and Overview shows %q", got)
	}
	if !strings.Contains(home.words, "Contact 100 29 71 29%") {
		t.Error("GRD-R16 of 100 messages 29 are read, and By form does not show 29%")
	}
	if !strings.Contains(must(t, v.get("/admin/quarantine"), 200).words, " 29% of traffic") {
		t.Error("GRD-R16 of 100 messages 29 are held, and the quarantine page does not show 29%")
	}
}
