package steps_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// A step for a tag is done as any other once the tag is there (T47; TAG-R3, TAG-AC5, design E1, E3).
// Which runs a tag has wait is in internal/store/tags_test.go.

// isFor adds a step for a tag alone.
func (b *bench) isFor(form, tag string, kind store.StepKind, target string) {
	b.t.Helper()
	_, err := b.AddStep(store.Step{FormID: form, Kind: kind, On: true, Target: target, OnlyTag: tag, AddedAt: b.now()})
	b.must(err)
}

// tag puts a tag on a message, and takes it off with on false.
func (b *bench) tag(id, name string, on bool) {
	b.t.Helper()
	does := func() (bool, error) { return b.Untag(id, name, b.now()) }
	if on {
		does = func() (bool, error) { return b.Tag(id, name, false, b.now()) }
	}
	if did, err := does(); err != nil || !did {
		b.t.Fatalf("the tag %q of %s, on %v: %v, %v", name, id, on, did, err)
	}
}

// TestAStepForATagIsDoneAfterTheStart: the program ends when the tag is kept and before anybody
// does its step. The next one does it, once.
func TestAStepForATagIsDoneAfterTheStart(t *testing.T) { // TAG-R3, TAG-AC5, E1
	t.Parallel()
	atTheBench(t, func(t *testing.T, b *bench) {
		b.has("f1", chatTo)
		b.isFor("f1", "sales lead", store.StepEmail, "lead@example.com")
		b.comes("f1", "m1", "m2")
		b.passes(time.Minute)
		b.is("TAG-R3 before the tag", b.ran("m1"), "slack done 1")
		b.tag("m1", "Sales lead", true)
		b.kill()
		b.starts()
		b.passes(time.Minute)
		b.is("TAG-R3 after the start", b.ran("m1"), "slack done 1, email done 1")
		b.is("TAG-R3 of the message without the tag", b.ran("m2"), "slack done 1")
		b.tag("m1", "Sales lead", false)
		b.tag("m1", "SALES LEAD", true)
		b.Message("m1")
		b.passes(time.Hour)
		b.is("TAG-AC5 the tag once more", b.ran("m1"), "slack done 1, email done 1")
		times := 0
		for _, c := range b.calls {
			if c.message == "m1" && c.target == "lead@example.com" {
				times++
			}
		}
		b.is("TAG-AC5 emails to the address of the step", times, 1)
	})
}

// TestATagIsGoneWhileItsStepIsTried: the try that is under way ends, none comes after it, and the
// tag has the rest of the tries go on.
func TestATagIsGoneWhileItsStepIsTried(t *testing.T) { // TAG-AC5, E3
	t.Parallel()
	atTheBench(t, func(t *testing.T, b *bench) {
		b.has("f1")
		b.isFor("f1", "sales lead", store.StepEmail, "lead@example.com")
		b.comes("f1", "m1")
		away := true
		b.answers(func(_ context.Context, c call) steps.Outcome {
			if away {
				b.tag("m1", "sales lead", false) // somebody presses while it is tried
				away = false
				return steps.Outcome{Is: steps.Failed, Said: "It did not answer"}
			}
			return steps.Outcome{Is: steps.Done, Said: "Sent"}
		})
		b.tag("m1", "sales lead", true)
		b.Message("m1")
		b.passes(24 * time.Hour)
		b.is("TAG-AC5 a day after it was taken away", b.ran("m1"), "email left_out untagged 1")
		b.tag("m1", "sales lead", true)
		b.Message("m1")
		b.passes(time.Hour)
		b.is("TAG-AC5 with the tag again", b.ran("m1"), "email done 2")
	})
}

// TestWhatIsSaidOfAStepWhoseTagIsGone, or that is for another one by now, on an install and on the
// hosted service.
func TestWhatIsSaidOfAStepWhoseTagIsGone(t *testing.T) { // TAG-R3, E3
	t.Parallel()
	for _, hosted := range []bool{false, true} {
		for why, want := range map[store.Why]string{store.WhyUntagged: "The tag was removed", "other_tag": "The step is for another tag now"} {
			run := store.Run{Kind: store.StepEmail, State: store.RunIsOut, Why: why}
			if got := steps.Reason(run, hosted); got != want {
				t.Errorf("TAG-R3 %s, hosted %v: it says %q, want %q", why, hosted, got, want)
			}
		}
	}
}

// TestAFailureOfAStepForATagIsNotCalledARestore: the log says what had the message done.
func TestAFailureOfAStepForATagIsNotCalledARestore(t *testing.T) { // TAG-R3, TAG-AC7
	logged := ownprocess.LogOf(t)
	atTheBench(t, func(t *testing.T, b *bench) {
		b.has("f1")
		b.isFor("f1", "sales lead", store.StepSlack, "https://hooks.example/zz")
		b.comes("f1", "m1", "m2")
		b.answers(func(context.Context, call) steps.Outcome {
			return steps.Outcome{Is: steps.Failed, Said: "It did not answer", Err: errors.New("zz-away")}
		})
		b.tag("m1", "sales lead", true)
		b.tag("m2", "sales lead", true)
		b.Tagged([]string{"m1", "m2"})
		support.Passes(time.Second)
		for _, id := range []string{"m1", "m2"} {
			b.is("TAG-R3 "+id, b.ran(id), "slack waits 1")
			b.is("TAG-R3 the log of "+id, strings.Contains(logged.String(), "tag: webhook failed for submission "+id), true)
		}
	})
}
