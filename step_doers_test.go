package main

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
)

// Who does each kind of step (the review of T37 of phase 4): the program of an install and the service
// behind its pages have to know the same, or a step that is tried later finds nobody.

// nobodyDid says of the steps of a data file which kinds found nobody who does them, or waits still.
func nobodyDid(t *testing.T, s *store.Store) string {
	t.Helper()
	return value(t, s.DB(), "SELECT coalesce(group_concat(kind || ' ' || state || ' ' || why), '') FROM runs WHERE why = ? OR tries = 0", store.WhyNobodyDoes)
}

// everyKind gives a form a step of each of theKinds that does something with a message.
func everyKind(t *testing.T, s *store.Store, form string) (n int) {
	t.Helper()
	hasPlaces(t, s)
	for _, one := range theKinds {
		if one.kind != store.StepPage {
			ofSteps(t, s, form, string(one.kind)+" "+one.good)
			n++
		}
	}
	return n
}

// TestEachKindIsDoneAtOnceAndLater, on an install and on the service, where a later try has nobody at a page.
func TestEachKindIsDoneAtOnceAndLater(t *testing.T) { // ACT-AC2, ACT-AC12, E4
	t.Parallel()
	const wait = "UPDATE runs SET state = 'waits', why = '', said = '', tries = 0, ended_at = '', not_before = '', claimed_until = ''"
	t.Run("an install", func(t *testing.T) {
		t.Parallel()
		onAClockThatStands(t, func(t *testing.T) {
			r, s := withItsRounds(t, serverDeps{confirms: &thanks{}, mailer: &tellsNobody{}, webhook: &chat{}})
			aForm(t, s, "f1", "Quote request")
			n := everyKind(t, s, "f1")
			writesAs(t, r, 1, "ada@example.com")
			time.Sleep(time.Minute)
			for _, when := range []string{"at once", "later"} {
				if got := nobodyDid(t, s); got != "" || value(t, s.DB(), "SELECT count(*) FROM runs") != fmt.Sprint(n) {
					t.Errorf("ACT-AC2 %s nobody does %q", when, got)
				}
				if _, err := s.DB().Exec(wait); err != nil {
					t.Fatal(err)
				}
				time.Sleep(time.Hour)
			}
		})
	})
	t.Run("the service", func(t *testing.T) {
		t.Parallel()
		h, _, _ := goesOut(t, 100, func(d *hostedDeps) { d.sendsTo(postbox.Open(t)) })
		h.addsForm(h.acme, store.Form{ID: "j1", Name: "Quotes"})
		h.in(h.acme, func(s *store.Store) { everyKind(t, s, "j1") })
		thanked(t, "a message", writes(t, h, 1, "/f/j1", chrome, url.Values{"name": {"Ada"}, "email": {"ada@example.org"}, "message": {"look"}}.Encode()))
		h.settled()
		for _, when := range []string{"at once", "later"} {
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
