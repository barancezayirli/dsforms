package store

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/dbfail"
)

// What happens after a submit is written down with the message, and each step that is on
// then is done once (T32 of phase 4; after-a-submit.md R1, R2, R7, design §2 and E1 to E11).
// The driver is box, in waiting_test.go. Who does the runs is tested in internal/steps.

// has gives a form these steps, from top to bottom, as "email ada@example.com". One with a
// "-" before it is off.
func (b *box) has(form string, list ...string) (ids []string) {
	b.t.Helper()
	for _, one := range list {
		kind, target, _ := strings.Cut(one, " ")
		kind, off := strings.CutPrefix(kind, "-")
		made, err := b.AddStep(Step{FormID: form, Kind: StepKind(kind), On: !off, Target: target})
		b.must(err)
		ids = append(ids, made.ID)
	}
	return ids
}

// listed is the steps of a form, as has takes them.
func (b *box) listed(form string) string {
	b.t.Helper()
	all, err := b.Steps(form)
	b.must(err)
	var out []string
	for i, one := range all {
		if one.ID == "" || one.FormID != form || one.Place != i+1 {
			b.t.Errorf("step %d of %s is %+v; want an id, its form and its place", i+1, form, one)
		}
		off := "-"
		if one.On {
			off = ""
		}
		out = append(out, off+string(one.Kind)+" "+one.Target)
	}
	return strings.Join(out, ", ")
}

// ran is what each step did of a message: its kind, how it stands with why, and its tries.
func (b *box) ran(id string) string {
	b.t.Helper()
	all, err := b.Runs(id)
	b.must(err)
	var out []string
	for _, one := range all {
		if one.ID == "" || one.SubmissionID != id || one.StepID == "" {
			b.t.Errorf("a run of %s is %+v; want its id, its message and its step", id, one)
		}
		is := string(one.Kind) + " " + string(one.State)
		if one.Why != "" {
			is += " " + string(one.Why)
		}
		out = append(out, fmt.Sprint(is, " ", one.Tries))
	}
	return strings.Join(out, ", ")
}

// runOf is the run of one kind of a message that has one of it.
func (b *box) runOf(id string, kind StepKind) Run {
	b.t.Helper()
	all, err := b.Runs(id)
	b.must(err)
	for _, one := range all {
		if one.Kind == kind {
			return one
		}
	}
	b.t.Fatalf("%s has no run of %s: %+v", id, kind, all)
	return Run{}
}

// claims takes one run, and fails unless it can.
func (b *box) claims(id string, kind StepKind) Run {
	b.t.Helper()
	run, sub, mine, err := b.ClaimRun(b.runOf(id, kind).ID, b.now)
	b.must(err)
	if !mine || sub.ID != id {
		b.t.Fatalf("the %s of %s is not to be had: %v, of %q", kind, id, mine, sub.ID)
	}
	return run
}

// due is what is to be done now, as "m1 email".
func (b *box) due() string {
	b.t.Helper()
	var out []string
	for after := 0; ; {
		runs, last, err := b.DueRuns(b.now, after)
		b.must(err)
		for _, one := range runs {
			out = append(out, one.SubmissionID+" "+string(one.Kind))
		}
		if len(runs) == 0 {
			return strings.Join(out, ", ")
		}
		after = last
	}
}

const (
	mailTo, chatTo, hookTo = "email ada@example.com", "slack https://hooks.example/a", "webhook https://crm.example/in"
	threeWait              = "email waits 0, slack waits 0, webhook waits 0"
)

// eachWayIn has m1 let in in each way there is.
func eachWayIn(t *testing.T, do func(t *testing.T, b *box, in func() error)) {
	for name, way := range map[string]struct{ before, in func(b *box) error }{
		"it arrives": {func(*box) error { return nil }, func(b *box) error {
			return second(b.TakeSubmission(b.typed("m1", "f1"), b.limits(9, 9)))
		}},
		"by Not spam": {func(b *box) error { b.spam("m1", 9); return nil }, func(b *box) error {
			return second(b.ReleaseHeld([]string{"m1"}, b.limits(9, 9)))
		}},
		"it is freed": {func(b *box) error { b.comes("m1", 0); return nil }, func(b *box) error {
			return second(b.ReleaseWaiting(b.limits(9, 9)))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b, _ := inFile(t)
			b.must(way.before(b))
			do(t, b, func() error { return way.in(b) })
		})
	}
}

func TestEachStepThatIsOnHasOneRunWhicheverWayAMessageIsLetIn(t *testing.T) { // ACT-R1, E1
	t.Parallel()
	eachWayIn(t, func(t *testing.T, b *box, in func() error) {
		b.has("f1", mailTo, "-discord https://discord.example/off", chatTo, hookTo, "page /thanks")
		b.has("f2", "email other@example.com")
		b.must(in())
		b.want("ACT-R1 its runs", b.ran("m1"), threeWait)
		b.want("ACT-R1 to be done now", b.due(), "m1 email, m1 slack, m1 webhook")
	})
}

func TestAMessageAndItsRunsAreOneWrite(t *testing.T) { // ACT-R1, E1
	t.Parallel()
	eachWayIn(t, func(t *testing.T, b *box, in func() error) {
		b.has("f1", mailTo, chatTo, hookTo)
		if _, err := b.DB().Exec("CREATE TRIGGER zz BEFORE INSERT ON runs WHEN NEW.kind = 'webhook' BEGIN SELECT RAISE(ABORT, 'zz-full'); END"); err != nil {
			t.Fatal(err)
		}
		kept := dbfail.Keep(t, b.DB())
		if err := in(); err == nil || !strings.Contains(err.Error(), "zz-full") {
			t.Errorf("ACT-R1 its third run can't be written, and it says %v; want the reason", err)
		}
		if changed := kept.Changed(); changed != "" {
			t.Errorf("ACT-R1 its third run can't be written, and this is there all the same:\n%s", changed)
		}
	})
}

func TestAMessageThatIsNotLetInHasNoRun(t *testing.T) { // ACT-R1, E2
	t.Parallel()
	b := inMemoryBox(t)
	b.has("f1", mailTo, chatTo)
	b.want("it is held", b.spam("held", 9), Held)
	b.want("it is held, above the allowance", b.spam("hidden", 0), HeldHidden)
	b.want("it waits", b.comes("over", 0), Waits)
	for _, id := range []string{"held", "hidden", "over"} {
		b.want("ACT-R1 the runs of "+id, b.ran(id), "")
	}
	b.want("ACT-R1 to be done now", b.due(), "")
	for name, list := range map[string][]string{"no step": nil, "a page alone": {"page /thanks"}, "one that is off": {"-email ada@example.com"}} {
		b := inMemoryBox(t)
		b.has("f1", list...)
		b.want("it comes", b.comes("m1", 9), InInbox)
		b.want("ACT-R1 with "+name+" its runs", b.ran("m1"), "")
	}
}

// TestNotSpamTwiceAtOnceDoesEachStepOnceAsItIsNow: the steps were others when the message
// came. It is pressed on the message alone and with others that are ticked, by two at once.
func TestNotSpamTwiceAtOnceDoesEachStepOnceAsItIsNow(t *testing.T) { // ACT-AC6, E1, E7
	t.Parallel()
	b, path := inFile(t)
	ids := b.has("f1", "email old@example.com", chatTo, "webhook https://gone.example/in", "-discord https://discord.example/on")
	for _, id := range []string{"m1", "m2", "m3"} {
		b.spam(id, 9)
	}
	b.must(b.SaveStep(Step{ID: ids[0], Kind: StepEmail, On: true, Target: "new@example.com"}))
	b.must(b.SaveStep(Step{ID: ids[1], Kind: StepSlack, On: false, Target: "https://hooks.example/a"}))
	b.must(b.RemoveStep(ids[2]))
	b.must(b.SaveStep(Step{ID: ids[3], Kind: StepDiscord, On: true, Target: "https://discord.example/on"}))
	b.has("f1", hookTo)
	press := func(ids ...string) func(*Store) error {
		return func(s *Store) error { return second(s.ReleaseHeld(ids, b.limits(99, 99))) }
	}
	another := func() *Store { return openWork(t, path) }
	for _, err := range dbfail.Together(t, b.Store, another, press("m1"), press("m1", "m2", "m3"), press("m1"), press("m3", "m2")) {
		b.must(err)
	}
	for _, id := range []string{"m1", "m2", "m3"} {
		b.want("ACT-AC6 the runs of "+id, b.ran(id), "email waits 0, discord waits 0, webhook waits 0")
		b.want("ACT-AC6 its email goes to", b.claims(id, StepEmail).Target, "new@example.com")
	}
}

// TestWhatWaitedIsFreedOnce: three weeks later, by the night and by a change of the plan at one
// moment. The steps are those of that day.
func TestWhatWaitedIsFreedOnce(t *testing.T) { // ACT-AC7, E1, E7
	t.Parallel()
	b, path := inFile(t)
	was := b.has("f1", "slack https://hooks.example/before")
	b.want("it comes in a full month", b.comes("m1", 0), Waits)
	b.want("ACT-AC7 while it waits its runs are", b.ran("m1"), "")
	b.now = b.now.AddDate(0, 0, 21)
	b.must(b.RemoveStep(was[0]))
	b.has("f1", mailTo, hookTo)
	frees := func(s *Store) error { return second(s.ReleaseWaiting(b.limits(99, 99))) }
	for _, err := range dbfail.Together(t, b.Store, func() *Store { return openWork(t, path) }, frees, frees) {
		b.must(err)
	}
	b.want("ACT-AC7 its runs", b.ran("m1"), "email waits 0, webhook waits 0")
	b.want("ACT-AC7 to be done now", b.due(), "m1 email, m1 webhook")
}

// TestSpamAndBackFiveTimes: only what waits goes on, with the tries it had. A step that was
// added since does nothing for it.
func TestSpamAndBackFiveTimes(t *testing.T) { // ACT-AC6, E9, E10
	t.Parallel()
	b := inMemoryBox(t)
	b.has("f1", mailTo, chatTo, hookTo, "discord https://discord.example/a")
	b.comes("m1", 9)
	b.must(b.RunDone(b.claims("m1", StepEmail).ID, "Sent", b.now))
	b.must(b.RunFailed(b.claims("m1", StepSlack).ID, "", "It did not answer", b.now, b.now.Add(time.Minute)))
	b.must(b.RunFailed(b.claims("m1", StepWebhook).ID, WhyRefused, "It is gone", b.now, time.Time{}))
	b.must(b.RunLeftOut(b.claims("m1", StepDiscord).ID, WhyPlan, "Not in your plan", b.now))
	const is = "email done 1, slack %s 1, webhook failed refused 1, discord left_out plan 1"
	b.want("ACT-AC6 before", b.ran("m1"), fmt.Sprintf(is, "waits"))
	for round := range 5 {
		b.later()
		b.must(second(b.HoldByHand("m1", "ada", b.limits(99, 99))))
		b.want(fmt.Sprintf("ACT-AC6 marked for the %d. time", round+1), b.ran("m1"), fmt.Sprintf(is, "left_out spam"))
		b.want("ACT-AC6 to be done while it is spam", b.due(), "")
		if round == 2 {
			b.has("f1", "email added@example.com")
		}
		b.later()
		b.release(99, "m1")
		b.want(fmt.Sprintf("ACT-AC6 restored for the %d. time", round+1), b.ran("m1"), fmt.Sprintf(is, "waits"))
	}
	b.later()
	b.want("ACT-AC6 to be done after all", b.due(), "m1 slack")
	b.want("ACT-AC6 it is the try after the first", b.claims("m1", StepSlack).Tries, 2)
	b.must(b.RunDone(b.runOf("m1", StepSlack).ID, "Sent", b.now))
	b.must(second(b.HoldByHand("m1", "ada", b.limits(99, 99))))
	b.release(99, "m1")
	b.want("ACT-AC6 once all ended", b.ran("m1"), "email done 1, slack done 2, webhook failed refused 1, discord left_out plan 1")
	b.want("ACT-AC6 to be done then", b.due(), "")
}

// TestAMessageIsMarkedWhileAStepIsUnderWay: a step that is under way ends, and what came of it
// is noted as it was.
func TestAMessageIsMarkedWhileAStepIsUnderWay(t *testing.T) { // ACT-AC6, E7, E10, E11
	t.Parallel()
	works := func(b *box, id string) error { return b.RunDone(id, "Sent", b.now) }
	fails := func(b *box, id string) error {
		return b.RunFailed(id, "", "It did not answer", b.now, b.now.Add(time.Minute))
	}
	refused := func(b *box, id string) error { return b.RunFailed(id, WhyRefused, "It is gone", b.now, time.Time{}) }
	for name, tc := range map[string]struct {
		ends           func(b *box, id string) error
		spam, restored string
	}{
		"it worked":               {works, "email done 1", "email done 1"},
		"it failed":               {fails, "email left_out spam 1", "email waits 1"},
		"it failed for good":      {refused, "email left_out spam 1", "email waits 1"},
		"its claim is given back": {func(b *box, id string) error { return b.RunPutBack(id, time.Time{}) }, "email left_out spam 0", "email waits 0"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := inMemoryBox(t)
			b.has("f1", mailTo)
			b.comes("m1", 9)
			run := b.claims("m1", StepEmail)
			b.must(second(b.HoldByHand("m1", "ada", b.limits(99, 99))))
			b.must(tc.ends(b, run.ID))
			b.want("ACT-AC6 ended while it is spam", b.ran("m1"), tc.spam)
			b.release(99, "m1")
			b.want("ACT-AC6 restored", b.ran("m1"), tc.restored)
		})
	}
	t.Run("restored while it is still under way", func(t *testing.T) {
		t.Parallel()
		b := inMemoryBox(t)
		b.has("f1", mailTo)
		b.comes("m1", 9)
		run := b.claims("m1", StepEmail)
		b.must(second(b.HoldByHand("m1", "ada", b.limits(99, 99))))
		b.release(99, "m1")
		if _, _, mine, err := b.ClaimRun(run.ID, b.later()); mine || err != nil {
			t.Errorf("ACT-AC6 a second worker has it: %v, %v; it would go out twice", mine, err)
		}
		b.must(works(b, run.ID))
		b.now = b.now.Add(time.Hour)
		b.want("ACT-AC6 to be done afterwards", b.due(), "")
		b.want("ACT-AC6 its run", b.ran("m1"), "email done 1")
	})
	for name, gone := range map[string]func(b *box) error{
		"its message is deleted": func(b *box) error { return b.DeleteSubmission("m1") },
		"its form is deleted":    func(b *box) error { return b.DeleteForm("f1") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := inMemoryBox(t)
			b.has("f1", mailTo, chatTo)
			b.comes("m1", 9)
			run := b.claims("m1", StepEmail)
			b.must(gone(b))
			for what, err := range map[string]error{
				"done": works(b, run.ID), "failed": fails(b, run.ID), "left out": b.RunLeftOut(run.ID, WhyPlan, "", b.now),
				"given back": b.RunPutBack(run.ID, time.Time{}),
			} {
				if err != nil {
					t.Errorf("ACT-AC6 noted as %s it says %v; want no error", what, err)
				}
			}
			var left int
			b.must(b.DB().QueryRow("SELECT count(*) FROM runs").Scan(&left))
			b.want("ACT-AC6 runs that are left", left, 0)
		})
	}
}

// TestOneWorkerHasARun: a claim counts as a try, lasts ten minutes, and is one worker's alone.
func TestOneWorkerHasARun(t *testing.T) { // ACT-AC14, E5, E7
	t.Parallel()
	b, path := inFile(t)
	b.has("f1", mailTo, chatTo)
	b.comes("m1", 9)
	id := b.runOf("m1", StepEmail).ID
	var had [3]bool
	var asks []func(*Store) error
	for n := range had {
		asks = append(asks, func(s *Store) (err error) { _, _, had[n], err = s.ClaimRun(id, b.now); return err })
	}
	for _, err := range dbfail.Together(t, b.Store, func() *Store { return openWork(t, path) }, asks...) {
		b.must(err)
	}
	workers := 0
	for _, mine := range had {
		if mine {
			workers++
		}
	}
	b.want("ACT-AC14 workers that have it", workers, 1)
	b.want("ACT-AC14 to be done by another", b.due(), "m1 slack")
	b.want("ACT-AC14 its tries", b.runOf("m1", StepEmail).Tries, 1)
	began := b.now
	b.now = began.Add(10*time.Minute - time.Second)
	b.want("ACT-AC14 just before the claim ends", b.due(), "m1 slack")
	b.now = began.Add(10*time.Minute + time.Second)
	b.want("ACT-AC14 once it ended", b.due(), "m1 email, m1 slack")
	b.want("ACT-AC14 its tries when it is taken up", b.claims("m1", StepEmail).Tries, 2)

	b.must(b.RunPutBack(id, time.Time{}))
	b.want("ACT-AC14 given back it is due at once, and that was no try", b.due()+" / "+b.ran("m1"), "m1 email, m1 slack / email waits 1, slack waits 0")
	b.must(b.RunFailed(b.claims("m1", StepEmail).ID, "", "It did not answer", b.now, b.now.Add(10*time.Minute)))
	b.now = b.now.Add(10*time.Minute - time.Second)
	b.want("E4 before its time", b.due(), "m1 slack")
	if _, _, mine, err := b.ClaimRun(id, b.now); mine || err != nil {
		t.Errorf("E4 before its time it is to be had: %v, %v", mine, err)
	}
	at, waits, err := b.NextRun()
	b.must(err)
	if !waits || at.After(b.now) {
		t.Errorf("E58 the next is due at %v (%v); slack is due since %v", at, waits, began)
	}
	b.must(b.RunDone(b.claims("m1", StepSlack).ID, "Sent", b.now))
	at, _, err = b.NextRun()
	b.must(err)
	b.want("E58 the next is due at", at.UTC(), b.now.Add(time.Second).UTC())
	b.now = b.now.Add(time.Second)
	b.want("E4 at its time", b.due(), "m1 email")
	b.must(b.RunDone(b.claims("m1", StepEmail).ID, "Sent", b.now))
	if at, waits, err := b.NextRun(); waits || err != nil {
		t.Errorf("E58 with none that waits the next is due at %v, %v", at, err)
	}
}

// TestAStepIsChangedWhileARunWaits: the run does what the step says now, and one whose step is
// off or gone is left out for good.
func TestAStepIsChangedWhileARunWaits(t *testing.T) { // ACT-R4, E8
	t.Parallel()
	saves := func(kind StepKind, on bool, target string) func(b *box, id string) error {
		return func(b *box, id string) error { return b.SaveStep(Step{ID: id, Kind: kind, On: on, Target: target}) }
	}
	for name, tc := range map[string]struct {
		change func(b *box, id string) error
		sent   string // the kind and the target it is done with, "" for not at all
		ran    string
	}{
		"nothing changed":     {saves(StepSlack, true, "https://hooks.example/a"), "slack https://hooks.example/a", "slack waits 1"},
		"another address":     {saves(StepSlack, true, "https://hooks.example/b"), "slack https://hooks.example/b", "slack waits 1"},
		"Slack made Discord":  {saves(StepDiscord, true, "https://discord.example/a"), "discord https://discord.example/a", "discord waits 1"},
		"moved":               {func(b *box, id string) error { return b.MoveStep(id, 1) }, "slack https://hooks.example/a", "slack waits 1"},
		"switched off":        {saves(StepSlack, false, "https://hooks.example/a"), "", "slack left_out off 0"},
		"removed":             {func(b *box, id string) error { return b.RemoveStep(id) }, "", "slack left_out removed 0"},
		"another one removed": {func(b *box, _ string) error { all, err := b.Steps("f1"); b.must(err); return b.RemoveStep(all[0].ID) }, "slack https://hooks.example/a", "slack waits 1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := inMemoryBox(t)
			ids := b.has("f1", "-email ada@example.com", chatTo)
			b.comes("m1", 9)
			b.must(tc.change(b, ids[1]))
			all, err := b.Runs("m1")
			b.must(err)
			run, _, mine, err := b.ClaimRun(all[0].ID, b.now)
			b.must(err)
			sent := ""
			if mine {
				sent = string(run.Kind) + " " + run.Target
			}
			b.want("ACT-R4 it is done with", sent, tc.sent)
			all, err = b.Runs("m1")
			b.must(err)
			// Whoever has it writes down what it is now (review H2 of T35), so that the page says where it went.
			b.want("ACT-R4 how it stands", b.ran("m1"), tc.ran)
			if tc.sent == "" {
				b.want("ACT-R4 to be done later", b.due(), "")
			}
		})
	}
}

// TestAgainIsOneTry: of the one that failed, once, however often it is pressed.
func TestAgainIsOneTry(t *testing.T) { // ACT-R7, E7, E59
	t.Parallel()
	b, path := inFile(t)
	b.has("f1", mailTo, chatTo, hookTo)
	b.comes("m1", 9)
	b.must(b.RunDone(b.claims("m1", StepEmail).ID, "Sent", b.now))
	b.must(b.RunFailed(b.claims("m1", StepSlack).ID, WhyRefused, "It is gone", b.now, time.Time{}))
	b.must(b.RunFailed(b.claims("m1", StepWebhook).ID, WhyRefused, "It is gone", b.now, time.Time{}))
	for _, kind := range []StepKind{StepEmail} {
		if mine, err := b.AgainRun(b.runOf("m1", kind).ID, b.now); mine || err != nil {
			t.Errorf("ACT-R7 one that is done is tried again: %v, %v", mine, err)
		}
	}
	id := b.runOf("m1", StepSlack).ID
	var had [2]bool
	var asks []func(*Store) error
	for n := range had {
		asks = append(asks, func(s *Store) (err error) { had[n], err = s.AgainRun(id, b.now); return err })
	}
	for _, err := range dbfail.Together(t, b.Store, func() *Store { return openWork(t, path) }, asks...) {
		b.must(err)
	}
	if had[0] == had[1] {
		t.Errorf("E7 two presses at once are answered with %v; want one of them to have it", had)
	}
	b.want("ACT-R7 to be done now", b.due(), "m1 slack")
	b.want("ACT-R7 the others", strings.Join([]string{string(b.runOf("m1", StepEmail).State), string(b.runOf("m1", StepWebhook).State)}, " "), "done failed")
}

// TestAgainIsRefusedInTheOneWrite (review H1 of T35): of a step that is off or gone and of a message that is held
// nothing is noted, so the reason and the time of the last try stay, also where that changed since it was read.
func TestAgainIsRefusedInTheOneWrite(t *testing.T) { // ACT-R7, ACT-AC13, E8, E10
	t.Parallel()
	for name, tc := range map[string]struct {
		change func(b *box, step string) error
		mine   bool
	}{
		"nothing changed": {func(*box, string) error { return nil }, true},
		"another address": {func(b *box, id string) error {
			return b.SaveStep(Step{ID: id, Kind: StepSlack, On: true, Target: "https://hooks.example/b"})
		}, true},
		"switched off": {func(b *box, id string) error {
			return b.SaveStep(Step{ID: id, Kind: StepSlack, Target: "https://hooks.example/a"})
		}, false},
		"removed":             {func(b *box, id string) error { return b.RemoveStep(id) }, false},
		"the message is spam": {func(b *box, _ string) error { return second(b.HoldByHand("m1", "admin", b.limits(9, 9))) }, false},
		"the message is gone": {func(b *box, _ string) error { return b.DeleteSubmission("m1") }, false},
		"off, and on it again": {func(b *box, id string) error {
			b.must(b.SaveStep(Step{ID: id, Kind: StepSlack, Target: "x"}))
			return b.SaveStep(Step{ID: id, Kind: StepSlack, On: true, Target: "https://hooks.example/a"})
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := inMemoryBox(t)
			steps := b.has("f1", mailTo, chatTo)
			b.comes("m1", 9)
			id := b.runOf("m1", StepSlack).ID
			b.must(b.RunFailed(b.claims("m1", StepSlack).ID, WhyRefused, "It is gone", b.now, time.Time{}))
			b.must(tc.change(b, steps[1]))
			is := func() string {
				all, err := b.Runs("m1")
				b.must(err)
				return fmt.Sprintf("%+v", all)
			}
			before := is()
			b.now = b.now.Add(time.Hour)
			mine, err := b.AgainRun(id, b.now)
			b.must(err)
			b.want("ACT-R7 it is tried again", mine, tc.mine)
			if now := is(); !tc.mine && now != before {
				t.Errorf("ACT-R7 refused, the runs were %s and are %s", before, now)
			}
		})
	}
}

// TestAStepIsOfItsFormAlone: what is done to one form's list changes no other's, and a step or a
// run that is not there is said to be none.
func TestAStepIsOfItsFormAlone(t *testing.T) { // ACT-R1, ACT-R4
	t.Parallel()
	b := inMemoryBox(t)
	mine := b.has("f1", mailTo, chatTo, hookTo)
	b.has("f2", "email '); DROP TABLE steps; --", "page /thanks")
	b.must(b.MoveStep(mine[2], 1))
	b.must(b.SaveStep(Step{ID: mine[0], FormID: "f2", Kind: StepEmail, On: false, Target: "x@example.com"}))
	b.must(b.RemoveStep(mine[1]))
	b.want("ACT-R1 the first form's", b.listed("f1"), hookTo+", -email x@example.com")
	b.want("ACT-R1 the other form's", b.listed("f2"), "email '); DROP TABLE steps; --, page /thanks")
	all, err := b.Steps("f1")
	b.must(err)
	b.want("ACT-R4 a step keeps its id", all[0].ID+" "+all[1].ID, mine[2]+" "+mine[0])
	for what, err := range map[string]error{
		"saving": b.SaveStep(Step{ID: "zz", Kind: StepEmail}), "moving": b.MoveStep("zz", 1), "removing": b.RemoveStep("zz"),
	} {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("%s a step that is not there says %v, want ErrNotFound", what, err)
		}
	}
	b.comes("m1", 9)
	b.must(b.DeleteForm("f1"))
	var left int
	b.must(b.DB().QueryRow("SELECT (SELECT count(*) FROM steps WHERE form_id = 'f1') + (SELECT count(*) FROM runs)").Scan(&left))
	b.want("E11 left of a form that is gone", left, 0)
}

// TestAskedWhatIsDueItReadsNoMessage: there can be thousands, and a message is as long as a
// visitor made it. One that can't be read keeps no other from being done.
func TestAskedWhatIsDueItReadsNoMessage(t *testing.T) { // ACT-AC14, ORG-AC20, E15
	t.Parallel()
	b, path := inFile(t)
	b.has("f1", mailTo)
	for _, id := range []string{"m1", "m2", "m3"} {
		b.later()
		b.comes(id, 9)
	}
	if _, err := b.DB().Exec("UPDATE submissions SET created_at = 'zz', data = 'zz' WHERE id = 'm2'"); err != nil {
		t.Fatal(err)
	}
	w, asks := b.working(path)
	w.want("E15 due with one that can't be read", w.due(), "m1 email, m2 email, m3 email")
	if len(asks.asked) == 0 {
		t.Fatal("it asked nothing, so this tests nothing")
	}
	for _, q := range asks.asked {
		if strings.Contains(q.text, "submissions") {
			t.Errorf("ORG-AC20 asked what is due it reads the messages: %s", q.text)
		}
	}
	for _, id := range []string{"m1", "m3"} {
		b.claims(id, StepEmail)
	}
}

// TestWhatIsOverIsNotOwedToAVersionOfBefore: whoever goes back to the version they had opens the
// same data, and that one tells what the two columns of a message say is still to be told.
func TestWhatIsOverIsNotOwedToAVersionOfBefore(t *testing.T) { // T32, ACT-AC8, ORG-AC20, docs/upgrading.md
	t.Parallel()
	owed := func(b *box) string {
		sub, err := b.GetSubmission("m1")
		b.must(err)
		return fmt.Sprintf("email %v, chat %v", !sub.Notified, sub.ChatOwed)
	}
	for name, ends := range map[string]func(b *box, id string) error{
		"it was sent":       func(b *box, id string) error { return b.RunDone(id, "Sent", b.now) },
		"it is given up":    func(b *box, id string) error { return b.RunFailed(id, WhyTries, "No answer", b.now, time.Time{}) },
		"it was left out":   func(b *box, id string) error { return b.RunLeftOut(id, WhyPlan, "Not in your plan", b.now) },
		"it is tried again": nil,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := inMemoryBox(t)
			b.has("f1", mailTo, chatTo)
			b.spam("m1", 9)
			b.release(9, "m1")
			b.want("ORG-AC20 to be told of one that was given back", owed(b), "email true, chat true")
			if ends == nil {
				ends = func(b *box, id string) error { return b.RunFailed(id, "", "No answer", b.now, b.now.Add(time.Minute)) }
			}
			b.must(ends(b, b.claims("m1", StepEmail).ID))
			still := name == "it is tried again"
			b.want("ORG-AC20 once that is so of the email", owed(b), fmt.Sprintf("email %v, chat true", still))
			b.must(ends(b, b.claims("m1", StepSlack).ID))
			b.want("ORG-AC20 once that is so of both", owed(b), fmt.Sprintf("email %v, chat %v", still, still))
		})
	}
}

// TestWhatIsPutBackLeavesAPauseAsItIs: nothing was asked, so the other program still wants its pause until
// then, and still since then. Of a run that it never put off the moment is the one that is given.
func TestWhatIsPutBackLeavesAPauseAsItIs(t *testing.T) { // ACT-AC20, ACT-R10, E17, M2 of the end of phase 4
	t.Parallel()
	b := inMemoryBox(t)
	b.has("f1", mailTo, chatTo)
	b.comes("m1", 9)
	const row = "SELECT why || ', since ' || ended_at || ', until ' || not_before || ', ' || tries || ' tries, claimed ' || claimed_until FROM runs WHERE id = ?"
	is := func(id string) (all string) {
		t.Helper()
		b.must(b.DB().QueryRow(row, id).Scan(&all))
		return all
	}
	paused, never := b.claims("m1", StepEmail).ID, b.claims("m1", StepSlack).ID
	b.must(b.RunFailed(paused, WhyPutOff, "", b.now, b.now.Add(10*time.Minute)))
	was := is(paused)
	b.now = b.now.Add(11 * time.Minute)
	b.claims("m1", StepEmail)
	b.must(b.RunPutBack(paused, time.Time{}))
	b.want("E17 the pause", is(paused), was)

	at := b.now.Add(3 * time.Minute)
	b.must(b.RunPutBack(never, at))
	b.want("ACT-AC14 one that was never put off", is(never), ", since , until "+dbconn.Timestamp(at)+", 0 tries, claimed ")
}
