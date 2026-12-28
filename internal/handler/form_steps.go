package handler

import "github.com/barancezayirli/formward/internal/store"

// KindPage is what a kind of step is on the pages: the words where one is picked, and what its
// own page can do.
type KindPage struct {
	Kind        store.StepKind
	Title, Hint string
	Tested      bool // it has "Send a test"
}

// StepPage is the page of a kind of step, and false where nobody has made one. It is the one
// list of them: a kind that is not in it is offered nowhere.
func StepPage(kind store.StepKind) (KindPage, bool) { panic("todo") }
