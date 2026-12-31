package main

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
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
	_ = ofAcme.During(func(at int) bool {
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
					w.mainBack()
				}
			}
			if waited == 0 && share.name != "the door" {
				t.Error("nothing was asked of Acme's database, so this tests nothing")
			}
		})
	}
}

// besideThe opens a database as another program does, with one connection that is there from now
// on: what is asked over it is not watched.
func besideThe(t *testing.T, path string) *sql.DB {
	t.Helper()
	db := openShared(t, path)
	db.SetMaxOpenConns(1)
	value(t, db, "SELECT count(*) FROM forms")
	return db
}

// TestNobodyWaitsForTheDatabaseOfAnotherInTheBackground: what is made and fails, and what the
// service does with Acme when nobody asks.
func TestNobodyWaitsForTheDatabaseOfAnotherInTheBackground(t *testing.T) { // ORG-AC30, ORG-AC19, E3, E4
	t.Parallel()
	h := theService(t, func(d *hostedDeps) { withContact(d); staysOpen(d) })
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
	// And one that leads to a form, and counts as gone.
	h.addsForm(h.acme, store.Form{ID: "zz-back-f", Name: "Back"})
	if err := h.main.AddressLost(h.acme, "zz-back-f", support.SurelyLost); err != nil {
		t.Fatal(err)
	}
	h.later(2 * time.Hour)
	// Its rules are changed over a connection that is none of its two, one of which the watching
	// keeps: whoever has the last while the sender has the turn to write waits for it for ever.
	beside := besideThe(t, h.file(h.acme))
	var ofAcme *dbfail.Queries
	h.in(h.acme, func(s *store.Store) { ofAcme = dbfail.Watch(t, s.DB()) })

	for _, one := range kinds {
		again := refuses(t, beside, "INSERT ON "+one.table)
		signsInMeanwhile(h, "a new "+one.kind+" that can't be made", ofAcme, func() {
			if a := makes(ada, one.kind, "Fresh one"); madeID(a) != "" {
				t.Errorf("a new %s is made, so this tests nothing", one.kind)
			}
			h.settled()
		})
		again()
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
	if got := fmt.Sprint(all); err != nil || strings.Contains(got, "zz-half") || !strings.Contains(got, "zz-acme-f") || !strings.Contains(got, "zz-back-f") {
		t.Errorf("ORG-R6 after the round these addresses are kept: %s, %v; want those that lead somewhere", got, err)
	}
}

// TestARoundBringsBackTheAddressOfWhatIsThere: a program ended after it noted that an address leads
// nowhere, and before it saw that what it is of had come back. What was deleted stays gone, and
// nobody is given what is another organization's.
func TestARoundBringsBackTheAddressOfWhatIsThere(t *testing.T) { // ORG-AC31, ORG-R6, E4
	t.Parallel()
	for _, one := range kinds {
		t.Run(one.kind, func(t *testing.T) {
			t.Parallel()
			h := theService(t, nil)
			ada, ben := h.as(h.ada, h.acme), h.as(h.ben, h.box)
			there, deleted := madeID(makes(ada, one.kind, "There")), madeID(makes(ada, one.kind, "Deleted"))
			both, theirs := madeID(makes(ada, one.kind, "Both have it")), madeID(makes(ada, one.kind, "Boxworks has it"))
			h.settled()
			for _, id := range []string{both, theirs} { // which Acme has too, with no address
				h.losesAddress(id, one.of == service.AWaitlist)
			}
			for v, id := range map[*visitor]string{ada: deleted, ben: theirs} {
				must(t, v.post(v.root+"/admin/"+one.kind+"s/"+id+"/delete", url.Values{}), http.StatusFound)
			}
			h.settled()
			before := h.addressesOf(h.acme) + ", " + h.addressesOf(h.box)
			for id, whose := range map[string]string{there: h.acme, both: h.box} {
				if err := h.main.AddressLost(whose, id, support.SurelyLost); err != nil {
					t.Fatal(err)
				}
			}
			for _, when := range []string{"after a round", "after another"} {
				h.later(24 * time.Hour)
				h.behind.Round(context.Background())
				h.settled()
				if now := h.addressesOf(h.acme) + ", " + h.addressesOf(h.box); now != before {
					t.Errorf("ORG-R6 %s these addresses count: %s; want those of before: %s", when, now, before)
				}
			}
			for id, whose := range map[string]string{there: h.acme, deleted: h.acme, both: h.box, theirs: h.box} {
				if is, err := h.main.OrganizationAt(id); err != nil || is != whose {
					t.Errorf("ORG-R6 %s is an address of %s, %v; want of %s", id, is, err, whose)
				}
			}
			if strings.Contains(before, deleted) || strings.Contains(before, theirs) || !strings.Contains(before, there) || !strings.Contains(before, both) {
				t.Errorf("at first these addresses count, so this tests something else: %s", before)
			}
		})
	}
}

// addressesOf are the forms and waitlists of an organization whose address counts.
func (h *hosted) addressesOf(id string) string {
	h.t.Helper()
	all, err := h.main.Addresses(id)
	if err != nil {
		h.t.Fatal(err)
	}
	var ids []string
	for _, one := range all {
		ids = append(ids, one.ID)
	}
	slices.Sort(ids)
	return strings.Join(ids, " ")
}

// TestWhatIsDeletedWhileARoundBringsItBackStaysGone: between any two of the questions that the
// round asks, of the organization or of the main database, somebody deletes what it has found
// there. It is young, so no other part of the round takes its address. Every question has a round of
// its own, before which both databases are put back to what they were.
func TestWhatIsDeletedWhileARoundBringsItBackStaysGone(t *testing.T) { // ORG-AC31, ORG-R6
	t.Parallel()
	for _, one := range kinds {
		for _, asked := range []string{"of the organization", "of the main database"} {
			t.Run(fmt.Sprintf("%s, before each question %s", one.kind, asked), func(t *testing.T) {
				t.Parallel()
				h := theService(t, nil)
				id := madeID(makes(h.as(h.ada, h.acme), one.kind, "Fresh"))
				h.settled()
				if err := h.main.AddressLost(h.acme, id, support.SurelyLost); err != nil {
					t.Fatal(err)
				}
				// Who deletes has connections that are there before anything is watched.
				inAcme := besideThe(t, h.file(h.acme))
				inMain := openShared(t, filepath.Join(h.dir, "service.db"))
				inMain.SetMaxOpenConns(1)
				value(t, inMain, "SELECT count(*) FROM addresses")
				main, acme, watched := dbfail.Keep(t, h.main.DB()), h.acmeKept(), h.main.DB()
				if asked == "of the organization" {
					h.in(h.acme, func(s *store.Store) { watched = s.DB() })
				}
				q := dbfail.Watch(t, watched)
				for at := 1; ; at++ {
					n := q.During(func(n int) bool {
						if n == at {
							if _, err := inAcme.Exec("DELETE FROM "+one.table+" WHERE id = ?", id); err != nil {
								t.Errorf("before question %d the %s can't be deleted: %v", at, one.kind, err)
							}
							if _, err := inMain.Exec("UPDATE addresses SET gone = 1 WHERE id = ?", id); err != nil {
								t.Errorf("before question %d its address can't be noted gone: %v", at, err)
							}
						}
						return false
					}, func() {
						h.behind.Round(context.Background())
						h.settled()
					})
					now := h.addressesOf(h.acme)
					if n < at {
						if !strings.Contains(now, id) || n < 6 {
							t.Errorf("a round asks %d questions %s, and those that count after one in which nobody deletes the %s are %s; so this tests something else", n, asked, one.kind, now)
						}
						break
					}
					if strings.Contains(now, id) {
						t.Errorf("ORG-R6 deleted before question %d, the %s has an address that counts: %s", at, one.kind, now)
					}
					q.Unwatched(func() { main.Back(); acme.Back() })
				}
			})
		}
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
			restore := besideThe(t, h.file(h.acme))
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
