package handler

import (
	"errors"
	"log"
	"net/http"

	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// The save of each section of a form's settings but that of the fields (forms_fields.go).
// Each reads its own fields alone and writes its own columns alone.

// oldPage is what is said to a page of the settings from before the sections.
const oldPage = "This page was open since before an update. Nothing was saved. Look at each section and save it there."

// EditForm saves the name of a form and the address that its new messages are sent to.
// The settings of before the sections posted all of them here: of such a post nothing is
// saved, since all but these two would be lost without a word.
func (h *AdminHandler) EditForm(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	typed := store.Form{ID: id, Name: r.FormValue("name"), EmailTo: r.FormValue("email_to")}
	lay := func(f *store.Form) { f.Name, f.EmailTo = typed.Name, typed.EmailTo }
	refuse := func(wrong mistakes, failed string) {
		h.refuse(w, r, basicsSection, id, lay, wrong, failed, nil)
	}
	// FormValue above has read the post.
	if r.PostForm.Has("redirect") || r.PostForm.Has("webhook_url") || r.PostForm.Has("spam_threshold") {
		h.refuse(w, r, basicsSection, id, lay, nil, "", func(data *formEditData) { data.NotSaved = oldPage })
		return
	}
	f, wrong, err := checkBasics(typed, !h.Hosted, func() (string, error) {
		saved, err := h.Store.GetForm(id)
		return saved.EmailTo, err
	})
	switch {
	case len(wrong) > 0:
		refuse(wrong, "")
	case errors.Is(err, store.ErrNotFound):
		h.NotFound(w, r)
	case err != nil:
		// Whether the address was changed is not known, so nobody is told that it is wrong.
		log.Printf("edit form: the address of %s: %v", logline.ID(id), err)
		refuse(nil, notSaved)
	default:
		err := h.Store.SaveBasics(id, f.Name, f.EmailTo)
		h.told(w, r, basicsSection, id, f.EmailTo, err, func(failed string) { refuse(nil, failed) })
	}
}

// SaveSpam saves how strict a form is.
func (h *AdminHandler) SaveSpam(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	threshold := thresholdOf(r.FormValue("spam_threshold"))
	err := h.Store.SaveStrictness(id, threshold)
	h.told(w, r, spamSection, id, "", err, func(failed string) {
		h.refuse(w, r, spamSection, id, func(f *store.Form) { f.SpamThreshold = threshold }, nil, failed, nil)
	})
}

// SaveAfter saves where a visitor is led, and which chat is told.
func (h *AdminHandler) SaveAfter(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	typed := store.Form{Redirect: r.FormValue("redirect"), WebhookURL: r.FormValue("webhook_url"), WebhookFormat: r.FormValue("webhook_format")}
	lay := func(f *store.Form) {
		f.Redirect, f.WebhookURL, f.WebhookFormat = typed.Redirect, typed.WebhookURL, typed.WebhookFormat
	}
	refuse := func(wrong mistakes, failed string) {
		h.refuse(w, r, afterSection, id, lay, wrong, failed, nil)
	}
	f, wrong := checkAfter(typed)
	if len(wrong) > 0 {
		refuse(wrong, "")
		return
	}
	err := h.Store.SaveAfterSubmit(id, f.Redirect, f.WebhookURL, f.WebhookFormat)
	h.told(w, r, afterSection, id, "", err, func(failed string) { refuse(nil, failed) })
}
