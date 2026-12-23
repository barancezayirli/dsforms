package hosted

import (
	"context"
	"errors"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// The pages of an organization, of its people and of an invite, from inside the package.
// What each of them promises is tested in a whole program, in the hosted_*_test.go files.

// team is Acme with its owner and a member, and the pages of an organization mounted as the
// front door mounts them. ada is signed in.
type team struct {
	*pages
	id       string
	ada, mia access.User
	forms    *store.Store
	made     []string
	letters  *keeper
}

// keeper keeps the letters of invites, whose button is at another address than the mailbox expects.
type keeper struct {
	*mailbox
	links []string
}

func (k *keeper) SendLetter(to, subject string, l letter.Letter) error {
	err := k.mailbox.SendLetter(to, subject, l)
	if err == nil && l.Button != nil {
		k.links = append(k.links, strings.TrimPrefix(l.Button.URL, "http://forms.example"))
	}
	return err
}

type placesOf struct {
	main *service.Main
	open string
}

func (p placesOf) Places(user string) ([]handler.MenuPlace, error) {
	return Places(p.main, p.open, user)
}

func newTeam(t *testing.T) *team {
	t.Helper()
	main, id, ada, mia, forms := organizationOfMia(t)
	p := open(t)
	p.main.Main = main
	main.Now = p.now
	o := &team{pages: p, id: id, ada: ada, mia: mia, forms: forms, letters: &keeper{mailbox: p.mail}}
	p.a.Mailer, p.a.Contact = o.letters, "hello@forms.example"
	p.a.Make = func(id string) error { o.made = append(o.made, id); return nil }

	base := map[string]*template.Template{}
	for _, page := range handler.Pages {
		if page.Bare {
			continue
		}
		files := []string{"../../templates/base.html", "../../templates/" + page.File}
		for _, partial := range handler.TemplatePartials {
			files = append(files, "../../templates/"+partial)
		}
		base[page.File] = template.Must(template.New("base").Funcs(handler.TemplateFuncs()).ParseFiles(files...))
	}
	in := func(serve func(*Organization, http.ResponseWriter, *http.Request)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			org := chi.URLParam(r, "org")
			token, _ := auth.GetSessionToken(r)
			who, err := p.main.GetSession(token)
			if err != nil {
				who = o.ada.ID // the main database is closed
			}
			user, err := p.main.GetUserByID(who)
			if err != nil {
				user = o.ada
			}
			role := service.Owner
			if theirs, err := p.main.MembershipsOf(who); err == nil {
				for _, one := range theirs {
					if one.Organization == org {
						role = one.Role
					}
				}
			}
			ctx := roles.With(auth.WithUser(r.Context(), user), roles.As(roles.Role(role)))
			page := &Organization{Base: handler.Base{SecretKey: p.a.SecretKey, Templates: base, Hosted: true, Root: "/o/" + org,
				Switching: placesOf{p.main.Main, org}}, ID: org, Accounts: p.a, Main: p.main.Main, Store: o.forms}
			serve(page, w, r.WithContext(ctx))
		}
	}
	p.r.Route("/o/{org}/admin", func(r chi.Router) {
		r.Get("/organization", in((*Organization).Settings))
		r.Post("/organization", in((*Organization).Rename))
		r.Post("/organization/leave", in((*Organization).Leave))
		r.Get("/organizations/new", in((*Organization).NewPage))
		r.Post("/organizations/new", in((*Organization).Create))
		r.Get("/members", in((*Organization).Members))
		r.Get("/members/invite", in((*Organization).InvitePage))
		r.Post("/members/invite", in((*Organization).SendInvite))
		r.Post("/members/{id}/role", in((*Organization).SetRole))
		r.Post("/members/{id}/remove", in((*Organization).Remove))
		r.Post("/members/invites/{id}/again", in((*Organization).InviteAgain))
		r.Post("/members/invites/{id}/back", in((*Organization).InviteBack))
	})
	signedIn := func(serve http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			token, _ := auth.GetSessionToken(r)
			who, _ := p.main.GetSession(token)
			if user, err := p.main.GetUserByID(who); err == nil {
				r = r.WithContext(auth.WithUser(context.Background(), user))
			}
			serve(w, r)
		}
	}
	p.r.Get("/first", signedIn(p.a.NoOrganization))
	p.r.Post("/first", signedIn(p.a.CreateFirst))
	o.as(ada)
	return o
}

// as signs somebody in, in a browser of their own.
func (o *team) as(u access.User) {
	o.t.Helper()
	token, err := o.main.CreateSession(u, time.Hour)
	if err != nil {
		o.t.Fatal(err)
	}
	o.jar = map[string]string{auth.CookieName: token}
}

func (o *team) at(path string) string { return "/o/" + o.id + "/admin" + path }

// then asks for a page after something was done, and looks for words in it.
func (o *team) then(path string, form url.Values, status int, words ...string) {
	o.t.Helper()
	method := "GET"
	if form != nil {
		method = "POST"
	}
	code, body := o.ask(method, path, form)
	if code != status {
		o.t.Errorf("%s %s answers %d, want %d", method, path, code, status)
	}
	for _, w := range words {
		if !strings.Contains(body, w) {
			o.t.Errorf("%s %s does not say %q", method, path, w)
		}
	}
}

func (o *team) account(email string) access.User {
	o.t.Helper()
	u, err := o.main.CreateAccount(email, "a long passphrase", "2027-01")
	if err != nil {
		o.t.Fatal(err)
	}
	return u
}

// invited sends an invite from the page and gives the path of its link.
func (o *team) invited(email string, role service.Role) string {
	o.t.Helper()
	o.later(5 * time.Hour) // past what one address may be sent
	n := len(o.letters.links)
	o.then(o.at("/members/invite"), url.Values{"email": {email}, "role": {string(role)}}, 303)
	if len(o.letters.links) != n+1 {
		o.t.Fatalf("no letter to %s", email)
	}
	return o.letters.links[n]
}

func (o *team) waiting(email string) string {
	o.t.Helper()
	all, err := o.main.Invites(o.id)
	if err != nil {
		o.t.Fatal(err)
	}
	for _, one := range all {
		if one.Email == email {
			return one.ID
		}
	}
	o.t.Fatalf("no invite of %s waits", email)
	return ""
}

var nothing = url.Values{}

func TestTheSettingsOfAnOrganization(t *testing.T) { // ORG-AC8, ORG-AC9
	t.Parallel()
	o := newTeam(t)
	o.then(o.at("/organization"), nil, 200, "Acme", "You are the only owner.")
	o.then(o.at("/organization"), url.Values{"name": {""}}, 200, "Type a name to go on.")
	o.then(o.at("/organization"), url.Values{"name": {strings.Repeat("a", 61)}}, 200, "A name has at most 60 letters.")
	o.then(o.at("/organization"), url.Values{"name": {"evil.example"}}, 200, "A name can&#39;t be a web address.")
	o.then(o.at("/organization"), url.Values{"name": {"a\nb"}}, 200, "no hidden signs")
	o.then(o.at("/organization"), url.Values{"name": {"Acme Two"}}, 303)
	o.then(o.at("/organization"), nil, 200, "Saved.", "Acme Two")
	o.then(o.at("/organization/leave"), nothing, 303)
	o.then(o.at("/organization"), nil, 200, onlyOwner)

	o.as(o.mia)
	o.then(o.at("/organization"), nil, 200, "You are a member.", "Member: read and mark messages")
	o.then(o.at("/organization/leave"), nothing, 303)
	o.then("/first", nil, 200, "Name your organization", "You left", "which send no email now.")
}

func TestMakingAnOrganization(t *testing.T) { // ORG-AC8, ORG-AC35
	t.Parallel()
	o := newTeam(t)
	o.then(o.at("/organizations/new"), nil, 200, freeOne, "mailto:hello@forms.example")
	o.then(o.at("/organizations/new"), url.Values{"name": {"Second"}}, 200, freeOne)

	o.as(o.account("jon@people.example"))
	o.then("/first", nil, 200, "Name your organization")
	o.then("/first", url.Values{"name": {""}}, 200, "Type a name to go on.")
	o.then(o.at("/organizations/new"), nil, 200, "New organization")
	o.then("/first", url.Values{"name": {"Harbour"}}, 303)
	if len(o.made) != 1 {
		t.Errorf("%d databases were made, want 1", len(o.made))
	}
	o.then("/first", nil, 200, freeOne)

	o.a.Make = func(string) error { return errors.New("the disk is full") }
	o.as(o.account("eve@people.example"))
	o.then("/first", url.Values{"name": {"Shed"}}, 500)
}

func TestTheMembersAndTheirInvites(t *testing.T) { // ORG-AC10 to ORG-AC15
	t.Parallel()
	o := newTeam(t)
	o.then(o.at("/members"), nil, 200, o.mia.Username, "What each role can do")
	o.then(o.at("/members/invite"), nil, 200, "Invite someone", "Send invite")
	o.then(o.at("/members/invite"), url.Values{"email": {"nobody"}, "role": {"king"}}, 200, notAnEmail, chooseARole)
	o.then(o.at("/members/invite"), url.Values{"email": {"mia@people.example"}, "role": {"member"}}, 200, "is a member already.")

	two := 2
	if err := o.main.SetException(service.Exception{Organization: o.id, Exception: plan.Exception{Change: plan.Change{Users: &two}, LastDay: o.now().AddDate(1, 0, 0)}, Why: "two places"}); err != nil {
		t.Fatal(err)
	}
	o.then(o.at("/members"), nil, 200, "You use 2 of 2 users")
	o.then(o.at("/members/invite"), url.Values{"email": {"ivy@people.example"}, "role": {"member"}}, 200, "No place is free")

	o.then(o.at("/members/"+o.mia.ID+"/role"), url.Values{"role": {"king"}}, 303)
	o.then(o.at("/members"), nil, 200, chooseARole)
	o.then(o.at("/members/"+o.mia.ID+"/role"), url.Values{"role": {"admin"}}, 303)
	o.then(o.at("/members"), nil, 200, "is now an admin.")
	o.then(o.at("/members/"+o.ada.ID+"/role"), url.Values{"role": {"admin"}}, 303)
	o.then(o.at("/members"), nil, 200, onlyOwner)

	// An admin does nothing to an owner.
	o.as(o.mia)
	o.then(o.at("/members/"+o.ada.ID+"/remove"), nothing, 303)
	o.then(o.at("/members"), nil, 200, "Only an owner can do this. Ask ada@people.example.")
	o.then(o.at("/members/nobody/role"), url.Values{"role": {"admin"}}, 404)
	o.then(o.at("/members/nobody/remove"), nothing, 404)

	o.as(o.ada)
	o.then(o.at("/members/"+o.mia.ID+"/remove"), nothing, 303)
	o.then(o.at("/members"), nil, 200, "was removed.", "which send no email now.", "Work on this together")

	o.invited("ivy@people.example", service.Owner)
	o.then(o.at("/members"), nil, 200, "Invites waiting", "invited today")
	o.later(25 * time.Hour)
	o.then(o.at("/members"), nil, 200, "invited 1 day ago")
	o.later(25 * time.Hour)
	o.then(o.at("/members"), nil, 200, "invited 2 days ago")
	o.then(o.at("/members/invites/"+o.waiting("ivy@people.example")+"/again"), nothing, 303)
	o.then(o.at("/members"), nil, 200, "Invite sent to ivy@people.example.")
	o.then(o.at("/members/invites/"+o.waiting("ivy@people.example")+"/back"), nothing, 303)
	o.then(o.at("/members"), nil, 200, "was taken back.")
	o.then(o.at("/members/invites/none/again"), nothing, 404)
	o.then(o.at("/members/invites/none/back"), nothing, 404)

	// A letter that does not go out is said on the page.
	o.mail.refuses = true
	o.later(5 * time.Hour)
	o.then(o.at("/members/invite"), url.Values{"email": {"kim@people.example"}, "role": {"member"}}, 303)
	o.then(o.at("/members"), nil, 200, "The email to kim@people.example could not be sent.")
}

func TestAnInviteOfSomebodyNew(t *testing.T) { // ORG-AC10, ORG-AC11
	t.Parallel()
	o := newTeam(t)
	if err := o.main.RemoveMember(o.id, o.mia.ID, o.ada.ID); err != nil {
		t.Fatal(err)
	}
	link := o.invited("ivy@people.example", service.Member)

	o.jar = map[string]string{}
	o.then("/invite", nil, 200, "This invite no longer works")
	o.then(link, nil, 302)
	o.then("/invite", nil, 200, "Join", "choose a password")
	o.then("/invite", url.Values{"do": {"join"}, "password": {"short"}}, 200, "Accept the terms to go on.")
	o.then("/invite", url.Values{"do": {"join"}, "password": {"a passphrase of hers"}, "terms": {"on"}}, 303)
	if o.jar[auth.CookieName] == "" {
		t.Error("whoever made their account is not signed in")
	}
}

func TestAnInviteOfSomebodyWithAnAccount(t *testing.T) { // ORG-AC10, ORG-AC11, ORG-AC13
	t.Parallel()
	o := newTeam(t)
	if err := o.main.RemoveMember(o.id, o.mia.ID, o.ada.ID); err != nil {
		t.Fatal(err)
	}
	link := o.invited("mia@people.example", service.Member)

	o.jar = map[string]string{} // nobody is signed in
	o.then(link, nil, 302)
	o.then("/invite", nil, 200, "Sign in as")
	o.then("/invite", url.Values{"do": {"join"}}, 303) // they sign in first

	cookies := o.jar
	o.as(o.ada) // somebody else is
	for name, value := range cookies {
		o.jar[name] = value
	}
	o.then("/invite", nil, 200, "This invite is for someone else")
	o.then("/invite", url.Values{"do": {"join"}}, 200, "This invite is for someone else")
	o.then("/invite", url.Values{"do": {"no"}}, 200, "This invite is for someone else")
	o.then("/invite", url.Values{"do": {"signout"}}, 303)

	o.as(o.mia)
	id := o.waiting("mia@people.example")
	o.then("/invite?id=nothing", nil, 404)
	o.then("/invite?id="+id, nil, 200, "Join", "You are signed in as")
	o.then("/invite", url.Values{"id": {id}}, 200, "Join") // neither yes nor no
	o.then("/invite", url.Values{"id": {id}, "do": {"no"}}, 303)
	o.then("/invite?id="+id, nil, 404)

	for _, how := range []string{"by its id", "by its link"} {
		o.as(o.ada)
		link = o.invited("mia@people.example", service.Member)
		o.as(o.mia)
		form := url.Values{"do": {"join"}}
		if how == "by its id" {
			form.Set("id", o.waiting("mia@people.example"))
		} else {
			o.then(link, nil, 302)
		}
		o.then("/invite", form, 303)
		if err := o.main.RemoveMember(o.id, o.mia.ID, o.ada.ID); err != nil {
			t.Fatalf("%s: %v", how, err)
		}
	}
}

// TestAnInviteToAFullOrganization: the invite goes on waiting.
func TestAnInviteToAFullOrganization(t *testing.T) { // ORG-AC15
	t.Parallel()
	o := newTeam(t)
	if err := o.main.RemoveMember(o.id, o.mia.ID, o.ada.ID); err != nil {
		t.Fatal(err)
	}
	link := o.invited("mia@people.example", service.Member)
	one := 1
	if err := o.main.SetException(service.Exception{Organization: o.id, Exception: plan.Exception{Change: plan.Change{Users: &one}, LastDay: o.now().AddDate(1, 0, 0)}, Why: "one place"}); err != nil {
		t.Fatal(err)
	}
	o.as(o.mia)
	o.then(link, nil, 302)
	o.then("/invite", url.Values{"do": {"join"}}, 200, "has no free place", "so you can come back to this link.")
}

// TestThePagesWhenNothingCanBeRead answers each of them with an error, and none with a page
// that says less than there is.
func TestThePagesWhenNothingCanBeRead(t *testing.T) {
	t.Parallel()
	o := newTeam(t)
	link := o.invited("ivy@people.example", service.Member)
	id := o.waiting("ivy@people.example")
	o.then(link, nil, 302)
	if err := o.main.Close(); err != nil && !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	for _, path := range []string{"/organization", "/organizations/new", "/members", "/members/invite"} {
		o.then(o.at(path), nil, 500)
	}
	for _, path := range []string{"/organization/leave", "/members/invite", "/members/x/role", "/members/x/remove",
		"/members/invites/" + id + "/again", "/members/invites/" + id + "/back"} {
		o.then(o.at(path), url.Values{"email": {"ivy@people.example"}, "role": {"member"}}, 500)
	}
	o.then("/first", url.Values{"name": {"Shed"}}, 500)
	o.then("/invite", nil, 500)
	o.then("/invite", url.Values{"do": {"signout"}}, 500)
}
