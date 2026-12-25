package hosted_test

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Only so many emails wait for the main database to count them, so that one that is busy keeps
// no more organizations open than that (ORG-AC30). The driver is in background_test.go.

// takesEveryPlace has more messages come to organization n than there are places to count, while
// somebody else has the turn to write, and returns once every place is held by one of them. That
// is so when all the others came back: one comes back only where no place is free, and one that
// has a place keeps it until its email is counted. That no more emails are under way than there
// are places says nothing by itself: they may not have asked for theirs yet.
func (r *running) takesEveryPlace(n, places, messages int) {
	r.t.Helper()
	if messages <= places {
		r.t.Fatalf("of %d messages none comes back from %d places, so nobody knows whether they are held", messages, places)
	}
	for range messages {
		r.writesIn(n, "zz-new")
	}
	now, done := context.WithCancel(context.Background())
	done()
	support.Comes(r.t, fmt.Sprintf("%d of %d emails to have no place", messages-places, messages), func() (any, bool) {
		left := r.work.Wait(now)
		return left, left["email"] == places
	})
}

// TestEmailsThatFoundNoPlaceToBeCountedGoAfter: somebody else has the turn to write while more
// messages come than there are places to count. Once it can be written to, each is emailed
// about once, and counted once, with no night in between.
func TestEmailsThatFoundNoPlaceToBeCountedGoAfter(t *testing.T) { // PAY-AC18, ORG-AC30, design E16
	t.Parallel()
	const open, messages = 4, 7 // two places to count, so five find none
	f := newFolder(t, 1)
	f.sql(0, "UPDATE forms SET webhook_url = ''")
	f.hasEmails(0, messages+1)
	r := f.starts(setup{open: open})
	letGo := dbfail.HoldTurn(t, f.file(-1))
	r.takesEveryPlace(0, open/2, messages)
	if got := f.emailsOut(); len(got) != 0 {
		t.Fatalf("while nothing can be counted there went out %q, so this tests nothing", got)
	}
	letGo()
	if err := support.Until(fmt.Sprintf("%d emails", messages), func() (bool, string, error) {
		got := len(f.emailsOut())
		return got >= messages, fmt.Sprint(got), nil
	}); err != nil {
		t.Error(err)
	}
	r.stops() // which waits for whatever is on its way
	if got := f.emailsOut(); len(got) != messages {
		t.Errorf("PAY-AC18 of %d messages there went out %d emails: %q", messages, len(got), got)
	}
	f.countsEmails("PAY-AC18 then", 0, messages)
}

// TestAnEmailWithoutAPlaceGoesAfterHoweverLongItsNoteTakes: that it stays owed is written into the
// organization's own database, or its claim is given back there, and either can take a while. A
// place comes free meanwhile, and all others are sent; this one goes out too once that is noted,
// with no change and no night in between. So it is whatever is said around the error.
func TestAnEmailWithoutAPlaceGoesAfterHoweverLongItsNoteTakes(t *testing.T) { // PAY-AC18, ORG-AC20, ORG-AC30, T31
	t.Parallel()
	const open, before = 4, 3 // two places to count, so one of these finds none, and what comes after them neither
	for what, tc := range map[string]struct {
		comes func(r *running)
		want  string
	}{
		"a message":      {func(r *running) { r.writesIn(0, "zz-late") }, "email 0@people.example "},
		"a sign-up":      {func(r *running) { r.signsUp(0, "zz-late") }, "email zz-late@example.org Welcome"},
		"after Not spam": {func(r *running) { r.meets(0, "/picked", url.Values{"do": {"restore"}, "ids": {"h1"}}) }, "email 0@people.example h1"},
	} {
		for _, wraps := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, with more around the error %v", what, wraps), func(t *testing.T) {
				t.Parallel()
				f := newFolder(t, 1)
				f.sql(0, "UPDATE forms SET webhook_url = ''")
				f.hasEmails(0, before+1)
				f.holds(0, f.now(), store.Allow(f.now(), 99, 99, theirDays), "h1")
				r := f.starts(setup{open: open})
				letGo := dbfail.HoldTurn(t, f.file(-1))
				r.takesEveryPlace(0, open/2, before)
				notes, goOn := make(chan struct{}), make(chan struct{})
				r.owing, r.wraps = func() { close(notes); <-goOn }, wraps
				tc.comes(r)
				support.Within(t, support.Hangs, notes, "the one that found no place to be noted as owed")
				letGo()
				now, done := context.WithCancel(context.Background())
				done()
				// Whoever looks for what is owed has looked by then, or looks once it is noted.
				support.Comes(t, "the one that is being noted to be all that is under way", func() (any, bool) {
					left := r.work.Wait(now)
					return left, len(left) == 1 && left["email"] == 1
				})
				close(goOn)
				// Nothing begins by itself here: what is not under way by now waits for a change or a night.
				r.settled()
				got := f.emailsOut()
				if len(got) != before+1 || !slices.ContainsFunc(got, func(one string) bool { return strings.HasPrefix(one, tc.want) }) {
					t.Errorf("PAY-AC18, ORG-AC20 of %d emails %d went out, want each and %q: %q", before+1, len(got), tc.want, got)
				}
				r.stops()
				f.countsEmails("PAY-AC18 then", 0, before+1)
			})
		}
	}
}

// TestWhatALookOrANightFindsNoPlaceForGoesAfter: what was let in and what a night tells again are
// claimed first, and the claim is given back where there is no place. Once there is one each goes
// out, with no other change and no other night: also what a mail server refused in an earlier one.
func TestWhatALookOrANightFindsNoPlaceForGoesAfter(t *testing.T) { // PAY-AC18, ORG-AC20, ORG-AC24, ORG-AC30, T31
	t.Parallel()
	const open, before = 4, 3
	for by, looks := range map[string]func(r *running){
		"a change": func(r *running) { r.LookAtChanges(context.Background()) },
		"a night":  func(r *running) { r.Round(context.Background()) },
	} {
		for what, tc := range map[string]struct {
			id, table, want string
			tries           int // that failed before
		}{
			"a message":                  {"m1", "submissions", "email 0@people.example m1", 0},
			"a sign-up":                  {"s1", "waitlist_entries", "email s1@example.org Welcome", 0},
			"a message that failed once": {"m1", "submissions", "email 0@people.example m1", 1},
			"a sign-up that failed once": {"s1", "waitlist_entries", "email s1@example.org Welcome", 1},
		} {
			if tc.tries > 0 && by == "a change" {
				continue // that is for the night
			}
			t.Run(by+", "+what, func(t *testing.T) {
				t.Parallel()
				f := newFolder(t, 1)
				f.sql(0, "UPDATE forms SET webhook_url = ''")
				f.comes(0, 9, f.now(), tc.id)
				owed := map[string]string{"submissions": "notified = 0", "waitlist_entries": "confirm_owed = 1"}[tc.table]
				f.sql(0, fmt.Sprintf("UPDATE %s SET %s, send_tries = %d", tc.table, owed, tc.tries),
					"CREATE TABLE zz_back (id TEXT)",
					"CREATE TRIGGER zz_back AFTER UPDATE OF sending_until ON "+tc.table+" WHEN OLD.sending_until <> '' AND NEW.sending_until = '' BEGIN INSERT INTO zz_back VALUES (NEW.id); END")
				f.hasEmails(0, before+1)
				r := f.starts(setup{open: open})
				letGo := dbfail.HoldTurn(t, f.file(-1))
				r.takesEveryPlace(0, open/2, before)
				f.sql(0, "DELETE FROM zz_back")
				ended := make(chan struct{})
				go func() { defer close(ended); looks(r) }()
				support.Comes(t, "the claim to be given back", func() (any, bool) {
					back := f.list(0, "SELECT id FROM zz_back WHERE id = ?", tc.id)
					return back, back == tc.id
				})
				letGo()
				support.Within(t, support.Hangs, ended, "the end of "+by)
				r.settled()
				got := f.emailsOut()
				if len(got) != before+1 || !slices.Contains(got, tc.want) {
					t.Errorf("PAY-AC18, ORG-AC20 of %d emails %d went out, want each and %q: %q", before+1, len(got), tc.want, got)
				}
				r.stops()
				f.countsEmails("PAY-AC18 then", 0, before+1)
			})
		}
	}
}

// TestAWaitlistsEmailWithoutAPlaceOpensNothingToTellOfMessages: it is noted that it is due, and
// whoever looks for those opens the organization for it. Meanwhile it is closed, and has no
// message to tell of.
func TestAWaitlistsEmailWithoutAPlaceOpensNothingToTellOfMessages(t *testing.T) { // PAY-R18, ORG-AC30
	t.Parallel()
	const open, messages, people = 4, 3, 3 // two places to count
	f := newFolder(t, 2)
	f.sql(0, "UPDATE forms SET webhook_url = ''")
	f.writes(1, people)
	f.sql(1, "UPDATE waitlist_entries SET confirm_owed = 0")
	f.due(f.now(), 1)
	r := f.starts(setup{open: open})
	letGo := dbfail.HoldTurn(t, f.file(-1))
	r.takesEveryPlace(0, open/2, messages)
	r.SendMail(context.Background())
	f.is("ORG-AC30 with one that has an email to its list, opened were", r.opened(), "0x1 1x1")
	f.later(f.now().Add(time.Hour))
	support.Comes(t, "the one that may not send to be closed", func() (any, bool) {
		r.orgs.CloseIdle()
		now, _ := r.orgs.Count()
		return now, now == 1
	})
	letGo()
	r.settled()
	f.is("ORG-AC30 once there is a place to count again, opened were", r.opened(), "0x1 1x1")
	r.sends(messages + people)
	for _, line := range newsOf(1, people) {
		if n := strings.Count(strings.Join(f.emailsOut(), "\n"), line); n != 1 {
			t.Errorf("PAY-R18 %q went out %d times, want once", line, n)
		}
	}
	r.stops()
}
