package webhook

import (
	"context"

	"github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
)

// Do sends what a step of the kind slack, discord or webhook tells of a message, to the target
// of the run. Every try of one run has the same Formward-Run in its head, so that a webhook that
// gets it twice can tell.
func (s *Sender) Do(ctx context.Context, run store.Run, m steps.Message) steps.Outcome {
	panic("todo")
}
