package hosted

// The yes that an address outside of an organization gives before the new messages of its
// forms go there: the email that asks for it, what the settings of a form say of it, and the
// pages behind the link. Whether a message may go to an address is asked beside the plan
// (planned.SendNotification), and nowhere else.

import (
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

const newMessagesTab = "New messages"

// mayGet says whether an address gets a message that came at that moment. err is nil where it
// does, handler.ErrLeftOut for one that says no yes or said it later, and handler.ErrHeldBack
// where it can't be read, which the log says once; what names no one address is left to the
// sender, which refuses it; one that it could send to and that can't be asked has said no yes.
// outside is the address, as it is kept, where whoever gets it is nobody in the organization,
// and "" for a member. asked is what the log says was asked: each look of one send has its
// own, or one that works would have the other's failure said anew.
func (b *Background) mayGet(organization, address string, came time.Time, asked string) (outside string, err error) {
	key, ok := service.Written(address)
	if !ok {
		if _, _, err := sender.ReadAddress(address); err == nil {
			return "", notAgreed
		}
		return "", nil
	}
	stands, err := b.o.Main.NoticeAddress(organization, key)
	b.say(asked, organization, err)
	switch {
	case err != nil:
		return "", handler.ErrHeldBack
	case stands.SaidNo:
		return "", handler.LeftOut{Reason: store.WhySaidNo, Said: "The address said no to these emails"}
	case !stands.Gets(came):
		return "", notAgreed
	case stands.Own:
		return "", nil
	}
	return key, nil
}

var notAgreed = handler.LeftOut{Reason: store.WhyNotAgreed, Said: "The address has not said yes"}

// askable is an address that a link can be sent to: the one address of what was typed, and
// how it is kept.
func askable(typed string) (to, key string, ok bool) {
	key, ok = service.Written(typed)
	if !ok {
		return "", "", false
	}
	_, address, _ := sender.ReadAddress(typed) // as Written read it
	to = sender.WithoutDot(address)
	if _, err := service.ReadEmail(to); err != nil {
		return "", "", false
	}
	return to, key, true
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
	if _, err := n.b.mayMail(n.organization); err != nil {
		if errors.Is(err, handler.ErrLeftOut) {
			err = nil
		}
		return c, err
	}
	to, key, ok := askable(address)
	if !ok {
		return handler.Consent{Address: address, Needed: true, Nowhere: true}, nil
	}
	// Asked before the row is read: what is on its way no more by now has noted there, or
	// here, what became of it.
	onItsWay, failed := n.a.howALinkGoes(noticeKey(n.organization, key))
	stands, err := n.a.Store.NoticeAddress(n.organization, key)
	if err != nil {
		return c, err
	}
	return consentOf(to, stands, onItsWay, failed), nil
}

// consentOf is how an address stands, as a page says it.
func consentOf(to string, stands service.NoticeAddress, onItsWay, failed bool) handler.Consent {
	return handler.Consent{Address: to, Needed: stands.Needs(), SaidNo: stands.SaidNo, LinkOut: stands.LinkOut || onItsWay, Failed: failed,
		AskAgain: stands.AskAgain, NeverAgain: stands.NeverAgain}
}

// EndedAmong is handler.AdminHandler.EndedAmong for one organization.
func (a *Accounts) EndedAmong(b *Background, organization string) func([]string) (map[string]handler.Consent, error) {
	return noticeAsks{a, b, organization}.ended
}

// ended is Of for each of these that ended the emails, by one question for all of them.
func (n noticeAsks) ended(addresses []string) (map[string]handler.Consent, error) {
	if _, err := n.b.mayMail(n.organization); err != nil {
		if errors.Is(err, handler.ErrLeftOut) {
			err = nil
		}
		return nil, err
	}
	type asked struct {
		to, key  string
		onItsWay bool
	}
	of := map[string]asked{}
	var keys []string
	for _, address := range addresses {
		to, key, ok := askable(address)
		if !ok {
			continue
		}
		// As in Of, asked before the rows are read.
		onItsWay, _ := n.a.howALinkGoes(noticeKey(n.organization, key))
		of[address] = asked{to, key, onItsWay}
		keys = append(keys, key)
	}
	if len(keys) == 0 {
		return nil, nil
	}
	kept, err := n.a.Store.NoticeAddresses(n.organization, keys)
	if err != nil {
		return nil, err
	}
	ended := map[string]handler.Consent{}
	for address, one := range of {
		if c := consentOf(one.to, kept[one.key], one.onItsWay, false); c.Ended() {
			ended[address] = c
		}
	}
	return ended, nil
}

// Gets says whether an address gets a message that came then, by the rule of mayGet.
func (n noticeAsks) Gets(address string, came time.Time) (bool, error) {
	_, key, ok := askable(address)
	if !ok {
		return false, nil
	}
	stands, err := n.a.Store.NoticeAddress(n.organization, key)
	return err == nil && stands.Gets(came), err
}

// linkOnItsWay says whether this program is sending a link to an address right now.
func (a *Accounts) linkOnItsWay(key string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.linksOnTheirWay[key] > 0
}

// howALinkGoes is linkOnItsWay and couldNotSend of one moment.
func (a *Accounts) howALinkGoes(key string) (onItsWay, failed bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	one := a.sent[key]
	return a.linksOnTheirWay[key] > 0, one != nil && one.failed
}

// sendingALink notes that one is being sent, until over is called, once and with a.mu held.
// Without another there is none where one is on its way.
func (a *Accounts) sendingALink(key string, another bool) (over func(), ok bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !another && a.linksOnTheirWay[key] > 0 {
		return nil, false
	}
	a.linksOnTheirWay[key]++
	return func() {
		if a.linksOnTheirWay[key]--; a.linksOnTheirWay[key] == 0 {
			delete(a.linksOnTheirWay, key)
		}
	}, true
}

// Ask sends the link that asks for a yes, after the answer, where one is due. One that was
// surely not handed over is not counted, and leaves what was there.
func (n noticeAsks) Ask(address, by string, again bool) (handler.LinkAnswer, string) {
	to, key, ok := askable(address)
	if !ok {
		return handler.NoLink, ""
	}
	switch _, err := n.b.mayMail(n.organization); {
	case errors.Is(err, handler.ErrLeftOut):
		return handler.NoLink, ""
	case err != nil:
		return handler.LinkFailed, to
	}
	sending := noticeKey(n.organization, key)
	// Asked first by reading: where no link is due, nothing is written and nobody waited for.
	stands, err := n.a.Store.NoticeAddress(n.organization, key)
	var organization service.Organization
	if err == nil {
		if !stands.Needs() || !again && (stands.SaidNo || stands.LinkOut || n.a.linkOnItsWay(sending)) {
			return handler.NoLink, ""
		}
		if stands.NeverAgain || !stands.AskAgain.IsZero() {
			return handler.NotAskedNow, to
		}
		organization, err = n.a.Store.Organization(n.organization)
	}
	if err != nil {
		log.Printf("organization %s: no link asks an address for its yes: %v", n.organization, err)
		return handler.LinkFailed, to
	}
	until := n.a.Now().Add(inviteLife)
	var giveBack, over func()
	refused := handler.NoMoreLinks
	link, err := n.a.Store.NewNoticeLink(n.organization, key, until, again, func() (func(), bool) {
		// Inside the write, so that of two at one moment the second finds the first.
		end, ok := n.a.sendingALink(sending, again)
		done := func() {
			n.a.mu.Lock()
			defer n.a.mu.Unlock()
			end()
		}
		if !ok {
			refused = handler.NoLink
			return nil, false
		}
		ours, ok := oneOfEach(share{n.a.linksOf, n.organization}, share{n.a.linksBy, by})
		if !ok {
			done()
			refused = handler.TooManyLinks
			return nil, false
		}
		today, ok := n.b.oneOfTheDay(n.organization, to)
		if !ok {
			ours()
			done()
			return nil, false
		}
		giveBack, over = func() { today(); ours() }, end
		return func() { giveBack(); done() }, true
	})
	switch {
	case errors.Is(err, service.ErrNoLinkDue):
		return handler.NoLink, ""
	case errors.Is(err, service.ErrNotAskedNow):
		return handler.NotAskedNow, to
	case errors.Is(err, service.ErrNoMoreLinks) && refused == handler.NoLink:
		return handler.NoLink, ""
	case errors.Is(err, service.ErrNoMoreLinks):
		return refused, to
	case err != nil:
		log.Printf("organization %s: no link asks an address for its yes: %v", n.organization, err)
		return handler.LinkFailed, to
	}
	email := n.a.noticeLetter(organization.Name, to, link.Secret)
	n.a.sendKept(sending, to, until, func() error {
		err := n.a.mail(to, email, "a link to the messages of organization "+n.organization)
		if err != nil {
			log.Printf("the link that asks for a yes to messages was not sent: %v", err)
		}
		// Unknown is not failure: it may be on its way, and counts.
		if err == nil || handler.Unsure(err) {
			if noted := link.Sent(); noted != nil {
				log.Printf("organization %s: a link that was sent is not noted: %v", n.organization, noted)
			}
			return nil
		}
		giveBack()
		if undone := link.Undo(); undone != nil {
			log.Printf("organization %s: a link that was not sent is still kept: %v", n.organization, undone)
		}
		return err
	}, over)
	return handler.LinkSent, to
}

// asked is the link of a request and what it asks, and answers where it no longer works or
// can't be read.
func (a *Accounts) asked(w http.ResponseWriter, secret string) (q service.NoticeQuestion, name string, ok bool) {
	if !access.IsLink(secret) {
		a.deadNotice(w, "", false)
		return q, "", false
	}
	q, err := a.Store.LookAtNoticeLink(secret)
	if errors.Is(err, service.ErrNotFound) {
		a.deadNotice(w, "", false)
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
		a.deadNotice(w, organization.Name, q.NeverAgain)
	default:
		return q, organization.Name, true
	}
	return q, "", false
}

// deadNotice answers a link that works no more. name is the organization's, for one whose
// time is over, and "" for any other. With never no other link goes there, and none is to be
// asked for.
func (a *Accounts) deadNotice(w http.ResponseWriter, name string, never bool) {
	says := "It works for 7 days, and only once."
	switch {
	case never:
		says = "It worked for 7 days."
	case name != "":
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
		a.deadNotice(w, "", false)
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
