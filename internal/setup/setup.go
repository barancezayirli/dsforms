// Package setup has the rules for setting up a form: what it may be called, where its messages and
// its visitors may be sent, what it may give, and what of that waits for a person (decision record
// 0009). The pages of the admin and the tools of an agent ask it alike, so that both refuse the
// same with the same sentence. It reads and writes nothing.
package setup

import (
	"errors"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/store"
)

// Mistake is why something can't be saved as it was typed: the field that it is about, as its page
// calls it, and the sentence for whoever typed it.
type Mistake struct{ Field, Text string }

// Plan is what is asked of the plan of an organization.
type Plan interface {
	// InForce is what the plan and its exception allow now.
	InForce() (plan.InForce, error)
}

// Rules are those of an install, or of one organization of the hosted service. The zero one is an
// install's, which calls any address and has every feature.
type Rules struct {
	Hosted bool
	// Judge says whether an address that was typed may be called, as of reach.Guard, with
	// lookingUp also by where its name leads. nil on an install.
	Judge func(address string, lookingUp bool) error
	// Plan is nil on an install, where nothing is asked.
	Plan Plan
}

// notBuilt is what each rule says until T48 is built.
const notBuilt = "todo: T48 of phase 5 is not built"

var errNotBuilt = errors.New(notBuilt)

// Form is a new form as it is stored, and everything that stops it from being made, in the order of
// its page: "name", "email_to", "redirect", "webhook_url".
func (r Rules) Form(typed store.Form) (store.Form, []Mistake) {
	return store.Form{}, []Mistake{{"", notBuilt}}
}

// Basics is the name and the notify address of a form as they are stored, and what is wrong with
// them. stored reads the address that is kept, and is nil for a new form: one that comes back
// unchanged stays as it is, whatever it is. Its error leaves the address unjudged.
func (r Rules) Basics(typed store.Form, stored func() (string, error)) (store.Form, []Mistake, error) {
	return store.Form{}, nil, errNotBuilt
}

// Ready is the form with the words and the colours of its ready-made form as they are stored, and
// what is wrong with them: "title", "button", "thanks". Colours that there are none of are "", for
// which the store keeps those that it has.
func Ready(typed store.Form) (store.Form, []Mistake) {
	return store.Form{}, []Mistake{{"", notBuilt}}
}

// Link is a link that a form gives and what its page calls it, as they are stored, and what is wrong
// with them: "link", "link_name".
func (r Rules) Link(link, name string) (to, called string, wrong []Mistake) {
	return "", "", []Mistake{{"", notBuilt}}
}

// Letter is the email of a freebie as it is stored, and what is wrong with it: "subject", "text".
func Letter(subject, text string) (line, body string, wrong []Mistake) {
	return "", "", []Mistake{{"", notBuilt}}
}
