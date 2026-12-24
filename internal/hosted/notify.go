package hosted

// The yes that an address outside of an organization gives before the new messages of its
// forms go there: the email that asks for it, what the settings of a form say of it, and the
// pages behind the link. Whether a message may go to an address is asked beside the plan
// (planned.SendNotification), and nowhere else.

import (
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/go-chi/chi/v5"
)

const newMessagesTab = "New messages"

// mayGet says whether an address gets a message that came at that moment: nil, or
// handler.ErrLeftOut for one that says no yes or said it later, and handler.ErrHeldBack
// where it can't be read, which the log says once. What names no one address is left to the
// sender, which refuses it.
func (b *Background) mayGet(organization, address string, came time.Time) error {
	key, ok := service.Written(address)
	if !ok {
		return nil
	}
	stands, err := b.o.Main.NoticeAddress(organization, key)
	b.say("may an address get the messages", organization, err)
	switch {
	case err != nil:
		return handler.ErrHeldBack
	case stands.Needs(), !stands.Own && came.Before(stands.SaidYes):
		return handler.ErrLeftOut
	}
	return nil
}

// askable is an address that a link can be sent to: the one address of what was typed, and
// how it is kept.
func askable(typed string) (to, key string, ok bool) {
	_, address, err := sender.ReadAddress(typed)
	if err != nil {
		return "", "", false
	}
	to = sender.WithoutDot(address)
	if _, err := service.ReadEmail(to); err != nil {
		return "", "", false
	}
	return to, strings.ToLower(to), true
}

func noticeKey(organization, key string) string { return "notice\x00" + organization + "\x00" + key }

// noticeAsks is what the pages of one organization ask of its forms' addresses.
type noticeAsks struct {
	a            *Accounts
	b            *Background
	organization string
}

// Consents is handler.Consents for one organization.
func (a *Accounts) Consents(b *Background, organization string) handler.Consents {
	return noticeAsks{a, b, organization}
}

// Of says how an address of a form stands. On a plan without emails nothing is to be said.
func (n noticeAsks) Of(address string) (c handler.Consent, err error) {
	to, key, ok := askable(address)
	if !ok {
		return c, nil
	}
	if err := n.b.mayMail(n.organization, noticeEmails); err != nil {
		if errors.Is(err, handler.ErrLeftOut) {
			err = nil
		}
		return c, err
	}
	stands, err := n.a.Store.NoticeAddress(n.organization, key)
	if err != nil {
		return c, err
	}
	_, failed := n.a.couldNotSend(noticeKey(n.organization, key), false)
	return handler.Consent{Address: to, Needed: stands.Needs(), LinkOut: stands.LinkOut, Failed: failed}, nil
}

// Ask sends the link that asks for a yes, after the answer, where one is due. One that was
// surely not handed over is not counted, and leaves what was there.
func (n noticeAsks) Ask(address string, again bool) (handler.LinkAnswer, string) {
	to, key, ok := askable(address)
	if !ok {
		return handler.NoLink, ""
	}
	switch err := n.b.mayMail(n.organization, noticeEmails); {
	case errors.Is(err, handler.ErrLeftOut):
		return handler.NoLink, ""
	case err != nil:
		return handler.LinkFailed, to
	}
	organization, err := n.a.Store.Organization(n.organization)
	if err != nil {
		log.Printf("organization %s: no link asks an address for its yes: %v", n.organization, err)
		return handler.LinkFailed, to
	}
	until := n.a.Now().Add(inviteLife)
	var back func()
	link, err := n.a.Store.NewNoticeLink(n.organization, key, until, again, func() (func(), bool) {
		give, ok := n.b.oneOfTheDay(n.organization, to)
		back = give
		return give, ok
	})
	switch {
	case errors.Is(err, service.ErrNoLinkDue):
		return handler.NoLink, ""
	case errors.Is(err, service.ErrNoMoreLinks):
		return handler.NoMoreLinks, to
	case err != nil:
		log.Printf("organization %s: no link asks an address for its yes: %v", n.organization, err)
		return handler.LinkFailed, to
	}
	email := n.a.noticeLetter(organization.Name, to, link.Secret)
	n.a.sendKept(noticeKey(n.organization, key), to, until, func() error {
		err := n.a.mail(to, email, "a link to the messages of organization "+n.organization)
		if err == nil {
			return nil
		}
		log.Printf("the link that asks for a yes to messages was not sent: %v", err)
		// Unknown is not failure: it may be on its way, and counts.
		if handler.Unsure(err) {
			return nil
		}
		back()
		if undone := link.Undo(); undone != nil {
			log.Printf("organization %s: a link that was not sent is still kept: %v", n.organization, undone)
		}
		return err
	})
	return handler.LinkSent, to
}

// asked is the link of a request and what it asks, and answers where it no longer works or
// can't be read.
func (a *Accounts) asked(w http.ResponseWriter, secret string) (q service.NoticeQuestion, name string, ok bool) {
	if !access.IsLink(secret) {
		a.deadNotice(w, "")
		return q, "", false
	}
	q, err := a.Store.LookAtNoticeLink(secret)
	if errors.Is(err, service.ErrNotFound) {
		a.deadNotice(w, "")
		return q, "", false
	}
	var organization service.Organization
	if err == nil {
		organization, err = a.Store.Organization(q.Organization)
	}
	switch {
	case err != nil:
		a.broke(w, err)
	case q.Over:
		a.deadNotice(w, organization.Name)
	default:
		return q, organization.Name, true
	}
	return q, "", false
}

// deadNotice answers a link that works no more. name is the organization's, for one whose
// time is over, and "" for any other.
func (a *Accounts) deadNotice(w http.ResponseWriter, name string) {
	says := "It works for 7 days, and only once."
	if name != "" {
		says = "It worked for 7 days. Ask " + handler.Isolate(name) + " to send it again."
	}
	a.state(w, http.StatusOK, handler.StateData{Root: a.root, Tab: "Link too old", Icon: "hourglass-medium",
		Title: "This link is too old", Words: []handler.Piece{{Text: says}}})
}

func (a *Accounts) noticePage(w http.ResponseWriter, r *http.Request) {
	secret := chi.URLParam(r, "secret")
	q, name, ok := a.asked(w, secret)
	if !ok {
		return
	}
	name = handler.Isolate(name)
	a.state(w, http.StatusOK, handler.StateData{Root: a.root, Tab: newMessagesTab, Icon: "envelope-open",
		Title: "Get the new messages of " + name + "?",
		Words: []handler.Piece{{Text: name + " wants to send every new message of its forms to "},
			{Text: q.Email, Strong: true}, {Text: "."}},
		Do: "notify", Secret: secret, Button: "Yes, send them here",
		Foot: "You don't know " + name + "? Then close this page."})
}

// sayYes is what the button of that page sends.
func (a *Accounts) sayYes(w http.ResponseWriter, r *http.Request) {
	secret := chi.URLParam(r, "secret")
	key := "notice\x00" + access.LinkHash(secret)
	defer a.inTurn(key)()
	// Pressed twice: the yes is there.
	if d, ok := a.doneBefore(key); ok {
		a.done(w, r, "/notify/done", joinFields([]string{d.organization, d.email}))
		return
	}
	if _, _, ok := a.asked(w, secret); !ok {
		return
	}
	organization, to, err := a.Store.SayYes(secret)
	switch {
	case errors.Is(err, service.ErrNotFound):
		a.deadNotice(w, "")
	case err != nil:
		a.broke(w, err)
	default:
		a.keepDone(key, done{organization: organization, email: to, until: a.Now().Add(invitePressed)})
		a.done(w, r, "/notify/done", joinFields([]string{organization, to}))
	}
}

func (a *Accounts) noticeDonePage(w http.ResponseWriter, r *http.Request) {
	f, ok := a.fromCookie(r, doneCookie, 3)
	var said []string
	if ok && f[0] == r.URL.Path {
		said, ok = splitFields(f[1])
	}
	if !ok || len(said) != 2 {
		http.Redirect(w, r, a.root+"/admin/login", http.StatusFound)
		return
	}
	organization, err := a.Store.Organization(said[0])
	if err != nil {
		a.broke(w, err)
		return
	}
	a.state(w, http.StatusOK, handler.StateData{Root: a.root, Tab: newMessagesTab, Icon: "check-circle",
		Title: "You get the new messages of " + handler.Isolate(organization.Name),
		Words: []handler.Piece{{Text: "They come to "}, {Text: said[1], Strong: true}, {Text: " from now on."}}})
}
