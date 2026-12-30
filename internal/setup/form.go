package setup

import (
	"strings"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/urlsafe"
)

// The name of a form and where its messages and visitors go.

// Form is a new form as it is stored, and everything that stops it from being made, in the order of
// its page: "name", "email_to", "redirect", "webhook_url".
func (r Rules) Form(typed store.Form) (store.Form, []Mistake) {
	// Nothing is read for a new one, so there is no error.
	f, wrong, _ := r.Basics(typed, nil)
	// A stored redirect is also the allowlist for _redirect on this form, so a
	// typo here fails twice and silently: the redirect stops working, and every
	// _redirect that named that origin starts falling back with no visible
	// cause. Which origin the operator picks is their business; whether it can
	// be a destination at all is not.
	switch {
	case !urlsafe.ConfiguredRedirect(f.Redirect):
		wrong = append(wrong, Mistake{"redirect", "Redirect must be a full http(s) URL or a path starting with /."})
	case urlsafe.HTTPScheme(f.Redirect) && r.inside(f.Redirect, true):
		wrong = append(wrong, Mistake{"redirect", InsideAddress})
	}
	// The service calls no address inside a network, so it keeps none.
	switch {
	case f.WebhookURL == "":
	case !urlsafe.HTTPScheme(f.WebhookURL):
		wrong = append(wrong, Mistake{"webhook_url", "Webhook URL must use http or https."})
	case r.inside(f.WebhookURL, true):
		wrong = append(wrong, Mistake{"webhook_url", InsideAddress})
	}
	switch {
	case f.WebhookURL == "":
		f.WebhookFormat = ""
	case f.WebhookFormat != "generic" && f.WebhookFormat != "slack" && f.WebhookFormat != "discord":
		f.WebhookFormat = "generic"
	}
	return f, wrong
}

// Basics is the name and the notify address of a form as they are stored, and what is wrong with
// them. stored reads the address that is kept, and is nil for a new form: one that comes back
// unchanged stays as it is, whatever it is. Its error leaves the address unjudged.
func (r Rules) Basics(typed store.Form, stored func() (string, error)) (store.Form, []Mistake, error) {
	var wrong []Mistake
	if sender.Blank(typed.Name) {
		wrong = append(wrong, Mistake{"name", "Type a name, so you can tell your forms apart."})
	}
	to, none, err := Address(typed.EmailTo, !r.Hosted, stored)
	typed.EmailTo = to
	if none {
		wrong = append(wrong, Mistake{"email_to", noAddressIn(to)})
	}
	return typed, wrong, err
}

// Address gives a notify address as it is stored, and whether what was typed names none that an
// email can go to. install is that of sender.OneAddress. old reads the stored one, and is nil where
// there is none: a value that comes back unchanged stays exactly as it is, whatever it is. A field
// cuts the blanks off.
func Address(typed string, install bool, old func() (string, error)) (to string, wrong bool, err error) {
	var refused error
	if !sender.Blank(typed) {
		to, refused = sender.OneAddress(typed, install)
	}
	if refused == nil && to == typed {
		return to, false, nil
	}
	if old != nil {
		was, err := old()
		if err != nil {
			return typed, false, err
		}
		if sender.TrimBlank(was) == sender.TrimBlank(typed) {
			return was, false, nil
		}
	}
	if refused != nil {
		return typed, true, nil
	}
	return to, false, nil
}

// noAddressIn is the sentence for a text that is no address: one of its own where several were
// typed where there is a list of them, or more than one "@".
func noAddressIn(typed string) string {
	if strings.Count(typed, "@") > 1 || strings.ContainsAny(typed, ",;") {
		return "Type one email address."
	}
	return string(fields.NotEmail)
}
