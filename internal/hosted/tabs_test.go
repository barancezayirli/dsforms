package hosted

import (
	"fmt"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/service"
)

// A form does what its page showed (C1): the browser can have opened another invite since, in
// another tab or by a link on somebody's site, and what is typed is meant for what is read.

// keptInvites is how many invites a browser keeps, so that as many tabs work beside each other.
const keptInvites = 5

// meanwhile is said when the invite of the page is not one of those.
const meanwhile = "Another invite was opened"

// tabs is a browser with invites of two organizations, and who sent them.
type tabs struct {
	*team
	ben   access.User
	other string // the organization of ben, called Harbour
}

func newTabs(t *testing.T) *tabs {
	t.Helper()
	o := newTeam(t)
	x := &tabs{team: o, ben: o.account("ben@people.example")}
	made, err := o.main.CreateOrganization("Harbour", x.ben.ID)
	if err != nil {
		t.Fatal(err)
	}
	x.other = made.ID
	o.jar = map[string]string{}
	return x
}

// link is one of an invite to an address, of Acme or of the other organization.
func (x *tabs) link(organization, to string) string {
	x.t.Helper()
	by := x.ben
	if organization == x.id {
		by = x.ada
	}
	raw, _, err := x.main.CreateInvite(service.Invite{Organization: organization, Email: to, Role: service.Member, By: by.ID, Until: x.now().Add(inviteLife)})
	if err != nil {
		x.t.Fatal(err)
	}
	return "/invite/" + raw
}

// become has somebody sign in in this browser, which keeps what else it has.
func (x *tabs) become(who access.User) {
	x.t.Helper()
	kept := x.jar
	x.as(who)
	kept[auth.CookieName] = x.jar[auth.CookieName]
	x.jar = kept
}

// are fails unless these have a membership or an invite, by name.
func (x *tabs) are(what, organization string, members, invited string) {
	x.t.Helper()
	all, err := x.main.Members(organization)
	if err != nil {
		x.t.Fatal(err)
	}
	var in []string
	for _, one := range all {
		in = append(in, one.Email)
	}
	waiting, err := x.main.Invites(organization)
	if err != nil {
		x.t.Fatal(err)
	}
	var wait []string
	for _, one := range waiting {
		wait = append(wait, one.Email)
	}
	names := func(emails []string) string {
		for i := range emails {
			emails[i] = strings.ToLower(strings.TrimSuffix(emails[i], "@people.example"))
		}
		slices.Sort(emails)
		return strings.Join(emails, " ")
	}
	if g, w := names(in)+" | "+names(wait), members+" | "+invited; g != w {
		x.t.Errorf("C1 %s: the people and the invites are %q, want %q", what, g, w)
	}
}

// signedInNow says whether the browser has a session that is one.
func (x *tabs) signedInNow() bool {
	_, err := x.main.GetSession(x.jar[auth.CookieName])
	return err == nil
}

func filledIn() url.Values { return url.Values{"password": {password}, "terms": {"on"}} }

// TestAnInviteIsNotForWhoeverIsWrittenAlike: their page says that it is for someone else, and
// that of whom it was sent to, in capitals, asks whether to join.
func TestAnInviteIsNotForWhoeverIsWrittenAlike(t *testing.T) { // ORG-AC11, ORG-R20
	t.Parallel()
	x := newTabs(t)
	link := x.link(x.id, "SUSI.ken@think.example")
	for _, twin := range []string{"susi.\u212Aen@think.example", "\u017Fusi.ken@think.example"} {
		x.become(x.account(twin))
		x.then(link, nil, 302, "")
		x.then("/invite", nil, 200, "This invite is for someone else")
	}
	x.become(x.account("susi.ken@think.example"))
	x.then(link, nil, 302, "")
	x.then("/invite", nil, 200, "Join Acme?")
}

// TestTheOlderOfTwoTabsDoesWhatItShows, whichever button is pressed, and so does the newer one after it.
func TestTheOlderOfTwoTabsDoesWhatItShows(t *testing.T) { // C1, ORG-AC11
	t.Parallel()
	t.Run("Join", func(t *testing.T) {
		t.Parallel()
		x := newTabs(t)
		x.become(x.account("jon@people.example"))
		older, newer := x.sees(x.link(x.id, "jon@people.example")), x.sees(x.link(x.other, "jon@people.example"))
		x.presses(older, "Join", nil, 303)
		x.are("the older one, Acme", x.id, "ada jon mia", "")
		x.are("the older one, Harbour", x.other, "ben", "jon")
		x.presses(newer, "Join", nil, 303)
		x.are("then the newer one, Harbour", x.other, "ben jon", "")
	})
	t.Run("No, thanks", func(t *testing.T) {
		t.Parallel()
		x := newTabs(t)
		x.become(x.account("jon@people.example"))
		older, newer := x.sees(x.link(x.id, "jon@people.example")), x.sees(x.link(x.other, "jon@people.example"))
		x.presses(older, "No, thanks", nil, 303)
		x.are("the older one, Acme", x.id, "ada mia", "")
		x.are("the older one, Harbour", x.other, "ben", "jon")
		x.then("/invite", nil, 200, "Join Harbour?") // the browser has forgotten the other one alone
		x.presses(newer, "No, thanks", nil, 303)
		x.are("then the newer one, Harbour", x.other, "ben", "")
	})
	t.Run("Create account and join", func(t *testing.T) {
		t.Parallel()
		x := newTabs(t)
		older, newer := x.sees(x.link(x.id, "ivy@people.example")), x.sees(x.link(x.other, "eve@people.example"))
		// A mistake shows the page of the same invite again.
		x.presses(older, "Create account and join", url.Values{"password": {"short"}, "terms": {"on"}}, 200, "Join Acme", "ivy@people.example")
		x.presses(older, "Create account and join", filledIn(), 303)
		x.are("the older one, Acme", x.id, "ada ivy mia", "")
		x.are("the older one, Harbour", x.other, "ben", "eve")
		x.passwordOf("ivy@people.example", true)
		x.passwordOf("eve@people.example", false)
		delete(x.jar, auth.CookieName)
		x.presses(newer, "Create account and join", url.Values{"password": {"another passphrase"}, "terms": {"on"}}, 303)
		x.are("then the newer one, Harbour", x.other, "ben eve", "")
		x.passwordOf("eve@people.example", false)
	})
	t.Run("Sign out and use the other account", func(t *testing.T) {
		t.Parallel()
		x := newTabs(t)
		x.account("jon@people.example")
		x.become(x.mia)
		older := x.sees(x.link(x.id, "jon@people.example"))
		x.sees(x.link(x.other, "ivy@people.example"))
		path, form := x.form(older, useTheOther)
		w := x.sends("203.0.113.1", "POST", path, form)
		for _, c := range w.Result().Cookies() {
			x.jar[c.Name] = c.Value
		}
		if w.Code != 303 || x.signedInNow() {
			t.Error("C1 the session goes on")
		}
		if page := seen(x.sees(w.Header().Get("Location"))); !strings.Contains(page, "Join Acme") || !strings.Contains(page, "Sign in as jon@people.example to join.") {
			t.Errorf("C1 signed out, the page says %q", page)
		}
	})
	t.Run("Sign in", func(t *testing.T) {
		t.Parallel()
		x := newTabs(t)
		jon := x.account("jon@people.example")
		older := x.sees(x.link(x.id, "jon@people.example"))
		x.sees(x.link(x.other, "jon@people.example"))
		next := x.next(older)
		x.become(jon)
		x.then(next, nil, 200, "Join Acme?")
	})
}

var aTag = regexp.MustCompile(`<[^>]*>`)

// seen is what somebody reads on a page: its words in a row, without the tags among them.
func seen(page string) string {
	return strings.Join(strings.Fields(plainly(html.UnescapeString(aTag.ReplaceAllString(mainOf.FindString(page), "")))), " ")
}

var signsIn = regexp.MustCompile(`<a\b[^>]*\bhref="([^"]*)"[^>]*>\s*Sign in\s*</a>`)

// next is where the way to sign in on a page leads to in the end.
func (x *tabs) next(page string) string {
	x.t.Helper()
	m := signsIn.FindStringSubmatch(page)
	if m == nil {
		x.t.Fatalf("the page has no way to sign in: %s", mainOf.FindString(page))
	}
	to, err := url.Parse(html.UnescapeString(m[1]))
	if err != nil {
		x.t.Fatal(err)
	}
	return to.Query().Get("next")
}

// passwordOf fails unless the password of these tests is that of an account, or not.
func (x *tabs) passwordOf(email string, want bool) {
	x.t.Helper()
	if _, err := x.main.CheckPassword(email, password); (err == nil) != want {
		x.t.Errorf("C1 the password that was typed is that of %s: %v, want %v", email, !want, want)
	}
}

// TestAsManyTabsAsABrowserKeeps: each works, however often one of the links is opened again.
func TestAsManyTabsAsABrowserKeeps(t *testing.T) { // C1
	t.Parallel()
	x := newTabs(t)
	first := x.sees(x.link(x.id, "ivy@people.example"))
	var last string
	for n := range keptInvites - 1 {
		last = x.link(x.other, fmt.Sprintf("a%d@people.example", n))
		x.sees(last)
	}
	for range keptInvites { // a page that is loaded again, and a mail program that opens links
		x.sees(last)
	}
	x.presses(first, "Create account and join", filledIn(), 303)
	x.passwordOf("ivy@people.example", true)
	x.are("the first of them", x.id, "ada ivy mia", "")
}

// TestALinkOfSomebodyElseWhileAPasswordIsTyped: a site can have a browser open any number of
// invites of its own. Nobody's password ends in an account that is not theirs.
func TestALinkOfSomebodyElseWhileAPasswordIsTyped(t *testing.T) { // C1, ORG-AC34
	t.Parallel()
	x := newTabs(t)
	page := x.sees(x.link(x.id, "ivy@people.example"))
	var newest string
	for n := range keptInvites {
		newest = fmt.Sprintf("theirs%d@people.example", n)
		x.sees(x.link(x.other, newest))
	}
	path, form := x.form(page, "Create account and join")
	for name, values := range filledIn() {
		form[name] = values
	}
	code, answer := x.ask("POST", path, form)
	if code != 200 || !strings.Contains(answer, meanwhile) || !strings.Contains(answer, newest) {
		t.Errorf("C1 it answers %d, want the page of the newest with %q: %s", code, meanwhile, mainOf.FindString(answer))
	}
	if strings.Contains(answer, password) {
		t.Error("C1 what was typed for one stands on the page of another")
	}
	if x.signedInNow() {
		t.Error("C1 somebody is signed in")
	}
	x.are("of the page", x.id, "ada mia", "ivy")
	all, err := x.main.Members(x.other)
	if err != nil || len(all) != 1 {
		t.Errorf("C1 of the others %d are in it, %v; want ben alone", len(all), err)
	}
	for n := range keptInvites {
		x.passwordOf(fmt.Sprintf("theirs%d@people.example", n), false)
	}
	x.passwordOf("ivy@people.example", false)
	// The page that came is one to act on.
	x.presses(answer, "Create account and join", filledIn(), 303)
	x.passwordOf(newest, true)
}

// TestAnInviteThatIsGoneFromTheBrowser: no button of its page does anything to another.
func TestAnInviteThatIsGoneFromTheBrowser(t *testing.T) { // C1
	t.Parallel()
	for button, who := range map[string]string{"Join": "jon@people.example", "No, thanks": "jon@people.example", useTheOther: "ben@people.example"} {
		t.Run(button, func(t *testing.T) {
			t.Parallel()
			x := newTabs(t)
			x.account("jon@people.example")
			u, err := x.main.GetUserByUsername(who)
			if err != nil {
				t.Fatal(err)
			}
			x.become(u)
			page := x.sees(x.link(x.id, "jon@people.example"))
			for n := range keptInvites {
				x.sees(x.link(x.other, fmt.Sprintf("a%d@people.example", n)))
			}
			path, form := x.form(page, button)
			code, answer := x.ask("POST", path, form)
			all, err := x.main.Invites(x.other)
			if err != nil || len(all) != keptInvites {
				t.Errorf("C1 of the others %d wait, %v; want all %d", len(all), err, keptInvites)
			}
			if button == useTheOther {
				if !x.signedInNow() || code != 200 || !strings.Contains(answer, meanwhile) {
					t.Errorf("C1 it answers %d, and the session is there: %v; want the page with %q and nothing done", code, x.signedInNow(), meanwhile)
				}
				return
			}
			// Whoever is signed in with its address has it in their menu all the same.
			if code == 200 && !strings.Contains(answer, meanwhile) || code != 200 && code != 303 {
				t.Errorf("C1 it answers %d: %s", code, mainOf.FindString(answer))
			}
		})
	}
}

// TestAFormThatNamesNoInviteDoesNothing.
func TestAFormThatNamesNoInviteDoesNothing(t *testing.T) { // C1
	t.Parallel()
	for what, id := range map[string]string{"none": "", "one that is none": "nothing", "the secret": "the secret"} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			x := newTabs(t)
			link := x.link(x.id, "ivy@people.example")
			x.sees(link)
			form := filledIn()
			form.Set("do", "join")
			if id == "the secret" {
				id = strings.TrimPrefix(link, "/invite/")
			}
			if id != "" {
				form.Set("id", id)
			}
			if code, _ := x.ask("POST", "/invite", form); code >= 500 {
				t.Errorf("C1 it answers %d", code)
			}
			x.are("nothing is done", x.id, "ada mia", "ivy")
			x.passwordOf("ivy@people.example", false)
		})
	}
}

// TestTheBrowserForgetsAnInviteThatWasAnswered: with yes, with no, and by whoever is in it.
func TestTheBrowserForgetsAnInviteThatWasAnswered(t *testing.T) { // C1, ORG-AC34
	t.Parallel()
	for what, answers := range map[string]func(x *tabs){
		"No, thanks": func(x *tabs) {
			x.become(x.account("jon@people.example"))
			x.presses(x.sees(x.link(x.id, "jon@people.example")), "No, thanks", nil, 303)
		},
		"Join": func(x *tabs) {
			x.become(x.account("jon@people.example"))
			x.presses(x.sees(x.link(x.id, "jon@people.example")), "Join", nil, 303)
		},
		"Create account and join": func(x *tabs) {
			x.presses(x.sees(x.link(x.id, "ivy@people.example")), "Create account and join", filledIn(), 303)
		},
		"in it already": func(x *tabs) {
			page := x.link(x.id, "mia2@people.example")
			if _, err := x.main.DB().Exec("UPDATE users SET username = 'mia2@people.example' WHERE id = ?", x.mia.ID); err != nil {
				x.t.Fatal(err)
			}
			x.become(x.mia)
			x.presses(x.sees(page), "Join", nil, 200, "You are in Acme already")
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			x := newTabs(t)
			answers(x)
			if left := x.jar[inviteCookie]; left != "" {
				t.Errorf("ORG-AC34 answered with %s, the browser keeps %q", what, left)
			}
		})
	}
}

// TestSendItAgainSendsToTheAddressOnItsPage, when the browser signed up somebody else since:
// or it sends to nobody, and says whom the page is about now.
func TestSendItAgainSendsToTheAddressOnItsPage(t *testing.T) { // C1, ORG-AC2
	t.Parallel()
	o := newTeam(t)
	o.jar = map[string]string{}
	o.then("/signup", url.Values{"email": {"ivy@people.example"}, "password": {password}, "terms": {"on"}}, 302)
	older := o.sees("/verify")
	o.then("/signup", url.Values{"email": {"eve@people.example"}, "password": {password}, "terms": {"on"}}, 302)
	newer := o.sees("/verify")
	letters := func(to string) (n int) {
		for _, one := range o.mail.all {
			if one.to == to {
				n++
			}
		}
		return n
	}
	path, form := o.form(older, "Send it again")
	code, page := o.ask("POST", path, form)
	if code == 302 {
		page = o.sees("/verify")
	}
	if n := letters("eve@people.example"); n != 1 {
		t.Errorf("C1 the page names ivy, and eve has %d emails, want the one from before", n)
	}
	if letters("ivy@people.example") == 1 && (!strings.Contains(page, "eve@people.example") || strings.Contains(page, "Sent again.")) {
		t.Errorf("C1 nothing was sent, and the page says %s", mainOf.FindString(page))
	}
	path, form = o.form(newer, "Send it again")
	o.then(path, form, 302)
	if n := letters("eve@people.example"); n != 2 {
		t.Errorf("C1 pressed on the page of eve, she has %d emails, want one more", n)
	}
}
