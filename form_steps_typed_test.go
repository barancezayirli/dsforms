package main

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/leadsto"
	"github.com/barancezayirli/formward/internal/store"
)

// What is typed on the page of a step (T34 of phase 4; ACT-AC3, form.action.errors). An address
// inside our network is refused on hosted alone: hosted_form_steps_test.go.

// wrongAddresses are what can't be saved as the address of Slack, Discord or a webhook, by what is
// wrong with them, with the reason where one is drawn.
var wrongAddresses = map[string]struct{ typed, says string }{
	"nothing":             {"", ""},
	"blanks":              {" \t\u00a0 ", ""},
	"no scheme":           {"hooks.example.com", startHTTPS},
	"no scheme, a path":   {"hooks.example.com/services/zz?a=1", startHTTPS},
	"another scheme":      {"ftp://hooks.example.com/zz", ""},
	"a script":            {"javascript:alert(1)//https://hooks.example.com", ""},
	"no server":           {"https://", ""},
	"no server, a path":   {"https:///services/zz", ""},
	"no server, a port":   {"https://:443/zz", ""},
	"a path of this site": {"/services/zz", ""},
	"of any scheme":       {"//hooks.example.com/zz", ""},
	"one that is broken":  {"https://hooks.example.com:zz/%", ""},
	"a line break inside": {"https://hooks.example.com/a\r\nX-Header: b", ""},
}

// wrongPages are what can't be saved as the page where a visitor lands.
var wrongPages = map[string]string{
	"nothing": "", "blanks": "  ", "no scheme": "shop.example/thanks", "a script": "javascript:alert(1)", "of any scheme": "//shop.example/thanks",
	"no server": "https://", "another scheme": "ftp://shop.example/thanks",
}

// saysWhatIsWrong looks at the page after a mistake: its own error at the field, what was typed
// still there, and nothing of it beside the field.
func saysWhatIsWrong(t *testing.T, where string, a answer, field, typed, says string) {
	t.Helper()
	if a.status != http.StatusOK || a.to != "" {
		t.Errorf("ACT-AC3 %s: %d, to %q; want the page with what was typed", where, a.status, a.to)
		return
	}
	got, wrong := stands(t, a, field)
	if browserTakes(got) != browserTakes(typed) {
		t.Errorf("ACT-AC3 %s: in the field stands %q, want what was typed, %q", where, got, typed)
	}
	if why := reasonAt(a); !wrong || why == "" || says != "" && !strings.HasPrefix(why, says) {
		t.Errorf("ACT-AC3 %s: marked as wrong: %v, with the reason %q; want %q", where, wrong, why, says)
	}
	if n := strings.Count(a.body, `aria-invalid="true"`); n != 1 {
		t.Errorf("ACT-AC3 %s: %d fields are marked as wrong, want one", where, n)
	}
	notSaid(t, "ACT-AC3", where, notices(a), "Saved.", cameThrough)
	if name := a.buttonOf(saveAction).fields[field]; len(typed) > 12 && strings.Contains(beside(a, name), typed) {
		t.Errorf("GRD-AC26 %s: what was typed stands beside the field", where)
	}
}

// browserTakes is a text as a field of one line shows it: without line breaks, and with a sign in
// the place of what no page can hold.
func browserTakes(s string) string {
	return strings.NewReplacer("\r", "", "\n", "", "\x00", "\uFFFD").Replace(s)
}

// TestAMistakeIsSaidAtItsField, of a new step and of one that is there, saved and tested alike.
// Nothing is saved, and nothing is sent.
func TestAMistakeIsSaidAtItsField(t *testing.T) { // ACT-AC3, ACT-R3, form.action.errors
	t.Parallel()
	v, s, server, at := aChat(t)
	aForm(t, s, "new", "Quote request")
	aForm(t, s, "there", "Quote request")
	kinds := typedKinds()[1:4]
	for _, kind := range kinds {
		ofSteps(t, s, "there", string(kind.kind)+" "+at+"/"+string(kind.kind))
	}
	before := flow(t, s, "there")
	for i, kind := range kinds {
		for page, a := range map[string]answer{"a new step": v.adds("new", kind), "a step that is there": v.opensStep("there", i+1)} {
			for _, button := range []string{saveAction, sendATest} {
				for what, wrong := range wrongAddresses {
					where := page + ", " + string(kind.kind) + ", " + button + ", " + what
					saysWhatIsWrong(t, where, v.press(a, button, typing{kind.field: wrong.typed}), kind.field, wrong.typed, wrong.says)
					if now := flow(t, s, "there"); now != before || flow(t, s, "new") != "" {
						t.Fatalf("ACT-AC3 %s: saved is %q and %q", where, now, flow(t, s, "new"))
					}
				}
			}
		}
	}
	if sent := server.got(); len(sent) != 0 {
		t.Errorf("ACT-R3 with a mistake this is sent: %q", sent)
	}
}

// TestAPageToLandOnIsOne: a path of this site, or a page of another.
func TestAPageToLandOnIsOne(t *testing.T) { // ACT-AC3, ORG-AC29, form.action.page
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	page := kindNamed(store.StepPage)
	open := v.adds("f1", page)
	wrong := map[string]string{}
	for what, to := range wrongPages {
		wrong[what] = to
	}
	for _, to := range slices.Concat(leadsto.Elsewhere, leadsto.Unplain) {
		if to != "https://evil.example/" && to == strings.TrimSpace(to) { // an owner may have a page on any site, and blanks at the ends are cut
			wrong[to] = to
		}
	}
	for what, to := range wrong {
		path, form := v.chooses(open, saveAction, landsOwn, typing{page.field: to})
		saysWhatIsWrong(t, "a page, "+what, v.post(path, form), page.field, to, "")
		if got := flow(t, s, "f1"); got != "" {
			t.Fatalf("ACT-AC3 %q is saved as the page to land on: %q", to, got)
		}
	}
	for i, to := range []string{"/thanks", "https://shop.example/thanks", "http://shop.example/thanks?a=1&b=<2>#c"} {
		id := fmt.Sprint("good", i)
		aForm(t, s, id, "Quote request")
		path, form := v.chooses(v.adds(id, page), saveAction, landsOwn, typing{page.field: " " + to + " "})
		v.lands(v.post(path, form))
		if got := flow(t, s, id); got != "page "+to {
			t.Errorf("ACT-AC3 with %q the steps are %q", to, got)
		}
	}
}

// TestAnEmailStepWritesToOneAddress, judged as the field in Basics is, on an install and on the
// service. Without an address there is no such step.
func TestAnEmailStepWritesToOneAddress(t *testing.T) { // ACT-AC3, PAY-AC39, form.action.email
	t.Parallel()
	mail := kindNamed(store.StepEmail)
	for where, o := range notifyPlaces(t) {
		o.in(func(s *store.Store) {
			aForm(t, s, "zz-refuses", "Refuses")
		})
		o.refuses["nothing"], o.refuses["blanks"] = "", " \t "
		open := o.v.adds("zz-refuses", mail)
		for what, typed := range o.refuses {
			says := addressWrong(typed)["email_to"]
			if strings.TrimSpace(typed) == "" {
				says = "" // nobody wrote it down
			}
			saysWhatIsWrong(t, where+", "+what, o.v.press(open, saveAction, typing{mail.field: typed}), mail.field, typed, says)
		}
		o.in(func(s *store.Store) {
			if got := flow(t, s, "zz-refuses"); got != "" {
				t.Errorf("ACT-AC3 %s: these are saved: %q", where, got)
			}
			ofSteps(t, s, "zz-refuses", "email old@x.example")
		})
		for typed, want := range o.takes {
			if want == "" {
				continue
			}
			o.v.lands(o.v.press(o.v.opensStep("zz-refuses", 1), saveAction, typing{mail.field: typed}))
			o.in(func(s *store.Store) {
				if got := flow(t, s, "zz-refuses"); got != "email "+want {
					t.Errorf("ACT-AC3 %s: with %q the steps are %q, want %q", where, typed, got, want)
				}
			})
			for _, el := range o.v.opensStep("zz-refuses", 1).elements { // a browser sends no form with a field it calls wrong
				if el.name == "input" && el.attr("value") == want && el.attr("type") == "email" && !aBrowserTakes.MatchString(want) {
					t.Errorf("PAY-AC39 %s: %q stands in a field of the type email, and nobody can save the page", where, want)
				}
			}
		}
	}
}

// TestWhatIsTakenAsAnAddress: whoever takes the format of Slack, on any server.
func TestWhatIsTakenAsAnAddress(t *testing.T) { // ACT-AC3
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	for i, typed := range []string{"https://chat.boxworks.example/hooks/zz1?a=1&b=2", "http://localhost:3000/hooks/zz2", "https://10.0.0.5/zz3", "HTTPS://Chat.Example/ZZ4", "https://chät.example/zz5"} {
		done := v.lands(v.press(v.adds("f1", kindNamed(store.StepSlack)), saveAction, typing{"Webhook address": " " + typed + "\t"}))
		all, err := s.Steps("f1")
		if err != nil || len(all) != i+1 || all[i].Kind != store.StepSlack || all[i].Target != typed || !strings.Contains(notices(done), "Saved.") {
			t.Fatalf("ACT-AC3 %q is typed, and the steps are %+v (%v); the page says %q", typed, all, err, notices(done))
		}
	}
}

// noSteps makes every change of the steps fail. What is stored can still be read.
func noSteps(t *testing.T, s *store.Store) {
	t.Helper()
	for _, does := range []string{"INSERT", "UPDATE", "DELETE"} {
		if _, err := s.DB().Exec("CREATE TRIGGER no_" + does + " BEFORE " + does + " ON steps BEGIN SELECT RAISE(ABORT, 'zz-disk'); END"); err != nil {
			t.Fatal(err)
		}
	}
}

// TestWhatWasNotSavedIsSaidAndKept: the disk fails, or any query of the page does.
func TestWhatWasNotSavedIsSaidAndKept(t *testing.T) { // ACT-R3, GRD-AC26, GRD-D22
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	hook := kindNamed(store.StepWebhook)
	ofSteps(t, s, "f1", "webhook https://old.example/zz-old", "email a@example.com")
	const mine = "https://new.example/zz?a=<1>"
	pages := map[string]answer{"a new step": v.adds("f1", hook), "a step that is there": v.opensStep("f1", 1)}
	list := v.theList("f1")
	before := flow(t, s, "f1")
	again := func() {
		for _, does := range []string{"DELETE FROM steps", "INSERT INTO steps SELECT * FROM kept"} {
			if _, err := s.DB().Exec(does); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := s.DB().Exec("CREATE TABLE kept AS SELECT * FROM steps"); err != nil {
		t.Fatal(err)
	}
	q := watchQueries(t, s)
	for what, page := range pages {
		q.eachRefused(v, func() answer { return v.press(page, saveAction, typing{hook.field: mine}) }, func(where string, a answer) {
			saved := false
			q.Unwatched(func() {
				if saved = flow(t, s, "f1") != before; saved {
					again()
				}
			})
			switch {
			case saved && a.to == "" || !saved && a.to != "":
				t.Errorf("GRD-AC26 %s, %s: saved: %v, and it is answered %d, to %q", what, where, saved, a.status, a.to)
			case saved:
			case a.buttonOf(saveAction) == nil:
				inTheLook(t, "GRD-AC26 "+what+", "+where, a, http.StatusInternalServerError, "Something went wrong")
			default:
				if got, _ := stands(t, a, hook.field); got != mine || a.status < 500 {
					t.Errorf("GRD-AC26 %s, %s: %d, and in the field stands %q, want %q", what, where, a.status, got, mine)
				}
			}
			showsNoPart(t, "GRD-AC26", where, a.body, "zz-disk")
		})
		again()
	}
	for what, press := range map[string]func() answer{
		"switched": func() answer { return v.turns(list, v.stepAt(list, 1)) },
		"moved":    func() answer { return v.presses(list, v.stepAt(list, 1), "Move down") },
		"removed":  func() answer { return v.removesStep(pages["a step that is there"]) },
	} {
		noSteps(t, s)
		a := v.lands(press())
		if says := notices(a); flow(t, s, "f1") != before || strings.Contains(says, "Saved.") || says == "" && a.status < 500 {
			t.Errorf("GRD-AC26 the disk fails while a step is %s: %d, and the page says %q", what, a.status, says)
		}
		if _, err := s.DB().Exec("DROP TRIGGER no_INSERT; DROP TRIGGER no_UPDATE; DROP TRIGGER no_DELETE"); err != nil {
			t.Fatal(err)
		}
	}
}

// TestAPageOfAStepIsWholeOrSaysThatItIsNot, with any query refused.
func TestAPageOfAStepIsWholeOrSaysThatItIsNot(t *testing.T) { // ACT-AC1, GRD-D22
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	ids := ofSteps(t, s, "f1", "webhook https://old.example/zz-old", "page /thanks")
	q := watchQueries(t, s)
	for _, path := range []string{"/new", "/new/webhook", "/" + ids[0], "/" + ids[1]} {
		at, whole := "/admin/forms/f1/after"+path, ""
		q.Unwatched(func() { whole = mainOf(must(t, v.get(at), http.StatusOK)).words })
		q.eachRefused(v, func() answer { return v.get(at) }, func(where string, a answer) {
			if a.status != http.StatusOK {
				inTheLook(t, "ACT-AC1 "+where, a, http.StatusInternalServerError, "Something went wrong")
			} else if !strings.Contains(a.words, notAll) && !cantBeRead.MatchString(a.words) && mainOf(a).words != whole {
				t.Errorf("GRD-D22 %s: something else stands there, and nothing says that it could not be read: %.400q, was %.400q", where, mainOf(a).words, whole)
			}
		})
	}
}
