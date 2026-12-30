package handler

import (
	"html"
	"net/http"
	"slices"

	"github.com/barancezayirli/formward/internal/setup"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// The section of a form's settings where its ready-made form is set up.

const readySection = "/ready"

// readyData is what stands in that section.
type readyData struct {
	Colours []option
	// Line is what is pasted into a website, and Preview the form itself.
	Line, Preview string
}

var readyColours = []option{
	{Value: coloursLight, Label: "Light"},
	{Value: coloursDark, Label: "Dark"},
	{Value: coloursVisitor, Label: "As the visitor"},
}

// readySettings is that section for the form as typed, under the form as it is kept.
func (h *AdminHandler) readySettings(typed, kept store.Form) *readyData {
	picked := typed.ReadyColours
	if picked == "" {
		picked = coloursLight
	}
	colours := slices.Clone(readyColours)
	for i := range colours {
		colours[i].Picked = colours[i].Value == picked
	}
	return &readyData{
		Colours: colours,
		Line:    `<script src="` + html.EscapeString(h.BaseURL+"/embed.js") + `" data-form="` + html.EscapeString(kept.ID) + `" async></script>`,
		Preview: "/f/" + kept.ID + "/form",
	}
}

// ReadyPage renders the section of the ready-made form.
func (h *AdminHandler) ReadyPage(w http.ResponseWriter, r *http.Request) {
	h.sectionPage(w, r, readySection)
}

// SaveReady saves the words and the colours of a form's ready-made form.
func (h *AdminHandler) SaveReady(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	title, button, thanks, colours := r.PostFormValue("title"), r.PostFormValue("button"), r.PostFormValue("thanks"), r.PostFormValue("colours")
	is, found := setup.Ready(store.Form{ReadyTitle: title, ReadyButton: button, ReadyThanks: thanks, ReadyColours: colours})
	colours, wrong := is.ReadyColours, ofRules(found)
	refuse := func(failed string) {
		h.refuse(w, r, readySection, id, func(f *store.Form) {
			f.ReadyTitle, f.ReadyButton, f.ReadyThanks, f.ReadyColours = title, button, thanks, colours
		}, wrong, failed, nil)
	}
	if len(wrong) > 0 {
		refuse("")
		return
	}
	err := h.Store.SaveReady(id, is.ReadyTitle, is.ReadyButton, is.ReadyThanks, colours)
	h.told(w, r, readySection, id, "", err, refuse)
}
