package main

import (
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
)

// Letting an app into one organization (T11 of phase 2): the page, what it grants, and what it
// never does. The driver is in hosted_apps_test.go.

// TestAnAppAsksInTheOrganizationThatWasUsedLast: from a browser in which nobody is signed in
// to an agent that sees one organization.
func TestAnAppAsksInTheOrganizationThatWasUsedLast(t *testing.T) { // ORG-AC15, settings.approve.4
	t.Parallel()
	h := theService(t, withApps)
	// By name is not by when she joined, and capitals make no difference.
	if err := h.main.RenameOrganization(h.box, "aardvark zz-box"); err != nil {
		t.Fatal(err)
	}
	if err := h.main.SetLastUsed(h.acme, h.mia.ID); err != nil {
		t.Fatal(err)
	}
	a, mia := h.app("Assistant"), h.browser()
	asked := must(t, mia.get(a.question), http.StatusFound)
	if want := "/admin/login?next=" + url.QueryEscape(a.question); asked.to != want {
		t.Fatalf("ORG-AC15 signed out she is sent to %q, want %q", asked.to, want)
	}
	// A wrong password loses nothing of the question.
	in := mia.lands(mia.press(mia.lands(asked), "Sign in", typing{"Email": h.mia.Username, "Password": "a wrong one, twice"}))
	back := mia.press(in, "Sign in", typing{"Email": h.mia.Username, "Password": theirPassphrase})
	if back.to != a.question {
		t.Fatalf("ORG-AC15 signed in she goes to %q, want the question again, %q", back.to, a.question)
	}
	page := must(t, mia.get(back.to), http.StatusOK)
	page.saysAll(t, "ORG-AC15", "Let Assistant in?", "It acts as "+h.mia.Username+".", "After this you go back to 127.0.0.1:9.", onlyThisOne,
		"You can disconnect it at any time in API tokens.")
	page.saysNone(t, "ORG-AC15", "self-hosted")
	c := page.organizations(t)
	if want := []string{"aardvark zz-box", "Acme zz-acme"}; !slices.Equal(c.names, want) || c.chosen != want[1] {
		t.Errorf("ORG-AC15 she can choose %q, and %q is chosen; want hers by name, %q, and the one used last", c.names, c.chosen, want)
	}
	if at := []int{strings.Index(page.words, "Organization"), strings.Index(page.words, onlyThisOne), strings.Index(page.words, "What it may do"), strings.Index(page.words, "Which forms"), strings.Index(page.words, "Allow")}; at[0] < 0 || !slices.IsSorted(at) {
		t.Errorf("ORG-AC15 the parts of the page stand at %v, want the organization above the rights", at)
	}
	if !strings.Contains(page.words, "Quotes zz-acme") || strings.Contains(page.words, "Quotes zz-box") {
		t.Errorf("ORG-AC15 of the forms it shows %.900s; want those of the one that is chosen", page.words)
	}
	if got := page.header.Get("Cache-Control"); !strings.Contains(got, "no-store") {
		t.Errorf("ORG-AC15 the page is sent with Cache-Control %q", got)
	}

	// The other one, without a script: the same question once more, and nothing is granted.
	before := h.granted()
	other := mia.shows(page, "aardvark zz-box")
	if !strings.Contains(other.words, "Quotes zz-box") || strings.Contains(other.words, "Quotes zz-acme") {
		t.Errorf("ORG-AC15 the other was chosen, and of the forms it shows %.900s", other.words)
	}
	if after := h.granted(); after != before {
		t.Errorf("ORG-AC15 looking at the forms of another granted\n%s\nand there was\n%s", after, before)
	}
	p := a.fetches(codeOf(t, mia.answers(other, "Allow", nil)))
	h.sees(t, "let into the other one", p.Access, h.box)
	if p.Scope != "read" {
		t.Errorf("ORG-AC15 nothing was ticked beside what is ticked at first, and the app may %q", p.Scope)
	}
}

// TestASingleOrganizationIsNamedToo: whoever is in one sees which it is.
func TestASingleOrganizationIsNamedToo(t *testing.T) { // ORG-AC15
	t.Parallel()
	h := theService(t, withApps)
	page := h.as(h.ada, h.acme).askedBy(h.app("Assistant"))
	if c := page.organizations(t); !slices.Equal(c.names, []string{"Acme zz-acme"}) || c.chosen != "Acme zz-acme" {
		t.Errorf("ORG-AC15 she is in one, and can choose %q", c.names)
	}
	if strings.Contains(page.body, "zz-box") || strings.Contains(page.body, h.box) {
		t.Error("ORG-AC15 the page of somebody in one organization names another")
	}
}

// TestWhoeverIsInNoneComesFirstToThat: no app is let in to nothing, and the question is kept
// for when there is an organization.
func TestWhoeverIsInNoneComesFirstToThat(t *testing.T) { // ORG-AC15
	t.Parallel()
	h := theService(t, withApps)
	a, jon := h.app("Assistant"), h.as(h.jon, h.acme)
	first := jon.get(a.question)
	page := must(t, jon.lands(first), http.StatusOK)
	page.saysNone(t, "ORG-AC15", anyTime)
	if page.buttonOf("Allow") != nil || strings.Contains(page.body, "zz-") {
		t.Errorf("ORG-AC15 he is in no organization, and is shown %.600s", page.reads())
	}
	kept := false
	for _, el := range page.elements {
		for _, value := range []string{el.attr("value"), el.attr("href"), el.attr("action")} {
			plain, err := url.QueryUnescape(value)
			kept = kept || value == a.question || err == nil && strings.Contains(value, url.QueryEscape(a.question)) || err == nil && strings.HasSuffix(plain, "="+a.question)
		}
	}
	if !kept && !strings.Contains(first.to, url.QueryEscape(a.question)) {
		t.Errorf("ORG-AC15 the way back to the question is lost: he is sent to %q, and the page says %.600s", first.to, page.reads())
	}
	// Written by hand, with what the page of somebody else sends.
	form := h.as(h.ada, h.acme).askedBy(a).buttonOf("Allow")
	before := h.granted()
	if got := jon.post(form.action, form.values); codeOf(t, got) != "" || got.status >= 500 {
		t.Errorf("ORG-AC15 in no organization he lets an app in: %d, to %q", got.status, got.to)
	}
	if h.granted() != before {
		t.Error("ORG-AC15 something was granted by somebody who is in no organization")
	}
}

// TestAnAnswerIsForTheOrganizationItWasShownFor: with another one written into it, the page
// comes again for that one, and is what grants.
func TestAnAnswerIsForTheOrganizationItWasShownFor(t *testing.T) { // ORG-AC15
	t.Parallel()
	h := theService(t, withApps)
	if err := h.main.SetLastUsed(h.acme, h.mia.ID); err != nil {
		t.Fatal(err)
	}
	a, mia := h.app("Assistant"), h.as(h.mia, h.acme)
	page := mia.askedBy(a)
	c := page.organizations(t)
	acme, box := c.value["Acme zz-acme"], c.value["Boxworks zz-box"]
	before := h.granted()

	// Chosen without a look at its forms, as a browser without scripts can.
	got := must(t, mia.lands(mia.answers(page, "Allow", func(f url.Values) { f.Set(c.field, box) })), http.StatusOK)
	if now := got.organizations(t); now.chosen != "Boxworks zz-box" || !strings.Contains(got.words, "Quotes zz-box") || strings.Contains(got.words, "Quotes zz-acme") {
		t.Errorf("ORG-AC15 Boxworks was sent with the page of Acme, and the page that comes is of %q: %.700s", now.chosen, got.reads())
	}
	if h.granted() != before {
		t.Fatal("ORG-AC15 an organization was sent that the page was not of, and something was granted")
	}
	p := a.fetches(codeOf(t, mia.answers(got, "Allow", nil)))
	h.sees(t, "allowed on the page that came", p.Access, h.box)
	before = h.granted()

	// The forms of the one with the other.
	for what, change := range map[string]func(f url.Values){
		"a form of another organization":    func(f url.Values) { f["form_ids"], f["reach"] = []string{"zz-box-f"}, []string{"listed"} },
		"one of its own and one of another": func(f url.Values) { f["form_ids"], f["reach"] = []string{"zz-acme-f", "zz-box-f"}, []string{"listed"} },
		"a form that never was":             func(f url.Values) { f["form_ids"], f["reach"] = []string{"zz-never-f"}, []string{"listed"} },
		"two organizations":                 func(f url.Values) { f[c.field] = []string{box, acme} },
		"no organization":                   func(f url.Values) { f.Del(c.field) },
		"no signature":                      func(f url.Values) { f.Del("consent") },
		"the signature of the other page":   func(f url.Values) { f.Set("consent", got.buttonOf("Allow").values.Get("consent")) },
	} {
		if done := mia.answers(page, "Allow", change); codeOf(t, done) != "" || done.status >= 500 || h.granted() != before {
			t.Errorf("ORG-AC15 with %s it is answered %d, to %q, and there is\n%s\nof\n%s", what, done.status, done.to, h.granted(), before)
		}
	}
	// Another member of the same one can't send her page.
	h.joins(h.jon, h.acme, h.ada)
	if done := h.as(h.jon, h.acme).answers(page, "Allow", nil); done.status != http.StatusBadRequest || done.to != "" || h.granted() != before {
		t.Errorf("ORG-AC15 her page, sent by a colleague, is answered %d, to %q", done.status, done.to)
	}
}

// TestWhatAnAppAsksForIsItsOwn: an organization is chosen on the page. What an app has in its
// question beside what is asked of it is ignored (RFC 6749, 3.1), and of the rights it names
// those are shown that there are.
func TestWhatAnAppAsksForIsItsOwn(t *testing.T) { // ORG-AC15
	t.Parallel()
	h := theService(t, withApps)
	if err := h.main.SetLastUsed(h.acme, h.mia.ID); err != nil {
		t.Fatal(err)
	}
	a, mia := h.app("Assistant"), h.as(h.mia, h.acme)
	page := mia.askedBy(a)
	field, box := page.organizations(t).field, page.organizations(t).value["Boxworks zz-box"]
	for _, more := range []string{field + "=" + box, field + "=zz-never", field + "=", field + "=" + box + "&" + field + "=" + box} {
		got := mia.get(a.question + "&" + more)
		if got.status != http.StatusOK {
			t.Errorf("ORG-AC15 an app has %q in its question, which is answered %d: %.300s", more, got.status, got.reads())
			continue
		}
		if now := got.organizations(t); now.chosen != "Acme zz-acme" {
			t.Errorf("ORG-AC15 an app has %q in its question, and %q is chosen; want the one used last", more, now.chosen)
		}
	}
	next := mia.lands(mia.answers(page, showForms, func(f url.Values) { f.Set("asked", "read, zz-anything, delete, delete, <b>") }))
	next.saysNone(t, "ORG-AC15", "zz-anything", "<b>")
	if next.status == http.StatusOK && !strings.Contains(next.words, "asked for read, delete") {
		t.Errorf("ORG-AC15 the page does not say what the app asked for: %.600s", next.reads())
	}
}

// TestAnOrganizationThatIsNotOnesOwnIsNone: the same bytes as for one that never was, and
// nothing of it is opened.
func TestAnOrganizationThatIsNotOnesOwnIsNone(t *testing.T) { // ORG-AC15, E1
	t.Parallel()
	h := theService(t, withApps)
	a, ada, mia := h.app("Assistant"), h.as(h.ada, h.acme), h.as(h.mia, h.box)
	page := ada.askedBy(a)
	c := page.organizations(t)
	box := mia.askedBy(a).organizations(t).value["Boxworks zz-box"]
	before := h.granted()
	h.closesAll()
	for _, button := range []string{"Allow", showForms} {
		sends := func(value string) (got answer) {
			if n := h.opens(func() {
				got = ada.answers(page, button, func(f url.Values) { f.Set(c.field, value) })
			}); n > 0 {
				t.Errorf("ORG-AC15 %s with %q opened %d databases", button, value, n)
			}
			return got
		}
		theirs := sends(box)
		if theirs.status != http.StatusBadRequest || theirs.to != "" || !strings.Contains(theirs.words, "We stopped this") || strings.Contains(theirs.body, "zz-") {
			t.Errorf("ORG-AC15 %s with an organization she is not in is answered %d, to %q: %.500s", button, theirs.status, theirs.to, theirs.reads())
		}
		for _, never := range []string{"00000000-0000-4000-8000-000000000000", "zz-never", "../" + box, "<b>", "\x00", strings.Repeat("a", 5000)} {
			got := sends(never)
			if is := sameAnswer(theirs, got); is != "" {
				t.Errorf("ORG-AC15 %s with one of another and with %.40q: %s", button, never, is)
			}
		}
	}
	if h.granted() != before {
		t.Error("ORG-AC15 something was granted for an organization she is not in")
	}
}

// TestWhoeverIsRemovedLetsNoAppIn: at each step after the page was shown.
func TestWhoeverIsRemovedLetsNoAppIn(t *testing.T) { // ORG-AC15, ORG-AC14, E2
	t.Parallel()
	onAHeldClock(t, func(t *testing.T) {
		h := theService(t, withApps)
		a, mia := h.app("Assistant"), h.as(h.mia, h.acme)
		page := mia.askedBy(a)
		if page.organizations(t).chosen != "Acme zz-acme" {
			page = mia.shows(page, "Acme zz-acme")
		}
		code := a.lets(mia, h.acme)
		connected, has := h.connected(h.mia, h.acme)
		inBox, there := h.connected(h.mia, h.box)
		h.sees(t, "while she is a member", has.Access, h.acme)
		if err := h.main.RemoveMember(h.acme, h.mia.ID, h.ada.ID); err != nil {
			t.Fatal(err)
		}

		before := h.granted()
		if got := mia.answers(page, "Allow", nil); got.status != http.StatusBadRequest || got.to != "" {
			t.Errorf("E2 removed before she allows it, she is answered %d, to %q", got.status, got.to)
		}
		never := a.fetches("zz-made-up")
		if got := a.fetches(code); got.said != never.said || got.status != http.StatusBadRequest || got.Error != "invalid_grant" {
			t.Errorf("E2 removed before the app fetches its access, it is answered %d %q, and with a code that never was %d %q", got.status, got.said, never.status, never.said)
		}
		h.ended(t, "removed after it was connected", has.Access)
		if got := connected.renews(has.Refresh); got.status != http.StatusBadRequest || got.said != never.said {
			t.Errorf("E2 removed before the app renews its access, it is answered %d %q", got.status, got.said)
		}
		// Nothing comes back with her.
		h.joins(h.mia, h.acme, h.ada)
		if got := a.fetches(code); got.status != http.StatusBadRequest {
			t.Errorf("E2 a member again, a code from before gives %d", got.status)
		}
		if got := connected.renews(has.Refresh); got.status != http.StatusBadRequest {
			t.Errorf("E2 a member again, an app from before renews its access: %d", got.status)
		}
		h.ended(t, "a member again", has.Access)
		if h.granted() != before {
			t.Errorf("E2 for somebody who was removed there is\n%s\nof\n%s", h.granted(), before)
		}
		h.sees(t, "in her other organization", there.Access, h.box)
		if got := inBox.renews(there.Refresh); got.status != http.StatusOK {
			t.Errorf("E2 her app in the other organization renews its access: %d %q", got.status, got.said)
		}
	})
}

// TestOneAppInTwoOrganizationsIsTwoConnections: each has its rights, forms and end.
func TestOneAppInTwoOrganizationsIsTwoConnections(t *testing.T) { // ORG-AC15, ORG-R16
	t.Parallel()
	h := theService(t, withApps)
	h.becomes(h.mia, h.acme, roles.Admin)
	a := h.app("Assistant")
	first := a.in(h.mia, h.acme, "read", "write", "delete")
	second := a.in(h.mia, h.box, "read")
	h.sees(t, "with another beside it", first.Access, h.acme)
	h.sees(t, "with another beside it", second.Access, h.box)
	if first.Scope != "read write delete" || second.Scope != "read" {
		t.Errorf("ORG-AC15 the app may %q in the one and %q in the other", first.Scope, second.Scope)
	}
	if in, beside := namesOf(toolsOf(t, h, first.Access)), namesOf(toolsOf(t, h, second.Access)); !slices.Contains(in, "delete_submission") || slices.Contains(beside, "delete_submission") || slices.Contains(beside, "mark_spam") {
		t.Errorf("ORG-AC15 in the one its tools are %q, in the other %q", in, beside)
	}
	// The same app, allowed once more in the one: its earlier connection there ends.
	again := a.in(h.mia, h.acme, "read")
	h.ended(t, "allowed once more", first.Access)
	h.sees(t, "allowed once more", again.Access, h.acme)
	h.sees(t, "while the app was allowed once more in the other", second.Access, h.box)

	// One and the same code, twice: what it gave ends, and nothing beside it.
	code := a.lets(h.as(h.mia, h.acme), h.acme, "read")
	once := a.fetches(code)
	if twice := a.fetches(code); once.status != http.StatusOK || twice.status != http.StatusBadRequest || twice.Error != "invalid_grant" {
		t.Errorf("ORG-AC15 a code gives %d, and the second time %d %q", once.status, twice.status, twice.said)
	}
	h.ended(t, "its code came twice", once.Access)
	h.sees(t, "while a code of the other came twice", second.Access, h.box)

	last := a.in(h.mia, h.acme, "read")
	mia := h.as(h.mia, h.acme)
	list := must(t, mia.get(mia.root+"/admin/tokens"), http.StatusOK)
	said(t, mia, press(t, mia, list, wholeMain, "Disconnect Assistant"))
	h.ended(t, "disconnected", last.Access)
	if got := a.renews(last.Refresh); got.status != http.StatusBadRequest {
		t.Errorf("ORG-AC15 disconnected, the app renews its access: %d", got.status)
	}
	h.sees(t, "disconnected in the other", second.Access, h.box)
	if got := a.renews(second.Refresh); got.status != http.StatusOK {
		t.Errorf("ORG-AC15 disconnected in the other, the app renews its access here: %d %q", got.status, got.said)
	}
}

// TestAnAppIsOfferedWhatARoleMayDoThere: deleting is for owners and admins, by the role in the
// organization that is chosen, as it is now.
func TestAnAppIsOfferedWhatARoleMayDoThere(t *testing.T) { // ORG-AC15, ORG-R9
	t.Parallel()
	onAHeldClock(t, func(t *testing.T) {
		h := theService(t, withApps)
		h.becomes(h.mia, h.box, roles.Admin)
		if err := h.main.SetLastUsed(h.acme, h.mia.ID); err != nil {
			t.Fatal(err)
		}
		a, mia := h.app("Assistant"), h.as(h.mia, h.acme)
		member := mia.askedBy(a)
		if got := scopesOn(member); !slices.Equal(got, []string{"read", "write", "tag"}) {
			t.Errorf("ORG-R9 a member is offered %q for an app, want no deleting and no setting up", got)
		}
		admin := mia.shows(member, "Boxworks zz-box")
		if got := scopesOn(admin); !slices.Equal(got, []string{"read", "write", "delete", "tag", "setup"}) {
			t.Errorf("ORG-R9 where she is an admin she is offered %q for an app", got)
		}
		before := h.granted()
		for _, scopes := range [][]string{{"delete"}, {"read", "delete"}, {"read", "write", "delete"}} {
			got := mia.answers(member, "Allow", func(f url.Values) { f["scopes"] = scopes })
			if got.status != http.StatusOK || got.to != "" || h.granted() != before {
				t.Fatalf("ORG-R9 a member sends %q for an app, and it is answered %d, to %q", scopes, got.status, got.to)
			}
			if again := got.buttonOf("Allow"); again == nil || slices.Contains(scopesOn(got), "delete") || !couldDo.MatchString(got.reads()) {
				t.Errorf("ORG-R9 a member sends %q for an app, and the page says %.700s; want who may", scopes, got.reads())
			}
		}
		// She was an admin when the page was made, and is none when she sends it.
		h.becomes(h.mia, h.box, roles.Member)
		if got := mia.answers(admin, "Allow", func(f url.Values) { f["scopes"] = []string{"read", "delete"} }); got.to != "" || h.granted() != before {
			t.Errorf("E2 made a member meanwhile, she lets an app delete: %d, to %q", got.status, got.to)
		}
		// Allowed by an admin, fetched when she is none: it may do what she may now, and more
		// again when she may.
		h.becomes(h.mia, h.box, roles.Admin)
		code := a.lets(mia, h.box, "read", "write", "delete")
		h.becomes(h.mia, h.box, roles.Member)
		p := a.fetches(code)
		if said := h.asks(p.Access, "delete_submission", map[string]any{"submission_id": "zz-box-1"}); !strings.Contains(said, `"refused"`) || !couldDo.MatchString(said) {
			t.Errorf("ORG-R9 the app of somebody who is a member now deletes: %.300s", said)
		}
		h.sees(t, "of a member", p.Access, h.box)
		if n := h.has(h.box, "submissions", "About zz-box"); n != 3 {
			t.Errorf("ORG-R9 %d of 3 messages are left", n)
		}
		h.becomes(h.mia, h.box, roles.Admin)
		if h.asks(p.Access, "delete_submission", map[string]any{"submission_id": "zz-box-1"}); h.has(h.box, "submissions", "About zz-box") != 2 {
			t.Error("ORG-R9 an admin again, her app can't delete")
		}
	})
}

// TestWhoeverMayHaveNoTokenLetsNoAppIn: letting an app in is having access of one's own there,
// by what a role may do now. Every role of today may; this one may do nothing.
func TestWhoeverMayHaveNoTokenLetsNoAppIn(t *testing.T) { // ORG-AC15, ORG-R9
	t.Parallel()
	h := theService(t, withApps)
	if err := h.main.SetLastUsed(h.acme, h.mia.ID); err != nil {
		t.Fatal(err)
	}
	a, mia := h.app("Assistant"), h.as(h.mia, h.acme)
	page, before := mia.askedBy(a), h.granted()
	conn, err := h.main.DB().Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, statement := range []string{"PRAGMA ignore_check_constraints = ON", "UPDATE members SET role = 'guest' WHERE organization_id = '" + h.acme + "' AND user_id = '" + h.mia.ID + "'",
		"PRAGMA ignore_check_constraints = OFF"} {
		if _, err := conn.ExecContext(t.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
	if got := mia.answers(page, "Allow", nil); codeOf(t, got) != "" || h.granted() != before {
		t.Errorf("ORG-R9 somebody who may do nothing there lets an app in: %d, to %q", got.status, got.to)
	}
	if got := mia.get(a.question); got.buttonOf("Allow") != nil {
		t.Errorf("ORG-R9 somebody who may do nothing there is asked to let an app in: %.600s", got.reads())
	}
}

// TestAnAppThatIsTurnedAwayGetsNothing: "Don't allow" goes back to the app and says so.
func TestAnAppThatIsTurnedAwayGetsNothing(t *testing.T) { // ORG-AC15
	t.Parallel()
	h := theService(t, withApps)
	a, ada := h.app("Assistant"), h.as(h.ada, h.acme)
	before := h.granted()
	got := ada.answers(ada.askedBy(a), "Don't allow", nil)
	to, err := url.Parse(got.to)
	if err != nil || !strings.HasPrefix(got.to, callback+"?") || to.Query().Get("error") != "access_denied" || to.Query().Get("state") != itsState || h.granted() != before {
		t.Errorf("ORG-AC15 turned away, the browser goes to %q (%d)", got.to, got.status)
	}
}

// TestNamesOnThePageOfApprovingAreText: whatever an organization, a form or an app is called.
func TestNamesOnThePageOfApprovingAreText(t *testing.T) { // ORG-AC15
	t.Parallel()
	h := theService(t, withApps)
	const evil = `"><script>zz()</script>`
	if err := h.main.RenameOrganization(h.acme, evil+rtl); err != nil {
		t.Fatal(err)
	}
	h.in(h.acme, func(s *store.Store) { aForm(t, s, "zz-acme-x", evil) })
	ada := h.as(h.ada, h.acme)
	page := ada.askedBy(h.app(evil))
	if strings.Contains(page.body, "<script>zz") {
		t.Error("ORG-AC15 a name is read as a part of the page")
	}
	if c := page.organizations(t); len(c.names) != 1 || !strings.HasPrefix(c.names[0], evil) || !strings.Contains(c.names[0], strings.TrimSpace(rtl)) {
		t.Errorf("ORG-AC15 the organization is called %q", c.names)
	}
	page.saysAll(t, "ORG-AC15", "Let "+evil+" in?")
}

// TestInTroubleNoAppIsLetInAndNobodyIsToldNo: whichever query of the main database fails, and
// with a database of an organization that can't be opened.
func TestInTroubleNoAppIsLetInAndNobodyIsToldNo(t *testing.T) { // ORG-AC15, E3, E15
	t.Parallel()
	h := theService(t, withApps)
	if err := h.main.SetLastUsed(h.acme, h.mia.ID); err != nil {
		t.Fatal(err)
	}
	a, mia := h.app("Assistant"), h.as(h.mia, h.acme)
	page := mia.askedBy(a)
	h.settled()
	q := dbfail.Watch(t, h.main.DB())
	var got answer
	look := func() { got = mia.get(a.question); h.settled() }
	n := q.Each(t, look, func(when string) {
		if strings.Contains(got.body, dbfail.Word) || got.status != http.StatusOK && got.status < 500 {
			t.Errorf("E15 %s the page of approving is answered %d, to %q: %.400s", when, got.status, got.to, got.reads())
		} else if got.status == http.StatusOK {
			if c := got.organizations(t); len(c.names) != 2 {
				t.Errorf("E15 %s she can choose %q of her two", when, c.names)
			}
		}
	})
	if n < 4 || got.status != http.StatusOK {
		t.Errorf("the page asks the main database %d times, and is answered %d", n, got.status)
	}
	var before string
	allow := func() {
		q.Unwatched(func() { before = h.granted() })
		got = mia.answers(page, "Allow", nil)
		h.settled()
	}
	if n = q.Each(t, allow, func(when string) {
		var after string
		q.Unwatched(func() { after = h.granted() })
		let := codeOf(t, got) != ""
		says := got.status >= 500 || strings.Contains(got.to, "error=server_error")
		if let == says || let == (after == before) || strings.Contains(got.body+got.to, dbfail.Word) {
			t.Errorf("E15 %s she allows it and is answered %d, to %q: %.300s; granted: %v", when, got.status, got.to, got.reads(), after != before)
		}
	}); n < 4 || codeOf(t, got) == "" {
		t.Errorf("allowing asks the main database %d times, and is answered %d", n, got.status)
	}
}

// TestAnOrganizationThatCanNotBeOpenedKeepsNoAppFromTheOthers: its forms can't be read, which
// is never "none".
func TestAnOrganizationThatCanNotBeOpenedKeepsNoAppFromTheOthers(t *testing.T) { // ORG-AC15, E3
	t.Parallel()
	h := theService(t, withApps)
	if err := os.WriteFile(h.file(h.box), []byte(strings.Repeat("no database ", 500)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.main.SetLastUsed(h.box, h.mia.ID); err != nil {
		t.Fatal(err)
	}
	a, mia := h.app("Assistant"), h.as(h.mia, h.acme)
	got := mia.get(a.question)
	if got.status < 500 && !strings.Contains(got.reads(), "could not be loaded") || strings.Contains(got.words, "No forms yet") || strings.Contains(got.body, "not a database") {
		t.Errorf("E3 its forms can't be read, and the page is answered %d: %.600s", got.status, got.reads())
	}
	if err := h.main.SetLastUsed(h.acme, h.mia.ID); err != nil {
		t.Fatal(err)
	}
	h.sees(t, "beside one that can't be opened", a.in(h.mia, h.acme).Access, h.acme)
}

// TestAnInstallAsksForNoOrganization: its page has no choice, and its apps see what is there.
func TestAnInstallAsksForNoOrganization(t *testing.T) { // ORG-AC29, ORG-R18
	t.Parallel()
	r, s := oauthRouter(t, site, true)
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	page := must(t, v.get(askForAccess(t, v)), http.StatusOK)
	page.saysNone(t, "ORG-R18", "Organization", "organization", showForms)
	if aSelect.MatchString(page.body) || !slices.Equal(scopesOn(page), []string{"read", "write", "delete", "tag", "setup"}) || !strings.Contains(page.words, "self-hosted") {
		t.Errorf("ORG-R18 the page of an install is %.900s, with the rights %q", page.reads(), scopesOn(page))
	}
	anApp(t, v)
	list := must(t, v.get("/admin/tokens"), http.StatusOK)
	list.saysAll(t, "ORG-R18", "Connected apps", "Assistant")
	list.saysNone(t, "ORG-R18", "organization", "Whose")
}
