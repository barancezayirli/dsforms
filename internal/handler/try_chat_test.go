package handler

import (
	"testing"

	"github.com/barancezayirli/formward/internal/store"
)

// theStepPages are the kinds of steps as they are drawn (form.action.pick), and which of them have
// "Send a test": what one says is in form_steps_tried_test.go of the root package.
var theStepPages = []KindPage{
	{store.StepEmail, "Send an email", "to you or a colleague", true},
	{store.StepSlack, "Post to Slack", "in a channel", true},
	{store.StepDiscord, "Post to Discord", "in a channel", true},
	{store.StepWebhook, "Send to a webhook", "as JSON, to any address", true},
	{store.StepPage, "Show a page", "where the visitor lands", false},
}

// TestEachKindOfAStepHasOnePage: one that the store knows and no page does could be neither seen
// nor changed.
func TestEachKindOfAStepHasOnePage(t *testing.T) { // ACT-R3, T34 one list of kinds
	t.Parallel()
	want := map[store.StepKind]KindPage{}
	for _, one := range theStepPages {
		want[one.Kind] = one
	}
	for _, kind := range store.StepKinds {
		if page, there := StepPage(kind); !there || page != want[kind] {
			t.Errorf("ACT-R3 the page of %q is %+v (%v), want %+v", kind, page, there, want[kind])
		}
	}
	for _, kind := range []store.StepKind{"", "generic", "sheet", "Email"} {
		if page, there := StepPage(kind); there {
			t.Errorf("ACT-R3 %q, which is no kind, has the page %+v", kind, page)
		}
	}
}
