package steps_test

import (
	"context"
	"errors"
	"fmt"
	"net/textproto"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Who does what happens after a submit (T32 of phase 4; after-a-submit.md R2 and R7, design E3
// to E7, E12, E13). A real store, others who answer as a test says, and a clock of the test's
// own: five tries over seven hours take no time. That a killed program loses nothing, on the
// files it leaves, is in internal/hosted/steps_killed_test.go.

// bench is the driver: a data file, those who do each kind, and one program at a time.
type bench struct {
	t *testing.T
	*store.Store
	began time.Time

	mu    sync.Mutex
	calls []call
	says  func(ctx context.Context, c call) steps.Outcome // nil is Done

	*steps.Runner // of the program that runs now
	ahead         atomic.Int64
	writing       atomic.Int64 // until when another program has the turn to write
	refusing      atomic.Int64 // until when each write fails at once
	refused       atomic.Int64 // writes that did
	kill          func()       // ends that program as a power cut does
	stop          context.CancelFunc
}

// call is one try, as whoever does the step sees it.
type call struct {
	at      time.Duration // since the test began, in whole seconds
	kind    string
	target  string
	message string
	form    string
	run     string
	nth     int // of this step of this message, from 1
}

type doer struct {
	b    *bench
	kind string
}

func (d doer) Do(ctx context.Context, run store.Run, m steps.Message) steps.Outcome {
	d.b.mu.Lock()
	c := call{time.Since(d.b.began).Round(time.Second), d.kind, run.Target, m.ID, m.Form.ID, run.ID, 1}
	for _, one := range d.b.calls {
		if one.run == c.run {
			c.nth++
		}
	}
	d.b.calls = append(d.b.calls, c)
	says := d.b.says
	d.b.mu.Unlock()
	if says == nil {
		return steps.Outcome{Is: steps.Done, Said: "Sent"}
	}
	return says(ctx, c)
}

// mortal is the data for a program that may be killed: from then on it writes nothing. While
// another has the turn to write, each write waits as long as the program has one wait, and fails.
type mortal struct {
	*store.Store
	dead    *atomic.Bool
	writing *atomic.Int64
	b       *bench
}

// aWait is how long a write waits for its turn.
const aWait = 30 * time.Second

var errBusy = errors.New("the database is busy with another write")

var errRefused = errors.New("the disk is full")

var errKilled = errors.New("the program is no more")

func (m mortal) ClaimRun(id string, now time.Time) (store.Run, store.Submission, bool, error) {
	if m.dead.Load() {
		return store.Run{}, store.Submission{}, false, errKilled
	}
	return m.Store.ClaimRun(id, now)
}

func (m mortal) alive(do func() error) error {
	if time.Now().UnixNano() < m.b.refusing.Load() {
		m.b.refused.Add(1)
		return errRefused
	}
	if left := time.Until(time.Unix(0, m.writing.Load())); left > 0 {
		time.Sleep(min(left, aWait))
		if left > aWait {
			return errBusy
		}
	}
	if m.dead.Load() {
		return errKilled
	}
	return do()
}

func (m mortal) RunDone(id, said string, now time.Time) error {
	return m.alive(func() error { return m.Store.RunDone(id, said, now) })
}

func (m mortal) RunFailed(id string, why store.Why, said string, now, again time.Time) error {
	return m.alive(func() error { return m.Store.RunFailed(id, why, said, now, again) })
}

func (m mortal) RunLeftOut(id string, why store.Why, said string, now time.Time) error {
	return m.alive(func() error { return m.Store.RunLeftOut(id, why, said, now) })
}

func (m mortal) RunPutBack(id string, notBefore time.Time) error {
	return m.alive(func() error { return m.Store.RunPutBack(id, notBefore) })
}

const (
	mailTo, chatTo, hookTo = "email ada@example.com", "slack https://hooks.example/a", "webhook https://crm.example/in"
)

// atTheBench runs a test on a clock that goes on only where everybody waits.
func atTheBench(t *testing.T, do func(t *testing.T, b *bench)) {
	t.Helper()
	now := time.Now()
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(now)) // SQLite has the clock of outside
		s, err := store.OpenWork(":memory:")
		if err != nil {
			t.Fatal(err)
		}
		b := &bench{t: t, Store: s, began: time.Now()}
		b.starts()
		defer func() {
			b.stop()
			b.Work.Stop()
			support.Passes(time.Hour) // what hangs has ended by then
			s.Close()
		}()
		do(t, b)
	})
}

// starts is a start of the program, after the one before ended.
func (b *bench) starts() {
	dead := new(atomic.Bool)
	until, stop := context.WithCancel(context.Background())
	do := map[string]steps.Doer{}
	for _, kind := range []string{"email", "slack", "discord", "webhook", "waitlist", "freebie"} {
		do[kind] = doer{b, kind}
	}
	b.Runner = &steps.Runner{Do: do, Data: mortal{b.Store, dead, &b.writing, b}, Work: new(underway.Work), Now: b.now, Until: until}
	b.kill, b.stop = func() { dead.Store(true); stop() }, stop
}

// now is the clock of the program, which can be wrong.
func (b *bench) now() time.Time { return time.Now().Add(time.Duration(b.ahead.Load())).UTC() }

func (b *bench) must(err error) {
	b.t.Helper()
	if err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) is(what string, got, want any) {
	b.t.Helper()
	if g, w := fmt.Sprint(got), fmt.Sprint(want); g != w {
		b.t.Errorf("%s: %s, want %s", what, g, w)
	}
}

// has makes a form with these steps, from top to bottom, as "email ada@example.com".
func (b *bench) has(form string, list ...string) (ids []string) {
	b.t.Helper()
	b.must(b.CreateForm(store.Form{ID: form, Name: "Form " + form}))
	for _, one := range list {
		kind, target, _ := strings.Cut(one, " ")
		made, err := b.AddStep(store.Step{FormID: form, Kind: store.StepKind(kind), On: true, Target: target})
		b.must(err)
		ids = append(ids, made.ID)
	}
	return ids
}

// comes stores messages that are let in, and does nothing with them yet.
func (b *bench) comes(form string, ids ...string) {
	b.t.Helper()
	for _, id := range ids {
		_, err := b.TakeSubmission(store.Submission{ID: id, FormID: form, RawData: `{"message":"zz-word"}`, CreatedAt: b.now()}, store.NoLimit())
		b.must(err)
	}
}

// passes lets time go by, in which the program looks for what is due every so often, as it does.
func (b *bench) passes(d time.Duration) {
	b.t.Helper()
	b.passesBy(d, 20*time.Second)
}

func (b *bench) passesBy(d, often time.Duration) {
	b.t.Helper()
	for end := time.Now().Add(d); time.Now().Before(end); {
		b.must(b.Due(b.now()))
		support.Passes(often)
	}
}

// answers is what each try gets from now on.
func (b *bench) answers(says func(ctx context.Context, c call) steps.Outcome) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.says = says
}

// told is each try until now, as it began: "0s email, 10s slack".
func (b *bench) told(of ...string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []string
	for _, c := range b.calls {
		if len(of) == 0 || slices.Contains(of, c.message) || slices.Contains(of, c.kind) {
			out = append(out, fmt.Sprint(c.at, " ", c.kind))
		}
	}
	return strings.Join(out, ", ")
}

// ran is how the steps of a message stand, with why and how many tries.
func (b *bench) ran(id string) string {
	b.t.Helper()
	all, err := b.Runs(id)
	b.must(err)
	var out []string
	for _, one := range all {
		is := string(one.Kind) + " " + string(one.State)
		if one.Why != "" {
			is += " " + string(one.Why)
		}
		out = append(out, fmt.Sprint(is, " ", one.Tries))
	}
	return strings.Join(out, ", ")
}

// hangs is somebody who never answers, until the try's own time is up.
func hangs(ctx context.Context) steps.Outcome {
	<-ctx.Done()
	return steps.Outcome{Is: steps.Failed, Said: "It did not answer in time"}
}

func away(call) steps.Outcome { return steps.Outcome{Is: steps.Failed, Said: "It did not answer"} }

var done = steps.Outcome{Is: steps.Done, Said: "Sent"}

// TestOneAfterAnotherAndNoneWaitsForOneThatHangs: from top to bottom, the next once the one
// before has ended, or ten seconds after it began.
func TestOneAfterAnotherAndNoneWaitsForOneThatHangs(t *testing.T) { // ACT-AC5, ACT-R1, ACT-R2, E3
	t.Parallel()
	takes := func(d time.Duration) func(context.Context) steps.Outcome {
		return func(ctx context.Context) steps.Outcome { time.Sleep(d); return done }
	}
	fails := func(context.Context) steps.Outcome { return away(call{}) }
	refuses := func(context.Context) steps.Outcome { return steps.Outcome{Is: steps.Refused, Said: "It is gone"} }
	breaks := func(context.Context) steps.Outcome { panic("zz-broken") }
	for name, tc := range map[string]struct {
		email, slack func(context.Context) steps.Outcome
		told, ran    string
	}{
		"each answers at once":       {takes(0), takes(0), "0s email, 0s slack, 0s webhook", "email done 1, slack done 1, webhook done 1"},
		"the first takes a while":    {takes(4 * time.Second), takes(3 * time.Second), "0s email, 4s slack, 7s webhook", "email done 1, slack done 1, webhook done 1"},
		"the first takes far longer": {takes(30 * time.Second), takes(0), "0s email, 10s slack, 10s webhook", "email done 1, slack done 1, webhook done 1"},
		"the first never answers":    {hangs, takes(0), "0s email, 10s slack, 10s webhook", "email waits 1, slack done 1, webhook done 1"},
		"the first two never answer": {hangs, hangs, "0s email, 10s slack, 20s webhook", "email waits 1, slack waits 1, webhook done 1"},
		"the first fails":            {fails, takes(0), "0s email, 0s slack, 0s webhook", "email waits 1, slack done 1, webhook done 1"},
		"the first fails for good":   {refuses, takes(0), "0s email, 0s slack, 0s webhook", "email failed refused 1, slack done 1, webhook done 1"},
		"the first breaks":           {breaks, takes(0), "0s email, 0s slack, 0s webhook", "email waits 1, slack done 1, webhook done 1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			atTheBench(t, func(t *testing.T, b *bench) {
				b.has("f1", mailTo, chatTo, hookTo)
				b.comes("f1", "m1")
				b.answers(func(ctx context.Context, c call) steps.Outcome {
					switch c.kind {
					case "email":
						return tc.email(ctx)
					case "slack":
						return tc.slack(ctx)
					}
					return done
				})
				b.Message("m1")
				b.is("ACT-R2 whoever let it in waited", time.Since(b.began).Round(time.Second), time.Duration(0))
				support.Passes(9 * time.Minute) // nobody looks for what is due, so each is tried once
				b.is("ACT-AC5 they began", b.told(), tc.told)
				b.is("ACT-AC5 each counts as one try", b.ran("m1"), tc.ran)
			})
		})
	}
}

// TestInOneLookNoNoticeWaitsForAnotherMessage: several are due together, and the mail server hangs at the
// first until the test lets go. Only those that put somebody on a waitlist go one after another
// (step_waitlist_stays_off_test.go), as the numbers on it are given in that order.
func TestInOneLookNoNoticeWaitsForAnotherMessage(t *testing.T) { // ACT-R2, ACT-R1, E4, E5
	t.Parallel()
	others := []string{"m2", "m3", "m4"}
	for first, step := range map[string]string{"a notice": mailTo, "a confirmation": "waitlist w1"} {
		for since, tries := range map[string]int{"a stop": 1, "a mail server that was away": 2} {
			t.Run(first+" hangs, after "+since, func(t *testing.T) {
				t.Parallel()
				atTheBench(t, func(t *testing.T, b *bench) {
					b.has("f1", step)
					b.has("f2", mailTo)
					b.comes("f1", "m1")
					b.comes("f2", others...)
					if tries == 2 {
						b.answers(func(_ context.Context, c call) steps.Outcome { return away(c) })
						for _, id := range append([]string{"m1"}, others...) {
							b.Message(id)
						}
						support.Passes(2 * time.Minute)
					}
					letsGo := make(chan struct{})
					b.answers(func(ctx context.Context, c call) steps.Outcome {
						if c.message == "m1" {
							select {
							case <-letsGo:
							case <-ctx.Done():
								return hangs(ctx)
							}
						}
						return done
					})
					b.must(b.Due(b.now()))
					support.Passes(5 * time.Second)
					kind, _, _ := strings.Cut(step, " ")
					b.is("the first, at which the mail server hangs,", b.ran("m1"), fmt.Sprint(kind, " waits ", tries))
					for _, id := range others {
						b.is("ACT-R2 meanwhile the notice of "+id, b.ran(id), fmt.Sprint("email done ", tries))
					}
					close(letsGo)
					support.Passes(5 * time.Second)
					b.is("ACT-R1 once it answers, the first", b.ran("m1"), fmt.Sprint(kind, " done ", tries))
				})
			})
		}
	}
}

// TestManyOfOneFormHoldUpNoOther: their address never answers.
func TestManyOfOneFormHoldUpNoOther(t *testing.T) { // ACT-R2
	t.Parallel()
	atTheBench(t, func(t *testing.T, b *bench) {
		b.has("f1", "webhook https://dead.example/in")
		b.has("f2", mailTo)
		for n := range 200 {
			b.comes("f1", fmt.Sprintf("m%03d", n))
		}
		b.comes("f2", "z1")
		b.answers(func(ctx context.Context, c call) steps.Outcome {
			if c.form == "f1" {
				return hangs(ctx)
			}
			return done
		})
		b.must(b.Due(b.now()))
		support.Passes(5 * time.Second)
		b.is("ACT-R2 of the other form", b.ran("z1"), "email done 1")
		b.passes(6 * time.Hour)
		b.mu.Lock()
		tried := map[string]bool{}
		for _, c := range b.calls {
			tried[c.message] = true
		}
		b.mu.Unlock()
		b.is("ACT-R1 messages that were tried", len(tried), 201)
	})
}

// TestHowOftenAStepIsTried: after 1 minute, 10 minutes, 1 hour and 6 hours. What it says at the
// end is there to be read.
func TestHowOftenAStepIsTried(t *testing.T) { // ACT-AC12, ACT-R7, E4
	t.Parallel()
	awayFor := func(d time.Duration) func(call) steps.Outcome {
		return func(c call) steps.Outcome {
			if c.at < d {
				return away(c)
			}
			return done
		}
	}
	for name, tc := range map[string]struct {
		says func(call) steps.Outcome
		told string
		ran  string
	}{
		"away for ten minutes": {awayFor(10 * time.Minute), "0s email, 1m0s email, 11m0s email", "email done 3, slack done 1"},
		"away for eight hours": {awayFor(8 * time.Hour), "0s email, 1m0s email, 11m0s email, 1h11m0s email, 7h11m0s email", "email failed tries 5, slack done 1"},
		"no try will change it": {func(call) steps.Outcome { return steps.Outcome{Is: steps.Refused, Said: "No such address"} },
			"0s email", "email failed refused 1, slack done 1"},
		"gone at the second try": {func(c call) steps.Outcome {
			if c.nth == 1 {
				return away(c)
			}
			return steps.Outcome{Is: steps.Refused, Said: "No such address"}
		}, "0s email, 1m0s email", "email failed refused 2, slack done 1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			atTheBench(t, func(t *testing.T, b *bench) {
				b.has("f1", mailTo, chatTo)
				b.comes("f1", "m1")
				b.answers(func(_ context.Context, c call) steps.Outcome {
					if c.kind == "slack" {
						return done
					}
					return tc.says(c)
				})
				b.Message("m1")
				support.Passes(20 * time.Second)
				b.passes(16 * time.Hour)
				b.is("ACT-AC12 it was tried", b.told("email"), tc.told)
				b.is("ACT-AC12 how they stand", b.ran("m1"), tc.ran)
				b.is("ACT-R7 what worked went out", b.told("slack"), "0s slack")
				all, err := b.Runs("m1")
				b.must(err)
				for _, one := range all {
					if one.Said == "" || one.At.IsZero() {
						t.Errorf("ACT-R7 of the %s it says %q, at %v; want what came of it and when", one.Kind, one.Said, one.At)
					}
				}
			})
		})
	}
}

// TestADayOfPausesIsAnUnbrokenOne: the other program asks for a pause again and again, and a run that it
// puts off for a whole day has failed. Time in which nobody asked it, or in which it said something else,
// is none of that day, which begins anew after it.
func TestADayOfPausesIsAnUnbrokenOne(t *testing.T) { // ACT-R10, ACT-AC20, E17
	t.Parallel()
	const (
		before = 3 * time.Hour   // how long it asks for pauses before
		looks  = 2 * time.Minute // which are many, for days
	)
	nothing := func(call) steps.Outcome { return steps.Outcome{Is: steps.NotYet} }
	for name, tc := range map[string]struct {
		off  bool                     // the program is
		mid  bool                     // it ends in the middle of a try
		says func(call) steps.Outcome // what each try gets between, else
		long time.Duration
		from time.Duration // when the last day of pauses begins at the latest
	}{
		"nothing between":                  {},
		"the program was off for two days": {off: true, long: 48 * time.Hour, from: before + 48*time.Hour},
		"its line was busy for a day":      {says: nothing, long: 24 * time.Hour, from: before + 24*time.Hour},
		"it was away for as long as a try": {says: away, long: time.Minute, from: before + time.Minute},
		"the program was off for a second": {off: true, long: time.Second},
		// A pause that it asks for here is over after ten minutes, so for most of the hour nobody asked.
		"the program was off for an hour": {off: true, long: time.Hour, from: before + time.Hour},
		// The run is the dead program's for ten minutes more, and then it is asked again.
		"it was killed in a try and started at once": {off: true, mid: true, long: time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			atTheBench(t, func(t *testing.T, b *bench) {
				b.has("f1", hookTo)
				b.comes("f1", "m1")
				var hung atomic.Bool
				pauses := func(ctx context.Context, c call) steps.Outcome {
					if tc.mid && c.at >= before && !hung.Swap(true) {
						<-ctx.Done()
						return steps.Outcome{Is: steps.NotYet, Err: ctx.Err()}
					}
					if tc.says != nil && c.at >= before && c.at < before+tc.long {
						return tc.says(c)
					}
					return steps.Outcome{Is: steps.NotYet, PutOff: true, NotBefore: b.now().Add(10 * time.Minute), Said: "It asked for a pause, for a day"}
				}
				b.answers(pauses)
				b.Message("m1")
				support.Passes(5 * time.Second)
				b.passesBy(before, looks)
				for tc.mid && !hung.Load() {
					b.passes(20 * time.Second)
				}
				if tc.off {
					b.kill()
					support.Passes(tc.long)
					b.starts()
				}
				b.passesBy(tc.from+23*time.Hour-time.Since(b.began), looks)
				if ran := b.ran("m1"); !strings.HasPrefix(ran, "webhook waits ") {
					t.Errorf("E17 after 23 hours of pauses it is %q, want that it waits", ran)
				}
				b.passesBy(2*time.Hour, looks)
				all, err := b.Runs("m1")
				b.must(err)
				if len(all) != 1 || all[0].State != store.RunFails || all[0].Said != "It asked for a pause, for a day" {
					t.Errorf("ACT-AC20 after 25 hours of pauses it is %+v, want that it failed and says why", all)
				}
			})
		})
	}
}

// TestAClockThatWasWrongPutsNoTryOff: by more than six hours, once it is right again.
func TestAClockThatWasWrongPutsNoTryOff(t *testing.T) { // ACT-AC12
	t.Parallel()
	const year = 400 * 24 * time.Hour
	for _, wrong := range []time.Duration{year, -year, 8 * time.Hour} {
		for _, killed := range []bool{false, true} {
			t.Run(fmt.Sprintf("by %v, killed %v", wrong, killed), func(t *testing.T) {
				t.Parallel()
				atTheBench(t, func(t *testing.T, b *bench) {
					b.has("f1", mailTo)
					b.comes("f1", "m1")
					b.ahead.Store(int64(wrong))
					b.answers(func(ctx context.Context, c call) steps.Outcome {
						switch {
						case c.nth > 1:
							return done
						case killed:
							return hangs(ctx)
						}
						return away(c)
					})
					b.Message("m1")
					support.Passes(5 * time.Second)
					if killed {
						b.kill()
						support.Passes(5 * time.Second)
						b.starts()
					}
					b.ahead.Store(0)
					b.passes(6*time.Hour + 11*time.Minute)
					b.is("ACT-AC12 how it stands six hours after the clock was put right", b.ran("m1"), "email done 2")
				})
			})
		}
	}
}

// TestAStepThatBringsTheProgramDown: each claim counts, or it would do so for ever.
func TestAStepThatBringsTheProgramDown(t *testing.T) { // ACT-AC14, E5
	t.Parallel()
	atTheBench(t, func(t *testing.T, b *bench) {
		b.has("f1", mailTo, chatTo)
		b.comes("f1", "m1")
		down := make(chan struct{}, 1)
		b.answers(func(ctx context.Context, c call) steps.Outcome {
			if c.kind == "slack" {
				return done
			}
			down <- struct{}{}
			return hangs(ctx)
		})
		b.Message("m1")
		for end := time.Now().Add(3 * time.Hour); time.Now().Before(end); {
			support.Passes(time.Second)
			select {
			case <-down:
				b.kill()
				support.Passes(4 * time.Second)
				b.starts()
			default:
			}
			b.must(b.Due(b.now()))
			support.Passes(5 * time.Second)
		}
		b.mu.Lock()
		var at []time.Duration
		for _, c := range b.calls {
			if c.kind == "email" {
				at = append(at, c.at.Round(time.Minute))
			}
		}
		b.mu.Unlock()
		b.is("ACT-AC14 it was begun", at, []time.Duration{0, 10 * time.Minute, 20 * time.Minute, 30 * time.Minute, 40 * time.Minute})
		b.is("ACT-AC14 how they stand", b.ran("m1"), "email failed tries 5, slack done 1")
	})
}

// TestAStopInOrderIsNoTry: what it cut off is done right after the next start, and what was not
// begun as well.
func TestAStopInOrderIsNoTry(t *testing.T) { // ACT-AC14, E5
	t.Parallel()
	for name, tc := range map[string]struct {
		ends             func(ctx context.Context) steps.Outcome
		stopped, started string
		told             string
	}{
		"cut off": {hangs, "email waits 0, slack waits 0", "email done 1, slack done 1", "0s email, 5s email, 5s slack"},
		"it had worked, and says so at the end": {func(ctx context.Context) steps.Outcome { <-ctx.Done(); return done },
			"email done 1, slack waits 0", "email done 1, slack done 1", "0s email, 5s slack"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			atTheBench(t, func(t *testing.T, b *bench) {
				b.has("f1", mailTo, chatTo)
				b.comes("f1", "m1")
				b.answers(func(ctx context.Context, c call) steps.Outcome {
					if c.nth == 1 && c.kind == "email" {
						return tc.ends(ctx)
					}
					return done
				})
				b.Message("m1")
				support.Passes(4 * time.Second)
				b.Work.Stop()
				b.stop()
				support.Passes(time.Second)
				b.is("ACT-AC14 after the stop", b.ran("m1"), tc.stopped)
				b.must(b.Due(b.now()))
				support.Passes(0)
				b.is("ACT-AC14 nothing begins during a stop", b.ran("m1"), tc.stopped)
				b.starts()
				b.must(b.Due(b.now()))
				support.Passes(time.Second)
				b.is("ACT-AC14 after the start", b.ran("m1"), tc.started)
				b.is("ACT-AC14 they began", b.told(), tc.told)
			})
		})
	}
}

// TestWhatThePlanSaysOfAStep: a plan that can't be read costs no try, however long. What is left
// out is never done later, and holds up no other step.
func TestWhatThePlanSaysOfAStep(t *testing.T) { // ACT-R7, E12, E13
	t.Parallel()
	const chat = ", slack done 1"
	for _, why := range []store.Why{store.WhyPlan, store.WhyUsedUp, store.WhyNotAgreed, store.WhySaidNo} {
		t.Run(string(why), func(t *testing.T) {
			t.Parallel()
			atTheBench(t, func(t *testing.T, b *bench) {
				b.has("f1", mailTo, chatTo)
				b.comes("f1", "m1")
				b.answers(func(_ context.Context, c call) steps.Outcome {
					if c.kind == "email" && c.nth == 1 {
						return steps.Outcome{Is: steps.LeftOut, Why: why, Said: "Not sent"}
					}
					return done
				})
				b.Message("m1")
				support.Passes(time.Second)
				b.passes(24 * time.Hour)
				all, err := b.Runs("m1")
				b.must(err)
				b.is("ACT-R7 the email", fmt.Sprint(all[0].State, " ", all[0].Why, ", ", all[0].Said), "left_out "+string(why)+", Not sent")
				b.is("ACT-R7 they went out", b.told(), "0s email, 0s slack")
			})
		})
	}
	t.Run("it can't be read", func(t *testing.T) {
		t.Parallel()
		atTheBench(t, func(t *testing.T, b *bench) {
			b.has("f1", mailTo, chatTo)
			b.comes("f1", "m1")
			b.answers(func(_ context.Context, c call) steps.Outcome {
				if c.kind == "email" && c.at < 9*time.Hour {
					return steps.Outcome{Is: steps.NotYet}
				}
				return done
			})
			b.Message("m1")
			support.Passes(time.Second)
			b.passes(8 * time.Hour)
			b.is("E13 after eight hours", b.ran("m1"), "email waits 0"+chat)
			b.passes(2 * time.Hour)
			b.is("E13 once it can be read", b.ran("m1"), "email done 1"+chat)
		})
	})
	t.Run("not before a time that is named", func(t *testing.T) {
		t.Parallel()
		atTheBench(t, func(t *testing.T, b *bench) {
			b.has("f1", mailTo)
			b.comes("f1", "m1")
			b.answers(func(_ context.Context, c call) steps.Outcome {
				if c.nth == 1 {
					return steps.Outcome{Is: steps.NotYet, NotBefore: b.now().Add(30 * time.Minute)}
				}
				return done
			})
			b.Message("m1")
			support.Passes(20 * time.Second)
			b.passes(time.Hour)
			b.is("E13 it was asked", b.told(), "0s email, 30m0s email")
			b.is("E13 it is no try", b.ran("m1"), "email done 1")
		})
	})
}

// TestAKindNobodyDoesHere: an install without a mail server says so at once, instead of failing
// five times.
func TestAKindNobodyDoesHere(t *testing.T) { // ACT-R7, E60
	t.Parallel()
	atTheBench(t, func(t *testing.T, b *bench) {
		delete(b.Runner.Do, "email")
		delete(b.Runner.Do, "discord")
		b.has("f1", mailTo, "discord https://discord.example/a", chatTo)
		b.comes("f1", "m1")
		b.Message("m1")
		support.Passes(time.Second)
		all, err := b.Runs("m1")
		b.must(err)
		var is []string
		for _, one := range all {
			is = append(is, fmt.Sprint(one.Kind, " ", one.State, " ", one.Why))
			if one.Kind == store.StepEmail && one.Said == "" {
				t.Error("E60 it does not say that there is no mail server")
			}
		}
		b.is("E60 how they stand", strings.Join(is, ", "), "email left_out no_server, discord left_out nobody_does, slack done ")
		b.starts() // somebody sets one up
		b.passes(time.Hour)
		b.is("ACT-R7 what went out later", b.told(), "0s slack")
	})
}

// TestTwoWhoAreAtItDoEachStepOnce: whoever let the message in, and those who look for what is due.
func TestTwoWhoAreAtItDoEachStepOnce(t *testing.T) { // ACT-AC6, E7
	t.Parallel()
	atTheBench(t, func(t *testing.T, b *bench) {
		b.has("f1", mailTo, chatTo, hookTo)
		b.comes("f1", "m1", "m2")
		b.answers(func(context.Context, call) steps.Outcome { time.Sleep(3 * time.Second); return done })
		for range 5 {
			b.Message("m1")
			b.must(b.Due(b.now()))
			support.Passes(time.Second)
		}
		b.passes(time.Hour)
		for _, id := range []string{"m1", "m2"} {
			b.is("E7 "+id, b.ran(id), "email done 1, slack done 1, webhook done 1")
		}
		b.is("E7 tries in all", len(strings.Split(b.told(), ", ")), 6)
	})
}

// TestAgainIsNotANewSeries: one press is one try, and what worked is never done again.
func TestAgainIsNotANewSeries(t *testing.T) { // ACT-R7, E59
	t.Parallel()
	atTheBench(t, func(t *testing.T, b *bench) {
		b.has("f1", mailTo, chatTo)
		b.comes("f1", "m1")
		b.answers(func(_ context.Context, c call) steps.Outcome {
			switch {
			case c.kind == "slack", c.nth == 3:
				return done
			case c.nth == 1:
				return steps.Outcome{Is: steps.Refused, Said: "It is gone"}
			}
			return away(c)
		})
		b.Message("m1")
		support.Passes(time.Second)
		for _, want := range []string{"failed", "done"} {
			all, err := b.Runs("m1")
			b.must(err)
			if mine, err := b.AgainRun(all[0].ID, b.now()); !mine || err != nil {
				t.Fatalf("E59 it can't be tried again: %v, %v", mine, err)
			}
			b.passes(8 * time.Hour)
			all, err = b.Runs("m1")
			b.must(err)
			b.is("E59 after one press", all[0].State, want)
		}
		b.is("E59 tries of the two", len(strings.Split(b.told(), ", ")), 4)
	})
}

// TestAMessageThatIsGoneIsNoTrouble: deleted, or its form, while a step is under way.
func TestAMessageThatIsGoneIsNoTrouble(t *testing.T) { // ACT-AC6, E11
	t.Parallel()
	atTheBench(t, func(t *testing.T, b *bench) {
		b.has("f1", mailTo, chatTo)
		b.comes("f1", "m1")
		b.answers(func(context.Context, call) steps.Outcome { time.Sleep(5 * time.Second); return done })
		b.Message("m1")
		b.Message("zz-never-there")
		support.Passes(time.Second)
		b.must(b.DeleteSubmission("m1"))
		b.passes(time.Hour)
		b.is("E11 nothing more was begun", b.told(), "0s email")
		forms, err := b.ListForms(access.AllForms())
		b.must(err)
		b.is("E11 its form is there", len(forms), 1)
	})
}

// TestHowLongATryHas: a mail server may take its time for each step of the talk, which is minutes
// in all, and less than the ten minutes of the claim. All others have a minute.
func TestHowLongATryHas(t *testing.T) { // ACT-AC5, ACT-AC12, ACT-R2, E4, E5
	t.Parallel()
	t.Run("that never ends", func(t *testing.T) {
		t.Parallel()
		atTheBench(t, func(t *testing.T, b *bench) {
			b.has("f1", mailTo, chatTo, "discord https://chat.example/b", hookTo, "waitlist w1")
			b.must(b.SaveFreebie(store.Freebie{FormID: "f1", Link: "https://example.com/guide", Name: "The guide", Subject: "Yours", Text: "Here", Since: b.now()}, nil))
			_, err := b.TakeSubmission(store.Submission{ID: "m1", FormID: "f1", RawData: `{"email":"ada@example.com"}`, CreatedAt: b.now()}, store.NoLimit())
			b.must(err)
			var mu sync.Mutex
			had := map[string]time.Duration{}
			b.answers(func(ctx context.Context, c call) steps.Outcome {
				began := time.Now()
				out := hangs(ctx)
				mu.Lock()
				defer mu.Unlock()
				if c.nth == 1 {
					had[c.kind] = time.Since(began)
				}
				return out
			})
			b.Message("m1")
			support.Passes(10 * time.Minute)
			mu.Lock()
			defer mu.Unlock()
			b.is("ACT-AC5 how long the first try of each had", had,
				map[string]time.Duration{"email": 8 * time.Minute, "waitlist": 8 * time.Minute, "freebie": 8 * time.Minute,
					"slack": time.Minute, "discord": time.Minute, "webhook": time.Minute})
		})
	})
	t.Run("that is slow", func(t *testing.T) {
		t.Parallel()
		atTheBench(t, func(t *testing.T, b *bench) {
			b.has("f1", mailTo)
			b.comes("f1", "m1")
			b.answers(func(ctx context.Context, _ call) steps.Outcome {
				for _, takes := range []time.Duration{20 * time.Second, 20 * time.Second, 25 * time.Second} {
					select {
					case <-time.After(takes):
					case <-ctx.Done():
						return hangs(ctx)
					}
				}
				return done
			})
			b.Message("m1")
			b.passes(10 * time.Minute)
			b.is("ACT-AC12 of a mail server that takes 65 seconds", b.told()+" / "+b.ran("m1"), "0s email / email done 1")
		})
	})
}

// TestWhatCameOfAStepIsWrittenOnceThereIsATurn: another program writes for longer than a write
// waits, right after the step was done. It is not done again for that.
func TestWhatCameOfAStepIsWrittenOnceThereIsATurn(t *testing.T) { // ACT-AC14, ACT-R2, E5
	t.Parallel()
	for name, tc := range map[string]struct {
		out steps.Outcome
		ran string
	}{
		"it was sent":            {done, "email done 1"},
		"it may have been sent":  {steps.Outcome{Is: steps.Done, Said: "Not confirmed", Unsure: true, Err: errors.New("no answer")}, "email done 1"},
		"no try will change it":  {steps.Outcome{Is: steps.Refused, Said: "It is gone"}, "email failed refused 1"},
		"it is not done here":    {steps.Outcome{Is: steps.LeftOut, Why: store.WhyPlan, Said: "The plan has none"}, "email left_out plan 1"},
		"it is to be done again": {away(call{}), "email waits 1"},
	} {
		for _, held := range []time.Duration{time.Minute, 9 * time.Minute} {
			t.Run(fmt.Sprintf("%s, for %v", name, held), func(t *testing.T) {
				t.Parallel()
				atTheBench(t, func(t *testing.T, b *bench) {
					b.has("f1", mailTo)
					b.comes("f1", "m1")
					b.answers(func(context.Context, call) steps.Outcome {
						b.writing.Store(time.Now().Add(held).UnixNano())
						return tc.out
					})
					var counted atomic.Int32
					wait, err := b.DueNoted(b.now(), func(steps.Outcome, bool) { counted.Add(1) })
					b.must(err)
					go wait()
					support.Passes(10 * time.Minute) // which is as long as it has the run
					b.is("ACT-AC14 once there is a turn", b.told()+" / "+b.ran("m1"), "0s email / "+tc.ran)
					all, err := b.Runs("m1")
					b.must(err)
					b.is("ACT-AC14 what is said of it", all[0].Said, tc.out.Said)
					b.is("ACT-AC14 it is counted", counted.Load(), 1)
					if tc.out.Is != steps.Failed {
						b.passes(time.Hour)
						b.is("ACT-AC14 an hour later", b.told()+" / "+b.ran("m1"), "0s email / "+tc.ran)
					}
				})
			})
		}
	}
}

// TestAStopDoesNotWaitForATurnToWrite: the claim stays, and the step is done once more after the
// start, as after a kill.
func TestAStopDoesNotWaitForATurnToWrite(t *testing.T) { // ACT-AC14, E5
	t.Parallel()
	atTheBench(t, func(t *testing.T, b *bench) {
		b.has("f1", mailTo)
		b.comes("f1", "m1")
		b.answers(func(_ context.Context, c call) steps.Outcome {
			if c.nth == 1 {
				b.writing.Store(time.Now().Add(9 * time.Minute).UnixNano())
			}
			return done
		})
		b.Message("m1")
		support.Passes(2 * time.Minute)
		b.Work.Stop()
		b.stop()
		support.Passes(aWait + time.Second) // for the write that waits already
		now, cancel := context.WithCancel(context.Background())
		cancel()
		if left := b.Work.Wait(now); len(left) > 0 {
			t.Errorf("ACT-AC14 half a minute after the end of a stop there is under way: %v", left)
		}
		support.Passes(7 * time.Minute)
		b.starts()
		b.passes(5 * time.Minute)
		b.is("ACT-AC14 after the start", b.ran("m1"), "email done 2")
	})
}

// TestWhatWasSentIsWrittenHoweverTheWriteFails: also where it fails at once, or it would be sent
// again. It is tried less and less often, and no longer than the claim lasts or the program does.
func TestWhatWasSentIsWrittenHoweverTheWriteFails(t *testing.T) { // ACT-AC14, ACT-R2, E5
	t.Parallel()
	const forGood = 100 * time.Hour
	underWay := func(b *bench) int {
		now, cancel := context.WithCancel(context.Background())
		cancel()
		return len(b.Work.Wait(now))
	}
	for name, out := range map[string]steps.Outcome{
		"it was sent":           done,
		"it may have been sent": {Is: steps.Done, Said: "Not confirmed", Unsure: true, Err: errors.New("no answer")},
	} {
		fails := func(b *bench, held time.Duration) {
			b.has("f1", mailTo)
			b.comes("f1", "m1")
			b.answers(func(_ context.Context, c call) steps.Outcome {
				if c.nth == 1 {
					b.refusing.Store(time.Now().Add(held).UnixNano())
				}
				return out
			})
			b.Message("m1")
		}
		for _, held := range []time.Duration{time.Millisecond, 5 * time.Second, 9 * time.Minute} {
			t.Run(fmt.Sprintf("%s, and it fails for %v", name, held), func(t *testing.T) {
				t.Parallel()
				atTheBench(t, func(t *testing.T, b *bench) {
					fails(b, held)
					support.Passes(10 * time.Minute) // as long as it has the run
					b.is("ACT-AC14 once it can be written", b.told()+" / "+b.ran("m1"), "0s email / email done 1")
					b.passes(time.Hour)
					b.is("ACT-AC14 an hour later", b.told()+" / "+b.ran("m1"), "0s email / email done 1")
				})
			})
		}
		t.Run(name+", and it fails for good", func(t *testing.T) {
			t.Parallel()
			atTheBench(t, func(t *testing.T, b *bench) {
				fails(b, forGood)
				support.Passes(9 * time.Minute)
				if n := b.refused.Load(); n < 5 || n > 60 {
					t.Errorf("ACT-AC14 in nine minutes it was written %d times, want it tried again, and less and less often", n)
				}
				support.Passes(2 * time.Minute)
				b.is("E5 under way once the claim is over", underWay(b), 0)
				was := b.refused.Load()
				support.Passes(time.Hour)
				b.is("E5 writes after that", b.refused.Load()-was, 0)
			})
		})
		t.Run(name+", and the program stops", func(t *testing.T) {
			t.Parallel()
			atTheBench(t, func(t *testing.T, b *bench) {
				fails(b, forGood)
				support.Passes(2 * time.Minute)
				b.is("ACT-AC14 under way, two minutes on", underWay(b), 1)
				b.Work.Stop()
				b.stop()
				support.Passes(time.Second)
				b.is("E5 under way a second after the end of a stop", underWay(b), 0)
				b.refusing.Store(0)
				support.Passes(time.Minute)
				b.starts()
				b.passes(20 * time.Minute)
				b.is("E5 after the start", b.ran("m1"), "email done 2")
			})
		})
	}
}

// TestWhatFailedIsWrittenOnceWhereTheWriteFailsAtOnce: to do that again harms nobody, and what fails at once is
// not mended by asking. The claim ends, and it is tried again.
func TestWhatFailedIsWrittenOnceWhereTheWriteFailsAtOnce(t *testing.T) { // ACT-AC14, E5
	t.Parallel()
	atTheBench(t, func(t *testing.T, b *bench) {
		b.has("f1", mailTo)
		b.comes("f1", "m1")
		b.answers(func(_ context.Context, c call) steps.Outcome {
			if c.nth == 1 {
				b.refusing.Store(time.Now().Add(9 * time.Minute).UnixNano())
				return steps.Outcome{Is: steps.Failed, Said: "Zz", Err: errors.New("no answer")}
			}
			return done
		})
		b.Message("m1")
		support.Passes(8 * time.Minute)
		b.is("E5 in eight minutes it was written", b.refused.Load(), 1)
		b.passes(20 * time.Minute)
		b.is("E5 once the claim is over", b.ran("m1"), "email done 2")
	})
}

// readsSlowly is data in which each look at the runs of a message takes five seconds.
type readsSlowly struct {
	steps.Data
	reading *atomic.Int32
}

func (d readsSlowly) Runs(id string) ([]store.Run, error) {
	d.reading.Add(1)
	defer d.reading.Add(-1)
	time.Sleep(5 * time.Second)
	return d.Data.Runs(id)
}

// TestAStopWaitsForWhoeverStillReads: a message that is asked for while its step is under way is looked at
// once more afterwards. That counts as under way too, or a stop would close the data beneath it.
func TestAStopWaitsForWhoeverStillReads(t *testing.T) { // F7, ACT-AC14, E5
	t.Parallel()
	atTheBench(t, func(t *testing.T, b *bench) {
		b.has("f1", mailTo)
		b.comes("f1", "m1")
		b.answers(func(context.Context, call) steps.Outcome { time.Sleep(30 * time.Second); return done })
		reads := readsSlowly{b.Data, new(atomic.Int32)}
		b.Data = reads
		b.Message("m1") // the step is under way for 30 seconds from now, or from five seconds on
		support.Passes(15 * time.Second)
		b.Message("m1")
		looked := false
		for range 60 {
			support.Passes(time.Second)
			if b.told() == "" || b.ran("m1") != "email done 1" || reads.reading.Load() == 0 {
				continue
			}
			looked = true
			b.Work.Stop()
			now, cancel := context.WithCancel(context.Background())
			cancel()
			if left := b.Work.Wait(now); len(left) == 0 {
				t.Error("F7 its data is still read, and a stop finds nothing under way")
			}
			break
		}
		if !looked {
			t.Error("nobody looked at the message again after its step, so this tests nothing")
		}
	})
}

// TestWhoeverCountsFailuresIsToldOfEachThatIsGivenUp, once and at its last try, with the address where a mail server
// refused it and with nothing where it was anything else.
func TestWhoeverCountsFailuresIsToldOfEachThatIsGivenUp(t *testing.T) { // LCH-R10
	t.Parallel()
	refused := &textproto.Error{Code: 550, Msg: "5.1.1 no such mailbox"}
	for what, tc := range map[string]struct {
		step string
		out  steps.Outcome
		want []string
	}{
		"an address that a mail server refused":   {"email gone@people.example", steps.Result(refused), []string{"gone@people.example"}},
		"the address of whoever wrote":            {"freebie", steps.Outcome{Is: steps.Refused, Said: steps.SaidMailRefused, To: "gone@people.example", Err: refused}, []string{"gone@people.example"}},
		"a mail server that refused us, not them": {"email ada@people.example", steps.Result(beforeThem{refused}), []string{""}},
		"a mail server that never answered":       {"email ada@people.example", steps.Result(errors.New("no answer")), []string{""}},
		"another website that refused it":         {"webhook https://hooks.example/zz", steps.Outcome{Is: steps.Refused, Said: "It answered 410", Err: errors.New("410")}, []string{""}},
		"an email that was sent":                  {"email ada@people.example", steps.Outcome{Is: steps.Done, Said: steps.SaidSent}, nil},
		"a step that is left out":                 {"email ada@people.example", steps.Outcome{Is: steps.LeftOut, Why: store.WhyOff}, nil},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			atTheBench(t, func(t *testing.T, b *bench) {
				var mu sync.Mutex
				var told []string
				b.Failed = func(refused string) { mu.Lock(); told = append(told, refused); mu.Unlock() }
				b.answers(func(context.Context, call) steps.Outcome { return tc.out })
				b.has("f1", tc.step)
				b.comes("f1", "m1")
				b.passes(48 * time.Hour)
				mu.Lock()
				defer mu.Unlock()
				b.is("LCH-R10 whoever counts is told", fmt.Sprintf("%q", told), fmt.Sprintf("%q", tc.want))
			})
		})
	}
}

// beforeThem is an answer of a mail server before it knew whom the email was for.
type beforeThem struct{ error }

func (beforeThem) BeforeTheAddress() string { return "The mail server did not let us in" }
