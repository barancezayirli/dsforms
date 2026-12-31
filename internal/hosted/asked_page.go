package hosted

// The page on which whoever runs the service answers a deletion that their agent asked for (service.delete).
// Whoever wired it lets nobody else to it.

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/date"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/go-chi/chi/v5"
)

const (
	restIsNotPaidBack = "The rest of the month they paid for is not paid back."
	reasonChanged     = "The reason was changed while this page was open. Read it again before you decide."
)

// deletionNoticeDays is what the terms promise the owners before we delete their organization. The text says
// it in words of its own (legal/texts/terms.txt), and TestThePageOfADeletionSaysWhatGoes holds the two together.
const deletionNoticeDays = 14

// Deletion is the page of one question. never answers as an address that never was.
func (a *Accounts) Deletion(b *Background, never http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// It names a customer, so no browser keeps it. What a press is answered with is kept for the way back: a
		// browser that may not keep it shows an error there.
		if r.Method != http.MethodPost {
			w.Header().Set("Cache-Control", "no-store")
		}
		q, err := b.o.Main.Question(chi.URLParam(r, "id"))
		p := &deletionPress{a: a, b: b, w: w, r: r, q: q, did: service.DidDelete}
		p.me, _ = auth.UserFromContext(r.Context())
		if r.Method == http.MethodPost && r.PostFormValue("action") == service.DidKeep {
			p.did = service.DidKeep
		}
		switch {
		case errors.Is(err, service.ErrNotFound):
			never(w, r)
		case err != nil:
			p.stands(err)
		case r.Method != http.MethodPost:
			p.show()
		case p.did == service.DidKeep:
			p.keep()
		case r.PostFormValue("action") == service.DidDelete:
			p.delete()
		default:
			p.show()
		}
	}
}

// deletionPress is one request for that page.
type deletionPress struct {
	a       *Accounts
	b       *Background
	w       http.ResponseWriter
	r       *http.Request
	me      access.User
	q       service.Asked
	did     string // what was answered, as the log says it
	changed bool   // the yes was to another reason than the question has
}

func (p *deletionPress) page(status int, d handler.DeletionData) {
	d.AssetVer = p.a.AssetVer
	p.a.page(p.w, "service_delete.html", status, d)
}

// logs writes the line of an answer that came to nothing, and says whether it could: the page says so only
// with its line.
func (p *deletionPress) logs(end string) bool {
	if p.r.Method != http.MethodPost {
		return true
	}
	if err := p.b.o.Main.LogUse(service.By{Person: p.me.ID}, p.did, p.q.About, end); err != nil {
		p.a.broke(p.w, err)
		return false
	}
	return true
}

// stands answers for a question that can't be answered any more, or for why it couldn't be asked.
func (p *deletionPress) stands(err error) {
	const answered, again = "It was answered already, or it is older than a day.", "Ask your agent to prepare it again."
	closed := func(end, words string) {
		if p.logs(end) {
			p.page(http.StatusOK, handler.DeletionData{Tab: "Closed", Icon: "hourglass-medium", Title: "This question is closed", Words: words})
		}
	}
	switch {
	case errors.Is(err, service.ErrAnswered):
		// How it ended, so that a second press is told what the first one did.
		switch p.q.Answered {
		case service.DidDelete:
			closed(service.EndAlready, "It was deleted.")
		case service.DidKeep:
			closed(service.EndAlready, "Nothing was deleted. "+again)
		default:
			closed(service.EndAlready, answered+" "+again)
		}
	case errors.Is(err, service.ErrTooLate):
		closed(service.EndRefused, answered+" "+again)
	case errors.Is(err, service.ErrGone):
		if p.logs(service.EndNotThere) {
			p.page(http.StatusOK, handler.DeletionData{Tab: "Closed", Icon: "check-circle", Title: "There is nothing left to delete",
				Words: "It is not there any more. You can close this page."})
		}
	default:
		p.a.broke(p.w, err)
	}
}

// anew asks the question again, with the reason that it has by now.
func (p *deletionPress) anew() {
	q, err := p.b.o.Main.Question(p.q.ID)
	p.q = q
	if err != nil {
		p.stands(err)
		return
	}
	if p.logs(service.EndRefused) {
		p.changed = true
		p.question(http.StatusOK, "", "")
	}
}

// subject is what a question is about, as the page names it in a sentence.
func (p *deletionPress) subject() (name string, err error) {
	if p.q.What == service.AskAccount {
		u, err := p.b.o.Main.GetUserByID(p.q.About)
		return u.Username, err
	}
	of, err := p.b.o.Main.Organization(p.q.About)
	return of.Name, err
}

func (p *deletionPress) keep() {
	name, err := p.subject()
	if err == nil {
		err = p.b.o.Main.KeepAsked(p.q.ID, service.By{Person: p.me.ID})
	}
	if err != nil {
		p.stands(p.since(err))
		return
	}
	if p.q.What == service.AskAccount {
		name = "The account of " + name
	}
	p.page(http.StatusOK, handler.DeletionData{Tab: "Kept", Icon: "check-circle", Title: "Nothing was deleted",
		Words: name + " stays as it is. You can close this page."})
}

// since is err, or, where another press came first or what was asked about was not found, how the question
// stands by now.
func (p *deletionPress) since(err error) error {
	if errors.Is(err, service.ErrNotFound) || errors.Is(err, service.ErrAnswered) {
		if q, now := p.b.o.Main.Question(p.q.ID); now != nil {
			p.q.Answered = q.Answered
			return now
		}
	}
	return err
}

func (p *deletionPress) delete() {
	// What has to be done first is said before the password is looked at, so that nobody tries one here.
	first, err := p.first()
	if err != nil {
		p.stands(p.since(err))
		return
	}
	if first != nil {
		if p.logs(service.EndRefused) {
			p.page(http.StatusOK, *first)
		}
		return
	}
	// Before the password, like all that has to be read first. The write compares it again.
	read := p.r.PostFormValue("read")
	if read != p.q.ReasonMark() {
		p.anew()
		return
	}
	switch err := p.a.Proves(p.r, p.me, p.r.PostFormValue("password")); {
	case errors.Is(err, access.ErrWrongPassword):
		if p.logs(service.EndRefused) {
			p.question(http.StatusOK, handler.NotCurrentPassword, "")
		}
		return
	case errors.Is(err, handler.ErrTooOften):
		if p.logs(service.EndRefused) {
			p.question(http.StatusTooManyRequests, "", handler.TooManyTries)
		}
		return
	case err != nil:
		p.a.broke(p.w, err)
		return
	}
	name, err := p.subject()
	if err == nil {
		err = p.b.DeleteAsked(p.r.Context(), p.q.ID, read, service.By{Person: p.me.ID})
	}
	switch {
	case errors.Is(err, service.ErrReasonChanged):
		p.anew()
		return
	case errors.Is(err, service.ErrPaidFor), errors.Is(err, service.ErrLastOwner), errors.Is(err, service.ErrNotAskable):
		// It began to be paid, or they became the only owner, a moment ago.
		first, failed := p.first()
		switch {
		case failed != nil:
			p.a.broke(p.w, failed)
		case first == nil:
			p.a.broke(p.w, err)
		case p.logs(service.EndRefused):
			p.page(http.StatusOK, *first)
		}
		return
	case err != nil:
		p.stands(p.since(err))
		return
	}
	d := handler.DeletionData{Tab: "Deleted", Icon: "check-circle", Title: name + " is deleted",
		Words: "Its forms no longer accept messages. You can close this page."}
	if p.q.What == service.AskAccount {
		d.Title, d.Words = "The account of "+name+" is deleted", "You can close this page."
	}
	p.page(http.StatusOK, d)
}

// first is the page that says what has to be done before it can be deleted, nil for nothing.
func (p *deletionPress) first() (*handler.DeletionData, error) {
	back := p.a.root + "/admin"
	if p.q.What == service.AskAccount && p.q.About == p.me.ID {
		// Somebody else asked, and whoever it is about runs the service since.
		return &handler.DeletionData{Tab: "Delete an account", Icon: "users", Back: back, Title: "This account runs the service",
			Words: "It is never deleted this way."}, nil
	}
	if p.q.What == service.AskAccount {
		alone, err := p.b.o.Main.OnlyOwnerOf(p.q.About)
		if err != nil || len(alone) == 0 {
			return nil, err
		}
		email, err := p.subject()
		if err != nil {
			return nil, err
		}
		names := make([]string, len(alone))
		for i, one := range alone {
			names[i] = one.Name
		}
		d := &handler.DeletionData{Tab: "Delete an account", Icon: "users", Back: back, Title: names[0] + " needs an owner first",
			Words: email + " is its only owner. Somebody else has to become an owner, or the organization is deleted first."}
		if len(names) > 1 {
			d.Title = sqlfile.List(names) + " need an owner first"
			d.Words = email + " is their only owner. Somebody else has to become an owner of each, or the organizations are deleted first."
		}
		return d, nil
	}
	of, err := p.b.o.Main.Organization(p.q.About)
	if err != nil {
		return nil, err
	}
	shut, err := IsSuspended(p.b.o.Main, p.q.About)
	if err != nil || shut {
		return nil, err // deleting ends what a suspended one pays
	}
	stands, err := p.b.o.Main.Standing(p.q.About)
	if err != nil {
		return nil, err
	}
	if stands.GoesOn() { // it may have been cancelled a moment ago
		p.b.askNow(p.r.Context(), p.q.About)
		if stands, err = p.b.o.Main.Standing(p.q.About); err != nil {
			return nil, err
		}
	}
	if !stands.GoesOn() {
		return nil, nil
	}
	what, err := (&Organization{ID: p.q.About, Main: p.b.o.Main}).paidFor(stands)
	if err != nil {
		return nil, err
	}
	return &handler.DeletionData{Tab: "Delete an organization", Icon: "credit-card", Back: back, Title: payFirstTitle,
		Words: of.Name + " pays for a " + what + paidUntil(stands, p.b.now()) + ". Cancel it in Stripe, then open this page again."}, nil
}

// show is the page as it is opened.
func (p *deletionPress) show() {
	first, err := p.first()
	switch {
	case err != nil:
		p.stands(p.since(err))
	case first != nil:
		p.page(http.StatusOK, *first)
	default:
		p.question(http.StatusOK, "", "")
	}
}

// question shows what goes, with the numbers of now.
func (p *deletionPress) question(status int, wrong, tooMany string) {
	ask := &handler.DeletionAsk{ID: p.q.ID, Until: date.WithTime(p.q.Until), Read: p.q.ReasonMark(), PasswordWrong: wrong, TooMany: tooMany}
	if p.changed {
		ask.Changed = reasonChanged
	}
	d := handler.DeletionData{Tab: "Delete an organization", Ask: ask}
	var err error
	if p.q.What == service.AskAccount {
		d.Tab = "Delete an account"
		err = p.ofAccount(ask)
	} else {
		err = p.ofOrganization(p.r.Context(), ask)
	}
	if err != nil {
		p.stands(p.since(err))
		return
	}
	ask.Facts = append(ask.Facts, handler.Fact{Key: "Reason", Value: p.q.Reason}, handler.Fact{Key: "Asked", Value: date.WithTime(p.q.At)})
	p.page(status, d)
}

func (p *deletionPress) ofAccount(ask *handler.DeletionAsk) error {
	email, err := p.subject()
	if err != nil {
		return err
	}
	all, err := p.b.o.Main.MembershipsOf(p.q.About)
	if err != nil {
		return err
	}
	var leaves []string
	for _, one := range all {
		of, err := p.b.o.Main.Organization(one.Organization)
		if err != nil {
			return err
		}
		leaves = append(leaves, of.Name+", as "+saysOf[one.Role].one)
	}
	ask.Title, ask.Button = "Delete the account of "+email+"?", "Delete the account"
	ask.Facts = []handler.Fact{{Key: "Email", Value: email}}
	if len(leaves) > 0 {
		ask.Facts = append(ask.Facts, handler.Fact{Key: "Leaves", Value: strings.Join(leaves, "\n")})
	}
	return nil
}

func (p *deletionPress) ofOrganization(ctx context.Context, ask *handler.DeletionAsk) error {
	is, err := p.b.o.Main.Look(p.q.About)
	if err != nil {
		return err
	}
	suspended, err := p.b.o.Main.Suspended(p.q.About)
	if err != nil {
		return err
	}
	stands, err := p.b.o.Main.Standing(p.q.About)
	if err != nil {
		return err
	}
	var goes []string
	if err := p.b.o.Orgs.UseBehind(ctx, p.q.About, func(o *orgs.Org) (err error) {
		goes, err = (&Organization{ID: p.q.About, Main: p.b.o.Main, Store: o.Store}).goes()
		return err
	}); err != nil {
		return err
	}
	ask.Title, ask.Button, ask.Days = "Delete "+is.Name+"?", "Delete everything", deletionNoticeDays
	owners := make([]string, len(is.Owners))
	for i, one := range is.Owners {
		owners[i] = one.Email
	}
	key := "Owner"
	if len(owners) > 1 {
		key = "Owners"
	}
	ask.Facts = []handler.Fact{{Key: key, Value: strings.Join(owners, "\n")}}
	if len(goes) > 0 {
		ask.Facts = append(ask.Facts, handler.Fact{Key: "Goes with it", Value: strings.Join(goes, "\n")})
	}
	plan, since := is.Plan, "No"
	if monthPaid(stands, p.b.now()) {
		plan += "\n" + restIsNotPaidBack
	}
	if !suspended.At.IsZero() {
		since = "Since " + handler.Day(suspended.At)
	}
	ask.Facts = append(ask.Facts, handler.Fact{Key: "Plan", Value: plan}, handler.Fact{Key: "Suspended", Value: since})
	return nil
}
