package main

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/store"
)

// queries is what is asked of one database while a visitor looks at it.
type queries struct{ *dbfail.Queries }

// oneCache is the address of a data file whose connections share what they have read. A
// new one does not read the whole schema again then, which is half the time of a test
// that watches the queries.
func oneCache(path string) string { return sqlfile.Address(path, "cache=shared") }

// watchQueries starts to watch the database of s, after the test has filled it. Counted and refused is
// what the request itself asks: the steps of a message, say, go on beside the answer, and were the last
// query of a request now and then. A test of those says so with WithWhatIsLeft.
func watchQueries(t *testing.T, s *store.Store) *queries {
	t.Helper()
	q := &queries{dbfail.Watch(t, s.DB())}
	q.OfTheRequestAlone()
	return q
}

// TestTheStepsOfAMessageAreNoQueryOfWhoeverLetItIn, however soon they are done: here the answer is looked
// at only once they are.
func TestTheStepsOfAMessageAreNoQueryOfWhoeverLetItIn(t *testing.T) { // GRD-AC23, ACT-R4
	t.Parallel()
	f := newFollowed(t, emailTo("me@people.example"))
	q := watchQueries(t, f.s)
	held(t, f.s, "f1", "m1", time.Hour, map[string]string{"message": "Tea boxes"})
	asked := q.During(nil, func() {
		must(t, f.v.post("/admin/quarantine/m1/restore", nil), http.StatusSeeOther)
		if got := f.ends("m1", 1); got != "done 1" {
			t.Errorf("the email is %s, want done", got)
		}
	})
	beside := slices.DeleteFunc(q.Who(), func(one string) bool {
		return !strings.Contains(one, "beside the request") && !strings.Contains(one, "internal/steps.") // a step that is taken for the request's own
	})
	if asked == 0 || whereIs(t, f.s, "m1") != "inbox, unread" || len(beside) > 0 {
		t.Errorf("the message is %s, and with the request is counted what goes on beside it: %q", whereIs(t, f.s, "m1"), beside)
	}
}

// eachRefused asks for one thing again and again, as v: each time another of its
// queries is refused, with all after it, and then alone. It ends when there is
// none left to refuse, which is the only time that what was asked for is done.
// It hands every answer to check, but for those of the sign-in check.
func (q *queries) eachRefused(v *visitor, ask func() answer, check func(where string, a answer)) {
	v.t.Helper()
	var a answer
	checked := 0
	asked := q.Each(v.t, func() { a = ask() }, func(refused string) {
		if v.uncheckedSignIn(a) {
			return
		}
		checked++
		where := a.path + ", " + refused
		if strings.Contains(a.body, dbfail.Word) {
			v.t.Errorf("%s: the page shows the database's own words", where)
		}
		check(where, a)
	})
	if checked < 2 {
		v.t.Fatalf("%d answers looked at, of %d queries: this test does not reach the page", checked, asked)
	}
}

// uncheckedSignIn says that an answer is none to what was asked: whether v is
// signed in could not be looked up (T15-AC2), or a new password has ended the
// session. In the first case the browser keeps its session, so the next try counts.
func (v *visitor) uncheckedSignIn(a answer) bool {
	return a.status == http.StatusServiceUnavailable && v.cookie("formward_session") != "" || strings.HasPrefix(a.to, "/admin/login")
}
