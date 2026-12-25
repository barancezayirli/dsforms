package handler

import (
	"net/http"
	"sync"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/store"
)

// The one way the pages read why a message was held or marked. The name of somebody's token
// is in some of those reasons, so each mark is asked whose it is on the way.

// reasoned is a store that has the reasons of a message. A page whose store has it reads
// them by Base.reasonsOf and in no other way (TestTheReasonsOfAMessageAreReadInOnePlace).
type reasoned interface {
	SubmissionSignals(submissionID string) ([]store.SpamSignal, error)
}

// reasonsOf reads the reasons of messages as whoever sent r may read them. Whose marks they
// may read is the same for every message, and is asked once, however many are read.
func (b *Base) reasonsOf(r *http.Request, from reasoned) func(id string) ([]store.SpamSignal, error) {
	marks := sync.OnceValues(func() (store.Marks, error) {
		user, _ := auth.UserFromContext(r.Context())
		return b.Marks(user.ID)
	})
	return func(id string) ([]store.SpamSignal, error) {
		signals, err := from.SubmissionSignals(id)
		if err != nil || b.Marks == nil {
			return signals, err
		}
		of, err := marks()
		if err != nil {
			return nil, err
		}
		return store.MarksFor(signals, of), nil
	}
}
