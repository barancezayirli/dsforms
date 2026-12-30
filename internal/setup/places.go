package setup

import "github.com/barancezayirli/formward/internal/store"

// Places are those that the messages and the visitors of an organization, or of an install, go to
// already. What an agent sets up works at once where it leads to one of them, and waits for a person
// where it does not (design E8 of phase 5).
type Places struct {
	// People are the email addresses of the person that the agent acts for, and of everybody who is
	// in the organization now.
	People []string
	// Steps are those of every form, those that are off too.
	Steps []store.Step
	// Form is the form that is set up, "" for one that is not made yet.
	Form string
	// Twenty says that one is connected.
	Twenty bool
}

// New says whether a step of this kind with this target leads to a place that is not among them.
// Whatever it can't tell is new.
func (p Places) New(kind store.StepKind, target string) bool { return true }
