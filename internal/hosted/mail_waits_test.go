package hosted_test

import (
	"fmt"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Only so many emails wait for the main database to count them, so that one that is busy keeps
// no more organizations open than that (ORG-AC30). The driver is in background_test.go.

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
