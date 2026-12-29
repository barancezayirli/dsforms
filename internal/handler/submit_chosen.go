package handler

import (
	"errors"
	"log"
	"net/http"
	"net/url"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
)

// accepted is what of a post goes on: what a form accepts of it, and nothing else is read after.
type accepted struct {
	data, files map[string]string
	// posted is every value sent under each name, for Screener.DropEmptyAddress. Where the fields
	// are chosen there is none: the first value of a name counts, and was judged.
	posted map[string][]string
	trap   string // the name of the form's trap
}

// accept takes from a post that was read what its form accepts, before anything judges it. ok is
// false where it answered the visitor itself.
func (h *SubmitHandler) accept(w http.ResponseWriter, r *http.Request, form store.Form, files map[string]string) (out accepted, ok bool) {
	formID := form.ID
	// A form that accepts any field asks nothing more of the database, as it never did.
	rules, trap := fields.Rules{Any: true}, form.Trap
	if form.OnlyChosen {
		// The list and the trap are of one moment: saved together, and judged together.
		var err error
		rules, trap, err = h.Store.Accepting(formID)
		switch {
		case errors.Is(err, store.ErrNotFound):
			h.Pages.refuse(w, r, aMessage, formGone)
			return accepted{}, false
		case err != nil:
			// Never as if any field were accepted, and nothing is taken.
			log.Printf("submit: form %s: %v", formID, err)
			h.Pages.refuse(w, r, aMessage, storeBusy)
			return accepted{}, false
		}
	}
	posted := fields.Posted{Values: url.Values{}, Files: files}
	for name, values := range r.PostForm {
		if !internalFields[name] && name != trap {
			posted.Values[name] = values
		}
	}
	data, wrong := rules.Judge(posted)
	if rules.Any && fromReadyForm(r) {
		// It asks for three fields there, and only it: every other post is taken as ever.
		_, wrong = fields.Rules{List: anyFields}.Judge(posted)
	}
	if len(wrong) > 0 {
		// How many, and no name: an owner may name a field by an address.
		log.Printf("submit: refused submission for form %s from %s (fields not right: %d)", formID, logline.Address(ExtractIP(r)), len(wrong))
		h.Pages.refuseFields(w, r, wrong)
		return accepted{}, false
	}
	out = accepted{data: data, files: rules.Files(posted), trap: trap}
	if rules.Any {
		out.posted = r.PostForm
	}
	return out, true
}

// fieldsWrong is a message that is not taken for one of the fields its form asks for.
var fieldsWrong = turnedAway{status: http.StatusUnprocessableEntity, icon: "warning", title: "Check these fields",
	advice: goBack + "correct them and send it again." + tellOwner, error: "some fields are not right"}

// toldField is a field on the page of a refused message: its name, and what is wrong with it.
type toldField struct {
	Label string
	Why   fields.Why
}

// refuseFields answers a message that is refused for these fields, naming each: a visitor on a
// page, a program by the owner's spelling. Nothing that was sent is repeated.
func (p VisitorPages) refuseFields(w http.ResponseWriter, r *http.Request, wrong []fields.Problem) {
	if !wantsJSON(r) {
		told := make([]toldField, len(wrong))
		for i, one := range wrong {
			label, cut := sender.Excerpt(fields.Label(one.Name), fields.MostOfAName)
			if cut {
				label += "…"
			}
			told[i] = toldField{Label: label, Why: one.Why}
		}
		p.show(w, visitorPage{Status: fieldsWrong.status, Icon: fieldsWrong.icon, Title: fieldsWrong.title,
			Text: "Your " + aMessage + " was not sent.", Told: told, Then: fieldsWrong.advice})
		return
	}
	why := make(map[string]fields.Why, len(wrong))
	for _, one := range wrong {
		why[one.Name] = one.Why
	}
	answer := map[string]any{"error": fieldsWrong.error, "fields": why}
	if fromReadyForm(r) {
		// It may lack a field that was chosen since it was opened, and names it above.
		labels := make(map[string]string, len(wrong))
		for _, one := range wrong {
			labels[one.Name] = fields.Label(one.Name)
		}
		answer["labels"] = labels
	}
	writeJSON(w, fieldsWrong.status, answer)
}
