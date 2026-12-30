package main

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"net/url"
	"reflect"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
	"github.com/barancezayirli/formward/internal/underway"
)

// TestAnInstallAndTheServiceDoEveryKindOfAStep: one function says who does each kind, and both make
// their runners with it, giving it all that it takes. A kind that needs something new is a field of
// handler.Doing, and this fails until both give it.
func TestAnInstallAndTheServiceDoEveryKindOfAStep(t *testing.T) { // T37, ACT-R11
	t.Parallel()
	does := handler.NewStepRunner(whomItTells{}, itsChat{},
		handler.Doing{Waitlists: handler.WaitlistDoer{Store: new(store.Store)}}, nil, handler.NoLimits{}, new(underway.Work), false).Do
	for _, kind := range theKinds {
		if kind.kind != store.StepPage && does[string(kind.kind)] == nil {
			t.Errorf("nobody does a step of the kind %s", kind.kind)
		}
	}
	files := everyFile(t)
	for _, path := range []string{"routes.go", "internal/hosted/background.go"} {
		given := map[string]bool{} // "Doing.Waitlists": the field of a literal of that type
		ast.Inspect(files[path], func(n ast.Node) bool {
			if lit, ok := n.(*ast.CompositeLit); ok {
				if of, ok := lit.Type.(*ast.SelectorExpr); ok {
					for _, e := range lit.Elts {
						if kv, ok := e.(*ast.KeyValueExpr); ok {
							given[of.Sel.Name+"."+kv.Key.(*ast.Ident).Name] = true
						}
					}
				}
			}
			return true
		})
		taken := []reflect.Type{reflect.TypeFor[handler.Doing]()}
		for i := 0; i < len(taken); i++ {
			for _, field := range reflect.VisibleFields(taken[i]) {
				if !given[taken[i].Name()+"."+field.Name] {
					t.Errorf("%s makes its runner without %s of handler.%s", path, field.Name, taken[i].Name())
				}
				if field.Type.Kind() == reflect.Struct {
					taken = append(taken, field.Type) // a doer: all that it takes too
				}
			}
		}
	}
}

// nobodyDid says of the steps of a data file which kinds found nobody who does them, or waits still.
func nobodyDid(t *testing.T, s *store.Store) string {
	t.Helper()
	return value(t, s.DB(), "SELECT coalesce(group_concat(kind || ' ' || state || ' ' || why), '') FROM runs WHERE why = ? OR tries = 0", store.WhyNobodyDoes)
}

// everyKind gives a form a step of each of theKinds that does something with a message, and what it does
// that with: a kind that needs something of its own, as a waitlist or a connection, has it made here.
func everyKind(t *testing.T, s *store.Store, form string, tw *twentytest.Twenty, address string) (n int) {
	t.Helper()
	hasPlaces(t, s)
	for _, one := range theKinds {
		if one.kind != store.StepPage {
			step := ofSteps(t, s, form, string(one.kind)+" "+one.good)[0]
			if one.kind == store.StepTwenty {
				savesIn(t, s, step, tw, address)
			}
			n++
		}
	}
	return n
}

// savesIn connects a Twenty, and has a step save there who wrote.
func savesIn(t *testing.T, s *store.Store, step string, tw *twentytest.Twenty, address string) {
	t.Helper()
	if err := errors.Join(s.Connect(store.Connection{Kind: store.StepTwenty, Address: address, Key: tw.Key, Since: time.Now()}),
		s.ChangeStep(store.Step{ID: step, Fields: store.MapTo([]store.Mapped{{From: "email", To: store.ToEmail}, {From: "message", To: store.ToNote}})})); err != nil {
		t.Fatal(err)
	}
}

// cameToTwenty fails unless who wrote is there, once, and forgets what it was asked.
func cameToTwenty(t *testing.T, when string, tw *twentytest.Twenty) {
	t.Helper()
	if n := len(tw.Live(twentytest.People)); n != 1 || len(tw.Requests()) == 0 {
		t.Errorf("ACT-AC2 %s Twenty was asked %d times and has %d people, want the one who wrote", when, len(tw.Requests()), n)
	}
	tw.Forget()
}

// TestEachKindIsDoneAtOnceAndLater, on an install and on the service, where a later try has nobody at a page.
func TestEachKindIsDoneAtOnceAndLater(t *testing.T) { // ACT-AC2, ACT-AC12, E4
	t.Parallel()
	const wait = "UPDATE runs SET state = 'waits', why = '', said = '', tries = 0, ended_at = '', not_before = '', claimed_until = ''"
	t.Run("an install", func(t *testing.T) {
		t.Parallel()
		onAClockThatStands(t, func(t *testing.T) {
			tw := twentytest.New(t)
			r, s := withItsRounds(t, serverDeps{guard: tw.Guard(), confirms: &thanks{}, mailer: &tellsNobody{}, webhook: &chat{}})
			aForm(t, s, "f1", "Quote request")
			n := everyKind(t, s, "f1", tw, twentytest.Address)
			writesAs(t, r, 1, "ada@example.com")
			time.Sleep(time.Minute)
			for _, when := range []string{"at once", "later"} {
				if got := nobodyDid(t, s); got != "" || value(t, s.DB(), "SELECT count(*) FROM runs") != fmt.Sprint(n) {
					t.Errorf("ACT-AC2 %s nobody does %q", when, got)
				}
				cameToTwenty(t, when, tw)
				if _, err := s.DB().Exec(wait); err != nil {
					t.Fatal(err)
				}
				time.Sleep(time.Hour)
			}
		})
	})
	t.Run("the service", func(t *testing.T) {
		t.Parallel()
		tw := twentyForTheService(t)
		h, _, _ := goesOut(t, 100, func(d *hostedDeps) { d.sendsTo(postbox.Open(t)); d.guard = tw.Guard() })
		h.addsForm(h.acme, store.Form{ID: "j1", Name: "Quotes"})
		h.in(h.acme, func(s *store.Store) { everyKind(t, s, "j1", tw, twentyOverHTTPS) })
		thanked(t, "a message", writes(t, h, 1, "/f/j1", chrome, url.Values{"name": {"Ada"}, "email": {"ada@example.org"}, "message": {"look"}}.Encode()))
		h.settled()
		for _, when := range []string{"at once", "later"} {
			cameToTwenty(t, when, tw)
			h.in(h.acme, func(s *store.Store) {
				if got := nobodyDid(t, s); got != "" {
					t.Errorf("ACT-AC2 %s nobody does %q", when, got)
				}
				if _, err := s.DB().Exec(wait); err != nil {
					t.Fatal(err)
				}
			})
			h.later(25 * time.Hour)
			h.behind.Round(context.Background())
			h.settled()
		}
	})
}

// tellsNobody takes each email to an owner.
type tellsNobody struct{}

func (tellsNobody) SendNotification(store.Form, store.Submission) error { return nil }
