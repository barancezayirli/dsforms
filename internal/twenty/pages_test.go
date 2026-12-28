package twenty_test

import (
	"net/http"
	"testing"

	"github.com/barancezayirli/formward/internal/twenty/twentytest"
)

// TestALookThatNeverReachesItsEndMakesNothing: more records that look alike than we go
// through is not "there is none".
func TestALookThatNeverReachesItsEndMakesNothing(t *testing.T) { // ACT-AC17
	both(t, func(t *testing.T, d *driver) {
		d.Before = func(r twentytest.Request) http.HandlerFunc {
			if r.Path != "/rest/companies" || r.Writes() {
				return nil
			}
			return twentytest.Page(200, text, `{"data":{"companies":[]},"pageInfo":{"endCursor":"more","hasNextPage":true}}`)
		}
		_, err := d.save(grace("m1"))
		d.ends("a look without an end", err, "failed")
		d.count("a look without an end", companies, 0)
		if asked := len(d.Requests()); asked > 60 {
			t.Errorf("ACT-AC17 it asked %d times", asked)
		}
	})
}
