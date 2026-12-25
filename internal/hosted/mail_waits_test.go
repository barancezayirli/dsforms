package hosted_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Only so many emails wait for the main database to count them, so that one that is busy keeps
// no more organizations open than that (ORG-AC30). The driver is in background_test.go.

// waitToBeCounted waits until so many emails are under way, each of which has a place to be
// counted, and no other is.
func (r *running) waitToBeCounted(want int) {
	r.t.Helper()
	now, done := context.WithCancel(context.Background())
	done()
	support.Comes(r.t, fmt.Sprintf("%d emails alone to wait until they are counted", want), func() (any, bool) {
		left := r.work.Wait(now)
		return left, left["email"] == want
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
	for range messages {
		r.writesIn(0, "zz-new")
	}
	r.waitToBeCounted(open / 2) // and the others came back without a place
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

// TestAWaitlistsEmailWithoutAPlaceOpensNothingToTellOfMessages: it is noted that it is due, and
// whoever looks for those opens the organization for it. Meanwhile it is closed, and has no
// message to tell of.
func TestAWaitlistsEmailWithoutAPlaceOpensNothingToTellOfMessages(t *testing.T) { // PAY-R18, ORG-AC30
	t.Parallel()
	const open, people = 4, 3 // two places to count
	f := newFolder(t, 3)
	for n := range 2 {
		f.sql(n, "UPDATE forms SET webhook_url = ''")
	}
	f.writes(2, people)
	f.sql(2, "UPDATE waitlist_entries SET confirm_owed = 0")
	f.due(f.now(), 2)
	r := f.starts(setup{open: open})
	letGo := dbfail.HoldTurn(t, f.file(-1))
	r.writesIn(0, "zz-new")
	r.writesIn(1, "zz-new")
	r.waitToBeCounted(open / 2)
	r.SendMail(context.Background())
	f.is("ORG-AC30 with one that has an email to its list, opened were", r.opened(), "0x1 1x1 2x1")
	f.later(f.now().Add(time.Hour))
	support.Comes(t, "the one that may not send to be closed", func() (any, bool) {
		r.orgs.CloseIdle()
		now, _ := r.orgs.Count()
		return now, now == 2
	})
	letGo()
	r.settled()
	f.is("ORG-AC30 once there is a place to count again, opened were", r.opened(), "0x1 1x1 2x1")
	r.sends(2 + people)
	for _, line := range newsOf(2, people) {
		if n := strings.Count(strings.Join(f.emailsOut(), "\n"), line); n != 1 {
			t.Errorf("PAY-R18 %q went out %d times, want once", line, n)
		}
	}
	r.stops()
}
