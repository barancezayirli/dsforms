package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// A whole database as it is at one moment, for the file with everything of an organization (T28
// of phase 3). What the file makes of it is in internal/takeout.

// full is a box with something of everything, and what a file of it has to say.
func full(t *testing.T) *box {
	t.Helper()
	b, _ := inFile(t)
	b.comes("m1", 100)
	b.comes("m2", 100)
	same := b.typed("m0", "f1") // in the same second as m2
	_, err := b.TakeSubmission(same, b.limits(100, 100))
	b.must(err)
	other := b.typed("other", "f2")
	_, err = b.TakeSubmission(other, b.limits(100, 100))
	b.must(err)
	b.comes("waits", 0)
	b.spam("h1", 100)
	b.spam("h2", 100)
	b.spam("hidden", 0)
	b.joins("p1", 100)
	b.joins("p2", 0) // on the list, and waits
	b.joins("p3", 100)
	_, err = b.TakeEntry(b.person("elsewhere", "w2"), b.limits(100, 100))
	b.must(err)
	_, err = b.AddFilterRule(screen.KindBlock, screen.TypeDomain, "spam.example", "")
	b.must(err)
	for _, id := range []string{"b1", "b2"} {
		_, err = b.BroadcastToWaitlist(Broadcast{ID: id, WaitlistID: "w1", Subject: "News " + id, Body: "Soon."}, nil)
		b.must(err)
	}
	b.must2("UPDATE broadcasts SET created_at = '2027-03-11 10:00:00' WHERE id = 'b1'")
	b.must2("UPDATE broadcasts SET created_at = '2027-03-11 09:00:00' WHERE id = 'b2'")
	// Each has a time of its own, whatever second it is made in, and the newest comes first.
	for _, table := range []string{"forms", "waitlists"} {
		b.must2("UPDATE " + table + " SET created_at = '2027-03-10 09:00:00' WHERE id IN ('f1', 'w1')")
		b.must2("UPDATE " + table + " SET created_at = '2027-03-10 10:00:00' WHERE id IN ('f2', 'w2')")
	}
	var one string
	b.must(b.DB().QueryRow("SELECT id FROM deliveries WHERE broadcast_id = 'b1' AND email LIKE '%-p1@%'").Scan(&one))
	b.must(b.MarkDeliveryFailed(one, "550 no such mailbox", 1, time.Time{}))
	return b
}

func (b *box) must2(query string) {
	b.t.Helper()
	_, err := b.DB().Exec(query)
	b.must(err)
}

// tells is all that a whole database tells, by what is asked, a line each.
func tells(w *Whole) map[string]func() (string, error) {
	var all []string
	line := func(format string, args ...any) { all = append(all, fmt.Sprintf(format, args...)) }
	message := func(sub Submission) error {
		line("%s %s %s", sub.ID, sub.IP, sub.CreatedAt.UTC().Format(time.TimeOnly))
		return nil
	}
	person := func(e WaitlistEntry) error { line("%s at %d", e.ID, e.Position); return nil }
	said := func(ask func() error) func() (string, error) {
		return func() (string, error) {
			all = nil
			err := ask()
			return strings.Join(all, ", "), err
		}
	}
	sorted := func(ask func() error) func() (string, error) {
		return func() (string, error) {
			all = nil
			err := ask()
			slices.Sort(all)
			return strings.Join(all, ", "), err
		}
	}
	return map[string]func() (string, error){
		"the forms": said(func() error {
			forms, err := w.Forms()
			for _, f := range forms {
				line("%s", f.Name)
			}
			return err
		}),
		"the waitlists": said(func() error {
			lists, err := w.Waitlists()
			for _, l := range lists {
				line("%s", l.Name)
			}
			return err
		}),
		"the rules": said(func() error {
			rules, err := w.Rules()
			for _, r := range rules {
				line("%s %s", r.Kind, r.Value)
			}
			return err
		}),
		"what is left out": said(func() error {
			n, err := w.LeftOut()
			line("%d messages, %d sign-ups, %d held", n.Messages, n.SignUps, n.Held)
			return err
		}),
		"the messages":                    said(func() error { return w.Messages("f1", message) }),
		"the messages in no order":        sorted(func() error { return w.MessagesAsTheyCome("f1", message) }),
		"the held ones":                   said(func() error { return w.Held("f1", message) }),
		"the held ones in no order":       sorted(func() error { return w.HeldAsTheyCome("f1", message) }),
		"the sign-ups":                    said(func() error { return w.SignUps("w1", person) }),
		"the sign-ups without a position": sorted(func() error { return w.SignUpsAsTheyCome("w1", person) }),
		"why one is held": said(func() error {
			reasons, err := w.Reasons("h1")
			for _, r := range reasons {
				line("%s %d", r.Check, r.Weight)
			}
			return err
		}),
		"the emails": said(func() error {
			return w.Sent(func(b Broadcast) error { line("%s to %s", b.Subject, b.WaitlistID); return nil })
		}),
		// The emails in their order, and the people of each in none.
		"whom they were for": said(func() error {
			var of []string
			people := map[string][]string{}
			err := w.Recipients(func(s SentTo) error {
				if people[s.BroadcastID] == nil {
					of = append(of, s.BroadcastID)
				}
				people[s.BroadcastID] = append(people[s.BroadcastID], fmt.Sprintf("%s of %s %s %q", s.Email, s.WaitlistID, s.Status, s.Error))
				return nil
			})
			for _, id := range of {
				slices.Sort(people[id])
				line("%s: %s", id, strings.Join(people[id], " and "))
			}
			return err
		}),
	}
}

// inFull is what full holds, by the rules of PAY-AC34: of what waits there is the number alone,
// and of a held one that can't be read; a position counts those who wait before it.
var inFull = map[string]string{
	"the forms":                       "Form f2, Form f1",
	"the waitlists":                   "List w2, List w1",
	"the rules":                       "block spam.example",
	"what is left out":                "1 messages, 1 sign-ups, 1 held",
	"the messages":                    "m0 " + visitor + " 12:02:00, m2 " + visitor + " 12:02:00, m1 " + visitor + " 12:01:00",
	"the messages in no order":        "m0 " + visitor + " 12:02:00, m1 " + visitor + " 12:01:00, m2 " + visitor + " 12:02:00",
	"the held ones":                   "h2 " + visitor + " 12:05:00, h1 " + visitor + " 12:04:00",
	"the held ones in no order":       "h1 " + visitor + " 12:04:00, h2 " + visitor + " 12:05:00",
	"the sign-ups":                    "p1 at 1, p3 at 3",
	"the sign-ups without a position": "p1 at 0, p3 at 0",
	"why one is held":                 "markup 5, repeat 4",
	"the emails":                      "News b2 to w1, News b1 to w1",
	"whom they were for": `b2: qx7typed-p1@example.com of w1 pending "" and qx7typed-p3@example.com of w1 pending "", ` +
		`b1: qx7typed-p1@example.com of w1 failed "550 no such mailbox" and qx7typed-p3@example.com of w1 pending ""`,
}

func (b *box) whole(ctx context.Context) *Whole {
	b.t.Helper()
	w, err := ReadWhole(ctx, b.Store)
	b.must(err)
	b.t.Cleanup(func() { b.must(w.Close()) })
	return w
}

func (b *box) tellsAll(what string, w *Whole, want map[string]string) {
	b.t.Helper()
	asks := tells(w)
	if len(asks) != len(want) {
		b.t.Errorf("PAY-AC34 it is asked %d things, and %d are known here", len(asks), len(want))
	}
	for name, ask := range asks {
		got, err := ask()
		if err != nil || got != want[name] {
			b.t.Errorf("PAY-AC34 %s %s: %s, %v\nwant %s", what, name, got, err, want[name])
		}
	}
}

func TestAWholeDatabaseTellsWhatCanBeSeen(t *testing.T) { // PAY-AC34, PAY-R20
	t.Parallel()
	b := full(t)
	w := b.whole(t.Context())
	b.tellsAll("of everything", w, inFull)
	// Nothing of what is not told of: neither what they typed nor who they are.
	for what, each := range map[string]func(func(Submission) error) error{
		"in": func(do func(Submission) error) error { return w.Messages("f1", do) }, "held": func(do func(Submission) error) error { return w.HeldAsTheyCome("f1", do) },
	} {
		b.must(each(func(sub Submission) error {
			if sub.ID == "waits" || sub.ID == "hidden" || !strings.Contains(sub.RawData, sub.ID) {
				t.Errorf("PAY-AC34 among those that are %s is %s, with %s", what, sub.ID, sub.RawData)
			}
			return nil
		}))
	}
}

// TestAWholeDatabaseIsOfOneMoment: whoever writes meanwhile does not wait for it, and it shows
// nothing of that, so that no half of the file is newer than the other.
func TestAWholeDatabaseIsOfOneMoment(t *testing.T) { // PAY-AC34, PAY-R20
	t.Parallel()
	b := full(t)
	w := b.whole(t.Context())
	b.comes("later", 100)
	b.spam("later-held", 100)
	b.joins("later-person", 100)
	b.must(b.CreateForm(Form{ID: "f3", Name: "Later"}))
	b.must(b.DeleteSubmission("m1"))
	b.must(b.DeleteForm("f2"))
	b.must(b.DeleteWaitlist("w1"))
	b.must2("DELETE FROM filter_rules")
	b.tellsAll("with changes since", w, inFull)
	now := b.whole(t.Context())
	if got, err := tells(now)["the forms"](); err != nil || !strings.Contains(got, "Later") || strings.Contains(got, "f2") {
		t.Errorf("PAY-AC34 the next one has the forms %s, %v", got, err)
	}
}

// TestAnEndedReadIsAnError and never a shorter list: the file would look whole.
func TestAnEndedReadIsAnError(t *testing.T) { // PAY-AC34, PAY-R20
	t.Parallel()
	b := full(t)
	ctx, stop := context.WithCancel(t.Context())
	w := b.whole(ctx)
	stop()
	// Go ends what was begun with ctx beside whoever stops it.
	support.Comes(t, "the moment to be let go", func() (any, bool) {
		_, err := w.LeftOut()
		return err, err != nil
	})
	for name, ask := range tells(w) {
		if got, err := ask(); err == nil {
			t.Errorf("PAY-AC34 once it was stopped, %s are %q and no error", name, got)
		}
	}
	if none, err := ReadWhole(ctx, b.Store); err == nil || none != nil {
		t.Errorf("PAY-AC34 once it was stopped a new one begins: %v", err)
	}
	b.must(w.Close())
	b.must(w.Close()) // twice is no error
}

// TestWhoeverWritesTheFileCanStop: a disk that is full ends the reading, and is what it says.
func TestWhoeverWritesTheFileCanStop(t *testing.T) { // PAY-AC34, PAY-R20
	t.Parallel()
	w := full(t).whole(t.Context())
	enough := errors.New("zz no space left")
	for name, read := range map[string]func(times *int) error{
		"messages":  func(n *int) error { return w.Messages("f1", func(Submission) error { *n++; return enough }) },
		"held ones": func(n *int) error { return w.Held("f1", func(Submission) error { *n++; return enough }) },
		"sign-ups":  func(n *int) error { return w.SignUps("w1", func(WaitlistEntry) error { *n++; return enough }) },
		"emails":    func(n *int) error { return w.Sent(func(Broadcast) error { *n++; return enough }) },
		"people":    func(n *int) error { return w.Recipients(func(SentTo) error { *n++; return enough }) },
	} {
		times := 0
		if err := read(&times); !errors.Is(err, enough) || times != 1 {
			t.Errorf("PAY-AC34 the %s go on for %d after the first could not be written, and say %v", name, times, err)
		}
	}
}

// TestAWholeDatabaseWithADamagedRowIsAnError, and not one without that row.
func TestAWholeDatabaseWithADamagedRowIsAnError(t *testing.T) { // PAY-AC34, T15-AC2
	t.Parallel()
	b := full(t)
	for _, damage := range []struct{ query, asks string }{
		{"UPDATE forms SET created_at = 'zz' WHERE id = 'f2'", "the forms"},
		{"UPDATE waitlists SET created_at = 'zz' WHERE id = 'w2'", "the waitlists"},
		{"UPDATE submissions SET created_at = 'zz' WHERE id = 'm1'", "the messages, the messages in no order"},
		{"UPDATE submissions SET created_at = 'zz' WHERE id = 'h1'", "the held ones, the held ones in no order"},
		{"UPDATE waitlist_entries SET created_at = 'zz' WHERE id = 'p3'", "the sign-ups, the sign-ups without a position"},
		{"UPDATE broadcasts SET created_at = 'zz' WHERE id = 'b2'", "the emails"},
		{"UPDATE deliveries SET updated_at = 'zz' WHERE broadcast_id = 'b2'", "whom they were for"},
	} {
		b.must2(damage.query)
		asks := tells(b.whole(t.Context()))
		for name := range strings.SplitSeq(damage.asks, ", ") {
			if got, err := asks[name](); err == nil {
				t.Errorf("PAY-AC34 after %s %s are %q and no error", damage.query, name, got)
			}
		}
	}
}

// TestTheSizeOfADatabaseHasWhatItsLogStillHolds: with it the service asks whether there is room
// for a file.
func TestTheSizeOfADatabaseHasWhatItsLogStillHolds(t *testing.T) { // PAY-AC34
	t.Parallel()
	b, _ := inFile(t)
	before, err := Size(b.Store)
	b.must(err)
	const more = 3 << 20
	b.later()
	sub := b.typed("large", "f1")
	sub.RawData = `{"message":"` + strings.Repeat("x", more) + `"}`
	_, err = b.TakeSubmission(sub, b.limits(9, 9))
	b.must(err)
	after, err := Size(b.Store)
	if grown := after - before; err != nil || before <= 0 || grown < more || grown > 5*more {
		t.Errorf("PAY-AC34 with %d bytes more it grew from %d to %d, %v", more, before, after, err)
	}
	b.must(b.Close())
	if n, err := Size(b.Store); err == nil {
		t.Errorf("PAY-AC34 of a database that is closed the size is %d and no error", n)
	}
}
