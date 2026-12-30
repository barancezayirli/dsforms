package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The hosted service is stopped at random as an install is (whole_stop_test.go, which has the visitors, the
// stops and what is looked at). There a message has one more way in: over the limit it waits, on arrival or
// given back from the quarantine, until a bigger plan has room. What that lets in begins its steps as the
// program starts, beside new visitors and just before the next stop.

func TestTheServiceIsStoppedAtRandom(t *testing.T) { // ACT-AC48, ACT-AC14, E1, E5, E6, TAG-AC18, TAG-R3
	t.Parallel()
	eachNumber(t, 1, 4, func(t *testing.T, number uint64) {
		serviceStopsAtRandom(t, number, theTimesOfStops{stops: 3, visitors: 2, held: 1})
	})
}

func TestSlow_TheServiceIsStoppedAtRandom(t *testing.T) { // ACT-AC48, ACT-AC14, E1, E5, E6, TAG-AC18, TAG-R3
	t.Parallel()
	eachNumber(t, 5, 12, func(t *testing.T, number uint64) {
		serviceStopsAtRandom(t, number, theTimesOfStops{stops: 8, visitors: 5, held: 2})
	})
}

func serviceStopsAtRandom(t *testing.T, number uint64, times theTimesOfStops) {
	t.Helper()
	x := newStopping(t, number, newProgram(t, cuttingService.path(t)))
	o := aFolderOfTwo(t, x.data())
	x.last = append(x.hosting(), x.last...)
	x.db, x.root = x.data("orgs", o.acme+".db"), rootOf(o.acme)
	// What its start does not come to in Twenty it leaves to its next look, most of a minute later.
	x.runs = 8 * time.Second
	x.signs = func(site string) *session {
		s := newBrowser(t, site)
		s.post(t, x.root+"/admin/login", x.root+"/admin/forms", url.Values{"username": {o.ada.Username}, "password": {theirPassphrase}})
		return s
	}
	x.ofService(func(main *service.Main, all *orgs.Orgs) error {
		return errors.Join(main.AddAddress(o.acme, service.AForm, "f1"), main.AddAddress(o.acme, service.AWaitlist, "w1"), support.HadBefore(main.DB(), o.acme, theOwner),
			all.Use(context.Background(), o.acme, func(o *orgs.Org) error {
				x.makes(o.Store, times.stops*times.held)
				for n := range times.stops * times.held { // as many wait from the start, whose visitors were thanked
					v := x.somebody()
					v.sent = true
					if _, err := o.Store.TakeSubmission(written(t, "f1", fmt.Sprintf("waits-%03d", n), time.Hour, map[string]string{"name": "Elif Demir", "email": v.who, "message": v.text}), store.Allow(time.Now(), 0, 9, 9)); err != nil {
						return err
					}
				}
				return nil
			}))
	})
	x.ofService(func(main *service.Main, _ *orgs.Orgs) (err error) {
		x.agent, _, err = main.For(o.acme).CreateAPIToken(o.ada.ID, "Sorter", []string{"read", "tag"}, nil, 0)
		return err
	})
	starts := 0
	x.before = func() {
		starts++
		most := 2 * (times.visitors + times.held)
		if starts == 1 {
			most = times.stops * times.held // so that some go on waiting over that night
		}
		room := x.chance.IntN(most)
		if starts > times.stops {
			room = 2 * len(x.visits)
		}
		x.makesRoom(o.acme, room, starts%2 == 1)
	}
	x.goesThrough(times)
	for _, way := range theWholeWay {
		if x.rows(t, "SELECT count(*) FROM runs WHERE state = 'done' AND kind = '"+way+"'")[0] == "0" {
			t.Errorf("no step %s of the service was ever done, so this tests little: %q", way, x.rows(t, "SELECT DISTINCT state, why, said FROM runs WHERE kind = '"+way+"'"))
		}
	}
}

// ofService changes what the service keeps while the program does not run.
func (x *stopping) ofService(do func(main *service.Main, all *orgs.Orgs) error) {
	x.t.Helper()
	main, err := service.Open(x.data())
	if err != nil {
		x.t.Fatal(err)
	}
	all := orgs.New(orgs.Options{Dir: x.data(), Limits: orgs.Usual, Work: new(underway.Work)})
	if err := errors.Join(do(main, all), all.Close(), main.Close()); err != nil {
		x.t.Fatal(err)
	}
}

// makesRoom has the organization get a plan with room for so many more, before the next start. That start finds
// it by the note of the change, or by the night that it is behind with, which may find it without the note.
// What is noted as due later is due, as whoever moves the runs ten minutes on needs.
func (x *stopping) makesRoom(organization string, more int, night bool) {
	x.t.Helper()
	used, err := strconv.Atoi(x.rows(x.t, "SELECT coalesce(max(accepted), 0) FROM tally")[0])
	if err != nil {
		x.t.Fatal(err)
	}
	messages := used + more
	x.room = fmt.Sprintf("(SELECT coalesce(max(accepted), 0) FROM tally) < %d", messages)
	noted := !night || x.chance.IntN(2) == 0
	x.ofService(func(main *service.Main, _ *orgs.Orgs) error {
		lasts, err := plan.NewException(plan.Change{Messages: &messages, Emails: number(1000)}, time.Now().AddDate(1, 0, 0))
		if err != nil {
			return err
		}
		if err := main.SetException(service.Exception{Organization: organization, Exception: lasts, Why: "a test"}); err != nil {
			return err
		}
		ago := "'-1 minute'"
		if night {
			ago = "'-2 days'"
		}
		statements := []string{"INSERT OR REPLACE INTO rounds (id, done_at) VALUES (1, datetime('now', " + ago + "))",
			"UPDATE steps_due SET due = datetime('now', '-1 second')", "UPDATE mail_due SET due = datetime('now', '-1 second')"}
		if !noted {
			statements = append(statements, "DELETE FROM to_look_at")
		}
		for _, statement := range statements {
			if _, err := main.DB().Exec(statement); err != nil {
				return fmt.Errorf("%s: %w", statement, err)
			}
		}
		return nil
	})
}
