package handler

import (
	"errors"
	"log"
	"maps"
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
	// named is those of files that have nothing typed, whose names the filter reads in their place.
	named map[string]string
	// apart are the values of the fields that are kept joined, each by itself.
	apart []string
	// posted is every value sent under each name, for Screener.DropEmptyAddress. Where the fields
	// are chosen there is none: what is kept of an address was judged.
	posted map[string][]string
	trap   string // the name of the form's trap
	at     string // the field of data that has the sender's address, "" for nobody
}

// accept takes from a post that was read what its form accepts, before anything judges it. ok is
// false where it answered the visitor itself.
func (h *SubmitHandler) accept(w http.ResponseWriter, r *http.Request, form store.Form, files sentFiles) (out accepted, ok bool) {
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
	posted := fields.Posted{Values: url.Values{}, Files: files.named}
	for name, values := range r.PostForm {
		if !internalFields[name] && name != trap {
			posted.Values[name] = values
		}
	}
	data, wrong := rules.Judge(posted)
	if len(wrong) > 0 {
		// How many, and no name: an owner may name a field by an address.
		log.Printf("submit: refused submission for form %s from %s (fields not right: %d)", formID, logline.Address(ExtractIP(r)), len(wrong))
		h.Pages.refuseFields(w, r, fieldsWrong.status, wrong)
		return accepted{}, false
	}
	if tooLongToKeep(data, r.PostForm) {
		log.Printf("submit: refused submission for form %s from %s (a field is too long)", formID, logline.Address(ExtractIP(r)))
		h.Pages.unread(w, r, aMessage, &http.MaxBytesError{Limit: maxText})
		return accepted{}, false
	}
	out = accepted{data: data, files: rules.Files(posted), apart: rules.Apart(posted), trap: trap}
	alone := posted
	alone.Files = maps.Clone(posted.Files)
	maps.DeleteFunc(alone.Files, func(name, _ string) bool { return files.typedToo[name] })
	out.named = rules.Files(alone)
	out.at, _ = rules.Address(data)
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
// page, a program by the owner's spelling, with status. No value that was sent is repeated.
func (p VisitorPages) refuseFields(w http.ResponseWriter, r *http.Request, status int, wrong []fields.Problem) {
	if !wantsJSON(r) {
		told := make([]toldField, len(wrong))
		for i, one := range wrong {
			told[i] = toldField{Label: shortName(fields.Label(one.Name)), Why: one.Why}
		}
		p.show(w, visitorPage{Status: status, Icon: fieldsWrong.icon, Title: fieldsWrong.title,
			Text: "Your " + aMessage + " was not sent.", Told: told, Then: fieldsWrong.advice})
		return
	}
	why := make(map[string]fields.Why, len(wrong))
	for _, one := range wrong {
		why[shortName(one.Name)] = one.Why
	}
	said := map[string]any{"error": fieldsWrong.error, "fields": why}
	if fromReadyForm(r) {
		// It may lack a field that was chosen since it was opened, and names it above. In the
		// answer itself: a header has no room for them.
		labels := map[string]string{}
		for _, one := range wrong {
			labels[shortName(one.Name)] = shortName(fields.Label(one.Name))
		}
		said["labels"] = labels
	}
	writeJSON(w, status, said)
}

// shortName is the name of a field, or its label, as a refusal says it: as it is, up to the
// longest a chosen field can have, and of a longer one, which a sender may have made up, the
// start, in whole signs.
func shortName(name string) string {
	if r := []rune(name); len(r) > fields.MostOfAName {
		return string(r[:sender.WholeSigns(r, fields.MostOfAName)]) + "…"
	}
	return name
}
