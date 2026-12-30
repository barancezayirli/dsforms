package main

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/roles"
)

// The tokens and connected apps of an organization (T11 of phase 2): who sees whose, who may
// end which, and that a token just made waits for whoever made it. What is expected is §5a of
// the spec and what is drawn (settings.tokens).

// staff are the people of Acme here: two who own it, two admins and two members.
type staff struct {
	*hosted
	all  map[string]access.User
	role map[string]roles.Role
}

func withStaff(t *testing.T) staff {
	t.Helper()
	h := theService(t, withApps)
	s := staff{h, map[string]access.User{"ada": h.ada, "ben": h.ben, "mia": h.mia, "jon": h.jon},
		map[string]roles.Role{"ada": roles.Owner, "omar": roles.Owner, "ben": roles.Admin, "eve": roles.Admin, "mia": roles.Member, "jon": roles.Member}}
	for _, name := range []string{"omar", "eve"} {
		u, err := h.main.CreateAccount(name+"@people.example", theirPassphrase, "2027-01")
		if err != nil {
			t.Fatal(err)
		}
		s.all[name] = u
	}
	for name, role := range s.role {
		if name != "ada" && name != "mia" { // who are in it
			h.joins(s.all[name], h.acme, h.ada)
			h.becomes(s.all[name], h.acme, role)
		}
	}
	return s
}

// mayEnd is §5a: whose tokens and apps somebody sees and may end.
func (s staff) mayEnd(name string) (whose []string) {
	for other, role := range s.role {
		if other == name || s.role[name] == roles.Owner || s.role[name] == roles.Admin && role == roles.Member {
			whose = append(whose, other)
		}
	}
	slices.Sort(whose)
	return whose
}

// credential is a token or an app of somebody's in an organization.
type credential struct{ id, access, end string }

// gives everybody a token and an app in Acme, called by their names, by "laptop-ada".
func (s staff) gives() map[string]credential {
	s.t.Helper()
	all := map[string]credential{}
	for name, u := range s.all {
		raw, made, err := s.main.For(s.acme).CreateAPIToken(u.ID, "laptop-"+name, []string{"read"}, nil, 0)
		if err != nil {
			s.t.Fatal(err)
		}
		all["laptop-"+name] = credential{made.ID, raw, "/admin/tokens/" + made.ID + "/delete"}
		app := connectsAs(s.t, s.main.For(s.acme), u.ID, "robot-"+name)
		all["robot-"+name] = credential{app.GrantID, app.Access, "/admin/tokens/grants/" + app.GrantID + "/delete"}
	}
	return all
}

var aCredential = regexp.MustCompile(`\b(?:laptop|robot)-[a-z]+\b`)

// credentialsOn are the tokens and apps on a page, by name.
func credentialsOn(a answer) []string {
	found := aCredential.FindAllString(mainOf(a).words, -1)
	slices.Sort(found)
	return slices.Compact(found)
}

func bothOf(names []string) (all []string) {
	for _, name := range names {
		all = append(all, "laptop-"+name, "robot-"+name)
	}
	slices.Sort(all)
	return all
}

// TestWhoSeesWhoseTokensAndApps: an owner everybody's, an admin their own and the members', a
// member their own; each of another with whose it is.
func TestWhoSeesWhoseTokensAndApps(t *testing.T) { // ORG-AC15, settings.tokens.5
	t.Parallel()
	s := withStaff(t)
	s.gives()
	s.token(s.ben, s.box) // of another organization
	connectsAs(t, s.main.For(s.box), s.ben.ID, "robot-elsewhere")
	for name, u := range s.all {
		v := s.as(u, s.acme)
		page := must(t, v.get(v.root+"/admin/tokens"), http.StatusOK)
		want := s.mayEnd(name)
		if got := credentialsOn(page); !slices.Equal(got, bothOf(want)) {
			t.Errorf("ORG-AC15 %s, who is %s, sees %q; want %q", name, s.role[name], got, bothOf(want))
			continue
		}
		for _, other := range want {
			for _, one := range []string{"laptop-", "robot-"} {
				if row := rowWith(t, page, one+other); other != name && !strings.Contains(row.words, s.all[other].Username) {
					t.Errorf("ORG-AC15 to %s the row of %s does not say whose it is: %q", name, one+other, row.words)
				}
			}
		}
		for other, them := range s.all {
			if !slices.Contains(want, other) && strings.Contains(mainOf(page).body, them.Username) {
				t.Errorf("ORG-AC15 to %s the page names %s, whose tokens are not theirs to see", name, other)
			}
		}
	}
}

// TestWhoEndsWhoseTokensAndApps: what somebody does not see is not there for them.
func TestWhoEndsWhoseTokensAndApps(t *testing.T) { // ORG-AC15, ORG-R7, E1
	t.Parallel()
	s := withStaff(t)
	elsewhere := connectsAs(t, s.main.For(s.box), s.ben.ID, "robot-elsewhere")
	_, theirs, err := s.main.For(s.box).CreateAPIToken(s.mia.ID, "elsewhere", []string{"read"}, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	for name, u := range s.all {
		have, v := s.gives(), s.as(u, s.acme)
		may := bothOf(s.mayEnd(name))
		never := map[string]answer{"laptop": v.post(v.root+"/admin/tokens/zz-never/delete", nil), "robot": v.post(v.root+"/admin/tokens/grants/zz-never/delete", nil)}
		for kind, a := range never {
			if a.status != http.StatusNotFound {
				t.Errorf("ORG-AC15 %s ends a %s that never was, and is answered %d", name, kind, a.status)
			}
		}
		hidden := map[string]string{"laptop, of another organization": "/admin/tokens/" + theirs.ID + "/delete", "robot, of another organization": "/admin/tokens/grants/" + elsewhere.GrantID + "/delete"}
		for one, c := range have {
			if !slices.Contains(may, one) {
				hidden[one] = c.end
			}
		}
		before := s.granted()
		for one, end := range hidden {
			if is := sameAnswer(v.post(v.root+end, nil), never[strings.FieldsFunc(one, func(r rune) bool { return r == '-' || r == ',' })[0]]); is != "" {
				t.Errorf("E1 %s, who is %s, ends %s, and one that never was: %s", name, s.role[name], one, is)
			}
		}
		if s.granted() != before {
			t.Fatalf("ORG-AC15 %s ended what is not theirs to end", name)
		}
		page := must(t, v.get(v.root+"/admin/tokens"), http.StatusOK)
		for i, one := range may {
			button := map[bool]string{true: "Revoke ", false: "Disconnect "}[strings.HasPrefix(one, "laptop")] + one
			if i == 0 {
				s.sees(t, "before "+name+" ends it", have[one].access, s.acme)
			}
			if a := said(t, v, press(t, v, page, wholeMain, button)); a.status != http.StatusOK || slices.Contains(credentialsOn(a), one) {
				t.Errorf("ORG-AC15 %s, who is %s, ends %s: %d, and the list is %q", name, s.role[name], one, a.status, credentialsOn(a))
			}
			s.ended(t, "ended by "+name, have[one].access)
		}
		// Everybody's is ended, before the next of them gets a set.
		for one, c := range have {
			if ada := s.as(s.ada, s.acme); !slices.Contains(may, one) {
				must(t, ada.post(ada.root+c.end, nil), http.StatusSeeOther)
			}
		}
	}
	s.sees(t, "of another organization", elsewhere.Access, s.box)
}

// TestWhoMayEndATokenIsAskedWhenItIsEnded: the page was made while the role was another.
func TestWhoMayEndATokenIsAskedWhenItIsEnded(t *testing.T) { // ORG-AC15, E2
	t.Parallel()
	s := withStaff(t)
	have, ben, omar := s.gives(), s.as(s.ben, s.acme), s.as(s.all["omar"], s.acme)
	ends := func(v *visitor, one string) int { return v.post(v.root+have[one].end, nil).status }
	s.becomes(s.ben, s.acme, roles.Member)
	for _, one := range []string{"laptop-mia", "robot-mia"} {
		if got := ends(ben, one); got != http.StatusNotFound {
			t.Errorf("E2 an admin who was made a member ends %s: %d", one, got)
		}
		s.sees(t, "after a member tried to end it", have[one].access, s.acme)
	}
	s.becomes(s.ben, s.acme, roles.Admin)
	s.becomes(s.mia, s.acme, roles.Admin)
	for _, one := range []string{"laptop-mia", "robot-mia"} {
		if got := ends(ben, one); got != http.StatusNotFound {
			t.Errorf("E2 an admin ends %s of a member who was made one too: %d", one, got)
		}
	}
	s.becomes(s.all["omar"], s.acme, roles.Admin)
	if got := ends(omar, "laptop-ada"); got != http.StatusNotFound {
		t.Errorf("E2 an owner who was made an admin ends an owner's: %d", got)
	}
	s.sees(t, "after an admin tried to end it", have["laptop-ada"].access, s.acme)
}

// TestTokensThatCanNotBeReadAreNotNone: whichever query of the main database fails, the page
// says so.
func TestTokensThatCanNotBeReadAreNotNone(t *testing.T) { // ORG-AC15, E15
	t.Parallel()
	h := theService(t, withApps)
	h.joins(h.jon, h.acme, h.ada)
	connectsAs(t, h.main.For(h.acme), h.jon.ID, "robot-jon")
	h.tokenNamed(h.jon, h.acme, "laptop-jon")
	ada := h.as(h.ada, h.acme)
	must(t, ada.get(ada.root+"/admin/tokens"), http.StatusOK)
	h.settled()
	q := dbfail.Watch(t, h.main.DB())
	var a answer
	n := q.Each(t, func() { a = ada.get(ada.root + "/admin/tokens"); h.settled() }, func(when string) {
		if a.status >= 500 {
			return
		}
		tokens, apps := slices.Contains(credentialsOn(a), "laptop-jon"), slices.Contains(credentialsOn(a), "robot-jon")
		if a.status != http.StatusOK || strings.Contains(a.words, "No agent has access") || strings.Contains(a.words, "No apps connected") ||
			!tokens && !strings.Contains(a.words, "The tokens can't be read right now.") || !apps && !strings.Contains(a.words, "The connected apps can't be read right now.") {
			t.Errorf("E15 %s the page of the tokens (%d) says %.700q", when, a.status, mainOf(a).words)
		}
	})
	if n < 4 || !slices.Equal(credentialsOn(a), []string{"laptop-jon", "robot-jon"}) {
		t.Errorf("the page asks the main database %d times, and lists %q", n, credentialsOn(a))
	}
}

// TestATokenThatCanNotBeEndedIsNotSaidToBe: whichever query of the main database fails, what is
// said is what is there.
func TestATokenThatCanNotBeEndedIsNotSaidToBe(t *testing.T) { // ORG-AC15, E15
	t.Parallel()
	h := theService(t, withApps)
	h.joins(h.jon, h.acme, h.ada)
	ada := h.as(h.ada, h.acme)
	must(t, ada.get(ada.root+"/admin/tokens"), http.StatusOK)
	h.settled()
	q := dbfail.Watch(t, h.main.DB())
	var a answer
	var kept access.APIToken
	var err error
	var there string
	ends := func() {
		q.Unwatched(func() {
			if _, kept, err = h.main.For(h.acme).CreateAPIToken(h.jon.ID, "laptop-jon", []string{"read"}, nil, 0); err != nil {
				t.Fatal(err)
			}
		})
		a = ada.post(ada.root+"/admin/tokens/"+kept.ID+"/delete", nil)
		h.settled()
	}
	n := q.Each(t, ends, func(when string) {
		says := a.status >= 500
		q.Unwatched(func() {
			there = value(t, h.main.DB(), "SELECT count(*) FROM api_tokens WHERE id = ?", kept.ID)
			if !says {
				a = ada.lands(a)
				says = strings.Contains(notices(a), "could not be revoked")
			}
		})
		if a.status == http.StatusNotFound || says != (there == "1") {
			t.Errorf("E15 %s of the token that is ended there is %s left, and it is answered %d %.400q", when, there, a.status, a.reads())
		}
	})
	if there = value(t, h.main.DB(), "SELECT count(*) FROM api_tokens WHERE id = ?", kept.ID); n < 4 || there != "0" {
		t.Errorf("ending a token asks the main database %d times, and with every query answered %s is left", n, there)
	}
}

// TestNamesOnTheListOfTokensAreText: a colleague chose them.
func TestNamesOnTheListOfTokensAreText(t *testing.T) { // ORG-AC15
	t.Parallel()
	h := theService(t, withApps)
	const evil = `"><script>zz()</script>`
	if _, _, err := h.main.For(h.acme).CreateAPIToken(h.mia.ID, evil, []string{"read"}, nil, 0); err != nil {
		t.Fatal(err)
	}
	connectsAs(t, h.main.For(h.acme), h.mia.ID, evil)
	ada := h.as(h.ada, h.acme)
	page := must(t, ada.get(ada.root+"/admin/tokens"), http.StatusOK)
	if strings.Contains(page.body, "<script>zz") || strings.Count(mainOf(page).words, evil) < 2 {
		t.Errorf("ORG-AC15 a member's token and app with a name like a part of a page read %.900q", mainOf(page).words)
	}
}

// TestATokenIsOfferedWhatARoleMayDo: deleting is for owners and admins, by the role of now, as
// for an app.
func TestATokenIsOfferedWhatARoleMayDo(t *testing.T) { // ORG-AC15, ORG-R9
	t.Parallel()
	h := theService(t, withApps)
	mia := h.as(h.mia, h.acme)
	at := mia.root + "/admin/tokens"
	pages := func(want ...string) (form answer) {
		t.Helper()
		form = must(t, mia.get(at+"/new"), http.StatusOK)
		for _, a := range []answer{form, must(t, opened(mia, at+"/new"), http.StatusOK)} {
			if got := scopesOn(a); !slices.Equal(got, want) {
				t.Errorf("ORG-R9 %s offers %q for a token, want %q", a.path, got, want)
			}
		}
		return form
	}
	h.becomes(h.mia, h.acme, roles.Admin)
	form := filled(t, pages("read", "write", "delete", "tag", "setup"), at)
	form.Set("name", "Tidy up")
	// Sent as a member: from a page of when she was an admin, or written by hand.
	h.becomes(h.mia, h.acme, roles.Member)
	pages("read", "write", "tag")
	before := h.granted()
	for _, scopes := range [][]string{{"delete"}, {"read", "delete"}, {"read", "write", "delete"}, {"setup"}, {"tag", "setup"}} {
		form["scopes"] = scopes
		got := mia.post(at, form)
		if got.status != http.StatusOK || got.to != "" || aToken.MatchString(got.body) || h.granted() != before {
			t.Fatalf("ORG-R9 a member asks for a token that may %q, and is answered %d, to %q", scopes, got.status, got.to)
		}
		if again := filled(t, got, at); again.Get("name") != "Tidy up" || slices.Contains(scopesOn(got), "delete") || slices.Contains(scopesOn(got), "setup") || !couldDo.MatchString(got.reads()) {
			t.Errorf("ORG-R9 a member asks for a token that may %q, and the page says %.700s; want who may, and what she typed", scopes, got.reads())
		}
	}
	form["scopes"] = []string{"read", "write"}
	h.sees(t, "with a token of a member", onlyToken(t, must(t, mia.get(mia.post(at, form).to), http.StatusOK)), h.acme)
	// An admin again, she gets one that deletes.
	h.becomes(h.mia, h.acme, roles.Admin)
	form["scopes"] = []string{"read", "write", "delete"}
	raw := onlyToken(t, must(t, mia.get(mia.post(at, form).to), http.StatusOK))
	if h.asks(raw, "delete_submission", map[string]any{"submission_id": "zz-acme-1"}); h.has(h.acme, "submissions", "About zz-acme") != 2 {
		t.Error("ORG-R9 the token of an admin can't delete")
	}
}

// ---- a token just made ----

// makesTokenAt is makesToken in the organization where somebody is.
func (v *visitor) makesTokenAt(name string) (to string) {
	v.t.Helper()
	form := filled(v.t, must(v.t, v.get(v.root+newToken), http.StatusOK), v.root+addToken)
	form.Set("name", name)
	a := v.post(v.root+addToken, form)
	if a.status != http.StatusSeeOther && a.status != http.StatusFound {
		v.t.Fatalf("ORG-AC15 after a token is made it answers %d: %.300s", a.status, a.reads())
	}
	return a.to
}

// onAHeldClock is onAClockThatStands for a test of the service. Its database goes by the clock of
// the computer, which goes on: the program's is ahead of that, so that an app's code, which is
// good for a minute, is one there for half an hour more.
func onAHeldClock(t *testing.T, test func(t *testing.T)) {
	t.Helper()
	aFolderOfTwo(t, t.TempDir()) // every test's is made by the real clock
	onAClockThatStands(t, func(t *testing.T) {
		time.Sleep(30 * time.Minute) // an app that nobody let in goes after an hour
		test(t)
	})
}

// TestATokenJustMadeIsNotLostToWhatOthersMake: colleagues and other organizations make many
// before its page is opened, and its organization is closed meanwhile.
func TestATokenJustMadeIsNotLostToWhatOthersMake(t *testing.T) { // ORG-AC15, E16
	t.Parallel()
	onAHeldClock(t, func(t *testing.T) {
		h := theService(t, func(d *hostedDeps) { withApps(d); d.limits.Open = 1 })
		const many = 40
		ada, mia, ben := h.as(h.ada, h.acme), h.as(h.mia, h.acme), h.as(h.ben, h.box)
		to := ada.makesTokenAt("Hers")
		for n := range many {
			mia.makesTokenAt(fmt.Sprint("Of a colleague ", n))
		}
		for n := range many {
			ben.makesTokenAt(fmt.Sprint("Elsewhere ", n))
		}
		h.settled()
		h.orgs.CloseIdle()
		page := must(t, ada.get(to), http.StatusOK)
		raw := onlyToken(t, page)
		h.sees(t, "made before many others", raw, h.acme)
		saysItIsOver(t, "a second time", ada.get(to))
	})
}

// TestATokenJustMadeIsShownWhereItBelongs: to who made it, in its organization, and to nobody
// else, who takes nothing by asking.
func TestATokenJustMadeIsShownWhereItBelongs(t *testing.T) { // ORG-AC15
	t.Parallel()
	onAHeldClock(t, func(t *testing.T) {
		h := theService(t, withApps)
		mia, ada, hers := h.as(h.mia, h.acme), h.as(h.ada, h.acme), h.as(h.mia, h.acme)
		to := mia.makesTokenAt("Of Acme")
		inBox := strings.Replace(to, rootOf(h.acme), rootOf(h.box), 1)
		if inBox == to {
			t.Fatalf("a new token is shown at %q, which is of no organization", to)
		}
		for who, ask := range map[string]func() answer{
			"the owner of the organization":  func() answer { return ada.get(to) },
			"she, in her other organization": func() answer { return mia.get(inBox) },
			"she, in another browser":        func() answer { return hers.get(to) },
			"somebody who is not a member":   func() answer { return h.as(h.ben, h.acme).get(to) },
			"somebody who is not signed in":  func() answer { return h.browser().get(to) },
			"she, with the name of no token": func() answer { return mia.get(mia.root + "/admin/tokens?made=zz-never") },
		} {
			if a := ask(); aToken.MatchString(a.body) {
				t.Errorf("ORG-AC15 %s sees the new token", who)
			}
		}
		h.sees(t, "asked for by others before", onlyToken(t, must(t, mia.get(to), http.StatusOK)), h.acme)
	})
}

// TestTheTokensOfAnInstallAreAsBefore: everybody sees their own, and one that is gone is said
// to be gone.
func TestTheTokensOfAnInstallAreAsBefore(t *testing.T) { // ORG-AC29, ORG-R18
	t.Parallel()
	r, s := oauthRouter(t, site, true)
	if err := s.CreateUser("omar", "a long password"); err != nil {
		t.Fatal(err)
	}
	omar, err := s.GetUserByUsername("omar")
	if err != nil {
		t.Fatal(err)
	}
	_, his, err := s.CreateAPIToken(omar.ID, "laptop-omar", []string{"read"}, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CreateAPIToken(theAdmin(t, s).ID, "laptop-admin", []string{"read"}, nil, 0); err != nil {
		t.Fatal(err)
	}
	v := admin(t, r)
	if got := scopesOn(must(t, v.get(newToken), http.StatusOK)); !slices.Equal(got, []string{"read", "write", "delete", "tag", "setup"}) {
		t.Errorf("ORG-R18 on an install a token may %q", got)
	}
	if got := credentialsOn(must(t, v.get(addToken), http.StatusOK)); !slices.Equal(got, []string{"laptop-admin"}) {
		t.Errorf("ORG-R18 on an install the admin sees %q, want their own", got)
	}
	a := said(t, v, v.post("/admin/tokens/"+his.ID+"/delete", nil))
	if there := value(t, s.DB(), "SELECT count(*) FROM api_tokens WHERE id = ?", his.ID); there != "1" || !strings.Contains(a.words, "That token is already gone.") {
		t.Errorf("ORG-R18 on an install another's token is ended with %q, and %s is there", notices(a), there)
	}
}
