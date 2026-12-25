package main

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Somebody deletes their account (T30 of phase 3, PAY-R22; planning/design/batch-2:
// account.delete). What ends in the main database, and which of its columns may keep
// something, is tested in internal/service/deleting_test.go.

const (
	deletePage  = "/admin/account/delete"
	deleteMine  = "Delete my account" // the button of the card, and that of the question
	herPassword = "Your password"
	isDeleted   = "Your account is deleted"
	noWayBack   = "This can't be undone."
)

// asksToDelete is the question that the button on the page of the account leads to.
func (v *visitor) asksToDelete() answer {
	v.t.Helper()
	page := must(v.t, v.get(v.root+"/admin/account"), http.StatusOK)
	return plainly(must(v.t, v.get(page.link(v.t, deleteMine)), http.StatusOK))
}

// deletes answers the question with a password, and gives the page after it.
func (v *visitor) deletes(password string) answer {
	v.t.Helper()
	return plainly(v.lands(v.press(v.asksToDelete(), deleteMine, typing{herPassword: password})))
}

// isGone fails unless there is no account of this address.
func (h *hosted) isGone(item, email string) {
	h.t.Helper()
	if _, err := h.main.GetUserByUsername(email); err == nil {
		h.t.Errorf("%s the account of %s is still there", item, email)
	}
}

// ---- the question ----

// TestTheQuestionNamesWhatIsLeft: none, one, two and three organizations, with names as long and
// as odd as they may be.
func TestTheQuestionNamesWhatIsLeft(t *testing.T) { // PAY-AC38, account.delete.confirm
	t.Parallel()
	h := theService(t, withContact)
	v := h.as(h.mia, h.acme)
	must(t, v.get(v.root+"/admin/account"), http.StatusOK).
		saysAll(t, "PAY-AC38", "Delete your account", "You leave every organization you are in.")
	asks := func(names ...string) {
		t.Helper()
		page := plainly(mainOf(v.asksToDelete()))
		page.saysAll(t, "PAY-AC38", "Delete your account?", noWayBack, herPassword, "Cancel")
		_, left, says := strings.Cut(page.reads(), "You leave ")
		left, _, ends := strings.Cut(left, ", and your access tokens stop working.")
		if len(names) == 0 {
			if says {
				t.Errorf("PAY-AC38 to somebody in none it says that they leave %q", left)
			}
			return
		}
		got := strings.Split(strings.ReplaceAll(left, " and ", ", "), ", ")
		slices.Sort(got)
		slices.Sort(names)
		if !ends || !slices.Equal(got, names) || strings.Count(left, " and ") != min(1, len(names)-1) {
			t.Errorf("PAY-AC38 it says that they leave %q, want %q as a sentence has them", left, names)
		}
	}
	asks(acmeName, boxName)
	long := strings.Repeat("Donaudampf", 6)
	of := h.organizationOf(h.jon, long)
	h.joins(h.mia, of, h.jon)
	asks(acmeName, boxName, long)
	for _, id := range []string{h.box, of} {
		if err := h.main.RemoveMember(id, h.mia.ID, h.mia.ID); err != nil {
			t.Fatal(err)
		}
	}
	asks(acmeName)
	if err := h.main.RemoveMember(h.acme, h.mia.ID, h.mia.ID); err != nil {
		t.Fatal(err)
	}
	v = h.browser()
	home := v.lands(v.signsIn(h.mia.Username, theirPassphrase))
	page := plainly(must(t, v.get(home.link(t, deleteMine)), http.StatusOK))
	page.saysAll(t, "PAY-AC38", "Delete your account?", noWayBack, herPassword)
	page.saysNone(t, "PAY-AC38", "You leave")
}

// TestTheQuestionNamesTheFormsThatWriteToThem, at any address they had here, for each
// organization and in the words that leaving it has. One that can't be opened just then is left
// out, and the question is asked all the same.
func TestTheQuestionNamesTheFormsThatWriteToThem(t *testing.T) { // PAY-AC38, ORG-AC14, ORG-D15
	t.Parallel()
	const before = "mia-before@people.example"
	// tells is the service with forms that write to her in both, and what leaving each says of them.
	tells := func(t *testing.T, change func(*hostedDeps)) (h *hosted, ofAcme, ofBox string) {
		t.Helper()
		h = theService(t, change)
		h.emailWas(h.mia, before)
		h.tells(h.acme, "Hers", "Mia <MIA@people.example>")
		h.tellsAt(h.acme, "Of before", before)
		h.tells(h.acme, "Of Ada", h.ada.Username)
		h.tells(h.box, "At Boxworks", h.mia.Username)
		leaving := func(id string) string {
			h.closesAll() // or there is no place where one is all there are
			v := h.as(h.mia, id)
			asks := plainly(answer{words: v.question(v.at("/organization"), "/admin/organization/leave")}).words
			_, says, _ := strings.Cut(asks, "Its forms and messages stay. ")
			return says
		}
		ofAcme, ofBox = leaving(h.acme), leaving(h.box)
		for _, one := range [][2]string{{ofAcme, "Hers"}, {ofAcme, "Of before"}, {ofAcme, "send no email."}, {ofBox, "At Boxworks, which then sends no email."}} {
			if !strings.Contains(one[0], one[1]) {
				t.Fatalf("leaving says %q, want %q in it", one[0], one[1])
			}
		}
		h.settled()
		return h, ofAcme, ofBox
	}
	t.Run("in both", func(t *testing.T) {
		t.Parallel()
		h, ofAcme, ofBox := tells(t, withContact)
		page := plainly(mainOf(h.as(h.mia, h.acme).asksToDelete()))
		page.saysAll(t, "PAY-AC38", "Delete your account?", noWayBack, ofAcme, ofBox)
		page.saysNone(t, "PAY-AC38", "Of Ada", "Quotes")
		// Whom no form writes to reads nothing of forms.
		ben := h.as(h.ben, h.box)
		h.joinsAs(h.ada, h.box, h.ben, service.Owner)
		plainly(mainOf(ben.asksToDelete())).saysNone(t, "PAY-AC38 to somebody whom no form writes to", "taken off", "no email", "At Boxworks")
	})
	for what, closes := range map[string]struct {
		change func(*hostedDeps)
		stops  func(t *testing.T, h *hosted)
	}{
		"a file that is away": {withContact, func(t *testing.T, h *hosted) {
			h.closesAll()
			if err := os.Rename(h.file(h.box), h.file(h.box)+".away"); err != nil {
				t.Fatal(err)
			}
		}},
		"no place is free": {func(d *hostedDeps) {
			withContact(d)
			d.limits = orgs.Limits{Open: 1, Most: 1, Wait: 50 * time.Millisecond, Idle: 10 * time.Minute, Connections: 2}
		}, func(_ *testing.T, h *hosted) { h.closesAll() }},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			h, ofAcme, _ := tells(t, closes.change)
			mia := h.as(h.mia, h.acme)
			closes.stops(t, h)
			for when, page := range map[string]answer{
				"asked":                       mia.asksToDelete(),
				"asked again after a mistake": mia.post(mia.root+deletePage, url.Values{"password": {theirs}}),
			} {
				page = plainly(mainOf(must(t, page, http.StatusOK)))
				page.saysAll(t, "PAY-AC38 "+when, "Delete your account?", herPassword, acmeName, boxName, ofAcme)
				page.saysNone(t, "PAY-AC38 "+when, "At Boxworks")
			}
		})
	}
}

// TestAWrongPasswordDeletesNothing: nor does an empty one, another's id in the form, or the
// right one after too many wrong ones.
func TestAWrongPasswordDeletesNothing(t *testing.T) { // PAY-AC38, ORG-AC7
	t.Parallel()
	h := theService(t, withContact)
	v := h.as(h.mia, h.acme)
	page := v.asksToDelete()
	h.settled()
	kept := dbfail.Keep(t, h.main.DB())
	for _, typed := range []string{"", " ", theirs, theirPassphrase + " ", strings.ToUpper(theirPassphrase), strings.Repeat("x", 5000), "' OR 1=1 --"} {
		h.later(time.Hour) // or it is too many
		a := plainly(v.lands(v.press(page, deleteMine, typing{herPassword: typed})))
		must(t, a, http.StatusOK).saysAll(t, fmt.Sprintf("PAY-AC38 with %.20q", typed), handler.NotCurrentPassword, "Delete your account?", acmeName)
		if typed != "" && strings.Contains(a.body, `value="`+typed) {
			t.Errorf("PAY-AC38 the page has the password %.20q in it", typed)
		}
	}
	h.later(time.Hour)
	a := v.lands(v.post(v.root+deletePage, url.Values{"id": {h.ben.ID}, "user_id": {h.ben.ID}, "email": {h.ben.Username}, "username": {h.ben.Username}}))
	a.saysAll(t, "PAY-AC38 without a password field", handler.NotCurrentPassword)
	_, last := slowed(t, "the password of the question", func(int) answer { return v.press(page, deleteMine, typing{herPassword: theirs}) })
	last.saysAll(t, "PAY-AC38 after many", handler.TooManyTries)
	if a := v.press(page, deleteMine, typing{herPassword: theirPassphrase}); a.status != http.StatusTooManyRequests {
		t.Errorf("PAY-AC38 the right one after too many is answered %d, want 429 as each", a.status)
	}
	h.settled()
	if is := kept.Changed(); is != "" {
		t.Errorf("PAY-AC38 it changed\n%s", is)
	}

	// Whatever else the form names, it is one's own account that goes.
	h = theService(t, withContact)
	v = h.as(h.mia, h.acme)
	path, form := v.fills(v.asksToDelete(), deleteMine, typing{herPassword: theirPassphrase})
	for name, value := range map[string]string{"id": h.ben.ID, "user_id": h.ben.ID, "email": h.ben.Username, "username": h.ben.Username} {
		form.Set(name, value)
	}
	v.lands(v.post(path, form)).saysAll(t, "PAY-AC38", isDeleted, "You are signed out everywhere.")
	h.isGone("PAY-AC38", h.mia.Username)
	if !h.getsIn(h.ben.Username, theirPassphrase) {
		t.Error("PAY-AC38 the account that the form named is gone")
	}
}

// ---- who may not ----

// TestTheOnlyOwnerIsToldWhatToDoFirst: of one or of three. They are not asked for the password,
// a form sent without the page is refused alike, and once somebody else owns each they go.
func TestTheOnlyOwnerIsToldWhatToDoFirst(t *testing.T) { // PAY-AC38, PAY-R22, account.delete.owner
	t.Parallel()
	h := theService(t, withContact)
	ada := h.as(h.ada, h.acme)
	h.joinsAs(h.ada, h.box, h.ben, service.Owner) // where ben is one too
	refused := func(what string, of map[string]string) {
		t.Helper()
		page := ada.asksToDelete()
		page.saysAll(t, "PAY-AC38 the only owner of "+what, slices.Collect(maps.Keys(of))...)
		page.saysAll(t, "PAY-AC38 the only owner of "+what, "owner")
		mainOf(page).saysNone(t, "PAY-AC38 the only owner of "+what, boxName, herPassword, noWayBack,
			"delete the organization") // which nobody can yet (T29)
		if page.buttonOf(deleteMine) != nil {
			t.Errorf("PAY-AC38 the only owner of %s can press %q", what, deleteMine)
		}
		for name, id := range of {
			to := rootOf(id) + "/admin/members"
			if !slices.ContainsFunc(mainOf(page).elements, func(el element) bool { return el.name == "a" && el.attr("href") == to }) {
				t.Errorf("PAY-AC38 the only owner of %s is led to the people of %s by no link to %s", what, name, to)
			}
			must(t, ada.get(to), http.StatusOK)
		}
		// Refused alike whatever is typed, so that nobody tries a password here, however often.
		is := func() string { return h.kept() + h.peopleOf(h.acme) }
		before := is()
		right := ada.post(ada.root+deletePage, url.Values{"password": {theirPassphrase}})
		plainly(ada.lands(right)).saysAll(t, "PAY-AC38 without the page, of "+what, slices.Collect(maps.Keys(of))...)
		for range 3 {
			if is := sameAnswer(right, ada.post(ada.root+deletePage, url.Values{"password": {theirs}})); is != "" {
				t.Errorf("PAY-AC38 of %s, a wrong password is told from the right one: %s", what, is)
			}
		}
		if after := is(); after != before {
			t.Errorf("PAY-AC38 refused, there is\n%s\nand before it\n%s", after, before)
		}
	}
	if err := h.main.PutOnPlan(h.acme, "first"); err != nil {
		t.Fatal(err)
	}
	all := map[string]string{acmeName: h.acme}
	ada.asksToDelete().saysAll(t, "PAY-AC38 account.delete.owner", acmeName+" needs an owner first", "You are its only owner.", "Open members")
	refused("one", all)
	for _, name := range []string{"Second & Sons", strings.Repeat("Donaudampf", 6)} {
		id := h.organizationOf(h.jon, name)
		h.joinsAs(h.ada, id, h.jon, service.Owner)
		if err := h.main.RemoveMember(id, h.jon.ID, h.ada.ID); err != nil {
			t.Fatal(err)
		}
		all[name] = id
		if _, err := h.main.DB().Exec("UPDATE organizations SET made_by = '' WHERE id = ?", id); err != nil { // or jon makes no other
			t.Fatal(err)
		}
	}
	refused("three", all)

	for name, id := range all {
		if name != acmeName {
			h.joinsAs(h.ben, id, h.ada, service.Owner)
		}
	}
	ada.setsRole(h.mia, "owner")
	ada.deletes(theirPassphrase).saysAll(t, "PAY-AC38 with another owner in each", isDeleted)
	areNow(t, "PAY-AC38 who is left", h.peopleOf(h.acme), "mia=owner")
	h.isGone("PAY-AC38", h.ada.Username)
}

// TestTwoOwnersDeleteTheirAccountsAtOnce, each from a question that was open: one is gone, and
// the other is told why not.
func TestTwoOwnersDeleteTheirAccountsAtOnce(t *testing.T) { // PAY-AC38, ORG-R8
	t.Parallel()
	h := theService(t, withContact)
	h.becomes(h.mia, h.acme, roles.Owner)
	got := make(chan answer, 2)
	var presses []func()
	for _, v := range []*visitor{h.as(h.ada, h.acme), h.as(h.mia, h.acme)} {
		at, form := v.fills(v.asksToDelete(), deleteMine, typing{herPassword: theirPassphrase})
		presses = append(presses, func() { got <- plainly(v.lands(v.post(at, form))) })
	}
	for _, press := range presses { // when both have the question open: after one is gone it is no question any more
		go press()
	}
	gone, stays := 0, 0
	for range 2 {
		a := support.Within(t, support.Hangs, got, "the answer to whoever deletes their account")
		switch {
		case strings.Contains(a.reads(), isDeleted):
			gone++
		case strings.Contains(a.reads(), acmeName+" needs an owner first"):
			stays++
		default:
			t.Errorf("PAY-AC38 one is answered %d %.300q", a.status, a.reads())
		}
	}
	if gone != 1 || stays != 1 {
		t.Errorf("PAY-AC38 %d are gone and %d stay, want one of each", gone, stays)
	}
	if people := h.peopleOf(h.acme); people != "ada=owner" && people != "mia=owner" {
		t.Errorf("PAY-AC38 the people are %q", people)
	}
}

// TestTheButtonIsPressedTwice: at the same moment, and once more after it. Nobody is told of
// trouble, and somebody is told that it is done.
func TestTheButtonIsPressedTwice(t *testing.T) { // PAY-AC38
	t.Parallel()
	for range 5 { // or the presses may miss each other
		deletedInTwoTabs(t)
	}
}

func deletedInTwoTabs(t *testing.T) {
	t.Helper()
	h := theService(t, withContact)
	v := h.as(h.mia, h.acme)
	page := v.asksToDelete()
	tabs := []*visitor{v, v.twin(), v.twin()}
	press := func(tab *visitor) answer {
		return plainly(tab.lands(tab.press(page, deleteMine, typing{herPassword: theirPassphrase})))
	}
	got := make(chan answer, 2)
	for _, tab := range tabs[:2] {
		go func() { got <- press(tab) }()
	}
	told := 0
	see := func(a answer) {
		t.Helper()
		if strings.Contains(a.reads(), isDeleted) {
			told++
		} else if a.status != http.StatusOK || a.buttonOf("Sign in") == nil {
			t.Errorf("PAY-AC38 a tab is answered %d at %s, want that it is done, or the sign-in: %.300q", a.status, a.path, a.reads())
		}
	}
	for range 2 {
		see(support.Within(t, support.Hangs, got, "the answer to a tab"))
	}
	if told == 0 {
		t.Error("PAY-AC38 neither tab is told that the account is deleted")
	}
	see(press(tabs[2]))
	h.isGone("PAY-AC38", h.mia.Username)
	areNow(t, "PAY-AC38 who is left", h.peopleOf(h.acme), "ada=owner")
}

// TestAClickAsTheAccountGoesLeadsToTheSignIn: other tabs are clicked in while the button of one is
// pressed. Each page is there, or it is the sign-in: none is missing, and nothing went wrong.
func TestAClickAsTheAccountGoesLeadsToTheSignIn(t *testing.T) { // PAY-AC38
	t.Parallel()
	for range 3 { // or no click meets the moment
		h := theService(t, withContact)
		v := h.as(h.mia, h.acme)
		page := v.asksToDelete()
		strange := make(chan string, 4)
		for range cap(strange) {
			tab := v.twin()
			go func() {
				strange <- func() string {
					for start := time.Now(); time.Since(start) < support.Hangs/2; {
						a := tab.get(tab.root + "/admin/account")
						if strings.HasPrefix(a.to, tab.root+"/admin/login") {
							return ""
						}
						if a.status != http.StatusOK {
							return fmt.Sprintf("%d, to %q: %.200q", a.status, a.to, a.reads())
						}
					}
					return "still the page of the account"
				}()
			}()
		}
		v.lands(v.press(page, deleteMine, typing{herPassword: theirPassphrase})).saysAll(t, "PAY-AC38", isDeleted)
		for range cap(strange) {
			if is := support.Within(t, support.Hangs, strange, "a tab to be led to the sign-in"); is != "" {
				t.Errorf("PAY-AC38 a click in another tab is answered %s", is)
			}
		}
	}
}

// TestWhoeverIsInNoOrganizationFindsTheWay, without making one: also the last account there is.
func TestWhoeverIsInNoOrganizationFindsTheWay(t *testing.T) { // PAY-AC38
	t.Parallel()
	h, _ := withMail(t)
	for _, query := range []string{"DELETE FROM organizations", "DELETE FROM users WHERE username <> 'jon@people.example'"} {
		if _, err := h.main.DB().Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	jon := h.browser()
	page := jon.lands(jon.signsIn(h.jon.Username, theirPassphrase))
	page.saysAll(t, "PAY-AC38", nameIt)
	question := must(t, jon.get(page.link(t, deleteMine)), http.StatusOK)
	jon.lands(jon.press(question, deleteMine, typing{herPassword: theirs})).saysAll(t, "PAY-AC38 with a wrong one", handler.NotCurrentPassword)
	jon.lands(jon.press(question, deleteMine, typing{herPassword: theirPassphrase})).saysAll(t, "PAY-AC38", isDeleted)
	h.isGone("PAY-AC38", h.jon.Username)
	h.browser().signsUp("new@people.example", hers).saysAll(t, "PAY-AC38 somebody signs up after the last one", checkMail)
}

// ---- after it ----

// TestNothingOfTheAccountWorksAnyMore: in this browser, on another device, with a token, by an
// app, and through a link of before. Each is answered as one that never was.
func TestNothingOfTheAccountWorksAnyMore(t *testing.T) { // PAY-AC38, PAY-AC39
	t.Parallel()
	h, box := withMail(t)
	h.becomes(h.mia, h.acme, roles.Admin)
	v, phone := h.as(h.mia, h.acme), h.as(h.mia, h.box)
	tab := v.twin()
	token := h.token(h.mia, h.box)
	app, given := h.connected(h.mia, h.acme)
	h.sees(t, "PAY-AC39 before", given.Access, h.acme)
	links := map[string]string{}
	h.browser().asksForReset(h.mia.Username)
	links["a new password"] = linkIn(t, mailTo(t, box, h.mia.Username, 1))
	v.asksForEmail(hersNext, theirPassphrase)
	links["another email"] = linkIn(t, mailTo(t, box, hersNext, 1))
	links["an invite she sent"] = h.invited(box, v, ivy, "member")

	done := v.deletes(theirPassphrase)
	must(t, done, http.StatusOK).saysAll(t, "PAY-AC38", isDeleted)
	done.saysNone(t, "PAY-AC38 the page after it", "Sign out", acmeName)
	h.settled()
	for _, c := range v.jar.Cookies(&url.URL{Scheme: "https", Host: "example.com", Path: "/"}) {
		if c.Name == auth.CookieName {
			t.Error("PAY-AC39 the browser still has the cookie of the session")
		}
	}
	// The next click of every open tab: where whoever is not signed in is led.
	for what, other := range map[string]*visitor{"this browser": v, "another tab": tab, "another device": phone} {
		for _, path := range []string{"/admin", "/admin/account", deletePage, "/admin/forms"} {
			other := other.twin()
			nobody := h.browser()
			nobody.root = other.root
			if what != "this browser" { // that one has dropped its cookie, and the others have one that is good for nothing
				nobody.hold(auth.CookieName, strings.Repeat(neverWas, 5))
			}
			if is := sameAnswer(withOpenCookies(other.get(other.root+path)), withOpenCookies(nobody.get(nobody.root+path))); is != "" {
				t.Errorf("PAY-AC39 %s at %s is answered otherwise than nobody: %s", what, path, is)
			}
		}
	}
	h.ended(t, "PAY-AC39 the account is gone", token)
	h.ended(t, "PAY-AC39 the account is gone, the app", given.Access)
	if p := app.renews(given.Refresh); p.status == http.StatusOK || p.Access != "" {
		t.Errorf("PAY-AC39 an app gets a new token: %d", p.status)
	}
	if h.getsIn(h.mia.Username, theirPassphrase) {
		t.Error("PAY-AC39 the account signs in")
	}
	for what, link := range links {
		secret := secretOf(t, link)
		never := strings.Repeat("Zk3Wq9TnBx", 10)[:len(secret)]
		browser := h.browser()
		got, want := browser.opens(link), browser.opens(strings.ReplaceAll(link, secret, never))
		if is := sameAnswer(asIfAt(got, secret), asIfAt(want, never)); is != "" {
			t.Errorf("PAY-AC39 the link for %s is not as one that never was: %s", what, is)
		}
	}
}

// TestNobodyLearnsThatThereWasAnAccount: whatever is asked for its address is answered as for
// one that never had any.
func TestNobodyLearnsThatThereWasAnAccount(t *testing.T) { // PAY-AC39, ORG-AC34
	t.Parallel()
	const never = "nob@people.example"
	for what, ask := range asksOfAnAddress {
		if what == "another email" {
			ask = func(h *hosted, email string) []answer { // hers is the account that is gone
				v := h.as(h.ben, h.box)
				first := v.press(must(h.t, v.get(v.root+"/admin/account"), http.StatusOK), "Change email", typing{"Email": email, "Current password": theirPassphrase})
				return []answer{first, v.lands(first)}
			}
		}
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			h, _ := withMail(t)
			h.as(h.mia, h.acme).deletes(theirPassphrase).saysAll(t, "PAY-AC39", isDeleted)
			h.settled()
			alikeAre(t, "PAY-AC39", h, []string{h.mia.Username, never}, ask)
		})
	}
}

// ---- their address ----

// TestTheFormsWriteToThemNoMore: neither to the address of now nor to one from before. The chat
// and every other address go on, and the forms say that they have none.
func TestTheFormsWriteToThemNoMore(t *testing.T) { // PAY-AC39, ORG-D15
	t.Parallel()
	h, box, said := goesOut(t, 100)
	const before = "mia-before@people.example"
	h.emailWas(h.mia, before)
	h.tells(h.acme, "Hers", h.mia.Username)
	h.tells(h.acme, "Of before", "")
	h.tells(h.acme, "Of Ada", h.ada.Username)
	h.tells(h.box, "At Boxworks", h.mia.Username)
	h.in(h.acme, func(s *store.Store) {
		for id, to := range map[string]string{"form-of-before": before, "f1": "Mia <MIA@people.example>"} { // f1 has a chat too
			if _, err := s.DB().Exec("UPDATE forms SET email_to = ? WHERE id = ?", to, id); err != nil {
				t.Fatal(err)
			}
		}
	})
	n := 0
	write := func(word string) {
		for _, form := range []string{"form-hers", "form-of-before", "form-of-ada", "f1", "form-at-boxworks"} {
			n++
			thanked(t, "a visitor of "+form, writes(t, h, n, "/f/"+form, chrome, "message="+word+"-"+form+"."))
		}
		h.settled()
	}
	// to is how many went to an address, however it is written on the form.
	to := func(email string) (n int) {
		for _, m := range box.Got() {
			if slices.ContainsFunc(m.To, func(one string) bool { return strings.EqualFold(one, email) }) {
				n++
			}
		}
		return n
	}
	write("zz-one")
	support.Comes(t, "the emails to both addresses", func() (any, bool) {
		now, old := to(h.mia.Username), to(before)
		return fmt.Sprint(now, " and ", old), now == 3 && old == 1
	})
	h.as(h.mia, h.acme).deletes(theirPassphrase).saysAll(t, "PAY-AC39", isDeleted)
	write("zz-two") // from that moment
	mailTo(t, box, h.ada.Username, 2)
	support.Comes(t, "the chat to be told", func() (any, bool) { return said(), strings.Contains(said(), "zz-two-f1.") })
	if now, old := to(h.mia.Username), to(before); now != 3 || old != 1 {
		t.Errorf("PAY-AC39 to the address of now went %d emails and to that of before %d, want the 3 and the 1 of before", now, old)
	}
	areNow(t, "PAY-AC39 the forms of Acme write to", h.toldBy(h.acme), "Contact=, Hers=, Of Ada=ada@people.example, Of before=, Quotes zz-acme=")
	areNow(t, "PAY-AC39 the forms of Boxworks write to", h.toldBy(h.box), "At Boxworks=, Quotes zz-box=")
	ada := h.as(h.ada, h.acme)
	if got := strings.Count(must(t, ada.at("/forms"), http.StatusOK).reads(), "no notification address"); got != 4 {
		t.Errorf("PAY-AC39 the list says of %d forms that they have no address, want 4", got)
	}
}

// tellsAt adds a form that writes to an address, and notes nothing of whose that is, as tells does.
func (h *hosted) tellsAt(id, name, address string) {
	h.t.Helper()
	h.tells(id, name, "")
	h.in(id, func(s *store.Store) {
		if _, err := s.DB().Exec("UPDATE forms SET email_to = ? WHERE name = ?", address, name); err != nil {
			h.t.Fatal(err)
		}
	})
}

// emailWas gives somebody an earlier email, as if they had changed it to the one they have.
func (h *hosted) emailWas(who access.User, before string) {
	h.t.Helper()
	for _, email := range []string{before, who.Username} {
		raw, err := h.main.CreateLink(service.Link{UserID: who.ID, For: service.ChangeEmail, Email: email, Until: h.now().Add(time.Hour)})
		if err != nil {
			h.t.Fatal(err)
		}
		if _, _, err := h.main.SetEmailByLink(raw); err != nil {
			h.t.Fatal(err)
		}
	}
}

// TestTheAddressGetsNothingWhateverWasLeftUndone: a form that can't be written, an organization
// whose file is in use or away, and a program that stopped right after the account was gone. The
// account is gone, no message goes to the address, also when somebody signs up with it again, and
// the night does the rest.
func TestTheAddressGetsNothingWhateverWasLeftUndone(t *testing.T) { // PAY-AC39, ORG-D15
	t.Parallel()
	deletes := func(h *hosted) {
		h.t.Helper()
		v := h.as(h.mia, h.box)
		page := v.asksToDelete()
		done := make(chan answer, 1)
		go func() { done <- v.lands(v.press(page, deleteMine, typing{herPassword: theirPassphrase})) }()
		support.Within(h.t, answersSoon, done, "the answer, whatever is with the other organization").saysAll(h.t, "PAY-AC39", isDeleted)
	}
	for what, stops := range map[string]func(t *testing.T, h *hosted) (mended func()){
		"a form that can not be written": func(t *testing.T, h *hosted) func() {
			run := func(query string) {
				h.in(h.acme, func(s *store.Store) {
					if _, err := s.DB().Exec(query); err != nil {
						t.Fatal(err)
					}
				})
			}
			run("CREATE TRIGGER stuck BEFORE UPDATE ON forms BEGIN SELECT RAISE(ABORT, 'disk I/O error'); END")
			deletes(h)
			h.settled()
			return func() { run("DROP TRIGGER stuck") }
		},
		"a file that is in use": func(t *testing.T, h *hosted) func() {
			letGo := dbfail.HoldTurn(t, h.file(h.acme))
			deletes(h)
			return func() { letGo(); h.settled() }
		},
		"a file that is away": func(t *testing.T, h *hosted) func() {
			h.closesAll()
			if err := os.Rename(h.file(h.acme), h.file(h.acme)+".away"); err != nil {
				t.Fatal(err)
			}
			deletes(h)
			h.settled()
			return func() {
				if err := os.Rename(h.file(h.acme)+".away", h.file(h.acme)); err != nil {
					t.Fatal(err)
				}
			}
		},
		"a program that stopped then": func(t *testing.T, h *hosted) func() {
			u, err := h.main.CheckPassword(h.mia.Username, theirPassphrase)
			if err != nil {
				t.Fatal(err)
			}
			if err := h.main.DeleteAccount(u); err != nil {
				t.Fatal(err)
			}
			return func() {}
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			h, box := withMail(t)
			h.tells(h.acme, "Hers", h.mia.Username)
			h.tells(h.acme, "Of Ada", h.ada.Username)
			mended := stops(t, h)
			h.isGone("PAY-AC39", h.mia.Username)
			mended()
			write := func(n int) {
				t.Helper()
				for i, form := range []string{"form-hers", "form-of-ada"} {
					thanked(t, "a visitor", writes(t, h, 2*n+i, "/f/"+form, chrome, "message=zz-asked"))
				}
				h.settled()
				mailTo(t, box, h.ada.Username, n)
				for _, m := range lettersTo(box, h.mia.Username) {
					if strings.Contains(m.Raw, "zz-asked") {
						t.Errorf("PAY-AC39 after %s message %d goes to the address of the deleted account", what, n)
					}
				}
			}
			write(1)
			v, link := h.waiting(box, h.mia.Username, hers)
			write(2)
			verified := v.confirms(link, "Confirm", hers)
			v.lands(v.get(verified.link(t, "Go on"))).saysAll(t, "PAY-AC39 the new account", nameIt)
			write(3)
			h.behind.Round(context.Background())
			h.settled()
			write(4)
			areNow(t, "PAY-AC39 after the night the forms write to", h.toldBy(h.acme), "Hers=, Of Ada=ada@people.example, Quotes zz-acme=")
			if left, err := h.main.Leavers(h.acme); err != nil || len(left) != 0 {
				t.Errorf("PAY-AC39 after the night %q are still to be taken off the forms, %v", left, err)
			}
		})
	}
}

// TestAnOrganizationThatIsPutBackHasNoAddressOfTheirs: the copy is from before they went, and a
// restore brings neither the address of now nor one from before back onto a form, whether what
// their going left to do was done by then or not.
func TestAnOrganizationThatIsPutBackHasNoAddressOfTheirs(t *testing.T) { // PAY-AC39, ORG-AC31, ORG-D15
	t.Parallel()
	const before = "mia-before@people.example"
	for when, first := range map[string]func(t *testing.T, h *hosted){
		"after the night": func(_ *testing.T, h *hosted) {
			h.as(h.mia, h.acme).deletes(theirPassphrase)
			h.settled()
			h.behind.Round(context.Background())
			h.settled()
		},
		"before anything was taken off": func(t *testing.T, h *hosted) {
			u, err := h.main.CheckPassword(h.mia.Username, theirPassphrase)
			if err == nil {
				err = h.main.DeleteAccount(u)
			}
			if err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(when, func(t *testing.T) {
			t.Parallel()
			h, box := withMail(t)
			h.emailWas(h.mia, before)
			h.tells(h.acme, "Hers", "Mia <MIA@people.example>")
			h.tellsAt(h.acme, "Of before", before)
			h.tells(h.acme, "Of Ada", h.ada.Username)
			p, backups := h.beside()
			given := h.copies(p, backups)
			first(t, h)
			h.isGone("PAY-AC39", h.mia.Username)
			said, err := p.run(nil, "org", "restore", h.acme, given).CombinedOutput()
			if err != nil {
				t.Fatalf("PAY-AC39 the restore: %v\n%s", err, said)
			}
			if !strings.Contains(string(said), "2 forms send no email any more") || strings.Contains(string(said), "@") {
				t.Errorf("PAY-AC39 the command says\n%s\nwant for how many forms it took an address off, and none of them", said)
			}
			want := "Hers=, Of Ada=ada@people.example, Of before=, Quotes zz-acme="
			areNow(t, "PAY-AC39 put back, the forms write to", h.toldBy(h.acme), want)
			h.behind.Round(context.Background())
			h.settled()
			areNow(t, "PAY-AC39 after the next night the forms write to", h.toldBy(h.acme), want)
			for n, form := range []string{"form-hers", "form-of-before", "form-of-ada"} {
				thanked(t, "a visitor", writes(t, h, n, "/f/"+form, chrome, "message=zz-asked"))
			}
			h.settled()
			mailTo(t, box, h.ada.Username, 1)
			for _, address := range []string{h.mia.Username, before} {
				for _, m := range lettersTo(box, address) {
					if strings.Contains(m.Raw, "zz-asked") {
						t.Errorf("PAY-AC39 a message goes to %s", address)
					}
				}
			}
			if those := dbfail.Holding(t, h.main.DB(), h.mia.Username, before); len(those) > 0 {
				t.Errorf("PAY-AC39 the main database has an address of theirs in %q", those)
			}
		})
	}
}

// TestDeletingWhenSomethingCanNotBeRead: whichever query fails, the account is whole or gone, and
// whoever pressed the button is told no other thing.
func TestDeletingWhenSomethingCanNotBeRead(t *testing.T) { // PAY-AC39, E15
	t.Parallel()
	const parts = 3
	for part := range parts {
		t.Run(fmt.Sprintf("part %d", part), func(t *testing.T) {
			t.Parallel()
			isWholeOrGone(t, part, parts)
		})
	}
}

func isWholeOrGone(t *testing.T, part, parts int) {
	t.Helper()
	h := withMessagesTo(t)
	token := h.token(h.mia, h.acme)
	mia := h.as(h.mia, h.acme)
	page := mia.asksToDelete()
	h.settled()
	kept, q := dbfail.Keep(t, h.main.DB()), dbfail.Watch(t, h.main.DB())
	whole := h.wholeOf(token)
	q.EachOf(t, part, parts, func() {
		v := mia.twin() // as if nothing was pressed yet
		a := v.press(page, deleteMine, typing{herPassword: theirPassphrase})
		h.settled()
		q.Unwatched(func() {
			_, err := h.main.GetUserByUsername(h.mia.Username)
			gone, said := err != nil, plainly(v.lands(a))
			if gone != strings.Contains(said.reads(), isDeleted) {
				t.Errorf("E15 the account is gone: %v, and the page after %d is %d %.300q", gone, a.status, said.status, said.reads())
			}
			is := h.wholeOf(token)
			if !gone && is != whole {
				t.Errorf("PAY-AC39 the account is there, and of it are left %s, want %s", is, whole)
			} else if gone && is != "0 0 0 0" {
				t.Errorf("PAY-AC39 the account is gone, and of it are left %s", is)
			}
			left, err := h.main.Leavers(h.acme)
			if err != nil {
				t.Fatal(err)
			}
			if told := h.toldBy(h.acme); gone && len(left) == 0 && told != othersYet {
				t.Errorf("PAY-AC39 it is gone, nothing is left to do, and the forms write to %q", told)
			} else if !gone && told != allTold {
				t.Errorf("PAY-AC39 the account is there, and the forms write to %q", told)
			}
			h.in(h.acme, func(s *store.Store) {
				for id, to := range map[string]string{"form-hers": h.mia.Username, "form-hers-too": "Mia <MIA@people.example>"} {
					if _, err := s.DB().Exec("UPDATE forms SET email_to = ? WHERE id = ?", to, id); err != nil {
						t.Fatal(err)
					}
				}
			})
		})
	}, func(string) { q.Unwatched(kept.Back) })
}

// wholeOf counts what there is of Mia: her account, her organizations, her tokens, and whether
// this one works.
func (h *hosted) wholeOf(token string) string {
	h.t.Helper()
	var users, members, tokens int
	if err := h.main.DB().QueryRow(`SELECT (SELECT COUNT(*) FROM users WHERE id = ?1), (SELECT COUNT(*) FROM members WHERE user_id = ?1),
		(SELECT COUNT(*) FROM api_tokens WHERE user_id = ?1)`, h.mia.ID).Scan(&users, &members, &tokens); err != nil {
		h.t.Fatal(err)
	}
	works := 0
	if _, _, err := h.main.OrganizationOfToken(token); err == nil {
		works = 1
	}
	return fmt.Sprint(users, members, tokens, works)
}

// ---- the same address again ----

// TestSomebodySignsUpWithTheAddressAgain: they confirm it, are in no organization, and nothing of
// before is theirs. An invite to the address waits for whoever has it.
func TestSomebodySignsUpWithTheAddressAgain(t *testing.T) { // PAY-AC39, ORG-D15
	t.Parallel()
	h, box := withMail(t)
	if err := h.main.RemoveMember(h.box, h.mia.ID, h.ben.ID); err != nil {
		t.Fatal(err)
	}
	invite := h.linkInto(h.box, h.mia.Username)
	h.tells(h.acme, "Hers", h.mia.Username)
	h.as(h.mia, h.acme).deletes(theirPassphrase).saysAll(t, "PAY-AC39", isDeleted)
	h.settled()

	v, link := h.waiting(box, h.mia.Username, hers)
	if h.getsIn(h.mia.Username, hers) {
		t.Error("PAY-AC39 the new account signs in before its address is confirmed")
	}
	verified := v.confirms(link, "Confirm", hers)
	a := plainly(v.lands(v.get(verified.link(t, "Go on"))))
	a.saysAll(t, "PAY-AC39 the new account", nameIt, boxName)
	a.saysNone(t, "PAY-AC39 the new account", acmeName)
	for _, path := range []string{"/admin/forms", "/admin/members", "/admin/account"} {
		if is := sameAnswer(asIfAt(v.get(rootOf(h.acme)+path), h.acme), asIfAt(v.get(rootOf(neverWas)+path), neverWas)); is != "" {
			t.Errorf("PAY-AC39 the new account at %s of the old organization: %s", path, is)
		}
	}
	if h.getsIn(h.mia.Username, theirPassphrase) {
		t.Error("PAY-AC39 the password of before signs in")
	}
	v.lands(v.joinsBy(v.opens(invite)))
	areNow(t, "PAY-AC39 what the new account is in", h.organizationsOf(access.User{ID: h.account(h.mia.Username)}), []string{boxName})
	areNow(t, "PAY-AC39 the people of the old one", h.peopleOf(h.acme), "ada=owner")
}

// TestAFileIsMadeForTheOwnersWhoAreLeft: whoever asked for it deleted their account since. It is
// there for the others, and no email about it goes to an address that is gone.
func TestAFileIsMadeForTheOwnersWhoAreLeft(t *testing.T) { // PAY-AC39, PAY-AC33
	t.Parallel()
	s := inSteps()
	h, box := exports(t, s)
	h.becomes(h.mia, h.acme, roles.Owner)
	mia, ada := h.as(h.mia, h.acme), h.as(h.ada, h.acme)
	mia.asksForFile(prepare)
	s.half(t)
	mia.deletes(theirPassphrase).saysAll(t, "PAY-AC39", isDeleted)
	s.end <- nil
	ada.loads(ada.comesTo("the file to be there", isThere))
	h.settled()
	if n := aboutFiles(box); n != 0 {
		t.Errorf("PAY-AC39 %d emails about the file went out, and nobody who is left asked for it", n)
	}
}

// TestAfterTheNightNothingNamesThem: of the whole main database only what others wrote has the
// address, and nothing in the organization has it.
func TestAfterTheNightNothingNamesThem(t *testing.T) { // PAY-AC39
	t.Parallel()
	h, box := withMail(t)
	h.becomes(h.mia, h.acme, roles.Admin)
	h.tells(h.acme, "Hers", h.mia.Username)
	jons := h.organizationOf(h.jon, "Of Jon")
	h.linkInto(jons, h.mia.Username)
	v := h.as(h.mia, h.acme)
	h.token(h.mia, h.acme)
	h.connected(h.mia, h.box)
	h.browser().asksForReset(h.mia.Username)
	mailTo(t, box, h.mia.Username, 1)
	h.browser().signsIn(h.mia.Username, theirs) // a try that is counted
	h.invited(box, v, ivy, "member")
	v.deletes(theirPassphrase).saysAll(t, "PAY-AC39", isDeleted)
	h.settled()
	h.behind.Round(context.Background())
	h.settled()
	areNow(t, "PAY-AC39 the address stands in", dbfail.Holding(t, h.main.DB(), h.mia.Username), []string{"invites.email"})
	areNow(t, "PAY-AC39 and in those that others wrote to", h.invitesOf(jons) != "" && h.invitesOf(h.acme) == "", true)
	h.in(h.acme, func(s *store.Store) {
		areNow(t, "PAY-AC39 in the organization it stands in", dbfail.Holding(t, s.DB(), h.mia.Username), []string(nil))
	})
}

// ---- an install ----

// TestAnInstallDeletesNoOwnAccount: its page has no such card and there is no such address, for an
// admin as for anybody. How many queries the page takes is TestAPageOfAnInstallAsksNoMoreThanItDid's,
// and that the last account stays is tested in internal/access.
func TestAnInstallDeletesNoOwnAccount(t *testing.T) { // PAY-AC38, ORG-AC29
	t.Parallel()
	r, _, _ := public(t, nil)
	v := admin(t, r)
	page := must(t, v.get("/admin/account"), http.StatusOK)
	page.saysNone(t, "PAY-AC38 an install", "Delete your account", deleteMine, "You leave every organization")
	if strings.Contains(page.body, deletePage) {
		t.Errorf("PAY-AC38 the page of an install has the address %s", deletePage)
	}
	for _, path := range []string{deletePage, "/account/deleted"} {
		never := path + "zz"
		if is := sameAnswer(asIfAt(v.get(path), path), asIfAt(v.get(never), never)); is != "" {
			t.Errorf("PAY-AC38 an install answers %s otherwise than an address it never had: %s", path, is)
		}
		if is := sameAnswer(asIfAt(v.post(path, url.Values{"password": {"admin"}}), path), asIfAt(v.post(never, url.Values{"password": {"admin"}}), never)); is != "" {
			t.Errorf("PAY-AC38 an install answers a post to %s otherwise than an address it never had: %s", path, is)
		}
	}
}
