package store

import (
	"testing"
	"time"
)

// What the list of a form says of a step that fails is that it can be tried again (P5E-1 of the end of phase 5;
// ACT-AC1, ACT-AC13, TAG-R3). So it counts no message that has no "Try again": one without its tag, one whose step
// is for another tag by now, one in quarantine. The count of the page of Twenty has always left them out.

// failedForGood is a form whose step for a tag failed for these messages, one after the other.
func failedForGood(t *testing.T, ids ...string) (b *box, step string) {
	t.Helper()
	b = inMemoryBox(t)
	step = b.hasFor(forLead, "f1", "twenty")[0]
	for _, id := range ids {
		b.comes(id, 9)
		b.tags(id, forLead)
		b.must(b.RunFailed(b.claims(id, StepTwenty).ID, WhyRefused, "It is gone", b.later(), time.Time{}))
	}
	return b, step
}

// canBeTried fails unless so many failed runs of the step are counted by the list, by the page of Twenty, and by
// "Try again" on each of these messages.
func (b *box) canBeTried(when, step string, want int, ids ...string) {
	b.t.Helper()
	counts := map[string]int{}
	if want > 0 {
		counts[step] = want
	}
	b.want("P5E-1 "+when+" the list counts", must2(b.Failing("f1")), counts)
	b.want("P5E-1 "+when+" Twenty's page counts", must2(b.Missed(StepTwenty)), want)
	tried := 0
	for _, id := range ids {
		if mine, err := b.AgainRun(b.runOf(id, StepTwenty).ID, b.now); err != nil {
			b.t.Fatal(err)
		} else if mine {
			tried++
		}
	}
	b.want("P5E-1 "+when+" those that are tried again", tried, want)
}

func TestTheListCountsWhatCanBeTriedAgainAlone(t *testing.T) { // P5E-1, ACT-AC1, ACT-AC13, TAG-R3
	t.Parallel()
	anotherTag := func(b *box, step string) {
		one := b.changeOf(step)
		one.OnlyTag = "big order"
		b.must(b.ChangeStep(one))
	}
	for what, tc := range map[string]struct {
		does func(b *box, step string)
		want int // of the two that failed
	}{
		"nothing happened since":              {func(*box, string) {}, 2},
		"the tag was taken off the newest":    {func(b *box, _ string) { b.untags("m2", forLead) }, 1},
		"the tag was taken off the older one": {func(b *box, _ string) { b.untags("m1", forLead) }, 1},
		"the tag was taken off both":          {func(b *box, _ string) { b.untags("m1", forLead); b.untags("m2", forLead) }, 0},
		"taken off, and put on again":         {func(b *box, _ string) { b.untags("m2", forLead); b.tags("m2", forLead) }, 2},
		"another tag was taken off":           {func(b *box, _ string) { b.tags("m2", "big order"); b.untags("m2", "big order") }, 2},
		"the step is for another tag":         {anotherTag, 0},
		"the newest was marked as spam":       {func(b *box, _ string) { b.marked("m2") }, 1},
		"both were marked as spam":            {func(b *box, _ string) { b.marked("m1"); b.marked("m2") }, 0},
		"marked as spam, and let in again":    {func(b *box, _ string) { b.marked("m2"); b.release(9, "m2") }, 2},
		"one is spam, the other has no tag":   {func(b *box, _ string) { b.marked("m1"); b.untags("m2", forLead) }, 0},
		"the newest was deleted":              {func(b *box, _ string) { b.must(b.DeleteSubmission("m2")) }, 1},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			b, step := failedForGood(t, "m1", "m2")
			tc.does(b, step)
			ids := []string{"m1", "m2"}
			if what == "the newest was deleted" {
				ids = ids[:1]
			}
			b.canBeTried(what+",", step, tc.want, ids...)
		})
	}
}

// TestAStepForEveryMessageIsCountedWithoutATag: whatever tags are taken off, and also where a tag made the run and
// the step is for every message by now.
func TestAStepForEveryMessageIsCountedWithoutATag(t *testing.T) { // P5E-1, TAG-R3
	t.Parallel()
	b, step := failedForGood(t, "m1")
	one := b.changeOf(step)
	one.OnlyTag = ""
	b.must(b.ChangeStep(one))
	b.untags("m1", forLead)
	b.canBeTried("for every message by now,", step, 1, "m1")
}

// TestAStepThatIsOffIsStillSaidToHaveFailed: once it is switched on again its messages can be tried, so what the
// list knows of it stays.
func TestAStepThatIsOffIsStillSaidToHaveFailed(t *testing.T) { // P5E-1, ACT-AC1
	t.Parallel()
	b, step := failedForGood(t, "m1", "m2")
	b.untags("m2", forLead)
	b.must(b.SwitchOffStep(step))
	b.want("P5E-1 switched off the list counts", must2(b.Failing("f1")), map[string]int{step: 1})
	b.must(b.SwitchOnStep(step))
	b.canBeTried("switched on again", step, 1, "m1", "m2")
}

// TestOneThatWorkedSinceEndsTheCount as before, also where that message has its tag no more.
func TestOneThatWorkedSinceEndsTheCount(t *testing.T) { // P5E-1, ACT-AC1, E65
	t.Parallel()
	b, _ := failedForGood(t, "m1")
	b.comes("m2", 9)
	b.tags("m2", forLead)
	b.must(b.RunDone(b.claims("m2", StepTwenty).ID, "Saved", b.later()))
	b.want("E65 the newest worked", must2(b.Failing("f1")), map[string]int{})
	b.untags("m2", forLead)
	b.want("E65 and has its tag no more", must2(b.Failing("f1")), map[string]int{})
}
