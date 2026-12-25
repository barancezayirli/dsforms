package main

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
)

// The page of the people of an organization, and inviting (T9 of phase 2). Who may change
// whom, and that two at once end as one after the other, is tested in internal/service.

const (
	ivy       = "ivy@people.example" // who has no account
	acmeName  = "Acme zz-acme"
	boxName   = "Boxworks zz-box"
	ownerOnly = "Only an owner can do this. Ask "
)

// rowOf is the row of somebody in the list of people.
func rowOf(t *testing.T, a answer, email string) answer {
	t.Helper()
	for _, row := range strings.Split(a.body, "<tr")[1:] {
		row, _, _ = strings.Cut(row, "</tr>")
		if one := piece(a, "the row of "+email, "<tr"+row+"</tr>"); slices.Contains(strings.Fields(plainly(one).words), email) {
			return one
		}
	}
	t.Fatalf("%s has no row for %s: %.600s", a.path, email, a.reads())
	return answer{}
}

func TestThePeopleOfAnOrganization(t *testing.T) { // ORG-AC8, ORG-AC12, org.members
	t.Parallel()
	h := theService(t, withContact)
	jon := h.as(h.jon, h.acme)
	jon.lands(jon.post("/admin/organizations/new", url.Values{"name": {"Jon's"}}))
	jon.root = jon.lands(jon.get("/admin")).path
	jon.root = strings.TrimSuffix(jon.root, "/admin")
	alone := plainly(jon.at("/members"))
	alone.saysAll(t, "ORG-AC8 org.members.only", "Members", "Everyone who can open Jon's.", h.jon.Username, "you", "Owner",
		"Work on this together", "Invite someone to read and mark messages with you.", "Invite someone", "What each role can do",
		"Everything, the plan too", "Forms, waitlists, people and settings", "Read and mark messages")
	alone.saysNone(t, "ORG-AC8 org.members.only", "Remove", "Invites waiting", "answer", "tag")

	h.joinsAs(h.ben, h.acme, h.ada, service.Admin)
	for who, one := range map[string]struct {
		v     *visitor
		offer map[string][]string // for each person, the roles their row offers; nil has nothing to press
	}{
		"an owner": {h.as(h.ada, h.acme), map[string][]string{h.ada.Username: nil,
			h.ben.Username: {"admin", "member", "owner"}, h.mia.Username: {"admin", "member", "owner"}}},
		"an admin": {h.as(h.ben, h.acme), map[string][]string{h.ada.Username: nil,
			h.ben.Username: nil, h.mia.Username: {"admin", "member"}}},
	} {
		a := one.v.at("/members")
		item := "ORG-AC12 to " + who
		for email, offers := range one.offer {
			row := rowOf(t, a, email)
			var roles []string
			for _, el := range row.elements {
				if el.name == "form" && strings.HasSuffix(el.attr("action"), "/role") {
					roles = row.choices(&el, "role")
				}
			}
			if !slices.Equal(roles, offers) {
				t.Errorf("%s the row of %s offers the roles %q, want %q", item, email, roles, offers)
			}
			if removes := strings.Contains(row.words, "Remove"); removes != (offers != nil) {
				t.Errorf("%s the row of %s has a Remove: %v", item, email, removes)
			}
			if !strings.Contains(row.words, h.now().Format("2006")) {
				t.Errorf("%s the row of %s does not say since when: %q", item, email, row.words)
			}
		}
		// Whoever may not be changed still says what they are.
		if row := rowOf(t, a, h.ada.Username); !strings.Contains(row.words, "Owner") {
			t.Errorf("%s the row of the owner says %q", item, row.words)
		}
	}
}

func TestInvitingSomebody(t *testing.T) { // ORG-AC8, ORG-AC11, org.invite, email.invite
	t.Parallel()
	h, box := withMail(t)
	h.joinsAs(h.ben, h.acme, h.ada, service.Admin)
	ada, ben := h.as(h.ada, h.acme), h.as(h.ben, h.acme)
	for who, one := range map[string]struct {
		v     *visitor
		roles []string
	}{"an owner": {ada, []string{"admin", "member", "owner"}}, "an admin": {ben, []string{"admin", "member"}}} {
		a := one.v.at("/members/invite")
		a.saysAll(t, "ORG-AC8", "Invite someone", "They get an email with a link that works for 7 days.", "Email", "Role", "Cancel")
		form := a.formTo("/admin/members/invite")
		if form == nil || a.buttonOf("Send invite") == nil {
			t.Fatalf("ORG-AC8 %s has no form: %.300q", a.path, a.words)
		}
		if got := a.choices(form, "role"); !slices.Equal(got, one.roles) {
			t.Errorf("ORG-AC12 %s can give the roles %q, want %q", who, got, one.roles)
		}
		if first := fieldsOf(a, form.form).Get("role"); first != "member" {
			t.Errorf("ORG-AC12 to %s the role %q is chosen, want the smallest", who, first)
		}
	}

	page := ada.lands(ada.post(ada.root+"/admin/members/invite", url.Values{"email": {" Ivy@people.example "}, "role": {"admin"}}))
	plainly(page).saysAll(t, "ORG-AC8 org.invite.sent", "Invite sent to Ivy@people.example.", "Invites waiting", "Admin, invited today", "Send again", "Take back")
	areNow(t, "ORG-AC11 the invites", h.invitesOf(h.acme), "Ivy@people.example=admin")
	h.later(48 * time.Hour)
	plainly(ada.at("/members")).saysAll(t, "ORG-AC8", "Admin, invited 2 days ago")
	if until := h.inviteOf(h.acme, "Ivy@people.example"); !until.Until.Equal(until.SentAt.Add(7 * 24 * time.Hour)) {
		t.Errorf("ORG-AC11 the invite of %s ends at %s, want 7 days later", until.SentAt, until.Until)
	}

	letter := mailTo(t, box, "Ivy@people.example", 1)
	bareOf := strings.NewReplacer("\u2068", "", "\u2069", "", "“", "", "”", "").Replace // the name is in quotes (ORG-AC32)
	if subject := bareOf(letter.Subject); subject != h.ada.Username+" invites you to "+acmeName {
		t.Errorf("email.invite is called %q", letter.Subject)
	}
	bare := letter
	bare.Text = bareOf(letter.Text)
	for _, says := range []string{h.ada.Username + " invites you to " + acmeName, "You can change its forms, waitlists, people and settings.", "as an admin", "The invite works for 7 days.", "Join " + acmeName,
		"You don't know " + h.ada.Username + "? Then ignore this email."} {
		if !strings.Contains(strings.Join(strings.Fields(bare.Text), " "), says) {
			t.Errorf("email.invite does not say %q: %q", says, bare.Text)
		}
	}
	letter.NeverSays(t, "answer", "tag its")
	if links := letter.Page.Links(); len(links) != 1 {
		t.Errorf("ORG-AC34 the letter has the links %q, want its button alone", links)
	}
	ivys := h.browser()
	plainly(must(t, ivys.opens(linkIn(t, letter)), http.StatusOK)).saysAll(t, "ORG-AC11", acmeName)
}

// TestAnInviteThatCanNotBeSentIsRefusedInWords, with what was typed still there.
func TestAnInviteThatCanNotBeSentIsRefusedInWords(t *testing.T) { // ORG-AC8, ORG-AC11, ORG-AC12, ORG-AC13
	t.Parallel()
	h, box := withMail(t)
	h.joinsAs(h.ben, h.acme, h.ada, service.Admin)
	ada, ben := h.as(h.ada, h.acme), h.as(h.ben, h.acme)
	link := h.invited(box, ada, ivy, "member")
	for what, tc := range map[string]struct {
		v                 *visitor
		email, role, says string
	}{
		"nothing typed":               {ada, "", "member", "This is not an email address."},
		"no address":                  {ada, "ivy", "member", "This is not an email address."},
		"two of them":                 {ada, "a@people.example, b@people.example", "member", "This is not an email address."},
		"a line break and more":       {ada, "a@people.example\r\nBcc: b@people.example", "member", "This is not an email address."},
		"a member":                    {ada, "MIA@people.example", "member", "is a member already."},
		"themselves":                  {ada, h.ada.Username, "member", "is a member already."},
		"no role":                     {ada, "eve@people.example", "", "Choose a role."},
		"a role that is none":         {ada, "eve@people.example", "root", "Choose a role."},
		"an owner, by an admin":       {ben, "eve@people.example", "owner", ownerOnly + h.ada.Username + "."},
		"whom an owner invited":       {ben, "IVY@people.example", "member", ownerOnly + h.ada.Username + "."},
		"whom an owner invited, more": {ben, ivy, "admin", ownerOnly + h.ada.Username + "."},
	} {
		n := len(newLetters(box))
		a := tc.v.sendsTo("/members/invite", url.Values{"email": {tc.email}, "role": {tc.role}})
		h.settled()
		plainly(a).saysAll(t, "ORG-AC8 "+what, tc.says)
		a.saysNone(t, "ORG-AC8 "+what, "Invite sent")
		if field := a.fieldNamed("email"); field == nil || !strings.Contains(what, "line break") && field.attr("value") != tc.email {
			t.Errorf("ORG-AC8 %s: what was typed is gone: %+v", what, field)
		}
		areNow(t, "ORG-AC8 "+what+", the invites", h.invitesOf(h.acme), ivy+"=member")
		if m := len(newLetters(box)); m != n {
			t.Errorf("ORG-AC8 %s: %d emails went out", what, m-n)
		}
	}
	plainly(h.browser().opens(link)).saysAll(t, "ORG-AC13 the owner's link after that", "Join "+acmeName)
	// Whoever may not invite at all is told so, and not what is wrong with the invite.
	mia := h.as(h.mia, h.acme)
	mia.sendsTo("/members/invite", url.Values{"email": {"eve@people.example"}, "role": {"member"}}).saysAll(t, "ORG-AC12", "Nobody was invited.", "only owners and admins")
	plainly(mia.sendsTo("/members/invites/"+h.inviteOf(h.acme, ivy).ID+"/back", nil)).saysAll(t, "ORG-AC12 taking one back", "Nothing was changed. You are a member of "+acmeName+" now, and only owners and admins take back invites.")
	areNow(t, "ORG-AC12 the invites", h.invitesOf(h.acme), ivy+"=member")
}

func TestAnInviteIsReplacedAndTakenBack(t *testing.T) { // ORG-AC11, ORG-AC13
	t.Parallel()
	h, box := withMail(t)
	h.joinsAs(h.ben, h.acme, h.ada, service.Admin)
	ada, ben := h.as(h.ada, h.acme), h.as(h.ben, h.acme)
	dead := func(what, link string) {
		t.Helper()
		h.browser().opens(link).saysAll(t, "ORG-AC11 "+what, "This invite no longer works")
	}
	first := h.invited(box, ben, ivy, "member")
	second := h.invited(box, ben, ivy, "admin")
	areNow(t, "ORG-AC11 invited twice", h.invitesOf(h.acme), ivy+"=admin")
	dead("replaced", first)

	again := ben.sendsTo("/members/invites/"+h.inviteOf(h.acme, ivy).ID+"/again", nil)
	plainly(again).saysAll(t, "ORG-AC11", "Invite sent to "+ivy+".")
	third := linkIn(t, mailTo(t, box, ivy, 3))
	areNow(t, "ORG-AC11 sent again", h.invitesOf(h.acme), ivy+"=admin")
	dead("sent again, the one before", second)
	h.browser().opens(third).saysNone(t, "ORG-AC11", "no longer works")

	back := ben.sendsTo("/members/invites/"+h.inviteOf(h.acme, ivy).ID+"/back", nil)
	plainly(back).saysAll(t, "ORG-AC11", "The invite to "+ivy+" was taken back.")
	areNow(t, "ORG-AC11 taken back", h.invitesOf(h.acme), "")
	dead("taken back", third)

	// Of an owner's an admin sees that it waits, and finds nothing to press.
	link := h.invited(box, ada, "eve@people.example", "member")
	invite := h.inviteOf(h.acme, "eve@people.example")
	if a := ben.at("/members"); a.formTo("/invites/"+invite.ID+"/back") != nil || a.formTo("/invites/"+invite.ID+"/again") != nil || !strings.Contains(a.words, "eve@people.example") {
		t.Errorf("ORG-AC13 to an admin the invite of an owner stands as %.600q", mainOf(a).words)
	}
	for _, do := range []string{"back", "again"} {
		plainly(ben.sendsTo("/members/invites/"+invite.ID+"/"+do, nil)).saysAll(t, "ORG-AC13 "+do, ownerOnly+h.ada.Username+".")
		areNow(t, "ORG-AC13 "+do+" by an admin", h.invitesOf(h.acme), "eve@people.example=member")
	}
	h.browser().opens(link).saysNone(t, "ORG-AC13", "no longer works")
	// One that is gone by the time a button is pressed is said to be, and nothing breaks.
	const gone = "/members/invites/11111111-2222-4333-8444-555555555555/"
	if a := ada.post(ada.root+"/admin"+gone+"again", nil); a.status != http.StatusNotFound {
		t.Errorf("ORG-AC9 one that never was is sent again: %d", a.status)
	}
	if a := must(t, ada.sendsTo(gone+"back", nil), http.StatusOK); a.path != ada.root+"/admin/members" {
		t.Errorf("ORG-AC11 taken back already, she is led to %s", a.path)
	}
}

// TestNobodyIsAskedToInviteWhereTheyCanNot: somebody who works alone is asked to invite while a
// place is free, not under the box that says none is, and a member never.
func TestNobodyIsAskedToInviteWhereTheyCanNot(t *testing.T) { // ORG-AC11, ORG-AC12, org.members.only, org.members.limit
	t.Parallel()
	h := theService(t, withContact)
	jon := h.as(h.jon, h.acme)
	jon.lands(jon.post("/admin/organizations/new", url.Values{"name": {"Jon's"}}))
	jon.root = strings.TrimSuffix(jon.lands(jon.get("/admin")).path, "/admin")
	const together, invite = "Work on this together", "Invite someone"
	invites := func(when string) {
		t.Helper()
		a := jon.at("/members")
		a.saysAll(t, "ORG-AC8 org.members.only, "+when, together, invite+" to read and mark messages with you.")
		if to := a.link(t, invite); to != jon.root+"/admin/members/invite" {
			t.Errorf("ORG-AC8 %s %q leads to %q", when, invite, to)
		}
		a.saysNone(t, "ORG-AC8 org.members.only, "+when, "No place is free")
	}
	h.allows(plan.Change{Users: number(2)})
	invites("with one place free")
	h.allows(plan.Change{Users: number(1)})
	full := jon.at("/members")
	notice(t, full, "You use 1 of 1 user ")
	full.saysNone(t, "ORG-AC11 org.members.limit", together, invite)
	h.allows(plan.Change{Users: number(2)})
	invites("with a place again")

	h.becomes(h.mia, h.acme, roles.Member)
	mia := h.as(h.mia, h.acme)
	for _, path := range []string{"/members", "/members/invite"} {
		mia.get(mia.root+"/admin"+path).saysNone(t, "ORG-AC12 a member at "+path, together, invite)
	}
}

// TestAFullOrganizationInvitesNobody: the box stands in place of the form and of the button.
func TestAFullOrganizationInvitesNobody(t *testing.T) { // ORG-AC11, ORG-AC35, org.members.limit
	t.Parallel()
	h, box := withMail(t)
	h.starts(func(d *hostedDeps) { d.sendsTo(box); withContact(d) }) // which says where to ask for more
	ada := h.as(h.ada, h.acme)
	h.allows(plan.Change{Users: number(4)})
	h.invited(box, ada, ivy, "member")
	open := ada.at("/members/invite") // before the last place is taken
	h.invited(box, ada, "eve@people.example", "member")

	for _, path := range []string{"/members", "/members/invite"} {
		a := ada.at(path)
		boxed(t, "ORG-AC11", a, "/admin/members/invite", "You use 4 of 4 users")
		notice(t, a, "You use 4 of 4 users").asksUs(t, "ORG-AC11", true)
		for words, to := range mainOf(a).places() {
			if strings.HasSuffix(to, "/admin/members/invite") {
				t.Errorf("ORG-AC11 with no place left %s offers %q", path, words)
			}
		}
	}
	n := len(newLetters(box))
	at, form := ada.fills(open, "Send invite", typing{"Email": "late@people.example"})
	late := ada.lands(ada.post(at, form))
	late.saysAll(t, "ORG-AC11 org.members.limit", "You use 4 of 4 users", "The people you have keep their place.", askUs)
	if field := late.fieldNamed("email"); field == nil || field.attr("value") != "late@people.example" {
		t.Error("ORG-AC11 what was typed is gone")
	}
	h.settled()
	if m := len(newLetters(box)); m != n {
		t.Errorf("ORG-AC11 %d emails went out with no place left", m-n)
	}
	areNow(t, "ORG-AC11 the invites", h.invitesOf(h.acme), "eve@people.example=member ivy@people.example=member")
	// An invite that waits can go out again, as it has its place; and one taken back frees it.
	plainly(ada.sendsTo("/members/invites/"+h.inviteOf(h.acme, ivy).ID+"/again", nil)).saysAll(t, "ORG-AC11", "Invite sent to "+ivy+".")
	ada.sendsTo("/members/invites/"+h.inviteOf(h.acme, ivy).ID+"/back", nil)
	h.invited(box, ada, "late@people.example", "member")
}

// TestInvitesAreSlowedInWords: what goes to one address is counted over all organizations.
func TestInvitesAreSlowedInWords(t *testing.T) { // ORG-AC11, ORG-D17
	t.Parallel()
	h, box := withMail(t)
	ada, ben := h.as(h.ada, h.acme), h.as(h.ben, h.box)
	h.invited(box, ada, ivy, "member")
	h.invited(box, ben, ivy, "member")
	last := h.invited(box, ben, ivy, "admin")
	refused := func(item string, a answer) {
		t.Helper()
		a.saysAll(t, item, "Too many invites were sent.")
		a.saysNone(t, item, "Invite sent")
		h.settled()
		if n := len(lettersTo(box, ivy)); n != 3 {
			t.Errorf("%s there are %d emails to one address, want 3", item, n)
		}
	}
	a := ada.sendsTo("/members/invite", url.Values{"email": {"IVY@people.example"}, "role": {"admin"}})
	refused("ORG-AC11 a fourth", a)
	if field := a.fieldNamed("email"); field == nil || field.attr("value") != "IVY@people.example" {
		t.Error("ORG-AC11 what was typed is gone")
	}
	refused("ORG-AC11 sent again", ada.sendsTo("/members/invites/"+h.inviteOf(h.acme, ivy).ID+"/again", nil))
	// What was refused ended nothing: the invites that wait still work.
	areNow(t, "ORG-AC11 the invites", h.invitesOf(h.acme)+", "+h.invitesOf(h.box), ivy+"=member, "+ivy+"=admin")
	h.browser().opens(last).saysNone(t, "ORG-AC11", "no longer works")
	h.later(4*time.Hour + time.Minute)
	h.invited(box, ada, ivy, "admin")
}

// TestAnEmailThatDidNotGoOutIsTold: to whoever looks at the people, with a way to try again.
func TestAnEmailThatDidNotGoOutIsTold(t *testing.T) { // ORG-AC11, ORG-AC7
	t.Parallel()
	var refuses atomic.Bool
	h, box := withMail(t, &postbox.Box{Answer: func(m postbox.Mail) string {
		if refuses.Load() && slices.Contains(m.To, ivy) {
			return "550 no such mailbox, says zz-server"
		}
		return ""
	}})
	refuses.Store(true)
	ada := h.as(h.ada, h.acme)
	ada.invites(ivy, "member")
	h.settled()
	a := plainly(ada.at("/members"))
	a.saysAll(t, "ORG-AC11", "The email to "+ivy+" could not be sent.", "Send again")
	a.saysNone(t, "ORG-AC34", "zz-server", "550")
	refuses.Store(false)
	n := len(lettersTo(box, ivy))
	ada.sendsTo("/members/invites/"+h.inviteOf(h.acme, ivy).ID+"/again", nil)
	h.settled()
	plainly(ada.at("/members")).saysNone(t, "ORG-AC11 sent again", "could not be sent")
	h.browser().opens(linkIn(t, mailTo(t, box, ivy, n+1))).saysNone(t, "ORG-AC11", "no longer works")
}

func TestChangingARole(t *testing.T) { // ORG-AC12, ORG-AC13, org.members.changed
	t.Parallel()
	h := theService(t, withContact)
	h.joinsAs(h.ben, h.acme, h.ada, service.Admin)
	ada, ben := h.as(h.ada, h.acme), h.as(h.ben, h.acme)
	is := func(item, want string) {
		t.Helper()
		areNow(t, item, h.peopleOf(h.acme), want)
	}
	plainly(ben.setsRole(h.mia, "admin")).saysAll(t, "ORG-AC12", h.mia.Username+" is now an admin.")
	is("ORG-AC12 by an admin", "ada=owner ben=admin mia=admin")
	plainly(ben.setsRole(h.mia, "member")).saysAll(t, "ORG-AC12", h.mia.Username+" is now a member.")
	is("ORG-AC12 back by an admin", "ada=owner ben=admin mia=member")

	// What only an owner does is said so, by who can: he is no member who asks for admins.
	for what, do := range map[string]func() answer{
		"making an owner":      func() answer { return ben.setsRole(h.mia, "owner") },
		"becoming one":         func() answer { return ben.setsRole(h.ben, "owner") },
		"making an owner less": func() answer { return ben.setsRole(h.ada, "member") },
		"removing an owner":    func() answer { return ben.removes(h.ada) },
	} {
		a := plainly(do())
		a.saysAll(t, "ORG-AC12 "+what, ownerOnly+h.ada.Username+".")
		a.saysNone(t, "ORG-AC12 "+what, "You are a member of", "only owners and admins")
		is("ORG-AC12 "+what, "ada=owner ben=admin mia=member")
	}
	plainly(ada.setsRole(h.mia, "owner")).saysAll(t, "ORG-AC13", h.mia.Username+" is now an owner.")
	is("ORG-AC13 by an owner", "ada=owner ben=admin mia=owner")
	plainly(ben.setsRole(h.mia, "member")).saysAll(t, "ORG-AC12 with two owners", ownerOnly, h.ada.Username, h.mia.Username)

	// She makes herself less, and then nobody else is an owner.
	h.as(h.mia, h.acme).setsRole(h.ada, "member")
	is("ORG-AC13 by the new owner", "ada=member ben=admin mia=owner")
	mia := h.as(h.mia, h.acme)
	for what, do := range map[string]func() answer{
		"making herself less": func() answer { return mia.setsRole(h.mia, "admin") },
		"removing herself":    func() answer { return mia.removes(h.mia) },
		"leaving":             func() answer { return mia.leaves() },
	} {
		plainly(do()).saysAll(t, "ORG-AC13 "+what, "You are the only owner. To leave, make someone else an owner first.")
		is("ORG-AC13 "+what, "ada=member ben=admin mia=owner")
	}
	mia.setsRole(h.ben, "root").saysAll(t, "ORG-AC12 a role that is none", "Choose a role.")
	is("ORG-AC12 a role that is none", "ada=member ben=admin mia=owner")
	if a := mia.post(mia.root+"/admin/members/"+h.jon.ID+"/role", url.Values{"role": {"admin"}}); a.status != http.StatusNotFound {
		t.Errorf("ORG-AC9 the role of somebody who is not in it is answered %d", a.status)
	}
}

// withMessagesTo is the service with forms of Acme that write to Mia and to others.
func withMessagesTo(t *testing.T) *hosted {
	t.Helper()
	h := theService(t, withContact)
	h.tells(h.acme, "Hers", h.mia.Username)
	h.tells(h.acme, "Hers too", "Mia <MIA@people.example>")
	h.tells(h.acme, "Not hers", "notmia@people.example")
	h.tells(h.acme, "Of Ada", h.ada.Username)
	h.tells(h.box, "At Boxworks", h.mia.Username)
	return h
}

const (
	allTold   = "Hers too=Mia <MIA@people.example>, Hers=mia@people.example, Not hers=notmia@people.example, Of Ada=ada@people.example, Quotes zz-acme="
	othersYet = "Hers too=, Hers=, Not hers=notmia@people.example, Of Ada=ada@people.example, Quotes zz-acme="
)

func TestRemovingSomebody(t *testing.T) { // ORG-AC14, ORG-R9, org.members.remove
	t.Parallel()
	h := withMessagesTo(t)
	ada := h.as(h.ada, h.acme)
	areNow(t, "the forms", h.toldBy(h.acme), allTold)
	token := h.token(h.mia, h.acme)
	asks := plainly(piece(answer{}, "the question", ada.question(ada.at("/members"), "/admin/members/"+h.mia.ID+"/remove"))).words
	for _, says := range []string{"Remove " + h.mia.Username + "?", "They lose access to " + acmeName + " at once, and their tokens and connected apps for it end. Its forms and messages stay.", "Hers", "Hers too"} {
		if !strings.Contains(asks, says) {
			t.Errorf("ORG-AC14 the question before does not say %q: %q", says, asks)
		}
	}
	for _, not := range []string{"Not hers", "Of Ada", "At Boxworks"} {
		if strings.Contains(asks, not) {
			t.Errorf("ORG-AC14 the question names %q, which goes on as before: %q", not, asks)
		}
	}
	mia := h.as(h.mia, h.acme)
	must(t, mia.get(mia.root+"/admin/forms"), http.StatusOK)
	a := plainly(ada.removes(h.mia))
	a.saysAll(t, "ORG-AC14", h.mia.Username+" was removed.", "Hers", "Hers too", "no email")
	if strings.Contains(notices(a), "Not hers") {
		t.Errorf("ORG-AC14 it names a form that goes on as before: %q", notices(a))
	}
	areNow(t, "ORG-AC14 the people", h.peopleOf(h.acme), "ada=owner")
	h.settled()
	areNow(t, "ORG-AC14 the forms write to", h.toldBy(h.acme), othersYet)
	if at := h.toldBy(h.box); !strings.Contains(at, "At Boxworks=mia@people.example") {
		t.Errorf("ORG-AC9 of the other organization the forms write to %q", at)
	}
	if a := mia.get(mia.root + "/admin/forms"); a.status != http.StatusNotFound {
		t.Errorf("ORG-AC14 whoever was removed gets %d", a.status)
	}
	if _, _, err := h.main.OrganizationOfToken(token); err == nil {
		t.Error("ORG-AC14 the token of whoever was removed works")
	}
	again := must(t, ada.removes(h.mia), http.StatusOK)
	if again.path != ada.root+"/admin/members" {
		t.Errorf("ORG-AC14 removed twice, she is led to %s", again.path)
	}
}

// TestTheFormsStopWhenTheyCanNotBeWrittenAtOnce, as when the program ends between the removal and the forms: the round that
// runs once a night finds it.
func TestTheFormsStopWhenTheyCanNotBeWrittenAtOnce(t *testing.T) { // ORG-AC14, ORG-AC13
	t.Parallel()
	h := withMessagesTo(t)
	ada := h.as(h.ada, h.acme)
	var again func()
	h.in(h.acme, func(s *store.Store) { again = refuses(t, s.DB(), "UPDATE ON forms") })
	if a := ada.removes(h.mia); a.status >= 500 {
		t.Errorf("ORG-AC14 she is out, and the answer is %d", a.status)
	}
	areNow(t, "ORG-AC14 the people", h.peopleOf(h.acme), "ada=owner")
	areNow(t, "ORG-AC14 the forms, which could not be written", h.toldBy(h.acme), allTold)
	left, err := h.main.Leavers(h.acme)
	if err != nil {
		t.Fatal(err)
	}
	areNow(t, "ORG-AC14 whom the next round finds", left, []string{h.mia.Username})
	again()
}

var anInvite = regexp.MustCompile(`/invites/[^/"]+/`)

// withoutIDs is a page of invites without what differs from one to the next: their ids.
func withoutIDs(a answer) answer {
	a.body = anInvite.ReplaceAllString(a.body, "/invites/X/")
	return a
}

// withoutInitial is a page without the one letter that stands beside an address, which is
// that of the address and says no more than it.
func withoutInitial(a answer, email string) answer {
	own := regexp.MustCompile(`(<span class="person-face[^>]*>)` + strings.ToUpper(email[:1]) + `</span>`)
	a.body = own.ReplaceAllString(a.body, "${1}X</span>")
	return a
}

// TestAnInviteSaysNothingOfAnAccount: not in its answer, not on the page after it, and not in
// what is asked of the database, which makes the time it takes.
func TestAnInviteSaysNothingOfAnAccount(t *testing.T) { // ORG-AC34, ORG-AC11
	t.Parallel()
	var slow atomic.Bool
	h, box := withMail(t, &postbox.Box{Answer: func(postbox.Mail) string {
		if slow.Load() {
			return "hold"
		}
		return ""
	}})
	h.waiting(box, unverified, hers)
	ben := h.as(h.ben, h.box)
	must(t, ben.get(ben.root+"/admin/members"), http.StatusOK)
	h.settled()
	h.sendsNoMore(h.box)
	q, asked := dbfail.Watch(t, h.main.DB()), map[string]int{}
	invites := func(h *hosted, email string) []answer {
		h.settled() // what the page before noted is not counted here
		before := q.Asked()
		first := ben.post(ben.root+"/admin/members/invite", url.Values{"email": {email}, "role": {"member"}})
		h.settled()
		asked[email] = q.Asked() - before
		all := []answer{first, withoutInitial(withoutIDs(ben.lands(first)), email), withoutInitial(withoutIDs(ben.at("/members")), email)}
		// The next address finds the organization as this one did.
		if _, err := h.main.TakeBackInvite(h.box, h.inviteOf(h.box, email).ID, h.ben.ID); err != nil {
			t.Error(err)
		}
		return all
	}
	alike(t, "ORG-AC34", h, invites)
	if asked[known] != asked[unknown] || asked[unverified] != asked[unknown] || asked[known] == 0 {
		t.Errorf("ORG-AC34 the database is asked %v times: that tells who has an account", asked)
	}
	// Nobody waits for the mail server.
	slow.Store(true)
	for _, email := range []string{"slow1@people.example", "slow2@people.example"} {
		if a := soonAnswered(t, "an invite, while the mail server says nothing", func() answer {
			return ben.post(ben.root+"/admin/members/invite", url.Values{"email": {email}, "role": {"member"}})
		}); a.status >= 400 {
			t.Errorf("ORG-AC34 it answers %d", a.status)
		}
	}
	slow.Store(false)
}

// TestPeopleOfManyKindsAreShown: long and strange addresses, and a hundred of them.
func TestPeopleOfManyKindsAreShown(t *testing.T) { // ORG-AC8
	t.Parallel()
	h := theService(t, withContact)
	var all []access.User
	for n, email := range []string{strings.Repeat("a", 60) + "@people.example", `x&y@people.example`, "+plus@people.example"} {
		u, err := h.main.CreateAccount(email, theirPassphrase, "2027-01")
		if err != nil {
			t.Fatal(n, err)
		}
		h.joins(u, h.acme, h.ada)
		all = append(all, u)
	}
	for n := range 90 {
		if _, _, err := h.main.CreateInvite(service.Invite{Organization: h.acme, Email: fmt.Sprintf("many%d@people.example", n), Role: service.Member, By: h.ada.ID, Until: h.now().Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	a := h.as(h.ada, h.acme).at("/members")
	for _, u := range all {
		rowOf(t, a, u.Username)
	}
	for _, n := range []int{0, 45, 89} {
		a.saysAll(t, "ORG-AC8", fmt.Sprintf("many%d@people.example", n))
	}
}
