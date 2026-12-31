package handler

// What a form's pages say of an address that has to say yes before messages go there, and
// the button that sends the link which asks. Whether a message goes is not decided here.

import (
	"net/http"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/date"
	"github.com/barancezayirli/formward/internal/setup"
	"github.com/go-chi/chi/v5"
)

// Consent is how the address of a form stands.
type Consent struct {
	Address string // as it is written to
	Needed  bool   // no message goes there before a yes
	SaidNo  bool   // the address ended the emails itself, and nobody there said yes since
	LinkOut bool   // a link is out that works
	Failed  bool   // the last link could not be sent
	Nowhere bool   // no email can be sent to what is written there
	// AskAgain is when an address that said no may be asked once more, and zero where that is
	// now. NeverAgain says that it had its three links since and is not asked any more.
	AskAgain   time.Time
	NeverAgain bool
}

// Ended says that the address ended the emails itself, and that nothing has been done about it
// since: no yes, and no link that is out.
func (c Consent) Ended() bool { return c.Needed && c.SaidNo && !c.LinkOut }

// LinkAnswer is what became of asking for a link.
type LinkAnswer int

const (
	NoLink       LinkAnswer = iota // none is due
	LinkSent                       // it goes out after the answer
	NoMoreLinks                    // the address got its emails for today
	LinkFailed                     // none could be made
	TooManyLinks                   // the organization or the person asked for its share today
	NotAskedNow                    // the address said no, and Of says when it may be asked again, if ever
)

// Consents is what the pages of an organization of the hosted service ask of an address.
type Consents interface {
	Of(address string) (Consent, error)
	// Gets says whether the address gets a message that came then.
	Gets(address string, came time.Time) (bool, error)
	// Ask sends a link where one is due, and says to which address. by is the id of whoever
	// asks. With again it sends one also while another is out.
	Ask(address, by string, again bool) (LinkAnswer, string)
}

const (
	linkNotSent = "The link could not be sent. Try again."
	noMoreToday = "This address got its emails for today. Try again tomorrow."
	noMoreLinks = "Too many links were sent. Try again later."
	nowhere     = "No email can be sent to this address. Check that it is written in full."
	linkSentTo  = "We sent a link to "       // and the address, which ends what is said
	saidNo      = " said no to these emails" // after the address; not drawn
	noLinkSent  = "The link was not sent."
)

// askedWhen says from when the button works: the next full minute, never one too early.
func askedWhen(t time.Time) string {
	return date.WithZone(t.Add(time.Minute - time.Nanosecond).Truncate(time.Minute))
}

// saidNoAndThen is what is said after an address that said no, by when it may be asked again.
func saidNoAndThen(c Consent) string {
	switch {
	case c.NeverAgain:
		return saidNo + ", and we asked three times since. It is not asked again."
	case !c.AskAgain.IsZero():
		return saidNo + ". You can ask again on " + askedWhen(c.AskAgain) + "."
	}
	return saidNo + "."
}

// yesBox is the notice of a form's address that gets no emails yet, or nil. degraded says
// that how it stands could not be read.
func (h *AdminHandler) yesBox(formID, address string) (box map[string]any, degraded bool) {
	if h.Consents == nil || address == "" {
		return nil, false
	}
	c, err := h.Consents.Of(address)
	if logged("form settings: the address of "+formID, err) || !c.Needed {
		return nil, err != nil
	}
	if c.Nowhere {
		return map[string]any{"Kind": "info", "Icon": "envelope-open", "Words": []Piece{{Text: nowhere}}}, false
	}
	stands := " gets no emails yet."
	if c.Ended() {
		stands = saidNoAndThen(c)
	}
	words := []Piece{{Text: setup.ReadableEmail(c.Address) + stands, Strong: true}}
	if line := otherLetters(c.Address); line != "" {
		words = append(words, Piece{Text: " " + line + "."})
	}
	button, failed := "Send the link", c.Failed && !c.LinkOut
	// Where it may not be asked now there is no button, and nothing tells to try again.
	held := c.NeverAgain || !c.AskAgain.IsZero()
	switch {
	case c.LinkOut:
		sent := " We sent a link there. Once somebody says yes, new messages go there too. Until then they are only in the inbox."
		switch {
		case c.NeverAgain:
			sent += " It is not asked again after this."
		case !c.AskAgain.IsZero():
			sent += " You can ask again on " + askedWhen(c.AskAgain) + "."
		}
		words = append(words, Piece{Text: sent})
		button = "Send the link again"
	case failed && !held:
		words = append(words, Piece{Text: " " + linkNotSent})
	}
	if held {
		button = ""
	}
	return map[string]any{"Kind": "info", "Icon": "envelope-open", "Words": words, "Open": button != "", "PostText": button, "LinkFailed": failed}, false
}

// unsay takes out of what is said once that a link was sent, where the box of the address knows
// by now that it could not be.
func (d *PageData) unsay(box map[string]any) {
	if box["LinkFailed"] != true || d.Flash == nil {
		return
	}
	before, _, said := strings.Cut(d.Flash.Message, linkSentTo)
	switch before = strings.TrimSpace(before); {
	case !said:
	case before == "":
		d.Flash = nil
	default:
		d.Flash.Message = before
	}
}

// emailGoes says whether an email about messages, the oldest of which came then, goes to the
// address of a form: what a page may promise. Where that can't be read, it promises nothing.
// An install writes to whomever it is told.
func emailGoes(c Consents, address string, oldest time.Time) bool {
	if c == nil {
		return true
	}
	goes, err := c.Gets(address, oldest)
	return !logged("an address of a form, for what is said of its emails", err) && goes
}

// linkNotice is the kind and the words of the notice about a link that was asked for, or
// "" where none is to be said.
func linkNotice(answer LinkAnswer, to string) (kind, words string) {
	switch answer {
	case LinkSent:
		return "success", withLetters(linkSentTo+setup.ReadableEmail(to)+".", to)
	case NoMoreLinks:
		return refusedNotice, noMoreToday
	case LinkFailed:
		return "error", linkNotSent
	case TooManyLinks:
		return refusedNotice, noMoreLinks
	}
	return "", ""
}

// ask asks for a link in the name of whoever sent r.
func (h *AdminHandler) ask(r *http.Request, address string, again bool) (LinkAnswer, string) {
	user, _ := auth.UserFromContext(r.Context())
	return h.Consents.Ask(address, user.ID, again)
}

// tellSaved says that a form was saved, after asking its address for a yes where one is due.
func (h *AdminHandler) tellSaved(w http.ResponseWriter, r *http.Request, saved, address string) {
	kind := "success"
	if h.Consents != nil && address != "" {
		if of, words := linkNotice(h.ask(r, address, false)); words != "" {
			kind, saved = of, saved+" "+words
		}
	}
	h.tell(w, kind, saved)
}

// sendLinkTo asks for another link to an address, and says what came of it.
func (h *AdminHandler) sendLinkTo(w http.ResponseWriter, r *http.Request, address string) {
	answer, to := h.ask(r, address, true)
	kind, words := linkNotice(answer, to)
	// An old page had the button still: it says why no link went.
	if answer == NotAskedNow {
		kind, words = refusedNotice, h.whyNotAsked(address)
	}
	if words != "" {
		h.tell(w, kind, words)
	}
}

// whyNotAsked is what is said where the button sent nothing after a no.
func (h *AdminHandler) whyNotAsked(address string) string {
	c, err := h.Consents.Of(address)
	if logged("the button of an address that said no", err) || !c.NeverAgain && c.AskAgain.IsZero() {
		return noLinkSent
	}
	return withLetters(setup.ReadableEmail(c.Address)+saidNoAndThen(c), c.Address)
}

// SendLink is the button of the notice: it sends the link to the address that is saved.
func (h *AdminHandler) SendLink(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	form, ok := h.readForm(w, r, id)
	if !ok {
		return
	}
	h.sendLinkTo(w, r, form.EmailTo)
	http.Redirect(w, r, h.Root+"/admin/forms/"+id+"/edit", http.StatusFound)
}
