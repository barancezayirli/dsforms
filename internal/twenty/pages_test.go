package twenty_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/twenty/twentytest"
)

// TestALookThatNeverReachesItsEndMakesNothing: more records that look alike than we go
// through is not "there is none". Whoever took it for that would make a second company or
// contact, or give up on somebody who was deleted.
func TestALookThatNeverReachesItsEndMakesNothing(t *testing.T) { // ACT-AC17, ACT-R8
	each(t, map[string]struct {
		kind, filter string
		only         twentytest.Version // the one that asks this, "" for both
	}{
		"companies":           {companies, "name[ilike]", ""},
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
			t.Errorf("ACT-AC17 it asked %d times", asked)
		}
	})
}
