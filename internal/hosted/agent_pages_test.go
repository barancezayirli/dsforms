package hosted

import (
	"errors"
	"net/url"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What the pages of an organization ask the main database about its agents, its people and
// its plan. Who may what is the table of the spec (ORG §5a).

// staff is Acme with somebody of each role: ada owns it, omar is an admin, mia and jon are
// members. eve owns another one. Each of them has a token and an app, named by the person.
type staff struct {
	*team
	who          map[string]access.User
	tokens, apps map[string]string // the ids, by whose they are
}

func newStaff(t *testing.T) *staff {
	t.Helper()
	o := newTeam(t)
	s := &staff{team: o, who: map[string]access.User{"ada": o.ada, "mia": o.mia}, tokens: map[string]string{}, apps: map[string]string{}}
	main := o.main.Main
	for _, name := range []string{"omar", "jon", "eve"} {
		who, err := anAccount(main, name+"@people.example")
		o.must(err)
		s.who[name] = who
	}
	o.must(joins(main, o.id, o.ada, s.who["omar"]))
	o.must(joins(main, o.id, o.ada, s.who["jon"]))
	o.must(main.SetRole(o.id, s.who["omar"].ID, service.Admin, o.ada.ID))
	other, err := main.CreateOrganization("Boxworks", s.who["eve"].ID)
	o.must(err)
	for name, who := range s.who {
		of := main.For(o.id)
		if name == "eve" {
			of = main.For(other.ID)
		}
		_, token, err := of.CreateAPIToken(who.ID, name, []string{"read"}, nil, 0)
		o.must(err)
		s.tokens[name] = token.ID
		app, err := main.CreateOAuthClient(name, []string{"https://app.example/cb"}, []string{"authorization_code", "refresh_token"})
		o.must(err)
		code, err := of.CreateAuthCode(access.AuthCode{ClientID: app.ID, UserID: who.ID, RedirectURI: "https://app.example/cb", CodeChallenge: "c", Scopes: []string{"read"}})
		o.must(err)
		_, err = of.ExchangeAuthCode(code, func(access.AuthCode) bool { return true })
		o.must(err)
		grants, err := of.ListOAuthGrants(who.ID)
		o.must(err)
		s.apps[name] = grants[0].ID
	}
	return s
}

func (s *staff) pages() AgentPages {
	return AgentPages{Main: s.main.Main, ID: s.id, Contact: "hello@forms.example"}
}

// sees is whose tokens and whose apps somebody has on the page, each beside its owner's email.
func (s *staff) sees(name string) (tokens, apps string) {
	s.t.Helper()
	its, theirs, err := s.pages().Tokens(s.who[name].ID)
	s.must(err)
	var of [2][]string
	for _, one := range its {
		of[0] = append(of[0], one.Name+" "+strings.ToLower(one.Email))
	}
	for _, one := range theirs {
		of[1] = append(of[1], one.ClientName+" "+strings.ToLower(one.Email))
	}
	for i := range of {
		slices.Sort(of[i])
	}
	return strings.Join(of[0], ", "), strings.Join(of[1], ", ")
}

// thoseOf is what sees gives for the things of these people.
func thoseOf(names ...string) string {
	for i, name := range names {
		names[i] = name + " " + name + "@people.example"
	}
	return strings.Join(names, ", ")
}

// TestEachRoleSeesAndEndsItsShareOfTheTokens, and of the connected apps: what somebody may not
// end is answered like what never was, and stays.
func TestEachRoleSeesAndEndsItsShareOfTheTokens(t *testing.T) { // ORG-AC12, ORG-AC15
	t.Parallel()
	may := map[string][]string{
		"ada":  {"ada", "jon", "mia", "omar"},
		"omar": {"jon", "mia", "omar"},
		"mia":  {"mia"},
	}
	for asker, ends := range may {
		t.Run(asker, func(t *testing.T) {
			t.Parallel()
			s := newStaff(t)
			tokens, apps := s.sees(asker)
			if want := thoseOf(slices.Clone(ends)...); tokens != want || apps != want {
				t.Errorf("ORG-AC15 %s sees the tokens %q and the apps %q, want %q", asker, tokens, apps, want)
			}
			by, stay := s.who[asker].ID, []string{}
			for owner := range s.who {
				want := slices.Contains(ends, owner)
				if !want && owner != "eve" {
					stay = append(stay, owner)
				}
				for what, end := range map[string]func() (bool, error){
					"token": func() (bool, error) { return s.pages().EndToken(s.tokens[owner], by) },
					"app":   func() (bool, error) { return s.pages().EndApp(s.apps[owner], by) },
				} {
					if did, err := end(); did != want || err != nil {
						t.Errorf("ORG-AC15 %s ends the %s of %s: %v, %v; want %v", asker, what, owner, did, err, want)
					}
					if did, err := end(); did && want || err != nil {
						t.Errorf("ORG-AC15 %s ends the %s of %s a second time: %v, %v", asker, what, owner, did, err)
					}
				}
			}
			slices.Sort(stay)
			if tokens, apps := s.sees("ada"); tokens != thoseOf(slices.Clone(stay)...) || apps != tokens {
				t.Errorf("ORG-AC15 after %s there are the tokens %q and the apps %q, want those of %v", asker, tokens, apps, stay)
			}
			boxworks := s.pages()
			for _, one := range s.organizationsOf("eve") {
				boxworks.ID = one
			}
			if its, apps, err := boxworks.Tokens(s.who["eve"].ID); len(its) != 1 || len(apps) != 1 || err != nil {
				t.Errorf("ORG-AC15 %s left another organization %d tokens and %d apps, %v; want one of each", asker, len(its), len(apps), err)
			}
		})
	}
}

func (s *staff) organizationsOf(name string) (ids []string) {
	s.t.Helper()
	all, err := s.main.MembershipsOf(s.who[name].ID)
	s.must(err)
	for _, one := range all {
		ids = append(ids, one.Organization)
	}
	return ids
}

// TestWhoeverIsNotInItIsToldNothingOfIt: neither its tokens nor since when.
func TestWhoeverIsNotInItIsToldNothingOfIt(t *testing.T) { // ORG-AC12, ORG-AC15
	t.Parallel()
	s := newStaff(t)
	s.must(s.main.RemoveMember(s.id, s.mia.ID, s.ada.ID))
	for _, name := range []string{"eve", "mia"} {
		if its, apps, err := s.pages().Tokens(s.who[name].ID); !errors.Is(err, service.ErrNotFound) || len(its)+len(apps) > 0 {
			t.Errorf("ORG-AC15 %s gets %d tokens and %d apps, %v; want ErrNotFound", name, len(its), len(apps), err)
		}
		if since, err := s.pages().Joined(s.who[name].ID); err == nil || !since.IsZero() {
			t.Errorf("ORG-AC12 %s is in it since %v, %v; want an error", name, since, err)
		}
	}
	if since, err := s.pages().Joined(s.who["jon"].ID); err != nil || since.IsZero() || time.Since(since) > time.Hour {
		t.Errorf("ORG-AC12 jon, who came just now, is in it since %v, %v", since, err)
	}
}

// TestWhoseAMarkIsGoesByTheRolesOfNow: everybody reads whose agent it was, and only whoever may
// see that token gets its name.
func TestWhoseAMarkIsGoesByTheRolesOfNow(t *testing.T) { // ORG-AC12, ORG-AC15
	t.Parallel()
	s := newStaff(t)
	is := func(when, asker, of, email string, named bool) {
		t.Helper()
		marks, err := s.pages().Marks(s.who[asker].ID)
		s.must(err)
		if got, sees := marks(s.who[of].ID); strings.ToLower(got) != email || sees != named {
			t.Errorf("ORG-AC12 %s: to %s the mark of %s is %q's, and its token is named: %v; want %q and %v", when, asker, of, got, sees, email, named)
		}
	}
	const mias, omars = "mia@people.example", "omar@people.example"
	is("at first", "mia", "mia", mias, true)
	is("at first", "mia", "omar", omars, false)
	is("at first", "omar", "mia", mias, true)
	is("at first", "omar", "ada", "ada@people.example", false)
	is("at first", "ada", "omar", omars, true)
	is("to one of elsewhere", "eve", "mia", mias, false)
	s.must(s.main.SetRole(s.id, s.who["omar"].ID, service.Member, s.ada.ID))
	is("omar is a member now", "omar", "mia", mias, false)
	s.must(s.main.RemoveMember(s.id, s.mia.ID, s.ada.ID))
	is("mia has left", "ada", "mia", "", false)
}

// TestThePagesHearWhatThePlanHasNow: agents, room and forms are read at each question.
func TestThePagesHearWhatThePlanHasNow(t *testing.T) { // ORG-AC17, ORG-AC18, ORG-R10
	t.Parallel()
	s := newStaff(t)
	yes, no := true, false
	s.has("The first one", small(3, 9, 9))
	s.has("The first one", plan.Change{Agents: &yes})
	if may, more, err := s.pages().Agents(); !may || err != nil || more.Organization != "" {
		t.Errorf("ORG-AC17 with agents in the plan: %v, %+v, %v; want that they may, and nobody to ask", may, more, err)
	}
	s.has("The first one", plan.Change{Agents: &no})
	want := handler.More{Organization: "Acme", Contact: "hello@forms.example", Owners: []string{"ada@people.example"}}
	may, more, err := s.pages().Agents()
	if may || err != nil || more.Organization != want.Organization || more.Contact != want.Contact || !slices.Equal(more.Owners, want.Owners) {
		t.Errorf("ORG-AC18 without agents in the plan: %v, %+v, %v; want that they may not, and to ask %+v", may, more, err, want)
	}

	main := s.main.Main
	s.must(main.AddAddress(s.id, service.AForm, "stays"))
	s.must(main.AddAddress(s.id, service.AForm, "goes"))
	s.must(main.AddAddress(s.id, service.AWaitlist, "list"))
	if room, err := s.pages().Room(plan.Forms); err != nil || room.Used != 2 || room.Of != 3 {
		t.Errorf("ORG-AC18 two forms of three are %+v, %v", room, err)
	}
	s.must(main.AddressLost(s.id, "goes", support.SurelyLost))
	if room, err := s.pages().Room(plan.Forms); err != nil || room.Used != 1 {
		t.Errorf("ORG-AC18 with one form left it is %+v, %v", room, err)
	}
	if ids, err := s.pages().Answering(); err != nil || len(ids) != 2 || !ids["stays"] || !ids["list"] {
		t.Errorf("ORG-AC18 there answer %v, %v; want the form that stays and the waitlist", ids, err)
	}
}

// TestWhatThePagesCanNotReadIsAnError, and never "none" or "no": a page would say it as a fact.
func TestWhatThePagesCanNotReadIsAnError(t *testing.T) { // ORG-AC12, ORG-AC17, E15
	t.Parallel()
	s := newStaff(t)
	p, ada := s.pages(), s.ada.ID
	s.must(s.main.Close())
	for what, ask := range map[string]func() error{
		"whether agents may": func() error { _, _, err := p.Agents(); return err },
		"the tokens":         func() error { _, _, err := p.Tokens(ada); return err },
		"the end of a token": func() error { _, err := p.EndToken(s.tokens["mia"], ada); return err },
		"the end of an app":  func() error { _, err := p.EndApp(s.apps["mia"], ada); return err },
		"whose marks":        func() error { _, err := p.Marks(ada); return err },
		"since when":         func() error { _, err := p.Joined(ada); return err },
		"what answers":       func() error { _, err := p.Answering(); return err },
		"the room":           func() error { _, err := p.Room(plan.Forms); return err },
		"whom to ask":        func() error { _, err := p.More(); return err },
	} {
		if err := ask(); err == nil || errors.Is(err, service.ErrNotFound) {
			t.Errorf("ORG-AC12 %s, with a database that is closed: %v, want its error", what, err)
		}
	}
}

// TestALinkThatFailedLaterIsSaidOnce: the page that asked for it was gone before the mail
// server refused, so the account's page says it, at its next opening alone.
func TestALinkThatFailedLaterIsSaidOnce(t *testing.T) { // ORG-AC6, ORG-AC7, E15
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		p := open(t)
		p.verified()
		p.account()
		// SQLite ends sessions, and its clock is not synctest's.
		if _, err := p.main.DB().Exec("UPDATE sessions SET expires_at = '2999-01-01 00:00:00'"); err != nil {
			t.Fatal(err)
		}
		const to, failed = "moved@people.example", "could not be sent"
		opens := func(when string, want bool) {
			t.Helper()
			body := strings.ReplaceAll(p.sends("203.0.113.1", "GET", "/admin/account", nil).Body.String(), "<wbr>", "")
			if !strings.Contains(body, "Your account") {
				t.Fatalf("ORG-AC6 %s the page of the account is %s", when, mainOf.FindString(body))
			}
			if got := strings.Contains(body, failed); got != want || want && !strings.Contains(body, to) {
				t.Errorf("ORG-AC7 %s it says that the email failed: %v, want %v, and to whom", when, got, want)
			}
		}
		p.mail.slowly(time.Minute)
		p.mail.refuses = true
		p.sends("203.0.113.1", "POST", "/admin/account/email", url.Values{"email": {to}, "email_password": {password}})
		opens("while it is on its way", false)
		support.Passes(2 * time.Minute)
		opens("after it was refused", true)
		opens("at the second opening", false)
	})
}

// TestWhoeverIsInNoneSeesTheInvitesThatWait, by the organization's name and by whom, and none
// that went to somebody else.
func TestWhoeverIsInNoneSeesTheInvitesThatWait(t *testing.T) { // ORG-AC10, ORG-AC11
	t.Parallel()
	o := newTeam(t)
	ivy, err := anAccount(o.main.Main, "ivy@people.example")
	o.must(err)
	o.as(ivy)
	if _, body := o.ask("GET", "/first", nil); strings.Contains(body, "Acme") {
		t.Error("ORG-AC10 without an invite the page names an organization")
	}
	invites := func(email string) {
		_, _, err := o.main.CreateInvite(service.Invite{Organization: o.id, Email: email, Role: service.Member, By: o.ada.ID, Until: o.now().Add(time.Hour)})
		o.must(err)
	}
	invites("jon@people.example")
	if _, body := o.ask("GET", "/first", nil); strings.Contains(body, "Acme") {
		t.Error("ORG-AC11 it shows the invite of somebody else")
	}
	invites("Ivy@people.example")
	o.then("/first", nil, 200, "Acme", "ada@people.example", "/invite?id=")
}
