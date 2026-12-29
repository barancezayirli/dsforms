package twenty_test

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What the program keeps of those who call Twenty (T36; after-a-submit.md AC18 and AC20, design
// E17): as much as their turns need, and nothing of whoever calls no more. That the turns are kept
// for many messages at once is in twenty_many_test.go.

// holdings is what is in memory from a value on: how many entries its maps and lists have, and
// every text.
type holdings struct {
	entries int
	texts   []string
}

func holdingsOf(t *testing.T, of any) (h holdings) {
	t.Helper()
	seen := map[uintptr]bool{}
	var look func(v reflect.Value)
	look = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.String:
			h.texts = append(h.texts, v.String())
		case reflect.Pointer:
			if !v.IsNil() && !seen[v.Pointer()] {
				seen[v.Pointer()] = true
				look(v.Elem())
			}
		case reflect.Interface:
			if !v.IsNil() {
				look(v.Elem())
			}
		case reflect.Struct:
			if v.Type().PkgPath() == "time" {
				return
			}
			for i := range v.NumField() {
				look(v.Field(i))
			}
		case reflect.Map:
			h.entries += v.Len()
			for all := v.MapRange(); all.Next(); {
				look(all.Key())
				look(all.Value())
			}
		case reflect.Slice, reflect.Array:
			if v.Type().Elem().Kind() == reflect.Uint8 {
				text := make([]byte, v.Len())
				for i := range text {
					text[i] = byte(v.Index(i).Uint())
				}
				h.texts = append(h.texts, string(text))
				return
			}
			if v.Kind() == reflect.Slice {
				h.entries += v.Len()
			}
			for i := range v.Len() {
				look(v.Index(i))
			}
		case reflect.UnsafePointer:
			t.Fatalf("something is kept where this test can't look: %s", v.Type())
		}
	}
	look(reflect.ValueOf(of))
	return h
}

// others is one more who calls with a key of their own that is none.
func (d *driver) others(turns *twenty.Turns, n int) {
	d.t.Helper()
	_, err := turns.Client(twentytest.Address, fmt.Sprintf("zz-wrong.key-%d.typed", n), d.now).Check(d.ctx)
	d.ends("a check with a wrong key", err, "lost")
}

// TestNothingIsKeptOfWhoCallsNoMore: each key that is tried has its own turns, and whoever tries many
// leaves nothing behind. No key stands in memory as it was typed, also not of who calls right now.
func TestNothingIsKeptOfWhoCallsNoMore(t *testing.T) { // ACT-AC18, ACT-AC20, design E17
	inTime(t, func(t *testing.T, d *driver) {
		const many = 300
		turns := &twenty.Turns{Guard: d.guard}
		noKey := func(when string) (entries int) {
			t.Helper()
			has := holdingsOf(t, turns)
			if i := slices.IndexFunc(has.texts, func(s string) bool { return strings.Contains(s, "zz-wrong") || strings.Contains(s, d.Key) }); i >= 0 {
				t.Errorf("ACT-AC18 %s a key is kept as it was typed: %q", when, has.texts[i])
			}
			return has.entries
		}
		for n := range many {
			d.others(turns, n)
		}
		noKey("after many wrong keys")
		time.Sleep(10 * time.Minute)
		if _, err := turns.Client(twentytest.Address, d.Key, d.now).Check(d.ctx); err != nil {
			t.Fatal(err)
		}
		if n := noKey("after one that holds"); n > 2 {
			t.Errorf("ACT-AC20 ten minutes after %d wrong keys, with one that calls, %d are kept; want that one alone", many, n)
		}
	})
}

// oneStep is a data file with a connection and one step to Twenty.
type oneStep struct{ at store.Connection }

func (o oneStep) Connection(store.StepKind) (store.Connection, bool, error) { return o.at, true, nil }
func (o oneStep) LoseConnection(store.StepKind, string, string, time.Time) (bool, error) {
	return true, nil
}
func (o oneStep) ConnectionHolds(store.StepKind, string) error { return nil }
func (o oneStep) Steps(string) ([]store.Step, error) {
	return []store.Step{{ID: "s1", Kind: store.StepTwenty, On: true, Fields: store.MapTo([]store.Mapped{
		{From: "name", To: store.ToName}, {From: "email", To: store.ToEmail}, {From: "company", To: store.ToCompany}, {From: "message", To: store.ToNote}})}}, nil
}

// aDoer does the runs of that step.
func (d *driver) aDoer(turns *twenty.Turns) *twenty.Doer {
	return &twenty.Doer{Of: oneStep{store.Connection{Kind: store.StepTwenty, Address: twentytest.Address, Key: d.Key}}, Turns: turns, Now: d.now}
}

// aRun is the run of a message.
func aRun(ctx context.Context, doer *twenty.Doer, message string) steps.Outcome {
	return doer.Do(ctx, store.Run{ID: "r-" + message, StepID: "s1", Kind: store.StepTwenty, Tries: 1}, steps.Message{Form: store.Form{ID: "f1", Name: "Contact"},
		Submission: store.Submission{ID: message, Data: map[string]string{"name": "Grace Hopper", "email": "grace@example.com", "company": "Acme", "message": "Hello."}}})
}

// TestWhoeverStillWaitsIsNotForgotten, while others come and go with keys of their own: the pace of
// whoever calls on and on, the time that Twenty named, and the run that is under way all hold.
func TestWhoeverStillWaitsIsNotForgotten(t *testing.T) { // ACT-AC20, ACT-R8, design E17
	runs := func(d *driver, turns *twenty.Turns) func(message string) steps.Outcome {
		doer := d.aDoer(turns)
		return func(message string) steps.Outcome { return aRun(d.ctx, doer, message) }
	}
	t.Run("the pace", func(t *testing.T) {
		inTime(t, func(t *testing.T, d *driver) {
			turns := &twenty.Turns{Guard: d.guard}
			var came []time.Time
			d.Before = func(r twentytest.Request) http.HandlerFunc {
				if r.Key == d.Key {
					came = append(came, time.Now())
				}
				return nil
			}
			for n := range 60 {
				if _, err := turns.Client(twentytest.Address, d.Key, d.now).Check(d.ctx); err != nil {
					t.Fatal(err)
				}
				d.others(turns, n)
			}
			for i, from := range came {
				if i+60 < len(came) && came[i+60].Sub(from) < time.Minute {
					t.Fatalf("ACT-AC20 more than 60 calls with one key came in the minute from %s", from.Format(time.TimeOnly))
				}
			}
			if len(came) < 200 {
				t.Errorf("only %d calls came, so this tests little", len(came))
			}
		})
	})
	t.Run("the time that Twenty named", func(t *testing.T) {
		inTime(t, func(t *testing.T, d *driver) {
			turns := &twenty.Turns{Guard: d.guard}
			run := runs(d, turns)
			d.Wait = "3600"
			d.Left(0)
			if out := run("m1"); out.Is != steps.NotYet || out.NotBefore.Sub(time.Now()) < 59*time.Minute {
				t.Fatalf("ACT-AC20 told to come back in an hour the run is %+v", out)
			}
			d.Left(-1)
			for n := range 11 { // 55 minutes
				time.Sleep(5 * time.Minute)
				d.others(turns, n)
				d.Forget()
				if out := run("m2"); out.Is != steps.NotYet || len(d.Requests()) != 0 {
					t.Fatalf("ACT-AC20 %d minutes after Twenty said an hour another run is %+v, and it was asked %d times; want that it waits", 5*(n+1), out, len(d.Requests()))
				}
			}
			time.Sleep(6 * time.Minute)
			if out := run("m1"); out.Is != steps.Done {
				t.Errorf("ACT-AC20 after the hour the run is %+v, want it done", out)
			}
		})
	})
	t.Run("the run that is under way", func(t *testing.T) {
		inTime(t, func(t *testing.T, d *driver) {
			turns := &twenty.Turns{Guard: d.guard}
			run := runs(d, turns)
			d.Before = func(r twentytest.Request) http.HandlerFunc {
				if r.Key == d.Key {
					time.Sleep(9 * time.Second)
				}
				return nil
			}
			first := make(chan steps.Outcome, 1)
			begun := time.Now()
			go func() { first <- run("m1") }()
			time.Sleep(8 * time.Second)
			d.others(turns, 1)
			if out := run("m2"); out.Is != steps.NotYet {
				t.Errorf("ACT-R8 while one run is under way another with the same key is %+v, want that it waits", out)
			}
			if out := <-first; out.Is != steps.Done || time.Since(begun) < 39*time.Second {
				t.Fatalf("the first run is %+v after %s, so this tests something else", out, time.Since(begun))
			}
			if out := run("m2"); out.Is != steps.Done {
				t.Errorf("ACT-R8 after the first run the other is %+v, want it done", out)
			}
		})
	})
}

// TestARunWhoseTimeIsUpBetweenTwoCallsWasATry: what it asked took nearly all of the time that it had, as a
// look through very many contacts does. With no try counted it would begin anew for ever, and hold the
// one place of its connection each time. One that never came to ask is no try, nor is one that a stop ends.
func TestARunWhoseTimeIsUpBetweenTwoCallsWasATry(t *testing.T) { // ACT-AC12, ACT-AC20, ACT-R8, design E17
	const itsTime = 9 * time.Second // what the wait for its line and other calls left of its minute
	inTime(t, func(t *testing.T, d *driver) {
		turns, ours := &twenty.Turns{Guard: d.guard}, true
		// All that may go out at once does, so that the next call has to wait for more than a second.
		useUp := func() {
			ours = false
			defer func() { ours = true }()
			for {
				ctx, done := context.WithTimeout(d.ctx, time.Millisecond)
				_, err := turns.Client(twentytest.Address, d.Key, d.now).Check(ctx)
				done()
				if err != nil {
					return
				}
			}
		}
		slow := true
		d.Before = func(twentytest.Request) http.HandlerFunc {
			if ours && slow {
				slow = false
				time.Sleep(itsTime - time.Second/2)
				useUp()
			}
			return nil
		}
		doer := d.aDoer(turns)
		within := func(has time.Duration, message string) steps.Outcome {
			ctx, done := context.WithTimeout(d.ctx, has)
			defer done()
			return aRun(ctx, doer, message)
		}
		out := within(itsTime, "m1")
		if slow {
			t.Fatal("it asked nothing, so this tests something else")
		}
		if out.Is != steps.Failed || out.Err == nil {
			t.Errorf("ACT-AC12 a run whose time was up after its first call is %+v, want a try that failed", out)
		}
		if strings.TrimSpace(out.Said) == "" || strings.Contains(out.Said, "context") || strings.Contains(out.Said, "deadline") || strings.Contains(out.Said, "turn to call") {
			t.Errorf("ACT-R7 it says %q, want why in plain words", out.Said)
		}

		time.Sleep(time.Hour)
		useUp()
		d.Forget()
		if out := within(time.Second/2, "m2"); out.Is != steps.NotYet || len(d.Requests()) != 0 {
			t.Errorf("ACT-AC20 a run whose time was up before its first call is %+v and asked %d times, want that it waits", out, len(d.Requests()))
		}

		time.Sleep(time.Hour)
		slow = true
		stop := make(chan struct{})
		doer.Stopping = stop
		go func() { time.Sleep(itsTime - time.Second/4); close(stop) }()
		if out := within(2*itsTime, "m3"); slow || out.Is != steps.NotYet {
			t.Errorf("ACT-AC14 a run that a stop ends between two calls is %+v, want that it is no try", out)
		}

		time.Sleep(time.Hour)
		doer.Stopping = nil
		if out := within(itsTime, "m1"); out.Is != steps.Done {
			t.Errorf("ACT-R8 the next try is %+v, want it done", out)
		}
	})
}

// doerFunc is a Doer.
type doerFunc func(ctx context.Context, run store.Run, m steps.Message) steps.Outcome

func (f doerFunc) Do(ctx context.Context, run store.Run, m steps.Message) steps.Outcome {
	return f(ctx, run, m)
}

// TestTwoWithOneConnectionAreBothToldAfterADayOfPauses: two organizations have the same address and key, and
// Twenty asks every call to slow down. Whichever of them finds the line taken by the other has asked
// nothing then, and waits for the same pause: that begins no new day of it, or neither owner is ever told.
func TestTwoWithOneConnectionAreBothToldAfterADayOfPauses(t *testing.T) { // ACT-AC20, ACT-R10, E17, M2 of the end of phase 4
	const looks = 20 * time.Second
	inTime(t, func(t *testing.T, d *driver) {
		must := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		d.Left(0)
		d.Before = func(twentytest.Request) http.HandlerFunc {
			time.Sleep(time.Second / 5) // in which the other one looks
			return nil
		}
		turns := &twenty.Turns{Guard: d.guard}
		until, stop := context.WithCancel(d.ctx)
		var both []*store.Store
		var each sync.WaitGroup
		var taken atomic.Int64
		defer func() { stop(); each.Wait() }()
		began := time.Now()
		for range 2 {
			s, err := store.OpenWork(":memory:")
			must(err)
			t.Cleanup(func() { s.Close() })
			must(s.CreateForm(store.Form{ID: "f1", Name: "Contact"}))
			must(s.Connect(store.Connection{Kind: store.StepTwenty, Address: twentytest.Address, Key: d.Key}))
			_, err = s.AddStep(store.Step{FormID: "f1", Kind: store.StepTwenty, On: true, Fields: store.MapTo([]store.Mapped{{From: "email", To: store.ToEmail}})})
			must(err)
			_, err = s.TakeSubmission(store.Submission{ID: "m1", FormID: "f1", RawData: `{"email":"grace@example.com"}`, CreatedAt: began}, store.NoLimit())
			must(err)
			does := (&twenty.Doer{Of: s, Turns: turns, Now: d.now}).Hurried() // as the service does them
			r := &steps.Runner{Data: s, Work: new(underway.Work), Now: d.now, Until: until, OneByOne: true, Quiet: true,
				Do: map[string]steps.Doer{string(store.StepTwenty): doerFunc(func(ctx context.Context, run store.Run, m steps.Message) steps.Outcome {
					out := does.Do(ctx, run, m)
					if out.Is == steps.NotYet && !out.PutOff {
						taken.Add(1)
					}
					return out
				})}}
			both = append(both, s)
			each.Go(func() {
				for until.Err() == nil {
					r.Run("m1", nil)
					select {
					case <-until.Done():
					case <-time.After(looks):
					}
				}
			})
		}
		are := func(after time.Duration, want store.RunState) {
			t.Helper()
			support.Passes(time.Until(began.Add(after)))
			for n, s := range both {
				all, err := s.Runs("m1")
				must(err)
				if len(all) != 1 || all[0].State != want {
					t.Errorf("ACT-AC20 after %v of pauses the run of organization %d is %+v, want %s", after, n+1, all, want)
				} else if want == store.RunFails && !strings.Contains(all[0].Said, "slow down") {
					t.Errorf("ACT-R7 organization %d is told %q, want that Twenty kept asking to slow down", n+1, all[0].Said)
				}
			}
		}
		are(23*time.Hour, store.RunWaits)
		if taken.Load() == 0 {
			t.Fatal("neither ever found the line taken, so this tests nothing")
		}
		are(26*time.Hour, store.RunFails)
	})
}
