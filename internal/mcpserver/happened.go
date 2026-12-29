package mcpserver

import (
	"time"

	"github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
)

// stepOut is what one step did of a submission. It has no address: nobody is told where a step
// goes.
type stepOut struct {
	Kind    string `json:"kind" jsonschema:"email, twenty, slack, discord, waitlist or webhook"`
	Result  string `json:"result" jsonschema:"done, failed, waits or left_out"`
	At      string `json:"at,omitempty" jsonschema:"when it ended"`
	NextTry string `json:"next_try,omitempty" jsonschema:"when one that waits is tried again"`
	Reason  string `json:"reason,omitempty" jsonschema:"why one is not done"`
	StepNow string `json:"step_now,omitempty" jsonschema:"off or removed, of a step that is not on any more"`
}

// stepsOf is what each step did of a submission, in the order of the list as it was. The list
// is empty, and not left out, where none did anything.
func (s *Server) stepsOf(id string) ([]stepOut, error) {
	all, err := s.store.RunsOf(id)
	if err != nil {
		return nil, err
	}
	out := make([]stepOut, 0, len(all))
	for _, run := range all {
		one := stepOut{Kind: string(run.Kind), Result: string(run.State), Reason: steps.Reason(run.Run, s.opts.Hosted), StepNow: string(run.Step)}
		switch {
		case run.State != store.RunWaits && !run.At.IsZero():
			one.At = run.At.UTC().Format(time.RFC3339)
		case run.State == store.RunWaits && !run.NotBefore.IsZero() && run.Tries > 0:
			one.NextTry = run.NotBefore.UTC().Format(time.RFC3339)
		}
		out = append(out, one)
	}
	return out, nil
}
