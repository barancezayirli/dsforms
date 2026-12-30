package setup

import "github.com/barancezayirli/formward/internal/store"

// Step is what follows a submit, as somebody typed it.
type Step struct {
	Kind   store.StepKind
	Target string
	// Ours is our own page of thanks for a step of the kind page, whatever stands in Target.
	Ours bool
	// Trying says that a test is sent there and nothing is saved. The test looks up where a name
	// leads by itself, so here it is not told.
	Trying bool
	// Stored is the step that is changed, the zero one for a new one.
	Stored store.Step
	// Among are the ids of the waitlists that there are, for a step of that kind.
	Among []string
}

// Step is where a step goes as it is stored, and what is wrong with it, at the field "target". What
// Twenty gets has rules of its own: Map.
func (r Rules) Step(typed Step) (target string, wrong []Mistake) {
	return "", []Mistake{{"", notBuilt}}
}

// StepRefused is the sentence for a step that the store did not take, by its error: the list is full,
// or has the one that it can have of this kind. It is "" for any other error.
func StepRefused(kind store.StepKind, err error) string { return notBuilt }

// AddressRefused is what is wrong with a notify address, at "email_to", that the store did not take
// since the list of steps is full, and nil for any other error.
func AddressRefused(err error) []Mistake { return []Mistake{{"", notBuilt}} }

// Row is one field of a form and the place that was chosen for it.
type Row struct{ From, Place string }

// Place is where a field can go in Twenty. The one with the Name "" is not to save it.
type Place struct {
	Name  string // as a choice names it
	To    string // as store.Mapped.To
	Type  string // as store.Mapped.Type: "" for a place that every Twenty has
	Label string // as the pages call it
}

// Map is what a step to Twenty saves of these rows, or what is wrong with them. from are the fields
// that can be chosen. Two fields for a place that takes one are a mistake at the Name of that place;
// any other is of all rows together, at "".
func Map(rows []Row, from []string, places []Place) (all []store.Mapped, wrong []Mistake) {
	return nil, []Mistake{{"", notBuilt}}
}
