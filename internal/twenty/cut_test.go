package twenty_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/barancezayirli/formward/internal/twenty"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
)

// A save that is cut off anywhere is whole after the next try: one of each, all linked.

// starts are what stands in Twenty before the message comes, by who writes.
var starts = map[string]func(*driver){
	"somebody new": func(*driver) {},
	"somebody who is there": func(d *driver) {
		d.Add(people, record{"name": record{"firstName": "Grace"}, "emails": record{"primaryEmail": "grace@example.com"}})
	},
	"somebody whose company is there": func(d *driver) {
		d.Add(companies, record{"name": "ACME"})
	},
	"somebody who was deleted": func(d *driver) {
		d.Delete(people, d.Add(people, record{"name": record{"firstName": "Grace"}, "emails": record{"primaryEmail": "grace@example.com"}}))
	},
	"somebody whose company was deleted": func(d *driver) {
		theirs := d.Add(companies, record{"name": "Navy"})
		d.Add(people, record{"name": record{"firstName": "Grace"}, "emails": record{"primaryEmail": "grace@example.com"}, "companyId": theirs})
		d.Delete(companies, theirs)
	},
}

// cuts are the ways in which a request ends without its answer. After it nothing else arrives
// either: whoever saves may ask once more by itself, and learns nothing.
var cuts = map[string]func(d *driver, n int){
	"the answer is lost": func(d *driver, n int) {
		d.Before = afterThe(n, twentytest.Lost)
		d.After = func(r twentytest.Request) http.HandlerFunc {
			if r.N >= n {
				return twentytest.Lost
			}
			return nil
		}
	},
	"the request never arrives": func(d *driver, n int) { d.Before = afterThe(n-1, twentytest.Lost) },
	"the service stops": func(d *driver, n int) {
		ctx, stop := context.WithCancel(context.Background())
		d.ctx, d.Before = ctx, afterThe(n, twentytest.Lost)
		d.After = func(r twentytest.Request) http.HandlerFunc {
			if r.N == n {
				stop()
				return twentytest.Never
			}
			return nil
		}
	},
}

func afterThe(n int, instead http.HandlerFunc) func(twentytest.Request) http.HandlerFunc {
	return func(r twentytest.Request) http.HandlerFunc {
		if r.N > n {
			return instead
		}
		return nil
	}
}

// cutOff saves a person, with the end of it cut off at its n-th request. It says that this is no
// answer, never that it is done.
func (d *driver) cutOff(how string, n int, p twenty.Person) {
	d.t.Helper()
	d.calm()
	cuts[how](d, n)
	_, err := d.save(p)
	d.ends(fmt.Sprintf("%s at request %d", how, n), err, "away")
	d.calm()
	d.ctx = context.Background()
}

// whole holds what stands in Twenty after the message m1 to what one try would have made.
func (d *driver) whole(what string) {
	d.t.Helper()
	is, company := d.the(people), d.the(companies)
	d.texts(what, is, map[string]string{"name.firstName": "Grace", "jobTitle": "Admiral", "emails.primaryEmail": "grace@example.com", "companyId": company.ID()})
	d.noted(what, is.ID(), "Hello from m1")
	if n := len(d.Live(links)); n != 1 {
		d.t.Errorf("ACT-AC18 %s: there are %d links, want one", what, n)
	}
}

// TestASaveThatIsCutOffIsWholeAfterTheNextTry: after each request, in each way.
func TestASaveThatIsCutOffIsWholeAfterTheNextTry(t *testing.T) { // ACT-AC18, design E6
	each(t, starts, func(t *testing.T, d *driver, ready func(*driver)) {
		steps := d.steps(ready, grace("m1"))
		for how := range cuts {
			for n := 1; n <= steps; n++ {
				d := drive(t, d.Version())
				ready(d)
				d.cutOff(how, n, grace("m1"))
				d.saves(grace("m1"))
				d.whole(fmt.Sprintf("%s at request %d, then tried again", how, n))
				d.saves(grace("m1"))
				d.whole(fmt.Sprintf("%s at request %d, then tried twice more", how, n))
				if t.Failed() {
					return
				}
			}
		}
	})
}

// TestASaveThatIsCutOffTimeAndAgainIsWholeInTheEnd: at any two requests, one after the other.
func TestASaveThatIsCutOffTimeAndAgainIsWholeInTheEnd(t *testing.T) { // ACT-AC18, design E6
	each(t, map[string]func(*driver){"somebody new": starts["somebody new"], "somebody who was deleted": starts["somebody who was deleted"]}, func(t *testing.T, d *driver, ready func(*driver)) {
		steps := d.steps(ready, grace("m1"))
		for first := 1; first <= steps; first++ {
			for second := 1; second <= 3; second++ { // a second try has at least three
				d := drive(t, d.Version())
				ready(d)
				d.cutOff("the answer is lost", first, grace("m1"))
				d.cutOff("the answer is lost", second, grace("m1"))
				d.saves(grace("m1"))
				d.whole(fmt.Sprintf("cut off at request %d, then at request %d", first, second))
				if t.Failed() {
					return
				}
			}
		}
	})
}

// TestTheNextMessageAfterACutOffOneIsNotMixedUpWithIt: both are saved, in whichever order.
func TestTheNextMessageAfterACutOffOneIsNotMixedUpWithIt(t *testing.T) { // ACT-AC18
	both(t, func(t *testing.T, d *driver) {
		for n := range d.steps(nil, grace("m1")) {
			d := drive(t, d.Version())
			d.cutOff("the answer is lost", n+1, grace("m1"))
			d.saves(grace("m2"))
			d.saves(grace("m1"))
			d.noted(fmt.Sprint("cut off at request ", n+1, ", with another message between"), d.the(people).ID(), "Hello from m1", "Hello from m2")
			d.texts("two messages", d.the(people), map[string]string{"companyId": d.the(companies).ID()})
		}
	})
}

// TestWhatAColleagueDidBetweenTwoTriesStays: what they changed is not changed back, what they
// deleted does not come back, and the run is done.
func TestWhatAColleagueDidBetweenTwoTriesStays(t *testing.T) { // ACT-AC18
	type row struct {
		kind    string
		deletes bool
		to      record
		is      map[string]string
	}
	each(t, map[string]row{
		"the note changed":    {notes, false, record{"title": "Called her"}, map[string]string{"title": "Called her"}},
		"the note deleted":    {notes, true, nil, nil},
		"the company renamed": {companies, false, record{"name": "Acme Holding"}, map[string]string{"name": "Acme Holding"}},
		"the company deleted": {companies, true, nil, nil},
		"the person changed":  {people, false, record{"name": record{"firstName": "Amazing", "lastName": "Grace"}, "jobTitle": "Rear Admiral"}, map[string]string{"name.firstName": "Amazing", "name.lastName": "Grace", "jobTitle": "Rear Admiral"}},
	}, func(t *testing.T, d *driver, row row) {
		found := 0
		for n := range d.steps(nil, grace("m1")) {
			d := drive(t, d.Version())
			d.cutOff("the answer is lost", n+1, grace("m1"))
			made := d.Live(row.kind)
			if len(made) == 0 {
				continue // it was cut off before
			}
			found++
			id := made[0].ID()
			linked := d.the(people).Text("companyId")
			if row.deletes {
				d.Delete(row.kind, id)
			} else {
				d.Change(row.kind, id, row.to)
			}
			for range 2 {
				d.Forget()
				if _, err := d.save(grace("m1")); err != nil {
					t.Errorf("ACT-AC18 cut off at request %d: the next try says %v, want it done", n+1, err)
				}
			}
			is := d.the(people)
			if !row.deletes {
				d.texts("what a colleague changed", d.the(row.kind), row.is)
				d.texts("what a colleague changed", is, map[string]string{"companyId": d.the(companies).ID()})
				if all := d.Live(links); len(all) != 1 || len(d.Live(notes)) != 1 || all[0].Text("noteId") != d.the(notes).ID() || all[0].Text("targetPersonId") != is.ID() {
					t.Errorf("ACT-AC18 cut off at request %d: the links are %v, want the note linked to the person once", n+1, all)
				}
				continue
			}
			d.count("what a colleague deleted", row.kind, 0)
			switch row.kind {
			case companies:
				d.texts("a deleted company is not linked anew", is, map[string]string{"companyId": linked})
				d.noted("beside a deleted company", is.ID(), "Hello from m1")
			case notes:
				d.count("a deleted note is linked to nobody", links, 0)
				d.texts("beside a deleted note", is, map[string]string{"companyId": d.the(companies).ID()})
			}
		}
		if found < 2 {
			t.Errorf("ACT-AC18 only %d tries were cut off after it was made", found)
		}
	})
}

// TestANoteIsLinkedOnce, though 1.17 would take a second link.
func TestANoteIsLinkedOnce(t *testing.T) { // ACT-AC18
	both(t, func(t *testing.T, d *driver) {
		for range 5 {
			d.saves(grace("m1"))
		}
		d.whole("after five tries")
		link := d.the(links).ID()
		d.Delete(links, link)
		d.saves(grace("m1"))
		d.count("a link that a colleague took away", links, 0)
	})
}
