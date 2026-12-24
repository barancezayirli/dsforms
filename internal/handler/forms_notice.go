package handler

// What a form's pages say of an address that has to say yes before messages go there, and
// the button that sends the link which asks. Whether a message goes is not decided here.

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

// Consent is how the address of a form stands.
type Consent struct {
	Address string // as it is written to
	Needed  bool   // no message goes there before a yes
	LinkOut bool   // a link is out that works
	Failed  bool   // the last link could not be sent
}

// LinkAnswer is what became of asking for a link.
type LinkAnswer int

const (
	NoLink      LinkAnswer = iota // none is due
	LinkSent                      // it goes out after the answer
	NoMoreLinks                   // the address got its emails for today
	LinkFailed                    // none could be made
)

// Consents is what the pages of an organization of the hosted service ask of an address.
type Consents interface {
	Of(address string) (Consent, error)
	// Ask sends a link where one is due, and says to which address. With again it sends one
	// also while another is out.
	Ask(address string, again bool) (LinkAnswer, string)
}

const (
	linkNotSent = "The link could not be sent. Try again."
	noMoreToday = "This address got its emails for today. Try again tomorrow."
)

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
	words := []Piece{{Text: c.Address + " gets no emails yet.", Strong: true}}
	button := "Send the link"
	switch {
	case c.LinkOut:
		words = append(words, Piece{Text: " We sent a link there. Once somebody says yes, new messages go there too. Until then they are only in the inbox."})
		button = "Send the link again"
	case c.Failed:
		words = append(words, Piece{Text: " " + linkNotSent})
	}
	return map[string]any{"Kind": "info", "Icon": "envelope-open", "Words": words, "Open": true, "PostText": button}, false
}

// saidYes says whether an email would go to a form's address, for what a page promises of
// emails. Where that can't be read, nothing is promised.
func (h *AdminHandler) saidYes(address string) bool {
	if h.Consents == nil {
		return true
	}
	c, err := h.Consents.Of(address)
	return !logged("waiting: an address of a form", err) && !c.Needed
}

// linkNotice is the kind and the words of the notice about a link that was asked for, or
// "" where none is to be said.
func linkNotice(answer LinkAnswer, to string) (kind, words string) {
	switch answer {
	case LinkSent:
		return "success", "We sent a link to " + to + "."
	case NoMoreLinks:
		return refusedNotice, noMoreToday
	case LinkFailed:
		return "error", linkNotSent
	}
	return "", ""
}

// tellSaved says that a form was saved, after asking its address for a yes where one is due.
func (h *AdminHandler) tellSaved(w http.ResponseWriter, saved, address string) {
	kind := "success"
	if h.Consents != nil && address != "" {
		if of, words := linkNotice(h.Consents.Ask(address, false)); words != "" {
			kind, saved = of, saved+" "+words
		}
	}
	h.tell(w, kind, saved)
}

// SendLink is the button of the notice: it sends the link to the address that is saved.
func (h *AdminHandler) SendLink(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	form, ok := h.readForm(w, r, id)
	if !ok {
		return
	}
	if kind, words := linkNotice(h.Consents.Ask(form.EmailTo, true)); words != "" {
		h.tell(w, kind, words)
	}
	http.Redirect(w, r, h.Root+"/admin/forms/"+id+"/edit", http.StatusFound)
}
