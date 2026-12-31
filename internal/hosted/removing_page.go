package hosted

import (
	"errors"
	"log"
	"net/http"
	"slices"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/urlsafe"
)

// The pages of deleting an organization for good (PAY-R21): the question, where its owner
// types its name, and the page after it, which is in no organization.

const (
	organizationDeletedPath = "/organization/deleted"
	notTheName              = "This is not the name of the organization."
	monthIsGone             = "The rest of the month you paid for is not paid back."
)

// monthEnds is how long before the moment Stripe turns a month its last day is named: it turns
// them at 10:00 UTC of the 1st, and the page says "until December 31".
const monthEnds = 11 * time.Hour

// Question shows what deleting the organization takes, and asks for its name: in a box over
// the page.
func (o *Organization) Question(w http.ResponseWriter, r *http.Request) {
	o.question(w, r, nil)
}

// question is that page. Where something is paid that goes on it says to cancel that first, but not
// while the organization is suspended: the page to cancel is closed, and deleting ends what is paid.
func (o *Organization) question(w http.ResponseWriter, r *http.Request, wrong handler.Mistakes) {
	organization, err := o.Main.Organization(o.ID)
	if errors.Is(err, service.ErrNotFound) {
		o.ledOn(w, r)
		return
	}
	if err != nil {
		o.Broke(w, err)
		return
	}
	_, me, owners, err := o.people(r)
	if err != nil {
		o.Broke(w, err)
		return
	}
	box := &handler.DeleteBox{Root: o.Root, Name: organization.Name, Title: "Delete " + organization.Name + "?",
		Label: "Type " + organization.Name + " to go on", Mistakes: wrong}
	if err := o.paying(r, box, organization.Name); err != nil {
		o.Broke(w, err)
		return
	}
	r, ok := o.anew(w, r, roles.DeleteOrganization) // Stripe may just have been asked
	if !ok {
		return
	}
	if box.Paid == "" {
		if box.Goes, err = o.goes(); err != nil {
			o.Broke(w, err)
			return
		}
	}
	o.RenderAsked(w, r, "organization.html", http.StatusOK, handler.OrganizationData{PageData: o.Shell(w, r, "Organization", "organization"),
		Name: organization.Name, You: youAre(me, owners), Tabs: true, Delete: box})
}

// paying says on the page what is paid. Where that goes on by itself Stripe is asked first, as
// it may have been cancelled a moment ago.
func (o *Organization) paying(r *http.Request, box *handler.DeleteBox, name string) error {
	stands, err := o.Main.Standing(o.ID)
	if err != nil {
		return err
	}
	shut, err := IsSuspended(o.Main, o.ID)
	if err != nil {
		return err
	}
	if stands.GoesOn() && !shut && o.Behind.o.Till != nil {
		user, _ := auth.UserFromContext(r.Context())
		o.Behind.askHowItStands(r.Context(), o.ID, user.ID)
		if stands, err = o.Main.Standing(o.ID); err != nil {
			return err
		}
	}
	switch {
	case stands.GoesOn() && !shut:
		what, err := o.paidFor(stands)
		if err != nil {
			return err
		}
		if o.Behind.o.Till == nil {
			// The service doesn't start like this (design E31). Nobody here could end it.
			return errors.New("something paid goes on, which can't be ended without Stripe")
		}
		box.Title = payFirstTitle
		box.Paid = name + " has a paid " + what + paidUntil(stands, o.Behind.now()) + ". Cancel it, then you can delete the organization at any time."
	case monthPaid(stands, o.Behind.now()):
		box.Rest = monthIsGone
	}
	return nil
}

// payFirstTitle is over what has to be cancelled before an organization is deleted.
const payFirstTitle = "Cancel the plan first"

// paidUntil names the last day that is paid for, "" for one that is past.
func paidUntil(stands pay.Standing, now time.Time) string {
	if !stands.PaidUntil.After(now) {
		return ""
	}
	return " until " + handler.Day(stands.PaidUntil.Add(-monthEnds))
}

// monthPaid says that a month is paid that goes on for now, of which nothing is paid back.
func monthPaid(stands pay.Standing, now time.Time) bool {
	return stands.State != pay.Ended && len(stands.Prices) > 0 && !stands.Over(now) && stands.PaidUntil.After(now)
}

// paidFor is "plan", and "extra" where no plan is among what is paid.
func (o *Organization) paidFor(stands pay.Standing) (string, error) {
	plans, err := o.Main.Plans()
	if err != nil {
		return "", err
	}
	if slices.ContainsFunc(plans, func(p service.Plan) bool {
		return slices.ContainsFunc(stands.Prices, func(price pay.Price) bool { return price.Product != "" && price.Product == p.Product })
	}) {
		return "plan", nil
	}
	return "extra", nil
}

// goes is what deleting takes, one line of each thing that there is.
func (o *Organization) goes() (lines []string, err error) {
	has, people, err := o.kept()
	if err != nil {
		return nil, err
	}
	members, err := o.Main.Members(o.ID)
	if err != nil {
		return nil, err
	}
	counted := func(n int, one, many string) string {
		if n == 1 {
			return "1 " + one
		}
		return sender.Count(n) + " " + many
	}
	line := func(n int, one, many string, withIt int, oneWith, manyWith, between string) {
		if n == 0 {
			return
		}
		said := counted(n, one, many)
		if withIt > 0 {
			said += " " + between + " " + counted(withIt, oneWith, manyWith)
		}
		lines = append(lines, said)
	}
	line(has.Forms, "form", "forms", has.Messages, "message", "messages", "and")
	on := "on it"
	if has.Waitlists > 1 {
		on = "on them"
	}
	line(has.Waitlists, "waitlist", "waitlists", people, "person "+on, "people "+on, "and")
	// Of one person it is named where they have a token or a connected app here to lose.
	with := len(members) > 1
	if len(members) == 1 {
		tokens, apps, err := o.Main.TokensFor(o.ID, members[0].UserID)
		if err != nil {
			return nil, err
		}
		with = len(tokens)+len(apps) > 0
	}
	if with {
		lines = append(lines, "Access for "+counted(len(members), "member", "members")+" and their agents")
	}
	return lines, nil
}

// kept is what the organization has: also the messages and the sign-ups that wait, which are
// deleted as all else is.
func (o *Organization) kept() (has store.Contents, people int, err error) {
	if has, err = o.Store.Contents(); err != nil {
		return has, 0, err
	}
	lists, err := o.Store.ListWaitlists()
	if err != nil {
		return has, 0, err
	}
	for _, one := range lists {
		people += one.EntryCount
	}
	waiting, err := o.Store.Waiting(access.AllForms())
	if err != nil {
		return has, 0, err
	}
	for _, one := range waiting {
		if one.WaitlistID != "" {
			people += one.Count
		} else {
			has.Messages += one.Count
		}
	}
	return has, people, nil
}

// Delete is the button of the question.
func (o *Organization) Delete(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	// Gone already, by the same button a moment ago or by another owner, or no owner any more:
	// whoever deleted it reads so again, and anybody else is led on as whoever is not in it.
	goneAlready := func() {
		if !o.Accounts.ReadsDeleted(w, r, o.ID, user.ID) {
			o.ledOn(w, r)
		}
	}
	organization, err := o.Main.Organization(o.ID)
	if errors.Is(err, service.ErrNotFound) {
		goneAlready()
		return
	}
	if err != nil {
		o.Broke(w, err)
		return
	}
	members, err := o.Main.Members(o.ID)
	if err != nil {
		o.Broke(w, err)
		return
	}
	takeBack := o.Accounts.keepDeleting(o.ID, organization.Name, members)
	switch err := o.Behind.Delete(r.Context(), o.ID, r.PostFormValue("name"), user.ID); {
	case errors.Is(err, service.ErrOtherName):
		takeBack()
		o.question(w, r, handler.Mistakes{{Field: "name", Text: notTheName}})
	case errors.Is(err, service.ErrPaidFor):
		takeBack()
		o.question(w, r, nil)
	case errors.Is(err, service.ErrMayNot):
		takeBack()
		goneAlready()
	case err != nil:
		takeBack()
		o.Broke(w, err)
	default:
		o.Accounts.LedOnFrom(w, user.ID) // whoever is in no other has nothing kept in their browser
		o.Accounts.done(w, r, organizationDeletedPath, organization.Name)
	}
}

// ledOn sends whoever asks to the organization that is left to them, or to naming one.
func (o *Organization) ledOn(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	root := o.Accounts.LedOnFrom(w, user.ID)
	http.Redirect(w, r, root+"/admin", http.StatusSeeOther)
}

// organizationDeletedPage says that the organization is deleted, to the browser that deleted it.
func (a *Accounts) organizationDeletedPage(w http.ResponseWriter, r *http.Request) {
	a.after(w, r, func(name string) handler.StateData {
		d := handler.StateData{Root: a.root, Tab: "Deleted", Icon: "check-circle", Title: name + " is deleted",
			Words: []handler.Piece{{Text: "Its forms no longer accept messages. Your own account is still here."}},
			Link:  a.root + "/admin", LinkText: "Go on"}
		next, root, err := a.usedLast(r)
		if err != nil {
			log.Printf("after a deletion: %v", err) // the page leads on all the same
		} else if next != "" {
			d.Link, d.LinkText = root+"/admin", "Go to "+next
		}
		return d
	})
}

// usedLast is the organization that whoever asks used last: its name and its root, "" for who
// is signed out or in none.
func (a *Accounts) usedLast(r *http.Request) (name, root string, err error) {
	token, ok := auth.GetSessionToken(r)
	if !ok {
		return "", "", nil
	}
	userID, err := a.Store.GetSession(token)
	if errors.Is(err, service.ErrNotFound) {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	id, err := a.Store.LastUsed(userID)
	if errors.Is(err, service.ErrNotFound) {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	organization, err := a.Store.Organization(id)
	if err != nil {
		return "", "", err
	}
	root, _ = urlsafe.Root(id)
	return organization.Name, root, nil
}
