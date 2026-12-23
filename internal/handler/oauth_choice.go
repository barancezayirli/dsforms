package handler

import (
	"context"
	"time"
)

// Letting an app into one organization of the hosted service. The front door says which the
// person can choose and which is chosen, and hands the request to that one. An install has
// none of this.

// What whoever is in no organization is told, wherever they are.
const (
	NoOrganizationTitle = "No organization yet"
	NoOrganizationWords = "You are not in an organization."
)

// Choice is an organization that somebody can let an app into.
type Choice struct{ ID, Name string }

// Approving is what the page of approving asks of the organization that is chosen.
type Approving interface {
	AgentsPlan
	// LookedAt keeps an app, whose question userID has open, until it can't be answered any
	// more, and LetGo says that they have it open no longer.
	LookedAt(clientID, userID string, until time.Time) error
	LetGo(clientID, userID string) error
}

type choosing struct {
	all    []Choice
	chosen string
}

type choosingKey struct{}

// WithChoice gives a request on with the organizations of whoever asks, by name, and the
// one that is chosen, which is one of them.
func WithChoice(ctx context.Context, all []Choice, chosen string) context.Context {
	return context.WithValue(ctx, choosingKey{}, choosing{all, chosen})
}

func choiceFrom(ctx context.Context) choosing {
	c, _ := ctx.Value(choosingKey{}).(choosing)
	return c
}

// options are the choice as the field on the page takes it.
func (c choosing) options() (out []choiceOption) {
	for _, one := range c.all {
		out = append(out, choiceOption{Value: one.ID, Label: one.Name, Picked: one.ID == c.chosen})
	}
	return out
}

type choiceOption struct {
	Value, Label string
	Picked       bool
}
