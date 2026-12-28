package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// TestWhereAVisitorLands: on the page that a step shows, as long as there is one that is on.
func TestWhereAVisitorLands(t *testing.T) { // ACT-AC3, form.action.page, form.connect.nopage
	t.Parallel()
	const own, other = "https://shop.example/thanks", "https://shop.example/other?a=1"
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	page := kindNamed("page")
	leads := func(what, want, asked string) {
		t.Helper()
		for ask, want := range map[string]string{"": want, other: asked} {
			form := url.Values{"message": {"Hello"}}
			if ask != "" {
				form.Set("_redirect", ask)
			}
			a := newVisitor(t, r).post("/f/f1", form)
			if a.status != http.StatusFound || want == "/success" && !strings.HasSuffix(a.to, "/success") || want != "/success" && a.to != want {
				t.Errorf("ACT-AC3 %s, with the choice %q of the form: %d, to %q, want %q", what, ask, a.status, a.to, want)
			}
		}
	}
	picks := func(open answer, choice, to string) answer {
		t.Helper()
		path, form := v.chooses(open, saveAction, choice, typing{page.field: to})
		return v.lands(v.post(path, form))
	}
	leads("nothing is set", "/success", "/success")
	picks(v.adds("f1", page), landsOwn, own)
	leads("a page of another site", own, other)

	list := v.theList("f1")
	v.lands(v.turns(list, v.stepAt(list, 1)))
	leads("the step is off", "/success", "/success")
	list = v.theList("f1")
	v.lands(v.turns(list, v.stepAt(list, 1)))
	leads("the step is on again", own, other)

	done := picks(v.opensStep("f1", 1), landsOurs, "")
	if !strings.Contains(notices(done), "Saved.") {
		t.Errorf("form.action.page our page is chosen, and the page says %q", notices(done))
	}
	leads("our page is chosen", "/success", "/success")
	if all := listOf(v.theList("f1")); len(all) == 1 {
		picks(v.opensStep("f1", 1), landsOwn, "/thanks")
	} else { // whether our page is a step that stays in the list, nobody has drawn
		picks(v.adds("f1", page), landsOwn, "/thanks")
	}
	leads("a path", "/thanks", "/success")
	all, err := s.Steps("f1")
	if err != nil || len(all) != 1 {
		t.Fatalf("ACT-AC2 there are %+v, %v; want one page", all, err)
	}
	if err := s.RemoveStep(all[0].ID); err != nil {
		t.Fatal(err)
	}
	leads("the step is removed", "/success", "/success")
}

// TestTheCodeSaysWhereVisitorsLand while no page of their own is set, and leads to where one is.
func TestTheCodeSaysWhereVisitorsLand(t *testing.T) { // ACT-AC1, form.connect.nopage
	t.Parallel()
	const none = "Visitors land on our thank-you page. To send them to a page of your own, set it first."
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	page := plainly(v.at("/forms/f1/connect"))
	page.saysAll(t, "form.connect.nopage", none)
	to := must(t, v.get(page.link(t, "Set a page")), http.StatusOK)
	if stands(t, to, "Address"); !strings.Contains(to.words, landsOurs) {
		t.Errorf("form.connect.nopage \"Set a page\" leads to %s: %.300q", to.path, mainOf(to).words)
	}
	id := ofSteps(t, s, "f1", "-page https://shop.example/thanks")[0]
	page = plainly(v.at("/forms/f1/connect")) // off: they land on ours
	page.saysAll(t, "form.connect.nopage", none)
	to = must(t, v.get(page.link(t, "Set a page")), http.StatusOK)
	if got, _ := stands(t, to, "Address"); got != "https://shop.example/thanks" {
		t.Errorf("form.connect.nopage with a page that is off \"Set a page\" leads to %s, with %q in the field", to.path, got)
	}
	list := v.theList("f1")
	v.lands(v.turns(list, v.stepAt(list, 1)))
	page = plainly(v.at("/forms/f1/connect"))
	if strings.Contains(page.words, none) || !strings.Contains(page.words, "https://shop.example/thanks") {
		t.Errorf("form.connect.nopage with the page %s the page of the code says %q", id, mainOf(page).words)
	}
}
