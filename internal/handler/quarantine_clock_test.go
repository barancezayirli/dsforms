package handler

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// atMoment is the Limits of an install with a clock that stands still.
type atMoment struct {
	NoLimits
	now time.Time
}

func (a atMoment) Now() time.Time { return a.now }

// claimed is a mailer that says which claim stood while it sent.
type claimed struct {
	read func() (string, error)
	saw  chan string
}

func (c claimed) SendNotification(store.Form, store.Submission) error {
	until, err := c.read()
	if err != nil {
		until = err.Error()
	}
	c.saw <- until
	return nil
}

// What is given back is claimed by the clock of the Limits, which is the one the night that
// sends again goes by. A claim by another clock would hold it back, or let it go twice.
func TestAHeldMessageGivenBackIsClaimedByTheClockOfTheLimits(t *testing.T) { // T15-AC2
	t.Parallel()
	in := newInside(t)
	if err := in.s.CreateForm(store.Form{ID: "f", Name: "Contact", EmailTo: "ada@example.com"}); err != nil {
		t.Fatal(err)
	}
	if _, err := in.s.DB().Exec("INSERT INTO submissions (id, form_id, data, ip, is_held, held_at, notified) VALUES ('h', 'f', '{}', '', 1, datetime('now'), 0)"); err != nil {
		t.Fatal(err)
	}
	mail := claimed{saw: make(chan string, 1), read: func() (until string, err error) {
		err = in.s.DB().QueryRow("SELECT claimed_until FROM runs WHERE submission_id = 'h'").Scan(&until)
		return until, err
	}}
	in.quarantine.Limits = atMoment{now: time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)}
	in.quarantine.Notifier = mail
	if a := in.post("/admin/quarantine/picked", url.Values{"do": {"restore"}, "ids": {"h"}}); a.kind != "success" {
		t.Fatalf("told %q %q", a.kind, a.told)
	}
	until := support.Within(t, support.Hangs, mail.saw, "the email of what was given back")
	if want := "2001-02-03"; !strings.HasPrefix(until, want) {
		t.Errorf("claimed until %q, want a time of %s", until, want)
	}
}
