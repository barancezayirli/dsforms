package setup

import (
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/urlsafe"
)

// What follows a submit.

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
	target, says := r.target(typed)
	if says != "" {
		return "", []Mistake{{"target", says}}
	}
	return target, nil
}

// target is Step, with the sentence alone.
func (r Rules) target(typed Step) (target, wrong string) {
	trimmed := strings.TrimSpace(typed.Target)
	switch typed.Kind {
	case store.StepEmail:
		if sender.Blank(typed.Target) {
			return "", noEmailTyped
		}
		var old func() (string, error)
		if typed.Stored.ID != "" {
			old = func() (string, error) { return typed.Stored.Target, nil }
		}
		to, none, _ := Address(typed.Target, !r.Hosted, old) // old has no error
		if none {
			return "", noAddressIn(to)
		}
		return to, ""
	case store.StepPage:
		switch {
		case typed.Ours:
			return "", ""
		case trimmed == "":
			return "", noPageTyped
		case !urlsafe.ConfiguredRedirect(trimmed):
			return "", NotAPage
		case urlsafe.HTTPScheme(trimmed) && r.inside(trimmed, !typed.Trying):
			return "", InsideAddress
		}
		return trimmed, ""
	case store.StepWaitlist:
		switch {
		case slices.Contains(typed.Among, trimmed):
			return trimmed, ""
		case trimmed == "" && typed.Stored.Target != "" && !slices.Contains(typed.Among, typed.Stored.Target):
			return "", WaitlistGone
		}
		return "", ChooseWaitlist
	case store.StepTwenty:
		return "", "" // it has no target
	case store.StepSlack, store.StepDiscord, store.StepWebhook:
		return r.called(typed, trimmed)
	}
	return "", noSuchKind
}

// called is target for an address that is called, which is judged as every call to it is.
func (r Rules) called(typed Step, trimmed string) (target, wrong string) {
	switch {
	case trimmed == "":
		return "", noAddressTyped
	case !strings.Contains(trimmed, "://") && !strings.HasPrefix(trimmed, "/"):
		return "", NoHTTPS
	}
	if !isServer(trimmed) {
		return "", NotWebAddress
	}
	// A test calls the address, which judges where a name leads and says no more than that it
	// could not be reached. So only what is inside by itself is refused at the field of a test.
	if r.inside(trimmed, !typed.Trying) {
		return "", InsideAddress
	}
	return trimmed, ""
}

// isServer says whether the address of a chat or a webhook is one of the web that names a server.
func isServer(address string) bool {
	u, err := url.Parse(address)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != ""
}

// StepRefused is the sentence for a step that the store did not take, by its error: the list is full,
// or has the one that it can have of this kind. It is "" for any other error.
func StepRefused(kind store.StepKind, err error) string {
	switch {
	case errors.Is(err, store.ErrStepsFull):
		return StepsFull
	case errors.Is(err, store.ErrStepTwice) && kind == store.StepPage:
		return PageTwice
	case errors.Is(err, store.ErrStepTwice) && kind == store.StepTwenty:
		return twentyTwice
	}
	return ""
}

// AddressRefused is what is wrong with a notify address, at "email_to", that the store did not take
// since the list of steps is full, and nil for any other error.
func AddressRefused(err error) []Mistake {
	if !errors.Is(err, store.ErrStepsFull) {
		return nil
	}
	return []Mistake{{"email_to", "This form has 10 actions. Remove one to add an address."}}
}
