package store

// What happens after a submit (design/phase-4-after-a-submit.md §2). A form has a list of
// steps, and a message that is let in has one run of each that is on at that moment, written
// in the write that lets it in.

// StepKind is what a step does.
type StepKind string

const (
	StepEmail   StepKind = "email"
	StepSlack   StepKind = "slack"
	StepDiscord StepKind = "discord"
	StepWebhook StepKind = "webhook"
	StepPage    StepKind = "page" // where the visitor lands: it has no run
)

// StepKinds is every kind there is. One that nobody does fails
// TestEveryKindOfAStepHasSomebodyWhoDoesIt.
var StepKinds = []StepKind{StepEmail, StepSlack, StepDiscord, StepWebhook, StepPage}

// Step is one thing that happens after a submit. Its id stays when it is saved or moved.
type Step struct {
	ID     string
	FormID string
	Place  int // from 1, from top to bottom
	Kind   StepKind
	On     bool
	Target string // the address, or the page
}

// Steps is the steps of a form from top to bottom, those that are off too.
func (s *Store) Steps(formID string) ([]Step, error) { panic("todo") }

// AddStep puts a step at the end of the list of its form, and gives it with its id and place.
func (s *Store) AddStep(one Step) (Step, error) { panic("todo") }

// SaveStep changes the kind, the target and whether it is on of the step with this id, and no
// other. ErrNotFound says that there is none.
func (s *Store) SaveStep(one Step) error { panic("todo") }

// MoveStep puts a step at a place of its list, and the others around it.
func (s *Store) MoveStep(id string, place int) error { panic("todo") }

// RemoveStep takes a step out of its list. Its runs stay.
func (s *Store) RemoveStep(id string) error { panic("todo") }
