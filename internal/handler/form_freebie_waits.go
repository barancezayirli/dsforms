package handler

import (
	"errors"
	"log"
	"net/http"

	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/setup"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// A link that an agent set as the freebie of a form waits beside what the form gives until a
// person turns it on, or takes it away.

// waitingLink is that link as the section shows it.
// ShownAs is what "Turn it on" sends back.
type waitingLink struct{ Shown, ShownAs, Name, Subject, Text, By, When, Says, DropTitle, DropText string }

// linkShownAs tells the link that waits from another, by it, its name and its email.
func linkShownAs(f store.Freebie) string {
	return hashed(f.LinkWaits, f.LinkName, f.Subject, f.Text)
}

// linkWaiting is the link that waits of what a form gives, nil for none.
func linkWaiting(f store.Freebie) *waitingLink {
	if f.LinkWaits == "" {
		return nil
	}
	w := &waitingLink{Shown: setup.ReadableAddress(f.LinkWaits), ShownAs: linkShownAs(f), Name: f.LinkName, Subject: f.Subject, Text: f.Text, By: f.LinkBy,
		Says: linkWaitsSays, DropTitle: dropTitle, DropText: dropText(f)}
	if !f.LinkAt.IsZero() {
		w.When = f.LinkAt.UTC().Format(lineTime)
	}
	return w
}

// dropText is what is asked before the link that waits of f is removed.
func dropText(f store.Freebie) string {
	if f.Empty() {
		return dropAsksEmpty
	}
	return dropAsks
}

// TurnOnLink is "Turn it on": the link that was shown is given from now on, and no other.
func (h *AdminHandler) TurnOnLink(w http.ResponseWriter, r *http.Request) {
	form, ok := h.readForm(w, r, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	turned := false
	given, err := h.Store.Freebie(form.ID)
	switch {
	case err != nil || given.LinkWaits == "": // it is on already, or gone
	case r.PostFormValue("shown") != linkShownAs(given):
		err = store.ErrLinkChanged
	default:
		turned, err = h.Store.TurnOnLink(given)
	}
	switch {
	case errors.Is(err, store.ErrLinkChanged):
		h.tell(w, refusedNotice, linkChanged)
	case errors.Is(err, store.ErrNotFound): // somebody removed it first
	case err != nil:
		log.Printf("freebie: turn on the link of %s: %v", logline.ID(form.ID), err)
		h.tell(w, "error", notSaved)
	case turned:
		h.tell(w, "success", linkIsOn)
	}
	h.toFreebie(w, r, form.ID)
}

// TurnDownLink is "Remove this link": the link that waits is taken away, once it is asked about.
func (h *AdminHandler) TurnDownLink(w http.ResponseWriter, r *http.Request) {
	form, ok := h.readForm(w, r, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	at := "forms/" + form.ID + freebieSection
	if Unasked(r) {
		given, err := h.Store.Freebie(form.ID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			h.Broke(w, err)
			return
		}
		data := AskData{PageData: h.Shell(w, r, dropTitle, "forms"), Question: Question{Title: dropTitle, Text: dropText(given), Yes: "Remove"},
			Below: at + "/turn-down", Back: at}
		h.Render(w, "ask.html", data)
		return
	}
	err := h.Store.DropLink(form.ID)
	switch {
	case errors.Is(err, store.ErrNotFound): // somebody else did
	case err != nil:
		log.Printf("freebie: drop the link of %s: %v", logline.ID(form.ID), err)
		h.tell(w, "error", notSaved)
	default:
		h.tell(w, "success", linkDropped)
	}
	h.toFreebie(w, r, form.ID)
}

func (h *AdminHandler) toFreebie(w http.ResponseWriter, r *http.Request, form string) {
	http.Redirect(w, r, h.Root+"/admin/forms/"+form+freebieSection, http.StatusFound)
}
