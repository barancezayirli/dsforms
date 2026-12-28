package mail

import (
	"context"

	"github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
)

// Do sends the email of a step about a message, to the target of the run.
func (m *Mailer) Do(ctx context.Context, run store.Run, of steps.Message) steps.Outcome {
	panic("todo")
}
