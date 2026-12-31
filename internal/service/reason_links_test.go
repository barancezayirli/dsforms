package service_test

import (
	"errors"
	"testing"

	"github.com/barancezayirli/formward/internal/service"
)

// A reason goes into an email of ours, so it takes nothing that any program might make a link of.
func TestAReasonTakesNothingThatCouldBecomeALink(t *testing.T) {
	t.Parallel()
	for _, typed := range []string{"Write to @zz-acme about it.", "Call tel:5550100 about it.", "It is at //zz-intranet now.", "Ask awww.zz about it."} {
		if _, err := service.ReasonToTell(typed); !errors.Is(err, service.ErrReasonLink) {
			t.Errorf("the reason %q: %v, want ErrReasonLink", typed, err)
		}
	}
	for _, typed := range []string{"Meet at 5 p.m. about No. 2, i.e. the last one.", "It costs 3.50 and Dr. Smith knows: see the rules."} {
		if _, err := service.ReasonToTell(typed); err != nil {
			t.Errorf("the reason %q: %v, want it taken", typed, err)
		}
	}
}
