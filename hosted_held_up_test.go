package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The main database has one turn to write, for all organizations. Whoever has it never waits for
// the database of one of them, which may be busy with its own searches: everybody else would
// wait as long.

// signsInMeanwhile has Ben, of Boxworks, sign in each time that something waits for Acme's
// database while do runs, and fails where he can't. Each question to Acme's is such a moment:
// it asks for a connection of its own, and gets it when Ben is done.
func signsInMeanwhile(h *hosted, what string, ofAcme *dbfail.Queries, do func()) (times int) {
	h.t.Helper()
	var n atomic.Int64
	ofAcme.During(func(at int) bool {
		n.Add(1)
		if _, err := h.main.CreateSession(h.ben, time.Hour); err != nil {
			h.t.Errorf("ORG-AC30 %s: while question %d waits for Acme's database, Ben of Boxworks can't sign in: %v", what, at, err)
		}
		return false
	}, do)
	return int(n.Load())
}

// TestNobodyWaitsForTheDatabaseOfAnother: whatever somebody does in Acme.
func TestNobodyWaitsForTheDatabaseOfAnother(t *testing.T) { // ORG-AC30, ORG-AC9, E3
	t.Parallel()
	for _, share := range theShares {
		t.Run(share.name, func(t *testing.T) {
			t.Parallel()
			w := twoApart(t, false)
			var ofAcme *dbfail.Queries
			w.in(w.acme, func(s *store.Store) { ofAcme = dbfail.Watch(t, s.DB()) })
			dbfail.Unsynced(t, w.main.DB())
			waited := 0
			for _, name := range w.everyRoute() {
				method, _, _ := strings.Cut(name, " ")
				if method == http.MethodGet {
					continue // which has no turn to keep, but for what it notes, as each of these does
				}
				if method == "*" {
					method = http.MethodPost
				}
				for _, c := range callsOfRoute(name) {
					if shareOf(name, c) != share.name {
						continue
					}
					r := w.fill(c, name, everywhere("own"))
					waited += signsInMeanwhile(w.hosted, name, ofAcme, func() {
						w.sends(method, r, rootOf(w.acme), "")
						w.settled()
					})
					w.ofOwn.Back()
					w.ofMain.Back()
				}
			}
			if waited == 0 && share.name != "the door" {
				t.Error("nothing was asked of Acme's database, so this tests nothing")
			}
		})
	}
}

// TestNobodyWaitsForTheDatabaseOfAnotherInTheBackground: what is made and fails, and what the
// service does with Acme when nobody asks.
func TestNobodyWaitsForTheDatabaseOfAnotherInTheBackground(t *testing.T) { // ORG-AC30, ORG-AC19, E3, E4
	t.Parallel()
	h := theService(t, withContact)
	dbfail.Unsynced(t, h.main.DB())
	ada := h.as(h.ada, h.acme)
	h.waitsSince(1, "zz-acme-f", "", 3)
	h.waitsSince(1, "", "zz-acme-w", 2)
	// Addresses that lead to nothing, one of each: a program ended before it made what they are of.
	for id, of := range map[string]service.AddressOf{"zz-half-f": service.AForm, "zz-half-w": service.AWaitlist} {
		if err := h.main.AddAddress(h.acme, of, id); err != nil {
			t.Fatal(err)
		}
	}
	h.later(2 * time.Hour)
	var ofAcme *dbfail.Queries
	h.in(h.acme, func(s *store.Store) { ofAcme = dbfail.Watch(t, s.DB()) })

	for _, one := range kinds {
		var again func()
		h.in(h.acme, func(s *store.Store) { again = refuses(t, s.DB(), "INSERT ON "+one.table) })
		signsInMeanwhile(h, "a new "+one.kind+" that can't be made", ofAcme, func() {
			if a := makes(ada, one.kind, "Fresh one"); madeID(a) != "" {
				t.Errorf("a new %s is made, so this tests nothing", one.kind)
			}
			h.settled()
		})
		ofAcme.Unwatched(again)
	}
	h.allows(plan.Change{Messages: number(200)})
	for what, does := range map[string]func(context.Context){
		"what waits is let in": h.behind.LookAtChanges, "the round of a night": h.behind.Round, "the emails that are due": h.behind.SendMail,
	} {
		n := signsInMeanwhile(h, what, ofAcme, func() { does(context.Background()); h.settled() })
		if n == 0 && what != "the emails that are due" {
			t.Errorf("%s asks nothing of Acme's database, so this tests nothing", what)
		}
	}
	all, err := h.main.Addresses(h.acme)
	if got := fmt.Sprint(all); err != nil || strings.Contains(got, "zz-half") || !strings.Contains(got, "zz-acme-f") {
		t.Errorf("ORG-R6 after the round these addresses are kept: %s, %v; want those that lead somewhere", got, err)
	}
}

// TestAFormThatIsBackMeanwhileKeepsItsAddress: a restore puts the form back between any two of
// the questions that its deletion asks. Its address counts then, whatever was found before.
func TestAFormThatIsBackMeanwhileKeepsItsAddress(t *testing.T) { // ORG-AC31, ORG-R6
	t.Parallel()
	for _, one := range kinds {
		t.Run(one.kind, func(t *testing.T) {
			t.Parallel()
			h := theService(t, nil)
			ada := h.as(h.ada, h.acme)
			// The restore is another program. Its one connection is there before anything is watched.
			restore, err := support.Open(h.file(h.acme))
			if err != nil {
				t.Fatal(err)
			}
			defer restore.Close()
			restore.SetMaxOpenConns(1)
			puts := func(id string) error {
				back, err := h.main.BeginPutBack(h.acme)
				if err != nil {
					return err // the deletion has the turn: this one gives up
				}
				defer back.Close()
				if _, err := back.Addresses([]service.Address{{ID: id, Of: one.of}}, nil); err != nil {
					return err
				}
				if _, err := restore.Exec("INSERT OR IGNORE INTO "+one.table+" (id, name) VALUES (?, 'Back')", id); err != nil {
					return err
				}
				return back.Commit()
			}
			value(t, restore, "SELECT count(*) FROM "+one.table)
			var ofAcme *dbfail.Queries
			h.in(h.acme, func(s *store.Store) { ofAcme = dbfail.Watch(t, s.DB()) })
			stayed := 0
			for at := 1; ; at++ {
				id := madeID(makes(ada, one.kind, fmt.Sprint("Fresh ", at)))
				h.settled()
				asked := ofAcme.During(func(n int) bool {
					if n == at {
						if err := puts(id); err != nil {
							t.Errorf("ORG-AC30 before question %d a restore of Acme can't note its addresses: %v", at, err)
						}
					}
					return false
				}, func() {
					ada.post(ada.root+"/admin/"+one.kind+"s/"+id+"/delete", url.Values{})
					h.settled()
				})
				if asked < at {
					break
				}
				all, err := h.main.Addresses(h.acme)
				if err != nil {
					t.Fatal(err)
				}
				counts := slices.ContainsFunc(all, func(a service.Address) bool { return a.ID == id })
				is := value(t, restore, "SELECT count(*) FROM "+one.table+" WHERE id = ?", id) == "1"
				if is != counts {
					t.Errorf("ORG-R6 put back before question %d, the %s is there: %v, and its address counts: %v", at, one.kind, is, counts)
				}
				if is {
					stayed++
				}
			}
			if stayed == 0 {
				t.Errorf("no %s was put back after it was deleted, so this tests nothing", one.kind)
			}
		})
	}
}
