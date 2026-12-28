package main

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
)

// Agents beside organizations and their people (T9 and T11 of phase 2 together): the question
// of an app is kept on the way to an organization, and who is out of one has nothing there.
// What a cookie of a question may hold is in internal/hosted/question_test.go.

const makesOne = "Create organization"

// names types the name of an organization into the page that asks for one, and presses its
// button. It gives the answer, which leads on.
func (v *visitor) names(page answer, name string) answer {
	v.t.Helper()
	page.saysAll(v.t, "ORG-AC8", nameIt)
	return v.press(page, makesOne, typing{"Name": name})
}

// joinsBy presses the button of an invite that is open, and gives the answer, which leads on.
func (v *visitor) joinsBy(page answer) answer {
	v.t.Helper()
	if page.buttonOf("Join") == nil {
		return v.press(page, "Create account and join", typing{"Password": hers, terms: "on"})
	}
	return v.press(page, "Join", nil)
}

// organizationNamed is the id of the one with this name that somebody is in.
func (h *hosted) organizationNamed(who, name string) string {
	h.t.Helper()
	all, err := h.main.MembershipsOf(h.account(who))
	if err != nil {
		h.t.Fatal(err)
	}
	for _, one := range all {
		if h.nameOf(one.Organization) == name {
			return one.Organization
		}
	}
	h.t.Fatalf("%s is in no organization called %q", who, name)
	return ""
}

// led fails unless an answer leads to the question of an app, as it was asked.
func (a *app) led(t *testing.T, when string, to answer) {
	t.Helper()
	if to.to != a.question {
		t.Errorf("ORG-AC15 %s, the browser is led to %q (%d), want to the question of the app", when, to.to, to.status)
	}
}

// home fails unless an answer leads into an organization, and to no question.
func home(t *testing.T, when string, to answer) {
	t.Helper()
	if !strings.HasPrefix(to.to, "/o/") || !strings.HasSuffix(to.to, "/admin") {
		t.Errorf("ORG-AC15 %s, the browser is led to %q (%d), want to the organization", when, to.to, to.status)
	}
}

// wayIn is what somebody does between the question of an app and being in an organization.
type wayIn struct {
	who    string // their email
	name   string // of the organization that they come to
	begins func(h *hosted) *visitor
	goes   func(h *hosted, box *postbox.Box, v *visitor, a *app) answer // the answer that leads on
}

func signedOut(h *hosted) *visitor { return h.browser() }

// signsUpAndNames is from the page of the sign-in to an organization of one's own.
func signsUpAndNames(h *hosted, box *postbox.Box, v *visitor, a *app) answer {
	page := must(h.t, v.lands(v.get(a.question)), http.StatusOK)
	page = must(h.t, v.get(page.link(h.t, "Create an account")), http.StatusOK)
	v.lands(v.press(page, "Create account", typing{"Email": ivy, "Password": hers, terms: "on"}))
	v.confirms(linkIn(h.t, mailTo(h.t, box, ivy, 1)), "Confirm", hers)
	page = v.lands(v.get("/admin"))
	page = v.names(page, "evil.example") // a mistake on the way loses nothing
	return v.names(page, "Ivy's")
}

var waysToOne = map[string]wayIn{
	"signing up, the link of the email and a name": {ivy, "Ivy's", signedOut, signsUpAndNames},
	"the same with a session that has ended": {ivy, "Ivy's", func(h *hosted) *visitor {
		v := h.browser()
		v.hold("formward_session", "zz-ended")
		return v
	}, signsUpAndNames},
	"signing in and a name": {"jon@people.example", "Jon's", signedOut, func(h *hosted, _ *postbox.Box, v *visitor, a *app) answer {
		in := v.press(v.lands(v.get(a.question)), "Sign in", typing{"Email": h.jon.Username, "Password": theirPassphrase})
		return v.names(v.lands(in), "Jon's")
	}},
	"a name alone": {"jon@people.example", "Jon's", func(h *hosted) *visitor { return h.as(h.jon, h.acme) }, func(_ *hosted, _ *postbox.Box, v *visitor, a *app) answer {
		return v.names(v.lands(v.get(a.question)), "Jon's")
	}},
	"an invite for somebody new": {ivy, acmeName, signedOut, func(h *hosted, box *postbox.Box, v *visitor, a *app) answer {
		link := h.invited(box, h.as(h.ada, h.acme), ivy, "member")
		must(h.t, v.lands(v.get(a.question)), http.StatusOK)
		return v.joinsBy(v.opens(link))
	}},
	"an invite and signing in from its page": {"jon@people.example", acmeName, signedOut, func(h *hosted, box *postbox.Box, v *visitor, a *app) answer {
		link := h.invited(box, h.as(h.ada, h.acme), h.jon.Username, "admin")
		must(h.t, v.lands(v.get(a.question)), http.StatusOK)
		return v.joinsBy(v.goesOnAs(v.opens(link), h.jon.Username, theirPassphrase))
	}},
	"an invite in place of a name": {"jon@people.example", acmeName, func(h *hosted) *visitor { return h.as(h.jon, h.acme) }, func(h *hosted, box *postbox.Box, v *visitor, a *app) answer {
		link := h.invited(box, h.as(h.ada, h.acme), h.jon.Username, "member")
		must(h.t, v.lands(v.get(a.question)), http.StatusOK)
		return v.joinsBy(v.opens(link))
	}},
	"an invite to a second one": {"ben@people.example", acmeName, signedOut, func(h *hosted, box *postbox.Box, v *visitor, a *app) answer {
		link := h.invited(box, h.as(h.ada, h.acme), h.ben.Username, "member")
		must(h.t, v.lands(v.get(a.question)), http.StatusOK)
		return v.joinsBy(v.goesOnAs(v.opens(link), h.ben.Username, theirPassphrase))
	}},
}

// TestAnAppsQuestionIsKeptOnTheWayToAnOrganization, to its end with a code for that one; and
// then it is forgotten.
func TestAnAppsQuestionIsKeptOnTheWayToAnOrganization(t *testing.T) { // ORG-AC15, ORG-AC10, ORG-AC11
	t.Parallel()
	for what, w := range waysToOne {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			h, box := withMail(t)
			a, v := h.app("Assistant"), w.begins(h)
			on := w.goes(h, box, v, a)
			a.led(t, "in an organization", on)
			id := h.organizationNamed(w.who, w.name)

			page := v.askedBy(a)
			if c := page.organizations(t); !slices.Contains(c.names, w.name) {
				t.Errorf("ORG-AC15 the one they came to can't be chosen, but %q", c.names)
			}
			p := a.fetches(a.lets(v, id))
			if in := value(t, h.main.DB(), "SELECT organization_id FROM oauth_grants WHERE client_id = ?", a.id); p.status != http.StatusOK || in != id {
				t.Errorf("ORG-AC15 the app is answered %d, and is let into %q, want %q", p.status, in, id)
			}

			next := h.box
			if w.who == h.ben.Username {
				next = h.organizationOfAnother(t)
			}
			home(t, "once the question was shown, another organization is joined", v.joinsBy(v.opens(h.linkInto(next, w.who))))
		})
	}
}

// organizationOfAnother is a new one of jon.
func (h *hosted) organizationOfAnother(t *testing.T) string {
	t.Helper()
	return h.organizationOf(h.jon, "Of Jon")
}

// organizationOf is a new one that somebody makes, who has none of their own.
func (h *hosted) organizationOf(who access.User, name string) string {
	h.t.Helper()
	made, err := h.main.CreateOrganization(name, who.ID)
	if err != nil {
		h.t.Fatal(err)
	}
	if err := h.orgs.Make(made.ID); err != nil {
		h.t.Fatal(err)
	}
	return made.ID
}

// linkInto is that of an invite which no email carries.
func (h *hosted) linkInto(id, email string) string {
	h.t.Helper()
	by := h.ben
	if id == h.acme {
		by = h.ada
	} else if id != h.box {
		by = h.jon
	}
	raw, _, err := h.main.CreateInvite(service.Invite{Organization: id, Email: email, Role: service.Member, By: by.ID, Until: h.now().AddDate(0, 0, 7)})
	if err != nil {
		h.t.Fatal(err)
	}
	return "/invite/" + raw
}

// TestAQuestionThatWasShownIsNotLedToAgain, answered or not, and neither is an older one of
// two.
func TestAQuestionThatWasShownIsNotLedToAgain(t *testing.T) { // ORG-AC15
	t.Parallel()
	h := theService(t, withApps)
	first, second, v := h.app("First"), h.app("Second"), h.as(h.jon, h.acme)
	v.lands(v.get(first.question))
	second.led(t, "asked by two apps, the last", v.names(v.lands(v.get(second.question)), "Jon's"))
	v.askedBy(second) // and nothing is pressed
	home(t, "after it was shown", v.joinsBy(v.opens(h.linkInto(h.acme, h.jon.Username))))

	// Whoever signs in is led to it by the address, which is not a second time after it.
	mia := h.browser()
	in := mia.press(mia.lands(mia.get(first.question)), "Sign in", typing{"Email": h.mia.Username, "Password": theirPassphrase})
	first.led(t, "signed in", in)
	mia.askedBy(first)
	home(t, "joining another after that", mia.joinsBy(mia.opens(h.linkInto(h.organizationNamed(h.jon.Username, "Jon's"), h.mia.Username))))
}

// TestAQuestionThatNeverCameUpIsNotLedToAgain: somebody was led to it, and closed the tab.
func TestAQuestionThatNeverCameUpIsNotLedToAgain(t *testing.T) { // ORG-AC15
	t.Parallel()
	h := theService(t, withApps)
	a, jon := h.app("Assistant"), h.as(h.jon, h.acme)
	a.led(t, "asked in none", jon.names(jon.lands(jon.get(a.question)), "Jon's"))
	home(t, "after he was led to it", jon.joinsBy(jon.opens(h.linkInto(h.acme, h.jon.Username))))
}

// TestAQuestionIsKeptOverAForgottenPassword: the first sign-in with the new one leads to it,
// and no later one does, whether it came up or not.
func TestAQuestionIsKeptOverAForgottenPassword(t *testing.T) { // ORG-AC15, ORG-AC10
	t.Parallel()
	for what, shown := range map[string]bool{"and it is shown": true, "and it never comes up": false} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			h, box := withMail(t)
			a, v := h.app("Assistant"), h.browser()
			signsIn := func(page answer) answer {
				return v.press(page, "Sign in", typing{"Email": h.ben.Username, "Password": hers})
			}
			page := must(t, v.lands(v.get(a.question)), http.StatusOK)
			page = must(t, v.get(page.link(t, "Forgot your password?")), http.StatusOK)
			v.lands(v.press(page, "Send the link", typing{"Email": h.ben.Username}))
			done := v.resets(linkIn(t, mailTo(t, box, h.ben.Username, 1)), hers)
			page = must(t, v.get(done.link(t, "Sign in")), http.StatusOK)
			page = v.lands(v.press(page, "Sign in", typing{"Email": h.ben.Username, "Password": theirPassphrase})) // the old one loses nothing
			a.led(t, "signed in with the new password", signsIn(page))
			if shown {
				h.sees(t, "let in after that", a.fetches(a.lets(v, h.box)).Access, h.box)
			}

			other := h.browser() // that no app asked
			plain := other.signsIn(h.ben.Username, hers)
			v.lands(v.press(v.lands(v.get("/admin")), "Sign out", nil))
			if again := signsIn(must(t, v.get("/admin/login"), http.StatusOK)); again.to != plain.to {
				t.Errorf("ORG-AC15 the next sign-in leads to %q, want %q as in any browser", again.to, plain.to)
			}
			home(t, "joining another after that", v.joinsBy(v.opens(h.linkInto(h.acme, h.ben.Username))))
		})
	}
}

// TestAnAppIsOfferedWhereSomebodyIsNow: what they joined or made is there at once, what they
// are out of never is, and the page that was open before is held to that too.
func TestAnAppIsOfferedWhereSomebodyIsNow(t *testing.T) { // ORG-AC15, ORG-AC14, E2
	t.Parallel()
	const boxName = "Boxworks zz-box"
	offered := func(v *visitor, a *app) []string { t.Helper(); return v.askedBy(a).organizations(t).names }
	t.Run("joined or made", func(t *testing.T) {
		t.Parallel()
		h := theService(t, withApps)
		a, ben := h.app("Assistant"), h.as(h.ben, h.box)
		before := ben.askedBy(a)
		tab := h.as(h.ben, h.box)
		home(t, "joined in another browser", tab.joinsBy(tab.opens(h.linkInto(h.acme, h.ben.Username))))
		if got, want := offered(ben, a), []string{acmeName, boxName}; !slices.Equal(got, want) {
			t.Errorf("ORG-AC15 just joined, he is offered %q, want %q", got, want)
		}
		// The page of before shows the forms of its own, and offers the new one from then on.
		if got := must(t, ben.lands(ben.answers(before, showForms, nil)), http.StatusOK).organizations(t).names; !slices.Contains(got, acmeName) {
			t.Errorf("ORG-AC15 the page of before is shown again and offers %q", got)
		}
		p := a.fetches(codeOf(t, ben.answers(before, "Allow", nil)))
		h.sees(t, "allowed on the page of before", p.Access, h.box)
	})
	for how, out := range map[string]func(h *hosted){
		"left":    func(h *hosted) { h.as(h.mia, h.acme).leaves() },
		"removed": func(h *hosted) { h.as(h.ada, h.acme).removes(h.mia) },
	} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			h := theService(t, withApps)
			a, mia := h.app("Assistant"), h.as(h.mia, h.acme)
			ofAcme, ofBox := mia.shows(mia.shows(mia.askedBy(a), boxName), acmeName), mia.shows(mia.askedBy(a), boxName)
			out(h)
			before := h.granted()
			for _, button := range []string{"Allow", showForms} {
				if got := mia.lands(mia.answers(ofAcme, button, nil)); strings.Contains(got.body, "zz-acme") || got.status >= 500 {
					t.Errorf("ORG-AC15 %q on the page of before is answered %d, %.500s", button, got.status, got.reads())
				}
			}
			if got := h.granted(); got != before {
				t.Errorf("ORG-AC15 the page of before lets an app in:\n%s", got)
			}
			if got := offered(mia, a); !slices.Equal(got, []string{boxName}) {
				t.Errorf("ORG-AC15 she is offered %q, want the other alone", got)
			}
			p := a.fetches(codeOf(t, mia.answers(ofBox, "Allow", nil)))
			h.sees(t, "of the one she is in", p.Access, h.box)
		})
	}
	t.Run("out of the last one", func(t *testing.T) {
		t.Parallel()
		h := theService(t, withApps)
		h.joins(h.jon, h.acme, h.ada)
		a, jon := h.app("Assistant"), h.as(h.jon, h.acme)
		page := jon.askedBy(a)
		jon.leaves()
		before := h.granted()
		got := jon.lands(jon.answers(page, "Allow", nil))
		got.saysAll(t, "ORG-AC15", nameIt)
		if h.granted() != before || strings.Contains(got.body, "zz-acme") {
			t.Errorf("ORG-AC15 in none any more he lets an app in, or is told of it: %.400s", got.reads())
		}
		a.led(t, "asked once more and with one of his own", jon.names(jon.lands(jon.get(a.question)), "Jon's"))
	})
}

// has is what somebody gave their agents in one organization: a token, an app that is
// connected, one whose code is on its way, and one whose question is open.
type has struct {
	token           string
	app, half, asks *app
	given           pair
	code            string
	v               *visitor
	page            answer
}

func (h *hosted) givesAll(who access.User, id string) (x has) {
	h.t.Helper()
	x.token = h.token(who, id)
	x.app, x.given = h.connected(who, id)
	x.half, x.asks, x.v = h.app("Half connected"), h.app("Asks"), h.as(who, id)
	x.code = x.half.lets(x.v, id)
	if x.page = x.v.askedBy(x.asks); x.page.organizations(h.t).chosen != h.nameOf(id) {
		x.page = x.v.shows(x.page, h.nameOf(id))
	}
	return x
}

// TestThePageOfTheMembersEndsWhatAgentsHave: "Remove" and "Leave" end all of it there and
// nothing elsewhere, and another role limits it from the next question on.
func TestThePageOfTheMembersEndsWhatAgentsHave(t *testing.T) { // ORG-AC14, ORG-AC15, ORG-R9, E2
	t.Parallel()
	for how, out := range map[string]func(h *hosted){
		"Leave":  func(h *hosted) { h.as(h.mia, h.acme).leaves() },
		"Remove": func(h *hosted) { h.as(h.ada, h.acme).removes(h.mia) },
	} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			onAHeldClock(t, func(t *testing.T) {
				h := theService(t, withApps)
				here, there := h.givesAll(h.mia, h.acme), h.givesAll(h.mia, h.box)
				ada := h.token(h.ada, h.acme)
				out(h)
				h.ended(t, "her token", here.token)
				h.ended(t, "her app", here.given.Access)
				if got := here.app.renews(here.given.Refresh); got.status != http.StatusBadRequest || got.Error != "invalid_grant" {
					t.Errorf("ORG-AC14 her app renews its access: %d %q", got.status, got.said)
				}
				if got := here.half.fetches(here.code); got.status != http.StatusBadRequest || got.Error != "invalid_grant" {
					t.Errorf("ORG-AC14 the code on its way gives access: %d %q", got.status, got.said)
				}
				if got := here.v.answers(here.page, "Allow", nil); codeOf(t, got) != "" {
					t.Error("ORG-AC14 the question that was open lets an app in")
				}
				h.sees(t, "of ada", ada, h.acme)
				h.sees(t, "of hers in the other", there.token, h.box)
				h.sees(t, "of her app in the other", there.given.Access, h.box)
				h.sees(t, "of the code in the other", there.half.fetches(there.code).Access, h.box)
				h.sees(t, "of the question in the other", there.asks.fetches(codeOf(t, there.v.answers(there.page, "Allow", nil))).Access, h.box)
			})
		})
	}
	t.Run("another role", func(t *testing.T) {
		t.Parallel()
		onAHeldClock(t, func(t *testing.T) {
			h := theService(t, withApps)
			h.becomes(h.mia, h.acme, roles.Admin)
			a, half, open, mia := h.app("Assistant"), h.app("Half connected"), h.app("Asks"), h.as(h.mia, h.acme)
			given := a.in(h.mia, h.acme, "read", "write", "delete")
			code := half.lets(mia, h.acme, "read", "write", "delete")
			page := mia.askedBy(open)
			if page.organizations(t).chosen != acmeName {
				page = mia.shows(page, acmeName)
			}
			h.as(h.ada, h.acme).setsRole(h.mia, "member")
			if got := mia.answers(page, "Allow", func(f url.Values) { f["scopes"] = []string{"read", "delete"} }); got.to != "" {
				t.Errorf("ORG-R9 the question that was open lets an app delete: %q", got.to)
			}
			for what, p := range map[string]pair{"of before": given, "of the code on its way": half.fetches(code)} {
				if said := h.asks(p.Access, "delete_submission", map[string]any{"submission_id": "zz-acme-1"}); !strings.Contains(said, `"refused"`) {
					t.Errorf("ORG-R9 the app %s deletes for a member: %.300s", what, said)
				}
				h.sees(t, what, p.Access, h.acme)
			}
			if n := h.has(h.acme, "submissions", "About zz-acme"); n != 3 {
				t.Errorf("ORG-R9 %d of 3 messages are left", n)
			}
		})
	})
}

// TestNothingIsLeftOfWhoeverIsTakenOutAsTheyLetAnAppIn: at the same moment she allows an app,
// makes a token and an app fetches its access. Whichever comes first, nothing of hers stays.
func TestNothingIsLeftOfWhoeverIsTakenOutAsTheyLetAnAppIn(t *testing.T) { // ORG-AC14, ORG-AC15, E2
	t.Parallel()
	for how, out := range map[string]func(ada, mia *visitor, h *hosted){
		"Leave":  func(_, mia *visitor, _ *hosted) { mia.leaves() },
		"Remove": func(ada, _ *visitor, h *hosted) { ada.removes(h.mia) },
	} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			onAHeldClock(t, func(t *testing.T) {
				h := theService(t, withApps)
				ada := h.as(h.ada, h.acme)
				for range 6 {
					x, tab := h.givesAll(h.mia, h.acme), h.as(h.mia, h.acme)
					makes := filled(t, must(t, tab.get(tab.root+newToken), http.StatusOK), tab.root+addToken)
					makes.Set("name", "Meanwhile")
					do := []func(){
						func() { out(ada, h.as(h.mia, h.acme), h) },
						func() { _ = x.v.answers(x.page, "Allow", nil) },
						func() { _ = tab.post(tab.root+addToken, makes) }, // it may be too late
						func() { x.half.fetches(x.code) },
						func() { x.app.renews(x.given.Refresh) },
					}
					begin, done := make(chan struct{}), make(chan struct{}, len(do))
					for _, one := range do {
						go func() { defer func() { done <- struct{}{} }(); <-begin; one() }()
					}
					close(begin)
					for range do {
						<-done
					}
					if left := value(t, h.main.DB(), `SELECT coalesce(group_concat(what), '') FROM (SELECT 'token' AS what, user_id, organization_id FROM api_tokens
					UNION ALL SELECT 'app', user_id, organization_id FROM oauth_grants UNION ALL SELECT 'code', user_id, organization_id FROM oauth_auth_codes)
					WHERE user_id = ? AND organization_id = ?`, h.mia.ID, h.acme); left != "" {
						t.Fatalf("ORG-AC14 she is out, and has %s there", left)
					}
					h.joins(h.mia, h.acme, h.ada)
				}
			})
		})
	}
}

// TestAPlanWithoutAgentsIsMetOnTheWay: whoever has just named their organization is told why
// no app can be let in there, and the way back to the app stays.
func TestAPlanWithoutAgentsIsMetOnTheWay(t *testing.T) { // ORG-AC26, ORG-AC15
	t.Parallel()
	h := theService(t, withAppsAndContact)
	h.agentsIn(false)
	a, jon := h.app("Assistant"), h.as(h.jon, h.acme)
	on := jon.names(jon.lands(jon.get(a.question)), "Jon's")
	a.led(t, "with a plan without agents", on)
	page := must(t, jon.lands(on), http.StatusOK)
	page.withoutAgents(t, true, "Jon%27s")
	if page.buttonOf("Allow") != nil || len(scopesOn(page)) > 0 {
		t.Errorf("ORG-AC26 there is something to allow: %q, %q", buttonsOf(page), scopesOn(page))
	}
	if got := jon.answers(page, "Don't allow", nil); !strings.HasPrefix(got.to, callback+"?") || !strings.Contains(got.to, "access_denied") {
		t.Errorf("ORG-AC26 the way back to the app leads to %q", got.to)
	}
	h.agentsIn(true)
	if code := a.lets(jon, h.organizationNamed(h.jon.Username, "Jon's")); code == "" {
		t.Error("ORG-AC26 with agents in the plan no app is let in")
	}
}

// TestFiftyAppsInOneAreNoneInTheNext: met on the way from an invite, the number is that of the
// organization that is chosen.
func TestFiftyAppsInOneAreNoneInTheNext(t *testing.T) { // ORG-AC15, E16
	t.Parallel()
	h := theService(t, withApps)
	h.connects(h.ben, h.box, 50)
	a, v := h.app("Assistant"), h.browser()
	must(t, v.lands(v.get(a.question)), http.StatusOK)
	on := v.joinsBy(v.goesOnAs(v.opens(h.linkInto(h.acme, h.ben.Username)), h.ben.Username, theirPassphrase))
	a.led(t, "with 50 apps in another", on)
	page := must(t, v.lands(on), http.StatusOK)
	full := page
	if page.organizations(t).chosen != "Boxworks zz-box" {
		full = v.shows(page, "Boxworks zz-box")
	}
	full.saysAll(t, "E16", manyApps)
	if full.buttonOf("Allow") != nil {
		t.Error("E16 with 50 connected apps one more can be allowed")
	}
	free := v.shows(full, acmeName)
	free.saysNone(t, "E16", manyApps)
	h.sees(t, "of the one just joined", a.fetches(codeOf(t, v.answers(free, "Allow", nil))).Access, h.acme)

	// Leaving gives the places back: from the naming page nothing stands in the way.
	h.joins(h.jon, h.acme, h.ada)
	h.connectsMore(h.jon, h.acme)
	jon := h.as(h.jon, h.acme)
	jon.leaves()
	next := h.app("Next")
	on = jon.names(jon.lands(jon.get(next.question)), "Jon's")
	next.led(t, "after leaving one with 50 apps", on)
	last := must(t, jon.lands(on), http.StatusOK)
	last.saysNone(t, "E16", manyApps)
	if code := codeOf(t, jon.answers(last, "Allow", nil)); code == "" {
		t.Error("E16 after leaving the one with 50 apps none can be allowed in a new one")
	}
}

// connectsMore is connects for the apps that connects has made.
func (h *hosted) connectsMore(who access.User, id string) {
	h.t.Helper()
	if _, err := h.main.DB().Exec("INSERT INTO oauth_grants (id, client_id, user_id, organization_id, redirect_uri, scopes) SELECT 'more-' || id, id, ?, ?, ?, 'read' FROM oauth_clients WHERE id LIKE 'robot-%'", who.ID, id, callback); err != nil {
		h.t.Fatal(err)
	}
}

// TestTwoTabsWithAQuestionAndAnInvite: each does what its page shows, whichever is first, and
// the question is come to once.
func TestTwoTabsWithAQuestionAndAnInvite(t *testing.T) { // C1, ORG-AC15, ORG-AC11
	t.Parallel()
	begins := func(t *testing.T) (h *hosted, a *app, jon *visitor, naming, invite answer) {
		h = theService(t, withApps)
		a, jon = h.app("Assistant"), h.as(h.jon, h.acme)
		naming = jon.lands(jon.get(a.question))
		return h, a, jon, naming, jon.opens(h.linkInto(h.acme, h.jon.Username))
	}
	t.Run("the invite first", func(t *testing.T) {
		t.Parallel()
		h, a, jon, naming, invite := begins(t)
		on := jon.joinsBy(invite)
		a.led(t, "joined in the other tab", on)
		page := jon.lands(on)
		home(t, "then a name in the first tab", jon.names(naming, "Jon's"))
		areNow(t, "ORG-AC8 what he is in", h.organizationsOf(h.jon), []string{acmeName, "Jon's"})
		// The question that is open was asked in Acme, and is answered there.
		h.sees(t, "of the open question", a.fetches(codeOf(t, jon.answers(page, "Allow", nil))).Access, h.acme)
	})
	t.Run("the name first", func(t *testing.T) {
		t.Parallel()
		h, a, jon, naming, invite := begins(t)
		on := jon.names(naming, "Jon's")
		a.led(t, "named in the first tab", on)
		page := jon.lands(on)
		home(t, "then the invite in the other", jon.joinsBy(invite))
		areNow(t, "ORG-AC11 the people", h.peopleOf(h.acme), "ada=owner jon=member mia=member")
		own := h.organizationNamed(h.jon.Username, "Jon's")
		if a.fetches(codeOf(t, jon.answers(page, "Allow", nil))); value(t, h.main.DB(), "SELECT organization_id FROM oauth_grants WHERE client_id = ?", a.id) != own {
			t.Error("C1 the question that was open is answered for another organization than it showed")
		}
	})
	t.Run("signed out", func(t *testing.T) {
		t.Parallel()
		h := theService(t, withApps)
		a, v := h.app("Assistant"), h.browser()
		signIn := v.lands(v.get(a.question))
		link := h.linkInto(h.acme, h.ben.Username)
		v.opens(link)
		in := v.press(signIn, "Sign in", typing{"Email": h.ben.Username, "Password": theirPassphrase})
		a.led(t, "signed in on the tab of the question", in)
		v.lands(in)
		home(t, "then the invite in the other", v.joinsBy(v.opens(link)))
	})
}
