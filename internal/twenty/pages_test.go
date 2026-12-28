package twenty_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/twenty/twentytest"
)

// TestALookThatNeverReachesItsEndMakesNothing: more people who look alike than we go through
// is not "there is none". Whoever took it for that would make a second contact, or give up on
// somebody who was deleted.
func TestALookThatNeverReachesItsEndMakesNothing(t *testing.T) { // ACT-R8
	each(t, map[string]struct {
		kind, filter string
		only         twentytest.Version // the one that asks this, "" for both
	}{
		"people":              {people, "emails.primaryEmail[ilike]", ""},
		"people, the deleted": {people, "deletedAt[is]", twentytest.Old},
	}, func(t *testing.T, d *driver, row struct {
		kind, filter string
		only         twentytest.Version
	}) {
		if row.only != "" && row.only != d.Version() {
			return
		}
		was := 0
		if row.filter == "deletedAt[is]" {
			d.Delete(people, d.Add(people, record{"emails": record{"primaryEmail": "grace@example.com"}}))
			was = 1
		}
		d.Before = func(r twentytest.Request) http.HandlerFunc {
			filter := r.Query.Get("filter")
			if r.Path != "/rest/"+row.kind || r.Writes() || !strings.Contains(filter, row.filter) || strings.Contains(filter, "id[eq]") {
				return nil
			}
			return twentytest.Page(200, text, `{"data":{"`+row.kind+`":[]},"pageInfo":{"endCursor":"more","hasNextPage":true}}`)
		}
		_, err := d.save(grace("m1"))
		d.ends("a look without an end", err, "failed")
		d.count("a look without an end", row.kind, 0)
		d.count("a look without an end", notes, 0)
		if gone := len(d.Gone(people)); gone != was {
			t.Errorf("ACT-R8 %d are deleted, want %d", gone, was)
		}
		if asked := len(d.Requests()); asked > 60 {
			t.Errorf("ACT-R8 it asked %d times", asked)
		}
	})
}

// TestACompanyThatCantBeSettledCostsOnlyTheCompany: more names look like the typed one than are
// worth going through. The person and the note are there, the run says so, at each try, and it
// takes few of the 60 requests that there are in a minute.
func TestACompanyThatCantBeSettledCostsOnlyTheCompany(t *testing.T) { // ACT-AC17, design E22
	each(t, map[string]func(*driver){"somebody new": func(*driver) {}, "somebody who is there": func(d *driver) {
		d.Add(people, record{"emails": record{"primaryEmail": "grace@example.com"}})
	}}, func(t *testing.T, d *driver, ready func(*driver)) {
		ready(d)
		d.Before = func(r twentytest.Request) http.HandlerFunc {
			if r.Path != "/rest/companies" || r.Writes() {
				return nil
			}
			return twentytest.Page(200, text, `{"data":{"companies":[]},"pageInfo":{"endCursor":"more","hasNextPage":true}}`)
		}
		for range 2 {
			d.Forget()
			if saved := d.saves(grace("m1")); !saved.NoCompany || len(saved.Refused) > 0 {
				t.Errorf("ACT-AC17 the run says %+v, want that the company could not be settled, and nothing else", saved)
			}
			if asked := len(d.Requests()); asked > 20 {
				t.Errorf("ACT-AC17 it asked %d times, want 20 at most", asked)
			}
			d.count("a company that can't be settled", companies, 0)
			d.texts("a company that can't be settled", d.the(people), map[string]string{"name.firstName": "Grace", "jobTitle": "Admiral", "emails.primaryEmail": "grace@example.com", "companyId": ""})
			d.keeps("Hello from m1")
			d.count("a company that can't be settled", links, 1)
		}
		d.calm()
		if saved := d.saves(grace("m2")); saved.NoCompany {
			t.Error("ACT-AC17 the run says that a company that was settled was not")
		}
		d.texts("a company that is settled", d.the(people), map[string]string{"companyId": d.the(companies).ID()})
	})
}
