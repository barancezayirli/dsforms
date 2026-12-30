package handler

import (
	"crypto/rand"
	"errors"
	"html/template"
	"log"
	"net/http"
	"regexp"
	"strings"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/setup"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// The ready-made form: a page of ours that a script puts into a frame on any website
// (static/embed.js). It is sent to the form's own address, as any form is.

// ReadyStore is what that page needs from storage.
type ReadyStore interface {
	GetForm(id string) (store.Form, error)
	Accepting(form string) (fields.Rules, string, error)
}

// ReadyFormHandler shows the ready-made form of a form.
type ReadyFormHandler struct {
	Store ReadyStore
	Pages VisitorPages
}

// The colours that its owner picks among.
const (
	coloursLight   = setup.ColoursLight
	coloursDark    = setup.ColoursDark
	coloursVisitor = setup.ColoursVisitor
)

// anyFields are what the ready-made form asks for where its form accepts any field.
var anyFields = []fields.Field{
	{Name: "name", Kind: fields.Text, Required: true},
	{Name: "email", Kind: fields.Email, Required: true},
	{Name: "message", Kind: fields.Long, Required: true},
}

// readyPage is what public_form.html shows: the form, that it is closed, or that it can't be shown.
type readyPage struct {
	AssetVer string
	Icons    template.HTML
	// State is "form", "closed" or "unshown".
	State string
	// Look is "light" or "dark", "" to follow the visitor.
	Look                               string
	ID, Title, Button, Thanks, KeyName string
	Key, Trap                          string
	Fields                             []readyField
	MadeWith                           bool // our name stands below, before it is sent and after
}

// readyField is one field of it.
type readyField struct {
	// ID is the field's in the page: a name of an owner's may be anything.
	ID, Name, Label, Type, Inputmode, Autocomplete string
	Required                                       bool
}

func readyFields(rules fields.Rules) []readyField {
	list := rules.List
	if rules.Any {
		list = anyFields
	}
	out := make([]readyField, len(list))
	for i, f := range list {
		one := readyField{ID: "f" + itoa(i), Name: f.Name, Label: fields.Label(f.Name), Type: "text", Required: f.Required}
		if !f.Required {
			one.Label += " (optional)"
		}
		switch f.Kind {
		case fields.Email:
			one.Type = "email"
		case fields.Number:
			one.Inputmode = "decimal"
		case fields.Long:
			one.Type = "textarea"
		}
		if folded := strings.ToLower(f.Name); folded == "name" || folded == "email" {
			one.Autocomplete = folded
		}
		out[i] = one
	}
	return out
}

// Handle shows the form as it is saved now.
func (h *ReadyFormHandler) Handle(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "formID")
	form, err := h.Store.GetForm(id)
	var rules fields.Rules
	var trap string
	if err == nil {
		// Read even where any field is accepted: the trap is of the same moment.
		rules, trap, err = h.Store.Accepting(id)
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		h.Pages.ReadyClosed(w, r)
		return
	case err != nil:
		// Never as closed, and never with less than the form asks for.
		log.Printf("ready-made form: %v", err)
		h.Pages.readyUnshown(w, http.StatusInternalServerError)
		return
	}
	look := coloursLight
	switch form.ReadyColours {
	case coloursDark:
		look = coloursDark
	case coloursVisitor:
		look = ""
	}
	button, thanks := form.ReadyButton, form.ReadyThanks
	if button == "" {
		button = "Send"
	}
	if thanks == "" {
		thanks = "Thanks, that came through"
	}
	h.Pages.ready(w, http.StatusOK, readyPage{State: "form", Look: look, ID: form.ID, Title: form.ReadyTitle, Button: button, Thanks: thanks,
		KeyName: fields.SentKey, Key: rand.Text(), Trap: trap, Fields: readyFields(rules)})
}

// readyIcons are the symbols of the sprite that the ready-made form shows. It carries no
// others: a page on somebody's website names no thing that they did not choose.
var readyIcons = regexp.MustCompile(`<symbol id="ph-(?:check|warning-circle|file|link|download-simple|arrow-up-right)".*?</symbol>`)

// icons is a sprite of those alone, taken from the whole one.
func (p VisitorPages) icons() template.HTML {
	// The sprite is text alone, so it is read as it stands: page.go alone runs a template.
	var sprite *template.Template
	if page := p.Templates["public_form.html"]; page != nil {
		sprite = page.Lookup("icons")
	}
	if sprite == nil || sprite.Tree == nil {
		// The page is broken, and sending it says so.
		log.Print("visitor page: the ready-made form has no icons")
		return ""
	}
	all := sprite.Tree.Root.String()
	// Our own file of icons, cut: nothing of anybody's words is in it.
	return template.HTML(`<svg xmlns="http://www.w3.org/2000/svg" class="sprite" aria-hidden="true">` +
		strings.Join(readyIcons.FindAllString(all, -1), "") + `</svg>`)
}

// ready sends the page. Nothing of it is kept: each carries a key of its own.
func (p VisitorPages) ready(w http.ResponseWriter, status int, page readyPage) {
	page.AssetVer, page.Icons = p.AssetVer, p.icons()
	if page.State == "closed" {
		page.MadeWith = p.goneNamed()
	} else {
		page.MadeWith = p.named()
	}
	w.Header().Set("Cache-Control", "no-store")
	if err := writeVisitorPage(w, p.Templates, "public_form.html", status, page); err != nil {
		log.Printf("visitor page: %v", err)
		mayBeFramed(w)
		http.Error(w, "This form can't be shown right now.", http.StatusInternalServerError)
	}
}

// ReadyClosed answers for a ready-made form that is not there, whether it ever was or not.
func (p VisitorPages) ReadyClosed(w http.ResponseWriter, _ *http.Request) {
	p.ready(w, http.StatusNotFound, readyPage{State: "closed"})
}

// ReadyUnavailable answers when it can't be told or opened whose the form is.
func (p VisitorPages) ReadyUnavailable(w http.ResponseWriter, _ *http.Request) {
	p.readyUnshown(w, http.StatusServiceUnavailable)
}

// ReadyTooMany answers whoever looks too often.
func (p VisitorPages) ReadyTooMany(w http.ResponseWriter, _ *http.Request) {
	p.readyUnshown(w, http.StatusTooManyRequests)
}

func (p VisitorPages) readyUnshown(w http.ResponseWriter, status int) {
	p.ready(w, status, readyPage{State: "unshown"})
}
