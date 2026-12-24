package hosted

// The page of an organization's people, and what is done there: invites, roles and
// removal. Who may is asked again in the write itself, by internal/service.

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/go-chi/chi/v5"
)

// inviteLife is how long an invite works.
const inviteLife = 7 * 24 * time.Hour

const chooseARole = "Choose a role."

// ownersOnly is what an admin is told who asks for what only an owner does.
func ownersOnly(owners []string) string {
	return "Only an owner can do this. Ask " + handler.NamedInWords(owners, " or ") + "."
}

// inOrder is the people as the page lists them: owners first, then by the day they joined,
// then by email.
func inOrder(a, b service.Membership) int {
	rank := func(m service.Membership) string {
		first := "1"
		if m.Role == service.Owner {
			first = "0"
		}
		return first + m.Since.Format(time.DateOnly) + strings.ToLower(m.Email)
	}
	return strings.Compare(rank(a), rank(b))
}

// noPlace is the box that stands in place of an invite, or nil where there is one.
func (o *Organization) noPlace(r *http.Request) (map[string]any, error) {
	room, err := roomOf(o.Main, o.ID, plan.Users)
	if err != nil || !room.Full() {
		return nil, err
	}
	more, err := moreOf(o.Main, o.ID, o.Accounts.Contact)
	if err != nil {
		return nil, err
	}
	return handler.Asking{More: more, Changes: o.Can(r, roles.ChangePlan)}.Reached(room), nil
}

// invitedAgo says on which day an invite was sent.
func invitedAgo(sent, now time.Time) string {
	switch days := int(now.Sub(sent) / (24 * time.Hour)); {
	case days < 1:
		return "invited today"
	case days == 1:
		return "invited 1 day ago"
	default:
		return "invited " + sender.Count(days) + " days ago"
	}
}

// ownersSent says whether an invite is an owner's: its sender is one now.
func ownersSent(all []service.Membership, one service.Invite) bool {
	return slices.ContainsFunc(all, func(m service.Membership) bool { return m.UserID == one.By && m.Role == service.Owner })
}

// Members shows who is in the organization and who is invited.
func (o *Organization) Members(w http.ResponseWriter, r *http.Request) {
	organization, err := o.Main.Organization(o.ID)
	if err != nil {
		o.broke(w, err)
		return
	}
	all, me, _, err := o.people(r)
	if err != nil {
		o.broke(w, err)
		return
	}
	invites, err := o.Main.Invites(o.ID)
	if err != nil {
		o.broke(w, err)
		return
	}
	slices.SortStableFunc(all, inOrder)
	box, err := o.noPlace(r)
	if err != nil {
		o.broke(w, err)
		return
	}
	owner := o.Can(r, roles.Owners)
	d := handler.MembersData{PageData: o.Shell(w, r, "Members", "members"), Name: organization.Name, Box: box, Full: box != nil,
		Alone: len(all) == 1 && len(invites) == 0}
	for _, role := range []service.Role{service.Owner, service.Admin, service.Member} {
		d.Facts = append(d.Facts, handler.RoleFact{Role: saysOf[role].title, Can: saysOf[role].can})
	}
	for _, one := range all {
		row := handler.PersonRow{ID: one.UserID, Email: one.Email, You: one.UserID == me.UserID, Says: saysOf[one.Role].title,
			Joined: one.Since.Format("Jan 2, 2006")}
		if !row.You && mayChange(owner, one) {
			names, err := o.telling(one.UserID)
			if err != nil {
				o.broke(w, err)
				return
			}
			row.Remove = true
			row.Roles = choices(owner, one.Role)
			row.Ask = removing(organization.Name, one.Email, names)
		}
		d.Rows = append(d.Rows, row)
	}
	var failed []string
	for _, one := range invites {
		d.Waiting = append(d.Waiting, handler.InviteRow{ID: one.ID, Email: one.Email,
			Says:  saysOf[one.Role].title + ", " + invitedAgo(one.SentAt, o.Accounts.Now()),
			Forms: owner || !ownersSent(all, one)})
		if o.Accounts.inviteFailed(o.ID, one.Email) {
			failed = append(failed, "The email to "+handler.Isolate(one.Email)+" could not be sent.")
		}
	}
	d.Failed = strings.Join(failed, " ")
	o.Render(w, "members.html", d)
}

// mayChange says whether somebody, an owner or not, may change or remove another.
func mayChange(owner bool, one service.Membership) bool { return owner || one.Role != service.Owner }

// removing is what is asked before a member is taken out. names are the forms that write
// to them.
func removing(organization, email string, names []string) handler.Question {
	return handler.Question{Title: "Remove " + handler.Isolate(email) + "?",
		Text: "They lose access to " + handler.Isolate(organization) + " at once, and their tokens and connected apps for it end. Its forms and messages stay." +
			willStop("Their", names),
		Yes: "Remove"}
}

// choices is the roles that somebody may give, in the order of "What each role can do".
func choices(owner bool, picked service.Role) []handler.Option {
	offered := []service.Role{service.Owner, service.Admin, service.Member}
	if !owner {
		offered = offered[1:]
	}
	out := make([]handler.Option, len(offered))
	for i, role := range offered {
		out[i] = handler.Option{Value: string(role), Label: saysOf[role].title, Says: saysOf[role].can, Picked: role == picked}
	}
	return out
}

// inviteForm is what stands on the page of an invite before it is made whole.
type inviteForm struct {
	typed   string
	role    service.Role
	refused string
	wrong   handler.Mistakes
}

// InvitePage asks whom to invite.
func (o *Organization) InvitePage(w http.ResponseWriter, r *http.Request) {
	o.invitePage(w, r, inviteForm{role: service.Member})
}

func (o *Organization) invitePage(w http.ResponseWriter, r *http.Request, f inviteForm) {
	box, err := o.noPlace(r)
	if err != nil {
		o.broke(w, err)
		return
	}
	o.Render(w, "members_invite.html", handler.InviteFormData{PageData: o.Shell(w, r, "Members", "members"), Box: box, Full: box != nil,
		Email: f.typed, Roles: choices(o.Can(r, roles.Owners), f.role), Error: f.refused, Mistakes: f.wrong})
}

// invite makes an invite and sends its email after the answer. refused is why none was
// made, in words for over the form; full says that no place is left.
func (o *Organization) invite(r *http.Request, email string, role service.Role, owners []string) (refused string, full bool, err error) {
	user, _ := auth.UserFromContext(r.Context())
	organization, err := o.Main.Organization(o.ID)
	if err != nil {
		return "", false, err
	}
	if refused = o.Accounts.MayInvite(o.ID, user.ID, email); refused != "" {
		return refused, false, nil
	}
	raw, made, err := o.Main.CreateInvite(service.Invite{Organization: o.ID, Email: email, Role: role, By: user.ID,
		Until: o.Accounts.Now().Add(inviteLife)})
	var noRoom *plan.FullError
	switch {
	case errors.As(err, &noRoom):
		return "", true, nil
	// An owner's invite, or one that makes an owner, is an owner's alone.
	case errors.Is(err, service.ErrOwnersInvite), errors.Is(err, service.ErrMayNotInvite) && role == service.Owner:
		return ownersOnly(owners), false, nil
	case errors.Is(err, service.ErrMayNotInvite):
		return handler.NotWithPeople(r.URL.Path, organization.Name), false, nil
	case err != nil:
		return "", false, err
	}
	o.Accounts.sendInvite(o.ID, made.ID, made.Email, inviteLetter(user.Username, organization.Name, made.Role, o.Accounts.at("/invite/"+raw)))
	return "", false, nil
}

// SendInvite invites the address that was typed.
func (o *Organization) SendInvite(w http.ResponseWriter, r *http.Request) {
	f := inviteForm{typed: strings.TrimSpace(r.PostFormValue("email")), role: service.Role(r.PostFormValue("role"))}
	_, _, owners, err := o.people(r)
	if err != nil {
		o.broke(w, err)
		return
	}
	if !slices.Contains([]service.Role{service.Owner, service.Admin, service.Member}, f.role) {
		f.wrong = append(f.wrong, handler.Mistake{Field: "role", Text: chooseARole})
	}
	address, err := service.ReadEmail(f.typed)
	if err != nil {
		f.wrong = append(handler.Mistakes{{Field: "email", Text: notAnEmail}}, f.wrong...)
	}
	if len(f.wrong) > 0 {
		o.invitePage(w, r, f)
		return
	}
	// Where no place is left nothing is asked of the counts.
	box, err := o.noPlace(r)
	if err != nil {
		o.broke(w, err)
		return
	}
	if box != nil {
		o.invitePage(w, r, f)
		return
	}
	refused, full, err := o.invite(r, address, f.role, owners)
	switch {
	case errors.Is(err, service.ErrAlreadyMember):
		f.wrong = handler.Mistakes{{Field: "email", Text: handler.Isolate(f.typed) + " is a member already."}}
		o.invitePage(w, r, f)
	case errors.Is(err, service.ErrNotAnEmail):
		f.wrong = handler.Mistakes{{Field: "email", Text: notAnEmail}}
		o.invitePage(w, r, f)
	case err != nil:
		o.broke(w, err)
	case refused != "" || full:
		f.refused = refused
		o.invitePage(w, r, f)
	default:
		o.back(w, r, o.Root+"/admin/members", "success", "Invite sent to "+handler.Isolate(f.typed)+".")
	}
}

// waitingInvite is the invite that an address names, and answers where it is none or is not
// the asker's to touch: none answers for one that is not there.
func (o *Organization) waitingInvite(w http.ResponseWriter, r *http.Request, none http.HandlerFunc) (service.Invite, []string, bool) {
	all, _, owners, err := o.people(r)
	var invites []service.Invite
	if err == nil {
		invites, err = o.Main.Invites(o.ID)
	}
	if err != nil {
		o.broke(w, err)
		return service.Invite{}, nil, false
	}
	i := slices.IndexFunc(invites, func(one service.Invite) bool { return one.ID == chi.URLParam(r, "id") })
	if i < 0 {
		none(w, r)
		return service.Invite{}, nil, false
	}
	if ownersSent(all, invites[i]) && !o.Can(r, roles.Owners) {
		o.back(w, r, o.Root+"/admin/members", "error", ownersOnly(owners))
		return service.Invite{}, nil, false
	}
	return invites[i], owners, true
}

// InviteAgain sends a new link in place of the one that waits.
func (o *Organization) InviteAgain(w http.ResponseWriter, r *http.Request) {
	one, owners, ok := o.waitingInvite(w, r, o.NotFound)
	if !ok {
		return
	}
	refused, full, err := o.invite(r, one.Email, one.Role, owners)
	switch {
	case errors.Is(err, service.ErrAlreadyMember):
		o.back(w, r, o.Root+"/admin/members", "error", handler.Isolate(one.Email)+" is a member already.")
	case err != nil:
		o.broke(w, err)
	case refused != "":
		o.back(w, r, o.Root+"/admin/members", "error", refused)
	case full:
		// The page of the members says that no place is left, in the box of every limit.
		http.Redirect(w, r, o.Root+"/admin/members", http.StatusSeeOther)
	default:
		o.back(w, r, o.Root+"/admin/members", "success", "Invite sent to "+handler.Isolate(one.Email)+".")
	}
}

// takenBack leads on from an invite that is taken back, whoever did it.
func (o *Organization) takenBack(w http.ResponseWriter, r *http.Request, which string) {
	o.back(w, r, o.Root+"/admin/members", "success", "The invite"+which+" was taken back.")
}

// InviteBack takes an invite back, so that its link ends. One that is not there is done.
func (o *Organization) InviteBack(w http.ResponseWriter, r *http.Request) {
	one, owners, ok := o.waitingInvite(w, r, func(w http.ResponseWriter, r *http.Request) { o.takenBack(w, r, "") })
	if !ok {
		return
	}
	user, _ := auth.UserFromContext(r.Context())
	_, err := o.Main.TakeBackInvite(o.ID, one.ID, user.ID)
	switch {
	case errors.Is(err, service.ErrOwnersInvite):
		o.back(w, r, o.Root+"/admin/members", "error", ownersOnly(owners))
	case errors.Is(err, service.ErrMayNotInvite):
		o.memberByNow(w, r)
	case err != nil:
		o.broke(w, err)
	default:
		o.takenBack(w, r, " to "+handler.Isolate(one.Email))
	}
}

// member is the one that an address names: none answers where there is no such member.
func (o *Organization) member(w http.ResponseWriter, r *http.Request, none http.HandlerFunc) (one service.Membership, owners []string, ok bool) {
	all, _, owners, err := o.people(r)
	if err != nil {
		o.broke(w, err)
		return one, nil, false
	}
	i := slices.IndexFunc(all, func(m service.Membership) bool { return m.UserID == chi.URLParam(r, "id") })
	if i < 0 {
		none(w, r)
		return one, nil, false
	}
	return all[i], owners, true
}

// refusedChange answers a change of a member that internal/service refused.
func (o *Organization) refusedChange(w http.ResponseWriter, r *http.Request, owners []string, err error) {
	switch {
	case errors.Is(err, service.ErrLastOwner):
		o.back(w, r, o.Root+"/admin/members", "error", onlyOwner)
	case errors.Is(err, service.ErrOwnersOnly):
		o.back(w, r, o.Root+"/admin/members", "error", ownersOnly(owners))
	case errors.Is(err, service.ErrNotFound):
		o.NotFound(w, r)
	case errors.Is(err, service.ErrMayNot):
		o.memberByNow(w, r)
	default:
		o.broke(w, err)
	}
}

// memberByNow answers who is a member by now what they can't do any more, and who can.
func (o *Organization) memberByNow(w http.ResponseWriter, r *http.Request) {
	organization, err := o.Main.Organization(o.ID)
	if err != nil {
		o.broke(w, err)
		return
	}
	o.back(w, r, o.Root+"/admin", "error", handler.NotWithPeople(r.URL.Path, organization.Name))
}

// SetRole gives a member another role.
func (o *Organization) SetRole(w http.ResponseWriter, r *http.Request) {
	one, owners, ok := o.member(w, r, o.NotFound)
	if !ok {
		return
	}
	role := service.Role(r.PostFormValue("role"))
	says, known := saysOf[role]
	if !known {
		o.back(w, r, o.Root+"/admin/members", "error", chooseARole)
		return
	}
	user, _ := auth.UserFromContext(r.Context())
	if err := o.Main.SetRole(o.ID, one.UserID, role, user.ID); err != nil {
		o.refusedChange(w, r, owners, err)
		return
	}
	o.back(w, r, o.Root+"/admin/members", "success", handler.Isolate(one.Email)+" is now "+says.one+".")
}

// removed leads on from somebody who is out, whoever took them out. What their going left
// to do on the forms is done where the one who did it got no further.
func (o *Organization) removed(w http.ResponseWriter, r *http.Request, who string, names []string) {
	kind, said := o.settle("Their", names)
	o.back(w, r, o.Root+"/admin/members", kind, who+" was removed."+said)
}

// Remove takes a member out. One who is no member is done.
func (o *Organization) Remove(w http.ResponseWriter, r *http.Request) {
	gone := func(w http.ResponseWriter, r *http.Request) {
		if handler.Unasked(r) { // a question writes nothing: who left is off the forms by the round
			o.back(w, r, o.Root+"/admin/members", "success", "The member was removed.")
			return
		}
		o.removed(w, r, "The member", nil)
	}
	one, owners, ok := o.member(w, r, gone)
	if !ok {
		return
	}
	names, err := o.telling(one.UserID)
	if err != nil {
		o.broke(w, err)
		return
	}
	user, _ := auth.UserFromContext(r.Context())
	if one.UserID == user.ID {
		o.Leave(w, r) // one's own removal is leaving
		return
	}
	if handler.Unasked(r) {
		if !mayChange(o.Can(r, roles.Owners), one) {
			o.refusedChange(w, r, owners, service.ErrOwnersOnly)
			return
		}
		organization, err := o.Main.Organization(o.ID)
		if err != nil {
			o.broke(w, err)
			return
		}
		o.ask(w, r, "Members", "members", handler.AskData{Question: removing(organization.Name, one.Email, names), Below: "members/" + one.UserID + "/remove", Back: "members"})
		return
	}
	switch err := o.Main.RemoveMember(o.ID, one.UserID, user.ID); {
	case errors.Is(err, service.ErrNotFound): // taken out a moment ago
		gone(w, r)
	case err != nil:
		o.refusedChange(w, r, owners, err)
	default:
		o.removed(w, r, handler.Isolate(one.Email), names)
	}
}
