package handler

// Single forms of a suspended organization are deleted from a list that stands by itself (design E6). Each
// is asked about as in its settings. Only the hosted service has the page.

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
)

const (
	deleteFormTitle = "Delete a form"
	deleteFormYes   = "Delete form"
	// suspendedForms is where that list is, below "/admin/".
	suspendedForms = "organization/forms"
)

// suspendedFormsData is suspended_forms.html.
type suspendedFormsData struct {
	PageData
	Rows []suspendedForm
}

// suspendedForm is one form of the list: how many messages it has and how many wait, "" where either
// can't be read, and what is asked before it is deleted.
type suspendedForm struct {
	ID, Name, Says, Title, Question, Yes string
}

// SuspendedForms lists the forms of a suspended organization. An open one deletes a form in its settings,
// so it is led to its forms.
func (h *AdminHandler) SuspendedForms(w http.ResponseWriter, r *http.Request) {
	if suspendedName(r) == "" {
		http.Redirect(w, r, h.Root+"/admin/forms", http.StatusFound)
		return
	}
	forms, err := h.Store.Forms(access.AllForms())
	if err != nil {
		h.Broke(w, fmt.Errorf("forms of a suspended organization: %w", err))
		return
	}
	data := suspendedFormsData{PageData: h.Shell(w, r, deleteFormTitle, "forms")}
	addresses := h.addresses()
	each := make([]*formEditData, len(forms))
	for i, f := range forms {
		each[i] = &formEditData{Form: f, Count: unknownFigure, Addresses: addresses}
	}
	degraded := h.countGoing(access.AllForms(), "forms: count what goes with them", "forms: what waits for them", each...)
	data.Degraded = data.Degraded || degraded || addresses.Unknown
	for _, d := range each {
		one := suspendedForm{ID: d.Form.ID, Name: d.Form.Name, Title: d.DeleteTitle(), Question: d.DeleteQuestion(), Yes: deleteFormYes}
		if d.Count != unknownFigure {
			one.Says = Counted(int(d.Count), "message", "messages")
			if d.Waiting > 0 {
				one.Says += ", " + sender.Count(d.Waiting) + " waiting"
			}
		}
		data.Rows = append(data.Rows, one)
	}
	h.Render(w, "suspended_forms.html", data)
}

// askDeleteForm asks on a page of its own, for whoever pressed in that list without a script.
func (h *AdminHandler) askDeleteForm(w http.ResponseWriter, r *http.Request, id string) {
	f, err := h.Store.GetForm(id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		h.NotFound(w, r)
		return
	case err != nil:
		h.Broke(w, fmt.Errorf("ask to delete form %s: %w", logline.ID(id), err))
		return
	}
	d := formEditData{Form: f, Count: unknownFigure, Addresses: h.addresses()}
	of := logline.ID(id)
	degraded := h.countGoing(access.OnlyForms([]string{id}), "ask to delete form: count "+of, "ask to delete form: waiting for "+of, &d)
	data := AskData{PageData: h.Shell(w, r, Unmarked(d.DeleteTitle()), "forms"),
		Question: Question{Title: d.DeleteTitle(), Text: d.DeleteQuestion(), Yes: deleteFormYes},
		Below:    "forms/" + id + "/delete", Back: suspendedForms}
	data.Degraded = data.Degraded || degraded || d.Addresses.Unknown
	h.Render(w, "ask.html", data)
}
