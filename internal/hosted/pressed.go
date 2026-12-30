package hosted

// A button that does something once, pressed twice: the second press leads where the first
// did, for whoever can show that it was theirs. What was done is kept in memory, so after a
// restart a second press is answered as any late one.

import (
	"errors"
	"log"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/urlsafe"
)

const (
	// invitePressed is how long the button of an answered invite still leads on.
	invitePressed = 10 * time.Minute
	// namedAgain is how long the same name from the same person is the button pressed twice,
	// and not another organization.
	namedAgain = 10 * time.Second
	// deletedRead is how long the owners of a deleted organization are told so again.
	deletedRead = 5 * time.Minute
	// questionForm is more than the question's form ever sends: a name and a mark.
	questionForm = 16 << 10
)

// done is what was done once, until its time is over: whose it was, and what a second press
// is compared with and led to. Each kind fills what it needs.
type done struct {
	userID, email string
	answer        string // of an invite: "join" or "no"
	link          string // the hash of the invite's link, "" where it was answered without one
	organization  string
	name          string // of an organization that was deleted
	until         time.Time
}

// The keys of what was done. A link of an account is known by its hash alone.
func inviteKey(id string) string          { return "invite\x00" + id }
func namedKey(userID, name string) string { return "named\x00" + userID + "\x00" + name }

func (a *Accounts) keepDone(key string, d done) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.used[key] = d
}

func (a *Accounts) doneBefore(key string) (done, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	d, ok := a.used[key]
	return d, ok && a.Now().Before(d.until)
}

func deletedKey(organization, userID string) string {
	return "deleted\x00" + organization + "\x00" + userID
}

// keepDeleting notes, for each of its owners, that an organization is about to be deleted, so
// that whoever presses second finds that too: by then they are no members any more. takeBack
// is for a deletion that was refused, and takes only what this noted.
func (a *Accounts) keepDeleting(organization, name string, members []service.Membership) (takeBack func()) {
	a.mu.Lock()
	defer a.mu.Unlock()
	noted := map[string]done{}
	for _, one := range members {
		key := deletedKey(organization, one.UserID)
		if d, ok := a.used[key]; one.Role != service.Owner || ok && a.Now().Before(d.until) {
			continue
		}
		noted[key] = done{userID: one.UserID, organization: organization, name: name, until: a.Now().Add(deletedRead)}
		a.used[key] = noted[key]
	}
	return func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		for key, d := range noted {
			if a.used[key] == d {
				delete(a.used, key)
			}
		}
	}
}

// ReadsDeleted answers an owner who presses the button of an organization that is deleted
// already with the page that says so, and says whether it has. The press has to be that of the
// question's own form, which says so in a field: what is only sent there is answered as
// for an organization that never was. Anybody else is not answered here, and neither is an
// owner while it is still there.
func (a *Accounts) ReadsDeleted(w http.ResponseWriter, r *http.Request, organization, userID string) bool {
	d, ok := a.doneBefore(deletedKey(organization, userID))
	if !ok {
		return false
	}
	// Read only for an owner who is noted here, and no more than the form is.
	r.Body = http.MaxBytesReader(w, r.Body, questionForm)
	if r.PostFormValue("from") != "question" {
		return false
	}
	if _, err := a.Store.Organization(organization); !errors.Is(err, service.ErrNotFound) {
		return false
	}
	a.LedOnFrom(w, userID)
	a.done(w, r, organizationDeletedPath, d.name)
	return true
}

// turn is whose it is to name an organization, for one key.
type turn struct {
	sync.Mutex
	wanted int // by how many, who hold it or wait for it; under Accounts.mu
}

// inTurn has whoever presses the same thing at the same moment wait, so that the second
// finds what the first did. It is for a signed-in person's own key, or for that of a link
// which says yes to messages, and held over the database's work alone. finished gives the turn to the next.
func (a *Accounts) inTurn(key string) (finished func()) {
	a.mu.Lock()
	t := a.turns[key]
	if t == nil {
		t = &turn{}
		a.turns[key] = t
	}
	t.wanted++
	a.mu.Unlock()
	t.Lock()
	return func() {
		t.Unlock()
		a.mu.Lock()
		defer a.mu.Unlock()
		if t.wanted--; t.wanted == 0 {
			delete(a.turns, key)
		}
	}
}

// keepAnswered notes what a button of an invite is about to do, before it is written, so that
// whoever finds the invite gone finds that too. takeBack is for a write that failed, and
// takes only this note.
func (a *Accounts) keepAnswered(o opened, answer string) (takeBack func()) {
	d := done{userID: o.who.ID, email: o.invite.Email, answer: answer, organization: o.invite.Organization, until: a.Now().Add(invitePressed)}
	if o.secret != "" {
		d.link = access.LinkHash(o.secret)
	}
	key := inviteKey(o.invite.ID)
	a.keepDone(key, d)
	return func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.used[key] == d {
			delete(a.used, key)
		}
	}
}

// in says whether somebody is a member of an organization now, and in which role.
func (a *Accounts) in(userID, organization string) (roles.Role, bool, error) {
	mine, err := a.Store.MembershipsOf(userID)
	i := slices.IndexFunc(mine, func(m service.Membership) bool { return m.Organization == organization })
	if i < 0 {
		return "", false, err
	}
	return mine[i].Role, true, err
}

// answeredBefore answers a button of an invite that is gone because this person pressed it
// before, and says whether it has. It is asked only once the invite is found gone. Whoever is signed in as them is led on. A browser that is signed in as
// nobody has to keep the link and, for an account made by it, to give the password, which is
// a try like any other; without it the answer is the sign-in. Anybody else is not answered
// here.
func (a *Accounts) answeredBefore(w http.ResponseWriter, r *http.Request) bool {
	id, answer := r.PostFormValue("id"), r.PostFormValue("do")
	d, ok := a.doneBefore(inviteKey(id))
	if r.Method != http.MethodPost || !ok || d.answer != answer {
		return false
	}
	who, err := a.visiting(r)
	if err != nil {
		a.broke(w, err)
		return true
	}
	switch {
	case who.ID != "" && (who.ID == d.userID || d.userID == "" && sender.Folded(who.Username) == sender.Folded(d.email)):
		d.userID = who.ID
	case who.ID != "" || d.link == "" || !slices.ContainsFunc(a.keptIn(r), func(one keptInvite) bool {
		return one.id == id && access.LinkHash(one.secret) == d.link
	}):
		return false
	default:
		proven, handled := a.provesInvited(w, r, d)
		d.userID = proven
		if proven == "" {
			if !handled {
				http.Redirect(w, r, a.root+"/admin/login", http.StatusSeeOther)
			}
			return true
		}
	}
	to := a.root + "/admin"
	if answer == "join" {
		role, member, err := a.in(d.userID, d.organization)
		if err != nil {
			a.broke(w, err)
			return true
		}
		root, ok := urlsafe.Root(d.organization)
		if !member || !ok {
			return false // taken out since: it leads in no more
		}
		to = a.joinedOnward(w, r, role, root)
	}
	a.forgetInvite(w, r, id)
	http.Redirect(w, r, to, http.StatusSeeOther)
	return true
}

// provesInvited signs in whoever sends the password of the account that an invite made, and
// gives its id. handled says that the request was answered.
func (a *Accounts) provesInvited(w http.ResponseWriter, r *http.Request, d done) (userID string, handled bool) {
	password := r.PostFormValue("password")
	back, ok := a.Try(r, d.email)
	if !ok {
		return "", false
	}
	// Nothing typed is nothing tried.
	if password == "" {
		back()
		return "", false
	}
	who, err := a.Store.CheckPassword(d.email, password)
	switch {
	case err == nil && (d.userID == "" || who.ID == d.userID):
		back()
		a.signIn(w, r, who, who)
		return who.ID, false
	case err == nil || errors.Is(err, access.ErrWrongPassword) || errors.Is(err, service.ErrNotVerified):
		return "", false
	}
	back()
	a.broke(w, err)
	return "", true
}

// makeOnce is CreateOrganization, but for the same name by the same person a moment later:
// that is the one they have just made.
func (a *Accounts) makeOnce(typed, userID string) (service.Organization, error) {
	name, err := service.ReadName(typed)
	if err != nil {
		return a.Store.CreateOrganization(typed, userID) // which refuses it
	}
	key := namedKey(userID, name)
	defer a.inTurn(key)()
	if d, ok := a.doneBefore(key); ok {
		if _, member, err := a.in(userID, d.organization); err != nil || member {
			return service.Organization{ID: d.organization}, err
		}
		log.Printf("organization %s: named again by somebody who is out of it", d.organization)
	}
	made, err := a.Store.CreateOrganization(typed, userID)
	if err == nil {
		a.keepDone(key, done{userID: userID, organization: made.ID, until: a.Now().Add(namedAgain)})
	}
	return made, err
}
