package store

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// What happened next, as whoever opens a message reads it (T35 of phase 4; after-a-submit.md R5,
// R6 and AC11, design E8, E10). The driver is box, in waiting_test.go and runs_test.go.

// happened is what RunsOf says of a message: of each step its place, its kind, how it stands
// with why, and what became of the step since.
func (b *box) happened(id string) string {
	b.t.Helper()
	all, err := b.RunsOf(id)
	b.must(err)
	var out []string
	for _, one := range all {
		if one.ID == "" || one.SubmissionID != id || one.StepID == "" {
			b.t.Errorf("ACT-R6 a run of %s is %+v; want its id, its message and its step", id, one)
		}
		if one.Target != "" {
			b.t.Errorf("ACT-R5 what happened with %s names whom a step tells: %q", id, one.Target)
		}
		is := fmt.Sprint(one.Place, " ", one.Kind, " ", one.State)
		for _, more := range []string{string(one.Why), string(one.Step)} {
			if more != "" {
				is += " " + more
			}
		}
		out = append(out, is)
	}
	return strings.Join(out, ", ")
}

// TestWhatEachStepDidIsReadAsItWas: each in its state, with what is known of it.
func TestWhatEachStepDidIsReadAsItWas(t *testing.T) { // ACT-AC11, ACT-R6, ACT-R5
	t.Parallel()
	b, _ := inFile(t)
	b.has("f1", mailTo, chatTo, "discord https://discord.example/a", hookTo, "page /thanks")
	b.comes("m1", 9)
	b.comes("m2", 9)
	b.must(b.RunDone(b.claims("m1", StepEmail).ID, "Sent", b.now))
	b.must(b.RunFailed(b.claims("m1", StepSlack).ID, WhyRefused, "It was refused", b.now, time.Time{}))
	next := b.now.Add(time.Hour)
	b.must(b.RunFailed(b.claims("m1", StepDiscord).ID, "", "It was not taken", b.now, next))
	b.must(b.RunLeftOut(b.claims("m1", StepWebhook).ID, WhyPlan, "Not sent", b.now))

	b.want("ACT-AC11 what happened", b.happened("m1"), "1 email done, 2 slack failed refused, 3 discord waits, 4 webhook left_out plan")
	b.want("ACT-AC11 of the other message", b.happened("m2"), "1 email waits, 2 slack waits, 3 discord waits, 4 webhook waits")
	b.want("ACT-AC11 of a message that is not there", b.happened("nobody"), "")
	all, err := b.RunsOf("m1")
	b.must(err)
	if done, failed, waits := all[0], all[1], all[2]; !done.At.Equal(b.now.Truncate(time.Second)) || failed.Said != "It was refused" || !waits.NotBefore.Equal(next.Truncate(time.Second)) || waits.Tries != 1 {
		t.Errorf("ACT-AC11 the one that is done is of %v, the one that failed says %q, and the third is tried next at %v after %d tries; want %v, what was said, %v and 1",
			done.At, failed.Said, waits.NotBefore, waits.Tries, b.now, next)
	}
}

// TestWhatWasDoneStaysWhateverBecomesOfItsStep: the kind and the place are those it had.
func TestWhatWasDoneStaysWhateverBecomesOfItsStep(t *testing.T) { // ACT-AC11, E8
	t.Parallel()
	b, _ := inFile(t)
	ids := b.has("f1", mailTo, chatTo, hookTo, "discord https://discord.example/a")
	b.comes("m1", 9)
	for _, kind := range []StepKind{StepEmail, StepSlack, StepWebhook, StepDiscord} {
		b.must(b.RunFailed(b.claims("m1", kind).ID, WhyRefused, "It was refused", b.now, time.Time{}))
	}
	b.must(b.SaveStep(Step{ID: ids[0], Kind: StepEmail, On: false, Target: "ada@example.com"}))
	b.must(b.SaveStep(Step{ID: ids[2], Kind: StepSlack, On: true, Target: "https://hooks.example/other"}))
	b.must(b.MoveStep(ids[3], 1))
	b.must(b.RemoveStep(ids[1]))
	b.want("E8 what happened", b.happened("m1"), "1 email failed refused off, 2 slack failed refused removed, 3 webhook failed refused, 4 discord failed refused")

	b.must(b.SaveStep(Step{ID: ids[0], Kind: StepEmail, On: true, Target: "ada@example.com"}))
	b.must(b.RemoveStep(ids[2]))
	b.want("E8 after more of it", b.happened("m1"), "1 email failed refused, 2 slack failed refused removed, 3 webhook failed refused removed, 4 discord failed refused")
}

// TestWhatHappenedIsNeverReadHalf: neither the runs without their steps, which would offer to try
// one that is gone, nor nothing at all.
func TestWhatHappenedIsNeverReadHalf(t *testing.T) { // ACT-AC11, GRD-D22
	t.Parallel()
	for _, table := range []string{"runs", "steps"} {
		t.Run(table, func(t *testing.T) {
			t.Parallel()
			b, _ := inFile(t)
			b.has("f1", mailTo)
			b.comes("m1", 9)
			if _, err := b.DB().Exec("PRAGMA legacy_alter_table = ON; PRAGMA foreign_keys = OFF; ALTER TABLE " + table + " RENAME TO zz_away"); err != nil {
				t.Fatal(err)
			}
			if all, err := b.RunsOf("m1"); err == nil {
				t.Errorf("ACT-AC11 without the table %s what happened reads as %+v, want an error", table, all)
			}
		})
	}
}
