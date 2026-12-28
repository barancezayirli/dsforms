package hosted

import (
	"context"
	"errors"
	"html"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"regexp"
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
	exports  *Exports // the files of the "Data" tab, where a test has them (export_page_test.go)
}

// framed is a page of whoever is signed in, in the frame that each of those has.
func framed(page string) *template.Template {
	files := []string{"../../templates/base.html", "../../templates/" + page}
	for _, partial := range handler.TemplatePartials {
		files = append(files, "../../templates/"+partial)
	}
	return template.Must(template.New("base").Funcs(handler.TemplateFuncs()).ParseFiles(files...))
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
	p := openOn(t, main)
	o := &team{pages: p, id: id, ada: ada, mia: mia, forms: forms, letters: &keeper{mailbox: p.mail}}
	p.a.Mailer, p.a.Contact = o.letters, "hello@forms.example"
	p.a.Make = func(id string) error { o.made = append(o.made, id); return nil }

	base := map[string]*template.Template{}
	for _, page := range handler.Pages {
		if !page.Bare {
			base[page.File] = framed(page.File)
		}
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
			page := &Organization{Base: handler.Base{SecretKey: p.a.SecretKey, Templates: base, Hosted: true, Root: "/o/" + org, Nav: o.forms,
				Plan:      AgentPages{Main: p.main.Main, ID: org, Contact: p.a.Contact, Clock: p.a.Now, Sells: p.a.Sells},
				Switching: placesOf{p.main.Main, org}}, ID: org, Accounts: p.a, Main: p.main.Main, Store: o.forms, Exports: o.exports}
			serve(page, w, r.WithContext(ctx))
		}
	}
	p.r.Route("/o/{org}/admin", func(r chi.Router) {
		r.Get("/organization", in((*Organization).Settings))
		r.Post("/organization", in((*Organization).Rename))
		r.Post("/organization/leave", in((*Organization).Leave))
		r.Get("/organization/data", in((*Organization).Data))
		r.Post("/organization/data", in((*Organization).Prepare))
		r.Get("/organization/data/file", in((*Organization).File))
		r.Get("/organizations/new", in((*Organization).NewPage))
		r.Post("/organizations/new", in((*Organization).Create))
		r.Get("/plan", in((*Organization).Plan))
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
		if !strings.Contains(plainly(body), w) {
			o.t.Errorf("%s %s does not say %q", method, path, w)
		}
	}
	for _, one := range notApart(mainOf.FindString(body)) {
		o.t.Errorf("M3 %s %s has an email that is not set apart: %q", method, path, one)
	}
}

// plainly is a text without the signs that set a name in it apart.
func plainly(text string) string {
	return strings.NewReplacer("\u2068", "", "\u2069", "").Replace(text)
}

var (
	anEmail = regexp.MustCompile(`[\w.+-]+@people\.example`)
	mainOf  = regexp.MustCompile(`(?s)<main.*</main>`)
	// before an email that keeps its direction to itself: the sign for that, or the element or
	// the attribute that it begins.
	setsApart = regexp.MustCompile(`(?:\x{2068}|<bdi>\s*|<[a-z0-9]+\b[^>]*\bdir="auto"[^>]*>\s*|\s(?:value|title)=")$`)
)

// notApart are the emails of a page or a letter that a sign of direction in them would reach
// out of, with what stands before each.
func notApart(text string) (loose []string) {
	for _, at := range anEmail.FindAllStringIndex(text, -1) {
		before := text[max(0, at[0]-400):at[0]]
		if !setsApart.MatchString(before) {
			loose = append(loose, text[max(0, at[0]-60):at[1]])
		}
	}
	return loose
}

var (
	aForm   = regexp.MustCompile(`(?s)<form\b[^>]*\baction="([^"]*)"[^>]*>(.*?)</form>`)
	aHidden = regexp.MustCompile(`<input\b[^>]*\btype="hidden"[^>]*>`)
	ofField = map[string]*regexp.Regexp{"name": regexp.MustCompile(`\bname="([^"]*)"`), "value": regexp.MustCompile(`\bvalue="([^"]*)"`)}
)

// form is what the button of a page sends beside what is typed, and where to.
func (o *team) form(page, button string) (path string, sends url.Values) {
	o.t.Helper()
	for _, form := range aForm.FindAllStringSubmatch(page, -1) {
		if !regexp.MustCompile(`>\s*` + regexp.QuoteMeta(button) + `\s*<`).MatchString(form[2]) {
			continue
		}
		sends = url.Values{}
		for _, field := range aHidden.FindAllString(form[2], -1) {
			var of [2]string
			for i, attr := range []string{"name", "value"} {
				if m := ofField[attr].FindStringSubmatch(field); m != nil {
					of[i] = html.UnescapeString(m[1])
				}
			}
			sends.Add(of[0], of[1])
		}
		return html.UnescapeString(form[1]), sends
	}
	o.t.Fatalf("the page has no button %q: %s", button, mainOf.FindString(page))
	return "", nil
}

// presses sends the form of a button on a page that was opened before.
func (o *team) presses(page, button string, typed url.Values, status int, words ...string) {
	o.t.Helper()
	path, form := o.form(page, button)
	for name, values := range typed {
		form[name] = values
	}
	o.then(path, form, status, words...)
}

// sees is the page at an address, as it is open in a tab from then on.
func (o *team) sees(path string) string {
	o.t.Helper()
	code, page := o.ask("GET", path, nil)
	if code == http.StatusFound || code == http.StatusSeeOther {
		code, page = o.ask("GET", "/invite", nil) // where the link of an invite leads
	}
	if code != http.StatusOK {
		o.t.Fatalf("GET %s answers %d", path, code)
	}
	return page
}

func (o *team) account(email string) access.User {
	o.t.Helper()
	u, err := anAccount(o.main.Main, email)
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

const useTheOther = "Sign out and use the other account"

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
	o.then(o.at("/members"), nil, 200, "You use 2 of 2 users", "The people you have keep their place.", "Ask us for more")
	o.then(o.at("/members/invite"), url.Values{"email": {"ivy@people.example"}, "role": {"member"}}, 200, "You use 2 of 2 users", "Ask us for more")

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
	o.then(o.at("/members/nobody/remove"), nothing, 303) // as whoever is out already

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
	o.then(o.at("/members/invites/none/back"), nothing, 303)

	// A letter that does not go out is said on the page.
	o.mail.refuses = true
	o.later(5 * time.Hour)
	o.then(o.at("/members/invite"), url.Values{"email": {"kim@people.example"}, "role": {"member"}}, 303)
	o.then(o.at("/members"), nil, 200, "The email to kim@people.example could not be sent.")
	// So is one that breaks as it is sent.
	o.then(o.at("/members/invites/"+o.waiting("kim@people.example")+"/back"), nothing, 303)
	o.mail.refuses, o.mail.breaks = false, true
	o.then(o.at("/members/invite"), url.Values{"email": {"lee@people.example"}, "role": {"member"}}, 303)
	o.then(o.at("/members"), nil, 200, "The email to lee@people.example could not be sent.")
}

// TestAnEmailThatWasNotSentIsSaidWhereItWasWritten: two organizations invite one address, and
// the email of one of them can't be sent. The page of the other one says nothing of it.
func TestAnEmailThatWasNotSentIsSaidWhereItWasWritten(t *testing.T) { // ORG-AC9, ORG-AC11
	t.Parallel()
	for what, fails := range map[string]int{"the first": 0, "the second": 1} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			o := newTeam(t)
			omar := o.account("omar@people.example")
			other, err := o.main.CreateOrganization("Other", omar.ID)
			o.must(err)
			_, invite, err := o.main.CreateInvite(service.Invite{Organization: other.ID, Email: o.ada.Username, Role: service.Admin, By: omar.ID, Until: o.now().Add(time.Hour)})
			o.must(err)
			_, err = o.main.JoinInvited(invite.ID, o.ada.ID)
			o.must(err)
			both := []string{o.id, other.ID}
			for i, id := range both {
				o.id, o.mail.refuses = id, i == fails
				o.then(o.at("/members/invite"), url.Values{"email": {"kim@people.example"}, "role": {"member"}}, 303)
			}
			for i, id := range both {
				o.id = id
				if _, page := o.ask("GET", o.at("/members"), nil); strings.Contains(page, "could not be sent") != (i == fails) {
					t.Errorf("ORG-AC9 number %d is told of an email that could not be sent: %v, want it of number %d alone", i, i != fails, fails)
				}
			}
		})
	}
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
	page := o.sees("/invite")
	o.presses(page, "Create account and join", url.Values{"password": {"short"}}, 200, "Accept the terms to go on.")
	o.presses(page, "Create account and join", url.Values{"password": {"a passphrase of hers"}, "terms": {"on"}}, 303)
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
	o.then("/invite", url.Values{"do": {"join"}, "id": {o.waiting("mia@people.example")}}, 303) // they sign in first

	cookies := o.jar
	o.as(o.ada) // somebody else is
	for name, value := range cookies {
		o.jar[name] = value
	}
	o.then("/invite", nil, 200, "This invite is for someone else")
	page := o.sees("/invite")
	for _, do := range []string{"join", "no"} { // what no button of this page sends
		_, form := o.form(page, useTheOther)
		form.Set("do", do)
		o.then("/invite", form, 200, "This invite is for someone else")
	}
	o.presses(page, useTheOther, nil, 303)

	o.as(o.mia)
	id := o.waiting("mia@people.example")
	o.then("/invite?id=nothing", nil, 404)
	o.then("/invite?id="+id, nil, 200, "Join", "You are signed in as")
	o.then("/invite", url.Values{"id": {id}}, 200, "Join") // neither yes nor no
	o.presses(o.sees("/invite?id="+id), "No, thanks", nil, 303)
	o.then("/invite?id="+id, nil, 404)

	for _, how := range []string{"by its id", "by its link"} {
		o.as(o.ada)
		link = o.invited("mia@people.example", service.Member)
		o.as(o.mia)
		if how == "by its id" {
			link = "/invite?id=" + o.waiting("mia@people.example")
		}
		o.presses(o.sees(link), "Join", nil, 303)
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
	o.presses(o.sees(link), "Join", nil, 200, "has no free place", "so you can come back to this link.")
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
