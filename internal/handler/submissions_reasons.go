package handler

import (
	"net/http"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/store"
)

// The one way the pages read why a message was held or marked. The name of somebody's token
// is in some of those reasons, so each mark is asked whose it is on the way.

// reasoned is a store that has the reasons of a message. A page whose store has it reads
// them by Base.reasons and in no other way (TestTheReasonsOfAMessageAreReadInOnePlace).
type reasoned interface {
	SubmissionSignals(submissionID string) ([]store.SpamSignal, error)
}

// reasons are those of one message as whoever sent r may read them.
func (b *Base) reasons(r *http.Request, from reasoned, id string) ([]store.SpamSignal, error) {
	signals, err := from.SubmissionSignals(id)
	if err != nil || b.Marks == nil {
		return signals, err
	}
	user, _ := auth.UserFromContext(r.Context())
	of, err := b.Marks(user.ID)
	if err != nil {
		return nil, err
	}
	return store.MarksFor(signals, of), nil
}
