package hosted

// The pages of an organization (its settings, and leaving it), making one, and the menu
// that changes between them.

import (
	"errors"
	"fmt"
	"log"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/urlsafe"
)

// Organization answers the pages of one organization and of its people. A request reaches
// it with a member of the organization, in the role that the front door read for it.
type Organization struct {
	handler.Base
	ID       string
	Accounts *Accounts
	Main     *service.Main
	Store    *store.Store // the organization's own database
	Exports  *Exports
	// Behind asks Stripe, where that is set up, and deletes it.
	Behind *Background
}

// The words of a role. can is what it may do where the roles stand side by side, and
// sentence the same said to the one who is invited.
type roleSays struct{ title, one, can, sentence string }

var saysOf = map[service.Role]roleSays{
	service.Owner: {"Owner", "an owner", "Everything, the plan too", "You can do everything, the plan too."},
	service.Admin: {"Admin", "an admin", "Forms, waitlists, people and settings",
		"You can change its forms, waitlists, people and settings."},
	service.Member: {"Member", "a member", "Read and mark messages", "You can read and mark its messages."},
}

const (
	onlyOwner = "You are the only owner. To leave, make someone else an owner first."
	freeOne   = "You have a free organization already."
)

// whyNot is what to change in a name that was refused, or "".
func whyNot(err error) string {
	switch {
	case errors.Is(err, service.ErrNoName):
		return "Type a name to go on."
	case errors.Is(err, service.ErrLongName):
		return "A name has at most 60 letters."
	case errors.Is(err, service.ErrNameIsALink):
		return "A name can't be a web address. Leave the dot out."
	case errors.Is(err, service.ErrNameIsHidden):
		return "A name has no line breaks and no hidden signs."
	}
	return ""
}

// Who is what somebody may do in an organization now: service.ErrNotFound for anybody who is no
// member of it. The front door asks it at each request, and so does a press that had to wait.
func Who(main *service.Main, organization, userID string) (roles.Who, error) {
	role, err := main.Role(organization, userID)
	if err != nil {
		return roles.Who{}, err
	}
	return roles.As(role), nil
}

// tell leaves a notice for the next page below root.
func (o *Organization) tell(w http.ResponseWriter, root, kind, words string) {
	flash.Set(w, o.SecretKey, root, kind, words)
}

// back leads to a page of the organization, with a notice.
func (o *Organization) back(w http.ResponseWriter, r *http.Request, to, kind, words string) {
	o.tell(w, o.Root, kind, words)
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// people is everybody in the organization, and whoever sent the request among them.
func (o *Organization) people(r *http.Request) (all []service.Membership, me service.Membership, owners []string, err error) {
	user, _ := auth.UserFromContext(r.Context())
	if all, err = o.Main.Members(o.ID); err != nil {
		return nil, me, nil, err
	}
	for _, one := range all {
		if one.UserID == user.ID {
			me = one
		}
	}
	owners = ownersOf(all)
	if me.UserID == "" {
		return nil, me, nil, fmt.Errorf("organization %s: %w", o.ID, service.ErrNotFound)
	}
	return all, me, owners, nil
}

// owners are those who can change the plan.
func owners(members []service.Membership) (those []service.Membership) {
	for _, one := range members {
		if roles.As(one.Role).Can(roles.ChangePlan) {
			those = append(those, one)
		}
	}
	return those
}

// ownersOf are the emails of the owners, whom the others are told to ask.
func ownersOf(members []service.Membership) (emails []string) {
	for _, one := range owners(members) {
		emails = append(emails, one.Email)
	}
	return emails
}

// telling names the forms whose new messages go to a member, at any address they had here.
func (o *Organization) telling(userID string) (names []string, err error) {
	emails, err := o.Main.AddressesOf(o.ID, userID)
	if err != nil {
		return nil, err
	}
	return formsTelling(o.Store, emails)
}

// formsTelling names the forms of an organization's database that write to one of emails.
func formsTelling(s *store.Store, emails []string) (names []string, err error) {
	forms, err := s.FormsTellingAny(emails)
	if err != nil {
		return nil, err
	}
	for _, f := range forms {
		names = append(names, f.Name)
	}
	return names, nil
}

// A notice travels in a cookie, which holds little: it names a few forms, each no longer
// than a name may be, and counts the rest.
const namedInANotice, nameInANotice = 3, 60

// list is the names of forms in a sentence, each set apart: all of them.
func list(names []string) string {
	apart := make([]string, len(names))
	for i, name := range names {
		apart[i] = handler.Isolate(name)
	}
	return sqlfile.List(apart)
}

// fewOf is that as a notice has it: the first by name, and the number of the others.
func fewOf(names []string) string {
	names = slices.SortedStableFunc(slices.Values(names), func(a, b string) int {
		return strings.Compare(strings.ToLower(a), strings.ToLower(b))
	})
	few := make([]string, 0, namedInANotice+1)
	for _, name := range names[:min(len(names), namedInANotice)] {
		few = append(few, handler.Isolate(sender.Cut(name, nameInANotice)))
	}
	switch others := len(names) - len(few); {
	case others == 1:
		return strings.Join(few, ", ") + " and 1 other"
	case others > 1:
		return strings.Join(few, ", ") + " and " + sender.Count(others) + " others"
	}
	return sqlfile.List(few)
}

// willStop is what a question says of the forms that write to whoever is about to be out.
func willStop(whose string, names []string) string {
	switch {
	case len(names) == 0:
		return ""
	case len(names) > 1:
		return " " + whose + " address is taken off " + list(names) + ", which then send no email."
	}
	return " " + whose + " address is taken off " + list(names) + ", which then sends no email."
}

// settle takes the addresses of who is out off the forms, and says what became of the
// forms named. kind is that of the notice.
func (o *Organization) settle(whose string, names []string) (kind, words string) {
	err := SettleLeavers(o.Main, o.ID, o.Store)
	if err != nil {
		log.Print(err) // the night's round tries again
	}
	switch {
	case len(names) == 0:
		return "success", ""
	case err != nil:
		return "error", " " + whose + " address could not be taken off " + fewOf(names) + " yet. Change it on each form."
	case len(names) > 1:
		return "success", " " + whose + " address was taken off " + fewOf(names) + ", which send no email now."
	}
	return "success", " " + whose + " address was taken off " + fewOf(names) + ", which sends no email now."
}

// leaving is what is asked before somebody leaves. names are the forms that write to them.
func leaving(organization string, names []string) handler.Question {
	return handler.Question{Title: "Leave " + handler.Isolate(organization) + "?",
		Text: "You lose access at once, and your tokens and connected apps for it end. Invites you sent that still wait end too. Its forms and messages stay." +
			willStop("Your", names),
		Yes: "Leave"}
}

// Settings shows the organization: to owners and admins with what they may change.
func (o *Organization) Settings(w http.ResponseWriter, r *http.Request) {
	o.settings(w, r, nil, nil, "")
}

// settings is that page. typed is what stands in the field where it is not the name.
func (o *Organization) settings(w http.ResponseWriter, r *http.Request, typed *string, wrong handler.Mistakes, failed string) {
	organization, err := o.Main.Organization(o.ID)
	if err != nil {
		o.Broke(w, err)
		return
	}
	_, me, owners, err := o.people(r)
	if err != nil {
		o.Broke(w, err)
		return
	}
	names, err := o.telling(me.UserID)
	if err != nil {
		o.Broke(w, err)
		return
	}
	d := handler.OrganizationData{PageData: o.Shell(w, r, "Organization", "organization"), Name: organization.Name,
		Typed: organization.Name, Edits: o.Can(r, roles.Name), Owners: owners, Mistakes: wrong, Error: failed,
		Role:  saysOf[me.Role].title + ": read and mark messages",
		Alone: me.Role == service.Owner && len(owners) == 1,
		Ask:   leaving(organization.Name, names)}
	if typed != nil {
		d.Typed = *typed
	}
	d.You = "You are " + saysOf[me.Role].one + "."
	if d.Alone {
		d.You = "You are the owner."
	}
	d.Tabs = o.Can(r, roles.TakeAll)
	if !d.Tabs && o.Can(r, roles.People) {
		d.OnlyOwners = owners
	}
	o.Render(w, "organization.html", d)
}

// SettingsHead is what stands over the settings of the organization that are not its name and
// its data.
func (o *Organization) SettingsHead(r *http.Request) (handler.SettingsHead, error) {
	_, me, owners, err := o.people(r)
	if err != nil {
		return handler.SettingsHead{}, err
	}
	organization, err := o.Main.Organization(o.ID)
	if err != nil {
		return handler.SettingsHead{}, err
	}
	return handler.SettingsHead{Name: organization.Name, You: youAre(me, owners), Data: o.Can(r, roles.TakeAll)}, nil
}

// Data is the tab where an owner takes everything of the organization along.
func (o *Organization) Data(w http.ResponseWriter, r *http.Request) {
	organization, err := o.Main.Organization(o.ID)
	if err != nil {
		o.Broke(w, err)
		return
	}
	_, me, owners, err := o.people(r)
	if err != nil {
		o.Broke(w, err)
		return
	}
	standing, err := o.Exports.Of(o.ID)
	if err != nil {
		o.Broke(w, err)
		return
	}
	d := handler.OrganizationData{PageData: o.Shell(w, r, "Organization", "organization"), Name: organization.Name,
		You: youAre(me, owners), Tabs: true, Deletes: o.Can(r, roles.DeleteOrganization), Export: &handler.ExportBox{Failed: standing.Failed}}
	if x := standing.Making; x != nil {
		d.Export.Making = "Preparing. You can leave this page."
		// Who asked is told by email, where there is one to send it and they are still an owner.
		asker, err := o.asker(*x)
		if err != nil {
			o.Broke(w, err)
			return
		}
		if asker != "" && o.Accounts.Mailer != nil {
			d.Export.Making = "Preparing. We email " + asker + " when it is ready. You can leave this page."
		}
	}
	if x := standing.Ready; x != nil {
		d.Export.File, d.Export.About = x.Name, handler.HumanBytes(x.Size)+", until "+handler.Day(x.Until)
	}
	o.Render(w, "organization.html", d)
}

// youAre says what whoever looks is, over the tabs.
func youAre(me service.Membership, owners []string) string {
	if me.Role == service.Owner && len(owners) == 1 {
		return "You are the owner."
	}
	return "You are " + saysOf[me.Role].one + "."
}

// asker is the address of whoever asked for x and may still have it, "" where nobody is.
func (o *Organization) asker(x service.Export) (string, error) {
	role, err := o.Main.Role(o.ID, x.User)
	if errors.Is(err, service.ErrNotFound) || err == nil && !roles.As(role).Can(roles.TakeAll) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	user, err := o.Main.GetUserByID(x.User)
	if errors.Is(err, service.ErrNotFound) {
		return "", nil
	}
	return user.Username, err
}

// Prepare asks for the file.
func (o *Organization) Prepare(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	switch err := o.Exports.Press(o.ID, user.ID); {
	case errors.Is(err, errTooManyExports):
		flash.Set(w, o.SecretKey, o.Root, "error", err.Error())
	case err != nil:
		o.Broke(w, err)
		return
	}
	http.Redirect(w, r, o.Root+"/admin/organization/data", http.StatusSeeOther)
}

// File gives the ready file. Where there is none, as for a link from before, it leads to the
// page.
func (o *Organization) File(w http.ResponseWriter, r *http.Request) {
	page := o.Root + "/admin/organization/data"
	standing, err := o.Exports.Of(o.ID)
	if err != nil {
		o.Broke(w, err)
		return
	}
	if standing.Ready == nil {
		http.Redirect(w, r, page, http.StatusSeeOther)
		return
	}
	f, err := o.Exports.Open(*standing.Ready)
	if notThere(err) {
		http.Redirect(w, r, page, http.StatusSeeOther)
		return
	}
	if err != nil {
		o.Broke(w, errors.New("open an export: "+withoutPaths(err)))
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": standing.Ready.Name}))
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "", time.Time{}, f)
}

// Rename gives the organization another name.
func (o *Organization) Rename(w http.ResponseWriter, r *http.Request) {
	typed := r.PostFormValue("name")
	err := o.Main.RenameOrganization(o.ID, typed)
	switch why := whyNot(err); {
	case why != "":
		o.settings(w, r, &typed, handler.Mistakes{{Field: "name", Text: why}}, "")
	case err != nil:
		log.Print(err)
		o.settings(w, r, &typed, nil, "Your changes were not saved. Try again.")
	default:
		o.back(w, r, o.Root+"/admin/organization", "success", "Saved.")
	}
}

// ask answers a form that nobody was asked about with its question, on a page. Whoever
// calls it has refused who may not, and writes nothing: a question never does.
func (o *Organization) ask(w http.ResponseWriter, r *http.Request, title, active string, d handler.AskData) {
	d.PageData = o.Shell(w, r, title, active)
	o.Render(w, "ask.html", d)
}

// LedOnFrom is where leaving leads: the root of the organization that was used last, or ""
// for who is in none, whose browser then drops what it kept. It is asked once somebody is
// out, so what fails here the next page says.
func (a *Accounts) LedOnFrom(w http.ResponseWriter, userID string) (root string) {
	next, err := a.Store.LastUsed(userID)
	switch {
	case err == nil:
		root, _ = urlsafe.Root(next)
	case errors.Is(err, service.ErrNotFound):
		handler.EmptyBrowser(w)
	default:
		log.Print(err)
	}
	return root
}

// Leave takes whoever asks out of the organization, and leads to another of theirs.
func (o *Organization) Leave(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	organization, err := o.Main.Organization(o.ID)
	if err != nil {
		o.Broke(w, err)
		return
	}
	names, err := o.telling(user.ID)
	if err != nil {
		o.Broke(w, err)
		return
	}
	if handler.Unasked(r) {
		_, me, owners, err := o.people(r)
		switch {
		case errors.Is(err, service.ErrNotFound): // out a moment ago: nothing is left to ask, or to say
			root := o.Accounts.LedOnFrom(w, user.ID)
			http.Redirect(w, r, root+"/admin", http.StatusSeeOther)
		case err != nil:
			o.Broke(w, err)
		case me.Role == service.Owner && len(owners) == 1:
			o.back(w, r, o.Root+"/admin/organization", "error", onlyOwner)
		default:
			o.ask(w, r, "Organization", "organization", handler.AskData{Question: leaving(organization.Name, names), Below: "organization/leave", Back: "organization"})
		}
		return
	}
	switch err := o.Main.RemoveMember(o.ID, user.ID, user.ID); {
	case errors.Is(err, service.ErrLastOwner):
		o.back(w, r, o.Root+"/admin/organization", "error", onlyOwner)
		return
	// Out already, by the same button a moment ago or by somebody else: led on the same way.
	case errors.Is(err, service.ErrMayNot):
	case err != nil:
		o.Broke(w, err)
		return
	}
	kind, said := o.settle("Your", names)
	root := o.Accounts.LedOnFrom(w, user.ID)
	o.tell(w, root, kind, "You left "+handler.Isolate(organization.Name)+"."+said)
	http.Redirect(w, r, root+"/admin", http.StatusSeeOther)
}

// NewPage asks for the name of a further organization.
func (o *Organization) NewPage(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	has, err := o.Main.HasFreeOne(user.ID)
	if err != nil {
		o.Broke(w, err)
		return
	}
	o.newPage(w, r, has, "", nil)
}

func (o *Organization) newPage(w http.ResponseWriter, r *http.Request, full bool, typed string, wrong handler.Mistakes) {
	d := handler.NewOrganizationData{PageData: o.Shell(w, r, "New organization", "organization"), Typed: typed, Mistakes: wrong}
	if full {
		user, _ := auth.UserFromContext(r.Context())
		d.Box = o.Accounts.noSecondOne(user.ID)
	}
	d.Shut = "" // it is about another one, so it says nothing of this one
	o.Render(w, "organization_new.html", d)
}

// Create makes a further organization and leads there.
func (o *Organization) Create(w http.ResponseWriter, r *http.Request) {
	o.Accounts.create(w, r, o.newPage, func(_ http.ResponseWriter, _ *http.Request, _, home string) string { return home })
}

// noSecondOne is the box of whoever has a free organization. While they own it and something is
// sold that costs, it names that one and leads to its plans.
func (a *Accounts) noSecondOne(userID string) map[string]any {
	asking := handler.Asking{More: handler.More{Contact: a.Contact}, Changes: true}
	var name string
	if a.Sells {
		var err error
		if name, asking.Plans.At, err = a.plansOfTheFreeOne(userID); err != nil {
			log.Printf("the way to the plans on the page of a new organization: %v", err)
		}
	}
	box := asking.Box(asking.Plans.At != "", "buildings", "", freeOne)
	if asking.Plans.At != "" {
		box["Text"] = strings.TrimSuffix(freeOne, ".") + ": "
		box["Words"] = []handler.Piece{{Text: name, Strong: true}, {Text: "."}}
	}
	return box
}

// plansOfTheFreeOne are the name of the free organization that userID owns and the page of its
// plans, both "" where there is none or nothing is sold that it could have instead.
func (a *Accounts) plansOfTheFreeOne(userID string) (name, at string, err error) {
	id, err := a.Store.FreeOneOwned(userID)
	if err != nil || id == "" {
		return "", "", err
	}
	_, with, err := a.Store.WithEachPlan(id)
	if err != nil || len(with) == 0 {
		return "", "", err
	}
	organization, err := a.Store.Organization(id)
	if err != nil {
		return "", "", err
	}
	at, _ = plansPage(id)
	return organization.Name, at, nil
}

// create makes an organization of the name that was typed, and leads to it, or where then
// says in place of its home. again answers with the page that was sent from, where none is made.
func (a *Accounts) create(w http.ResponseWriter, r *http.Request, again func(w http.ResponseWriter, r *http.Request, full bool, typed string, wrong handler.Mistakes),
	then func(w http.ResponseWriter, r *http.Request, root, home string) string) {
	user, _ := auth.UserFromContext(r.Context())
	typed := r.PostFormValue("name")
	made, err := a.makeOnce(typed, user.ID)
	if why := whyNot(err); why != "" {
		again(w, r, false, typed, handler.Mistakes{{Field: "name", Text: why}})
		return
	}
	if errors.Is(err, service.ErrOneOnFirstPlan) {
		again(w, r, true, typed, nil)
		return
	}
	if errors.Is(err, service.ErrNotOpen) {
		a.notOpen(w, r)
		return
	}
	if err == nil {
		err = a.Make(made.ID) // one that is left out is made at the next opening
	}
	root, ok := urlsafe.Root(made.ID)
	if err == nil && !ok {
		err = errors.New("a new organization has no address")
	}
	if err != nil {
		a.broke(w, err)
		return
	}
	http.Redirect(w, r, then(w, r, root, root+"/admin"), http.StatusSeeOther)
}

// NoOrganization answers whoever is signed in and is in none: they name their first. next is
// the question of an app that they came with.
func (a *Accounts) NoOrganization(w http.ResponseWriter, r *http.Request) {
	a.KeepQuestion(w, r.URL.Query().Get("next"))
	if err := a.keepChoiceFor(w, r); err != nil {
		a.broke(w, err)
		return
	}
	full := false
	if user, ok := auth.UserFromContext(r.Context()); ok {
		var err error
		if full, err = a.Store.HasFreeOne(user.ID); err != nil {
			a.broke(w, err)
			return
		}
	}
	a.namePage(w, r, full, "", nil)
}

// CreateFirst makes the organization that whoever is in none has named.
func (a *Accounts) CreateFirst(w http.ResponseWriter, r *http.Request) {
	a.create(w, r, a.namePage, a.Onward)
}

func (a *Accounts) namePage(w http.ResponseWriter, r *http.Request, full bool, typed string, wrong handler.Mistakes) {
	kind, notice := flash.Get(r, w, a.SecretKey, a.root)
	d := handler.NameData{AssetVer: a.AssetVer, Root: a.root, Notice: notice, Typed: typed, Mistakes: wrong}
	d.NoticeKind, d.NoticeIcon = handler.ShownAs(kind)
	if user, ok := auth.UserFromContext(r.Context()); ok && full {
		d.Box = a.noSecondOne(user.ID)
	}
	if user, ok := auth.UserFromContext(r.Context()); ok {
		var err error
		if d.Invites, err = a.waitingFor(user.ID); err != nil {
			a.broke(w, err)
			return
		}
	}
	// Whoever runs the service and is in no organization has this for their account page.
	if user, ok := auth.UserFromContext(r.Context()); ok {
		var unread bool
		if d.Agents, unread = handler.AgentRows(user.ID, a.Agents); unread {
			d.Notice = handler.AgentsUnread
			d.NoticeKind, d.NoticeIcon = handler.ShownAs("error")
		}
	}
	a.page(w, "organization_name.html", http.StatusOK, d)
}

// waitingFor are the invites that somebody can use: whoever is in no organization has no
// menu that would show them.
func (a *Accounts) waitingFor(userID string) (those []handler.WaitingInvite, err error) {
	invites, err := a.Store.InvitesTo(userID)
	if err != nil {
		return nil, err
	}
	for _, one := range invites {
		organization, err := a.Store.Organization(one.Organization)
		if err != nil {
			return nil, err
		}
		by, err := a.Store.GetUserByID(one.By)
		if err != nil {
			return nil, err
		}
		those = append(those, handler.WaitingInvite{Organization: organization.Name, By: by.Username, Href: a.inviteAt(one.ID)})
	}
	return those, nil
}

// Places is the menu that changes between organizations, of one person as they look at one:
// theirs by name, and the invites that wait for their email.
func Places(main *service.Main, open, userID string) ([]handler.MenuPlace, error) {
	mine, err := main.MembershipsOf(userID)
	if err != nil {
		return nil, err
	}
	invites, err := main.InvitesTo(userID)
	if err != nil {
		return nil, err
	}
	var places []handler.MenuPlace
	add := func(organization string, invite string) error {
		o, err := main.Organization(organization)
		if err != nil {
			return err
		}
		root, ok := urlsafe.Root(o.ID)
		if !ok {
			return fmt.Errorf("organization %q has no address", o.ID)
		}
		place := handler.MenuPlace{Name: o.Name, Href: root + "/admin", Open: invite == "" && o.ID == open}
		if invite != "" {
			place.Href, place.Invite = "/invite?id="+invite, true
		}
		places = append(places, place)
		return nil
	}
	for _, one := range mine {
		if err := add(one.Organization, ""); err != nil {
			return nil, err
		}
	}
	for _, one := range invites {
		if slices.ContainsFunc(mine, func(m service.Membership) bool { return m.Organization == one.Organization }) {
			continue
		}
		if err := add(one.Organization, one.ID); err != nil {
			return nil, err
		}
	}
	slices.SortStableFunc(places, func(a, b handler.MenuPlace) int {
		if a.Invite != b.Invite {
			if a.Invite {
				return 1
			}
			return -1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return places, nil
}
