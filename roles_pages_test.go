package main

import (
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/savedform"
	"github.com/go-chi/chi/v5"
)

// What a page offers to each person, what somebody is told whose role is too small, and
// that a role holds from the next request on.

// joins makes somebody a member of an organization.
func (h *hosted) joins(who access.User, id string, by access.User) {
	h.t.Helper()
	raw, _, err := h.main.CreateInvite(service.Invite{Organization: id, Email: who.Username, Role: service.Member, By: by.ID, Until: h.now().Add(time.Hour)})
	if err == nil {
		_, err = h.main.Join(raw, who.ID)
	}
	if err != nil {
		h.t.Fatal(err)
	}
}

// notOffered is what a member never finds on a button or a link of an organization's pages.
var notOffered = regexp.MustCompile(`(?i)\b(delete|empty|export|block|allow|settings|new (form|waitlist)|create|make|edit|rules?|tune|snippet|send|email|sent)\b`)

// tooMuch is what a page offers a member and should not. The service's own pages are nobody's
// work in an organization, and one's own tokens and account are for every role.
func tooMuch(root, path string, a answer) (found []string) {
	below, in := strings.CutPrefix(path, root)
	if root == "" || !in || strings.HasPrefix(below, "/admin/tokens") {
		return nil
	}
	// Whoever makes an organization owns it, whatever they are in this one.
	own := map[string][]string{"/admin/login": {"Create an account"}, "/admin/account": {"Change email", "Delete my account"},
		"/admin/account/delete": {"Delete my account"}, "/admin/organizations/new": {"Create organization"}}
	for _, button := range pressables(a) {
		if notOffered.MatchString(button) && !slices.Contains(own[below], strings.TrimSpace(button)) {
			found = append(found, button)
		}
	}
	return found
}

// TestAPageOffersWhatARoleMayDo: everything on every page leads to a route the role may use,
// and nothing a role may do is missing. Nobody lists the buttons: an owner's pages do.
func TestAPageOffersWhatARoleMayDo(t *testing.T) { // ORG-AC12
	t.Parallel()
	h := withForms(t)
	table := h.table(h.acme)
	all := asksOf(t, table, rootOf(h.acme))
	h.hasPeople()
	mia := h.as(h.mia, h.acme)
	h.settled()
	kept := h.acmeKept() // a message that was opened is read, and offers less
	offered := map[roles.Role]map[string]offer{}
	for _, role := range []roles.Role{roles.Owner, roles.Admin, roles.Member} {
		h.becomes(h.mia, h.acme, role)
		var saw []string
		offered[role] = offersOf(t, mia, table, func(path string, a answer) {
			saw = append(saw, secrets(a)...)
			if role != roles.Member {
				return
			}
			if found := secrets(a); len(found) > 0 {
				t.Errorf("ORG-AC12 %s shows a member %q", path, found)
			}
			// The address is not theirs to see, and "there is none" would not be true.
			if strings.Contains(a.words, "no notification address") {
				t.Errorf("ORG-AC12 %s says to a member that the form has no notification address", path)
			}
			forms := map[string]bool{}
			for _, el := range a.elements {
				if el.name == "form" && el.has("id") {
					forms[el.attr("id")] = true
				}
			}
			for _, el := range a.elements {
				if of := el.attr("form"); of != "" && !forms[of] {
					t.Errorf("ORG-AC12 %s: for a member a <%s> belongs to the form %q, which is not on the page", path, el.name, of)
				}
			}
			for _, button := range tooMuch(mia.root, path, a) {
				t.Errorf("ORG-AC12 %s offers a member %q", path, button)
			}
		})
		if role != roles.Member && !slices.Contains(saw, notifies) {
			t.Errorf("no page shows %s the address %s, so a member is not known to see less", role, notifies)
		}
		for name, o := range offered[role] {
			if asks := all[name]; asks.none == "" && !roles.As(role).Can(asks.action) {
				t.Errorf("ORG-AC12 %s offers %s to %s, who may not %s", o.on, name, role, asks.action)
			}
		}
		for name, asks := range all {
			_, here := offered[role][name]
			if _, there := offered[roles.Owner][name]; there && !here && roles.As(role).Can(asks.action) {
				t.Errorf("ORG-AC12 no page offers %s to %s, who may %s, and an owner's pages do", name, role, asks.action)
			}
		}
		h.settled()
		kept.Back()
	}
}

// pressables are the words of each link and each button of a page, its menu among them.
func pressables(a answer) (all []string) {
	for _, tag := range []string{"a", "button"} {
		for _, one := range strings.Split(a.body, "<"+tag+" ")[1:] {
			one, _, _ = strings.Cut("<"+tag+" "+one, "</"+tag+">")
			els, words := readHTML(one)
			// What a stranger wrote is on a link to a message; its name is none of ours.
			if href := els[0].attr("href"); strings.Contains(href, "/submissions/") || strings.Contains(href, "sel=") {
				continue
			}
			all = append(all, strings.Join(strings.Fields(words+" "+els[0].attr("aria-label")+" "+els[0].attr("title")+" "+els[0].attr("data-confirm")), " "))
		}
	}
	return all
}

// TestAnOrganizationWithNothingInItOffersAMemberNothingToMake: its pages lead an owner to
// their first form.
func TestAnOrganizationWithNothingInItOffersAMemberNothingToMake(t *testing.T) { // ORG-AC12
	t.Parallel()
	h := theService(t, nil)
	one, err := h.main.CreateOrganization("Cargo", h.jon.ID)
	if err == nil {
		err = h.orgs.Make(one.ID)
	}
	if err != nil {
		t.Fatal(err)
	}
	h.joins(h.mia, one.ID, h.jon)
	table := h.table(one.ID)
	all := asksOf(t, table, rootOf(one.ID))
	pages := 0
	mia := h.as(h.mia, one.ID)
	offers := offersOf(t, mia, table, func(path string, a answer) {
		pages++
		for _, button := range tooMuch(mia.root, path, a) {
			t.Errorf("ORG-AC12 %s, with nothing in the organization, offers a member %q", path, button)
		}
	})
	for name, o := range offers {
		if asks := all[name]; asks.none == "" && !roles.As(roles.Member).Can(asks.action) {
			t.Errorf("ORG-AC12 %s offers a member %s", o.on, name)
		}
	}
	if pages < 7 {
		t.Errorf("only %d pages were looked at", pages)
	}
}

// TestEveryRoleHasAnAccountOfItsOwn: its page, its password and its email ask for no role.
func TestEveryRoleHasAnAccountOfItsOwn(t *testing.T) { // ORG-AC12, ORG-AC5, ORG-AC6
	t.Parallel()
	for _, role := range []roles.Role{roles.Owner, roles.Admin, roles.Member} {
		h, box := withMail(t)
		h.becomes(h.mia, h.acme, role)
		mia := h.as(h.mia, h.acme)
		mia.asksForEmail(hersNext, theirPassphrase).saysAll(t, "ORG-AC6 as "+string(role), "Open the link we sent to "+hersNext+" to finish.")
		mailTo(t, box, hersNext, 1)
		page := must(t, mia.get(mia.root+"/admin/account"), http.StatusOK)
		mia.lands(mia.press(page, "Save password", typing{"Current password": theirPassphrase, "New password": hers, "The same password again": hers}))
		if !h.getsIn(h.mia.Username, hers) {
			t.Errorf("ORG-AC5 %s can't change their password", role)
		}
	}
}

// TestAPageThatIsNotForMembersSaysWhoCanHelp, as role.no.page is drawn.
func TestAPageThatIsNotForMembersSaysWhoCanHelp(t *testing.T) { // ORG-AC12, role.no.page
	t.Parallel()
	h := withForms(t)
	mia := h.as(h.mia, h.acme)
	says := func(when string, can ...string) {
		t.Helper()
		a := mia.get(mia.root + "/admin/forms/zz-acme-f/edit")
		if a.status != http.StatusForbidden || !strings.Contains(a.header.Get("Content-Type"), "text/html") {
			t.Errorf("ORG-AC12 %s: it answers %d as %q, want 403 and a page", when, a.status, a.header.Get("Content-Type"))
		}
		page := mainOf(a)
		helps := strings.Join(can, " and ") + " can change your role."
		if slices.Reverse(can); strings.Contains(page.words, strings.Join(can, " and ")+" can") {
			helps = "" // either may stand first
		}
		for _, want := range []string{"This page is for owners and admins", "You are a member of " + apart("Acme zz-acme") + ": you read messages and mark them.", helps} {
			if !strings.Contains(page.words, want) {
				t.Errorf("ORG-AC12 %s: the page does not say %q: %q", when, want, page.words)
			}
		}
		back := ""
		for _, el := range page.elements {
			if el.name == "a" {
				back += el.attr("href")
			}
		}
		if back != mia.root+"/admin" || !strings.Contains(page.words, "Back to Home") {
			t.Errorf("ORG-AC12 %s: the page leads back to %q, want Home", when, back)
		}
		// It is a page of the organization, with its menu, and nothing of the form on it.
		if places, _ := menu(a); !slices.Contains(places, "Forms "+mia.root+"/admin/forms") {
			t.Errorf("ORG-AC12 %s: its menu is %q", when, places)
		}
		if len(secrets(a)) > 0 || strings.Contains(a.words, "Quotes zz-acme") {
			t.Errorf("ORG-AC12 %s: the page shows something of the form: %q", when, a.words)
		}
	}
	says("with one owner", h.ada.Username)
	h.joins(h.ben, h.acme, h.ada)
	says("with a member beside her", h.ada.Username)
	h.becomes(h.ben, h.acme, roles.Admin)
	says("with an owner and an admin", h.ada.Username, h.ben.Username)

	// Whether what she asked for is there is not said either.
	for _, path := range []string{"/admin/forms/%s/edit", "/admin/forms/%s/export", "/admin/waitlists/%s/edit", "/admin/waitlists/%s/broadcasts/zz-acme-b"} {
		ask := func(id string) answer { return asIfAt(mia.get(mia.root+fmt.Sprintf(path, id)), id) }
		kind := map[bool]string{true: "f", false: "w"}[strings.Contains(path, "/forms/")]
		never := ask("zz-never")
		for _, id := range []string{"zz-acme-" + kind, "zz-box-" + kind} {
			if is := sameAnswer(ask(id), never); is != "" {
				t.Errorf("ORG-AC9 %s of %s and of what never was, for a member: %s", path, id, is)
			}
		}
	}
}

// TestWhatIsRefusedIsSaidWhereItWasPressed, as role.no.action is drawn: the page was opened
// before the role changed.
func TestWhatIsRefusedIsSaidWhereItWasPressed(t *testing.T) { // ORG-AC12, role.no.action
	t.Parallel()
	h := withForms(t)
	mia := h.as(h.mia, h.acme)
	h.becomes(h.mia, h.acme, roles.Admin)
	must(t, mia.get(mia.root+"/admin/forms/zz-acme-f"), http.StatusOK)
	h.becomes(h.mia, h.acme, roles.Member)
	kept := h.acmeKept()
	const inbox, queue, list = "/admin/forms/zz-acme-f", "/admin/quarantine", "/admin/waitlists/zz-acme-w"
	notDeleted := "Nothing was deleted. You are a member of " + apart("Acme zz-acme") + " now, and only owners and admins delete messages."
	notRemoved := "Nobody was removed. You are a member of " + apart("Acme zz-acme") + " now, and only owners and admins remove people from a waitlist."
	for _, tc := range []struct{ on, to, heading, says string }{
		{inbox, "/admin/submissions/zz-acme-1/delete", "Quotes zz-acme", notDeleted},
		{inbox, inbox + "/submissions/bulk-delete", "Quotes zz-acme", notDeleted},
		{queue, "/admin/quarantine/empty", "Quarantine", notDeleted},
		{queue, "/admin/quarantine/delete", "Quarantine", notDeleted},
		{queue, "/admin/rules", "Quarantine", ""},
		{list, list + "/entries/zz-acme-w-1/delete", "Launch zz-acme", notRemoved},
	} {
		where := "ORG-AC12 " + tc.to + ", pressed on " + tc.on
		a := offer{"POST", mia.root + tc.to, mia.root + tc.on, url.Values{"ids": {"zz-acme-1", "zz-acme-h1"}, "kind": {"block"}, "type": {"keyword"}, "value": {"zz-new"}}, nil}.send(mia)
		page := mia.lands(a)
		if said := notices(page); page.status != http.StatusOK || !notThisDeed.MatchString(said) || !strings.Contains(said, tc.says) {
			t.Errorf("%s: the page after it, %d, says %q, want %q", where, page.status, said, tc.says)
		}
		if page.path != mia.root+tc.on || !strings.Contains(mainOf(page).words, tc.heading) {
			t.Errorf("%s: it leads to %s, want the page it was on", where, page.path)
		}
		// Said once.
		if again := mia.get(mia.root + tc.on); strings.Contains(again.words, "Nothing was") || strings.Contains(again.words, "Nobody was") {
			t.Errorf("%s: it is said again on the next page: %q", where, notices(again))
		}
	}
	if changed := kept.Changed(); changed != "" {
		t.Errorf("ORG-AC12 what was refused changed\n%s", changed)
	}

	// The page it came from is what the browser says, so it leads nowhere else.
	for _, from := range []string{"", "https://evil.example/admin", "//evil.example/admin", site + "//evil.example", site + rootOf(h.box) + "/admin/forms", site + mia.root + "/admin/../../" + h.box + "/admin",
		site + "/\\evil.example", "javascript:alert(1)", site + mia.root + "/admin/logout", site + mia.root + "/admin/forms/zz-acme-f/export", "https://evil.example" + mia.root + "/admin/forms", strings.Repeat("a", 5000)} {
		req := httptest.NewRequest("POST", site+mia.root+"/admin/submissions/zz-acme-1/delete", nil)
		req.Header.Set("Content-Type", urlencoded)
		req.Header.Set("Referer", from)
		if is := isRefusal(mia, "POST", mia.send(req)); is != "" {
			t.Errorf("ORG-AC12 refused, with %.60q as the page it came from: %s", from, is)
		}
	}
}

// TestARefusalLeadsBackToWhereSomebodyWas: the list is long, or a message of it was open.
func TestARefusalLeadsBackToWhereSomebodyWas(t *testing.T) { // ORG-AC12, role.no.action
	t.Parallel()
	h := withForms(t)
	mia := h.as(h.mia, h.acme)
	for _, on := range []string{"/admin/forms/zz-acme-f?page=2", "/admin/quarantine?sel=zz-acme-h1&page=1", "/admin/forms/zz-acme-f/submissions/zz-acme-2?page=2&q=a%20b"} {
		if a := (offer{"POST", mia.root + "/admin/submissions/zz-acme-1/delete", mia.root + on, nil, nil}).send(mia); a.to != mia.root+on {
			t.Errorf("ORG-AC12 refused on %s, it leads to %s", on, a.to)
		}
	}
}

// TestANameStandsApartFromTheSentence, in both answers: it is shown as it was typed, and
// turns nothing around it.
func TestANameStandsApartFromTheSentence(t *testing.T) { // ORG-AC12
	t.Parallel()
	for typed, shown := range map[string]string{
		`Smith & <b>Sons</b> "Ltd"`: `Smith & <b>Sons</b> "Ltd"`,
		"\u05e2\u05e5 3":            "\u05e2\u05e5 3",
		"Sons\u202e & Smith\u2069":  "Sons & Smith", // the signs in it would reach the rest of the sentence
	} {
		h := theService(t, nil)
		one, err := h.main.CreateOrganization("Before", h.jon.ID)
		if err == nil {
			// As one can stand there that was named otherwise than on a page.
			_, err = h.main.DB().Exec("UPDATE organizations SET name = ? WHERE id = ?", typed, one.ID)
		}
		if err == nil {
			err = h.orgs.Make(one.ID)
		}
		if err != nil {
			t.Fatal(err)
		}
		h.joins(h.mia, one.ID, h.jon)
		mia := h.as(h.mia, one.ID)
		opened, sent := mia.get(mia.root+"/admin/rules"), mia.lands(mia.post(mia.root+"/admin/rules", url.Values{"kind": {"block"}}))
		if want := "You are a member of " + apart(shown) + ": you read"; opened.status != http.StatusForbidden || !strings.Contains(mainOf(opened).words, want) {
			t.Errorf("ORG-AC12 the page, %d, says %q, want %q", opened.status, mainOf(opened).words, want)
		}
		if want := "You are a member of " + apart(shown) + " now, and only"; !strings.Contains(notices(sent), want) {
			t.Errorf("ORG-AC12 what was sent is answered with %d %q, want %q", sent.status, notices(sent), want)
		}
	}
}

// TestOfSeveralPickedOnlyTheDeletingIsRefused: one form of the quarantine gives back and
// deletes, by the button that was pressed.
func TestOfSeveralPickedOnlyTheDeletingIsRefused(t *testing.T) { // ORG-AC12
	t.Parallel()
	h := withForms(t)
	mia := h.as(h.mia, h.acme)
	kept := h.acmeKept()
	picked := func(path, body string) answer {
		req := httptest.NewRequest("POST", site+mia.root+"/admin/quarantine/picked"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", urlencoded)
		return mia.send(req)
	}
	gone := func(what string) {
		t.Helper()
		if n := strings.Count(kept.Changed(), "- submissions "); n != strings.Count(kept.Changed(), "+ submissions ") {
			t.Errorf("ORG-AC12 %s, by a member: %d messages went\n%s", what, n, kept.Changed())
		}
	}
	a := picked("", "do=delete&ids=zz-acme-h1&ids=zz-acme-h2")
	if is := isRefusal(mia, "POST", a); is != "" {
		t.Errorf("ORG-AC12 a member deletes two that are picked, and this is no refusal: %s", is)
	}
	if changed := kept.Changed(); changed != "" {
		t.Errorf("ORG-AC12 it changed\n%s", changed)
	}
	// Said twice, in capitals, in the address or in parts: whatever is done, nothing goes.
	for path, bodies := range map[string][]string{
		"":           {"do=restore&do=delete&ids=zz-acme-h1", "do=delete&do=restore&ids=zz-acme-h1", "do=Delete&ids=zz-acme-h1", "do=delete+&ids=zz-acme-h1", "do=empty&ids=zz-acme-h1"},
		"?do=delete": {"ids=zz-acme-h1", "do=restore&ids=zz-acme-h1", "do=&ids=zz-acme-h1"},
	} {
		for _, body := range bodies {
			picked(path, body)
			h.settled()
			gone(path + " with " + body)
			kept.Back()
		}
	}
	page := mia.lands(picked("", "do=restore&ids=zz-acme-h1&ids=zz-acme-h2"))
	h.settled()
	if said := notices(page); !strings.HasPrefix(said, "2 submissions are back in their forms, unread.") {
		t.Errorf(`ORG-AC12 "Not spam" for two that a member picked says %q`, said)
	}
	if n := strings.Count(kept.Changed(), "- submissions "); n != 2 {
		t.Errorf("ORG-AC12 of the two a member gave back %d moved", n)
	}
	gone("not spam")
}

// TestARoleHoldsFromTheNextRequest, with the same sign-in, on a page that was opened before.
func TestARoleHoldsFromTheNextRequest(t *testing.T) { // ORG-AC12, E2
	t.Parallel()
	h := withForms(t)
	mia := h.as(h.mia, h.acme)
	for n, step := range []struct {
		role roles.Role
		may  bool
	}{{roles.Admin, true}, {roles.Member, false}, {roles.Owner, true}, {roles.Member, false}, {roles.Admin, true}} {
		h.becomes(h.mia, h.acme, step.role)
		opened := mia.get(mia.root + "/admin/forms/zz-acme-f/edit")
		before, word := h.holds(h.acme), fmt.Sprint("zz-step-", n)
		sent := mia.post(mia.root+"/admin/rules", url.Values{"kind": {"block"}, "type": {"keyword"}, "value": {word}})
		made := h.holds(h.acme) != before
		if (opened.status == http.StatusOK) != step.may || made != step.may || !step.may && isRefusal(mia, "POST", sent) != "" {
			t.Errorf("ORG-AC12 step %d, made %s: her page answers %d, a rule is made: %v", n, step.role, opened.status, made)
		}
		must(t, mia.get(mia.root+"/admin/forms/zz-acme-f"), http.StatusOK)
	}
	// What she is in one organization is nothing in another.
	if a := mia.get(rootOf(h.box) + "/admin/rules"); a.status != http.StatusForbidden {
		t.Errorf("ORG-AC12 an admin of one, and a member of another, gets %d for the rules of that one", a.status)
	}
}

// TestWhoeverIsRemovedDoesNothingMore: every request that a page offered while they were in it.
func TestWhoeverIsRemovedDoesNothingMore(t *testing.T) { // ORG-AC14, E2
	t.Parallel()
	h := withForms(t)
	h.becomes(h.mia, h.acme, roles.Admin)
	mia, stranger := h.as(h.mia, h.acme), h.as(h.ben, h.box)
	table := h.table(h.acme)
	all, offers := asksOf(t, table, mia.root), offersOf(t, mia, table, func(string, answer) {})
	h.settled()
	if err := h.main.RemoveMember(h.acme, h.mia.ID, h.ada.ID); err != nil {
		t.Fatal(err)
	}
	kept, people, asked := h.acmeKept(), dbfail.Keep(t, h.main.DB()), 0
	for _, name := range slices.Sorted(maps.Keys(offers)) {
		o := offers[name]
		if all[name].none != "" { // a public page is everybody's
			continue
		}
		asked++
		a, never := asIfAt(o.send(mia), h.acme), o
		never.path = strings.Replace(o.path, h.acme, neverWas, 1)
		want := http.StatusNotFound
		if name == "POST /admin/organization/leave" || name == "POST /admin/organization/delete" {
			want = http.StatusSeeOther // where leaving leads: hosted_leaving_test.go
		}
		if is := sameAnswer(a, asIfAt(never.send(stranger), neverWas)); is != "" || a.status != want {
			t.Errorf("ORG-AC14 removed a moment ago, %s answers %d, and otherwise than for one that never was: %s", name, a.status, is)
		}
	}
	h.settled()
	if changed := kept.Changed(); changed != "" {
		t.Errorf("ORG-AC14 whoever was removed changed\n%s", changed)
	}
	if changed := people.Changed(); changed != "" {
		t.Errorf("ORG-AC14 whoever was removed changed in the main database\n%s", changed)
	}
	if asked < 40 {
		t.Errorf("only %d requests were made", asked)
	}
	// In the other organization she is what she was.
	mia.root = rootOf(h.box)
	must(t, mia.get(mia.root+"/admin/forms/zz-box-f"), http.StatusOK)
	if a := mia.get(mia.root + "/admin/rules"); a.status != http.StatusForbidden {
		t.Errorf("ORG-AC14 in her other organization a member gets %d for the rules", a.status)
	}
}

// namesARole is a word that only the hosted service has. An install calls everybody an owner
// beside their name, as ever.
var namesARole = regexp.MustCompile(`(?i)\b(roles?|members?|admins|owners)\b|\bowner or an? admin\b`)

// installFor is an install with a second person, who signs in, an app and agents.
func installFor(t *testing.T, everyone roles.Who) (*visitor, *chi.Mux, *dbfail.Kept, string) {
	t.Helper()
	v, r, s, token := installOf(t, everyone)
	alreadyGives(t, s, "zz-acme-f")
	lostItsEmail(t, s, "zz-acme-f", "zz-acme-gift")
	agentAdds(t, s, "zz-acme-f", "", "webhook "+ordersHook) // both wait for a person, who turns them on or down
	linkWaits(t, s, "zz-acme-f", newGuide)
	return v, r, dbfail.Keep(t, s.DB()), token
}

// installOf is installFor with its data as it is.
func installOf(t *testing.T, everyone roles.Who) (*visitor, *chi.Mux, *store.Store, string) {
	t.Helper()
	r, s := testRouterWith(t, func(d *serverDeps) {
		d.everyone, d.webhook = everyone, &chat{}
		d.cfg.MCPEnabled, d.cfg.MCPOAuth, d.cfg.RateBurst, d.cfg.RatePerMinute = true, true, 1000, 6000
	})
	aForm(t, s, "zz-acme-f", "Contact")
	form, err := s.GetForm("zz-acme-f")
	if err == nil {
		form.EmailTo, form.WebhookURL, form.WebhookFormat = notifies, chatAddress, "slack"
		err = savedform.Save(s, form)
	}
	if err == nil {
		err = s.CreateUser("jonas", theirPassphrase)
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"1", "2", "3"} {
		accepted(t, s, "zz-acme-f", "zz-acme-"+n, time.Hour, map[string]string{"name": "Jane", "email": "zz@visitors.example", "message": "About zz-acme"})
		held(t, s, "zz-acme-f", "zz-acme-h"+n, time.Hour, map[string]string{"name": "Joe", "message": "Offer"})
	}
	hasFailed(t, s, "zz-acme-1", "zz-acme-r1") // which has the button that tries it again
	missedTwenty(t, s, "zz-acme-f")            // whose page tries all again, and disconnects
	aWaitlist(t, s, "zz-acme-w", "Launch", 2)
	jonas, err := s.GetUserByUsername("jonas")
	if err == nil {
		_, err = s.AddFilterRule("block", "keyword", "zz-rule", "")
	}
	if err == nil {
		_, err = s.BroadcastToWaitlist(store.Broadcast{ID: "zz-acme-b", WaitlistID: "zz-acme-w", Subject: "We open", Body: "Today."}, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	connects(t, s.Accounts, jonas.ID)
	token, _, err := s.CreateAPIToken(jonas.ID, "Assistant", []string{"read", "write", "delete"}, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	v := newVisitor(t, r)
	must(t, v.signIn(v.get("/admin/login"), "jonas", theirPassphrase), http.StatusFound)
	return v, r, s, token
}

// TestOnAnInstallEverybodyDoesEverything: whoever signs in, on every page and with every
// tool, and no answer names a role.
func TestOnAnInstallEverybodyDoesEverything(t *testing.T) { // ORG-AC29, ORG-R18
	t.Parallel()
	v, r, kept, token := installFor(t, roles.Everything())
	wordless := func(what, words string) {
		t.Helper()
		if found := namesARole.FindAllString(words, -1); len(found) > 0 {
			t.Errorf("ORG-AC29 on an install %s names %q", what, found)
		}
	}
	offers := offersOf(t, v, r, func(path string, a answer) { wordless(path, a.words) })
	offers["POST /admin/twenty"] = connectsNothing(v.root)
	n := 0
	for name, asks := range asksOf(t, r, "") {
		if !strings.Contains(name, " /admin") || asks.none != "" || strings.HasSuffix(name, "/backups/import") {
			continue
		}
		o, ok := offers[name]
		if !ok {
			t.Errorf("ORG-AC29 no page of an install leads to %s, so it is not tested", name)
			continue
		}
		n++
		a := o.send(v)
		if a.status == http.StatusForbidden || a.status >= 500 {
			t.Errorf("ORG-AC29 on an install %s answers %d: %.200q", name, a.status, a.words)
		}
		wordless(name, a.words+" "+a.to)
		if a.to != "" {
			wordless(name+", and the page after it,", v.get(a.to).words)
		}
		kept.Back()
	}
	if n < 47 {
		t.Errorf("only %d addresses were asked", n)
	}
	h := &hosted{door: &door{Handler: r}, t: t} // for asks alone
	tools := toolsOf(t, r, token)
	if len(tools) < 14 {
		t.Errorf("ORG-AC29 on an install an agent is told of %q", namesOf(tools))
	}
	for _, one := range tools {
		said := h.asks(token, one.Name, one.args())
		if !strings.HasPrefix(said, "200") || strings.Contains(said, `"refused"`) {
			t.Errorf("ORG-AC29 on an install the tool %s says %.300s", one.Name, said)
		}
		wordless("the tool "+one.Name, said)
		kept.Back()
	}
}

// TestAProgramThatDoesNotSayWhoMayDoWhatAllowsNothing: that everybody may do everything is
// said where the program is made. Left out, it is no install where all is allowed.
func TestAProgramThatDoesNotSayWhoMayDoWhatAllowsNothing(t *testing.T) { // ORG-AC12, ORG-AC29
	t.Parallel()
	v, r, kept, token := installFor(t, roles.Who{})
	n := 0
	for name, asks := range asksOf(t, r, "") {
		method, route, _ := strings.Cut(name, " ")
		if asks.none != "" || strings.HasSuffix(route, "/admin/login") || strings.HasSuffix(route, "/admin/logout") {
			continue
		}
		n++
		req := httptest.NewRequest(method, site+inBraces.ReplaceAllString(route, "zz-acme-f"), strings.NewReader(fillIns.Encode()))
		req.Header.Set("Content-Type", urlencoded)
		if a := v.send(req); a.status < 300 || method == "GET" && a.status != http.StatusForbidden {
			t.Errorf("ORG-AC12 nobody said who may do what, and %s answers %d", name, a.status)
		}
	}
	if n < 44 {
		t.Errorf("only %d addresses were asked", n)
	}
	h := &hosted{door: &door{Handler: r}, t: t}
	if said := h.asks(token, "delete_submission", map[string]any{"submission_id": "zz-acme-1"}); strings.Contains(said, `"ok":true`) {
		t.Errorf("ORG-AC12 nobody said who may do what, and an agent is told %.300s", said)
	}
	for line := range strings.Lines(kept.Changed()) {
		if !strings.Contains(line, "Assistant") { // when that token was last used
			t.Errorf("ORG-AC12 nobody said who may do what, and this changed\n%s", line)
		}
	}
}
