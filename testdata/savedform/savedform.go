// Package savedform saves a form as its first settings page did, for tests alone: one address, one
// chat and one page, each of which is the first step of its kind that is on.
package savedform

import (
	"errors"
	"slices"

	"github.com/barancezayirli/formward/internal/store"
)

// Save saves all that a test says of a form, section by section.
func Save(s *store.Store, f store.Form) error {
	return errors.Join(s.SaveBasics(f.ID, f.Name, f.EmailTo), s.SaveStrictness(f.ID, f.SpamThreshold), After(s, f))
}

// After saves where a visitor of the form is led, and which chat is told.
func After(s *store.Store, f store.Form) error {
	chat := store.StepWebhook
	if as := f.SentAs(); as != "generic" {
		chat = store.StepKind(as)
	}
	return errors.Join(
		first(s, store.Step{FormID: f.ID, Kind: chat, On: true, Target: f.WebhookURL}, store.StepSlack, store.StepDiscord, store.StepWebhook),
		first(s, store.Step{FormID: f.ID, Kind: store.StepPage, On: true, Target: f.Redirect}, store.StepPage))
}

// first makes the first step of these kinds that is on what want says: it is changed, added, or
// removed where want has no target.
func first(s *store.Store, want store.Step, kinds ...store.StepKind) error {
	all, err := s.Steps(want.FormID)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(all, func(o store.Step) bool { return o.On && slices.Contains(kinds, o.Kind) })
	switch {
	case at < 0 && want.Target == "":
		return nil
	case at < 0:
		_, err = s.AddStep(want)
		return err
	case want.Target == "":
		return s.RemoveStep(all[at].ID)
	}
	want.ID = all[at].ID
	return s.SaveStep(want)
}
