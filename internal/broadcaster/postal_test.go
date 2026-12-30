package broadcaster

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
)

// Who writes and where people can write to them, in the emails to a waitlist (T72 of phase 6). What is
// expected comes from LCH-R17, LCH-R16, LCH-AC16 and E21. The addresses are made up.

const (
	streetOne = "1 Sample Street\n00000 Exampletown"
	streetTwo = "PO Box 12\n00000 Otherville"
)

func (s *troubled) Postal() (string, error) {
	if err := s.ask("postal"); err != nil {
		return "", err
	}
	return s.Store.Postal()
}

// writesFrom orders an email to everybody on the waitlist, with an address that is kept from then on.
func writesFrom(t *testing.T, s *store.Store, id, postal string) {
	t.Helper()
	if _, err := s.BroadcastToWaitlist(store.Broadcast{ID: id, WaitlistID: "wl", Subject: id, Body: "Come in.", Postal: &postal}, nil); err != nil {
		t.Fatal(err)
	}
}

// footOf is what a plain email says after its text, without the address of the way out.
func footOf(e postbox.Email) string {
	parts := strings.Split(strings.TrimSpace(e.Text), "\n\n")
	last := parts[len(parts)-1]
	foot, _, _ := strings.Cut(last, "Leave the list: ")
	return foot + "Leave the list"
}

const joinedIt = "You get this because you joined Launch\n"

// TestEachEmailHasTheAddressAsItIsNow: it is read as an email goes out, so a list that was ordered before
// there was one, one that is half sent, and one that is tried again have the newest.
func TestEachEmailHasTheAddressAsItIsNow(t *testing.T) { // LCH-R17, LCH-AC16, T72
	t.Parallel()
	s, box, w := waitlist(t, "Launch", joined{"ada@example.com", "Ada"}, joined{"ben@example.com", "Ben"}, joined{"cem@example.com", "Cem"})
	w.Organization = func() (string, error) { return "Boxworks", nil }
	w.BatchSize = 1 // one email in each round
	goes := func(want string) {
		t.Helper()
		had := len(box.Got())
		if _, err := w.RunOnce(); err != nil {
			t.Fatal(err)
		}
		all := box.Got()
		if len(all) != had+1 {
			t.Fatalf("LCH-R17 a round sent %d emails, want one", len(all)-had)
		}
		if got := footOf(all[had].Open(t)); got != want {
			t.Errorf("LCH-R17 the foot is %q, want %q", got, want)
		}
	}
	broadcast(t, s, "Before the update", "Come in.")
	goes(joinedIt + "Boxworks\nLeave the list") // it goes on without one
	writesFrom(t, s, "b2", streetOne)
	goes(joinedIt + "Boxworks\n" + streetOne + "\nLeave the list")
	writesFrom(t, s, "b3", streetTwo)
	goes(joinedIt + "Boxworks\n" + streetTwo + "\nLeave the list")
}

// TestAnInstallNamesNobodyElse: the foot is as it was, with the address where there is one.
func TestAnInstallNamesNobodyElse(t *testing.T) { // LCH-R16, E21
	t.Parallel()
	for postal, want := range map[string]string{"": joinedIt + "Leave the list", streetOne: joinedIt + streetOne + "\nLeave the list"} {
		s, box, w := waitlist(t, "Launch", joined{"ada@example.com", "Ada"})
		writesFrom(t, s, "b1", postal)
		if got := footOf(received(t, w, box)["ada@example.com"]); got != want {
			t.Errorf("LCH-R16 with the address %q the foot is %q, want %q", postal, got, want)
		}
	}
}

// TestAnEmailWaitsForWhatStandsAtItsFoot: where the name or the address can't be read nobody gets an email
// without it, no try is counted, and it goes once it can.
func TestAnEmailWaitsForWhatStandsAtItsFoot(t *testing.T) { // LCH-R17, T72
	t.Parallel()
	for _, what := range []string{"the address", "the name"} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w, s, box := atWork(t, 2)
			w.BatchSize = 10
			broken := true
			s.breaksWhen(func(asked string, _ int) error {
				if broken && what == "the address" && asked == "postal" {
					return errFull
				}
				return nil
			})
			w.Organization = func() (string, error) {
				if broken && what == "the name" {
					return "", errFull
				}
				return "Boxworks", nil
			}
			writes(t, s, "b1")
			for range 4 { // more often than an email is tried
				if n, err := w.RunOnce(); n != 0 || !errors.Is(err, errFull) {
					t.Errorf("LCH-R17 while %s can't be read a round sends %d emails and says %v, want none and why", what, n, err)
				}
			}
			var stands string
			if err := s.DB().QueryRow("SELECT group_concat(status || ' ' || attempts, ', ') FROM deliveries").Scan(&stands); err != nil || stands != "pending 0, pending 0" || len(box.got()) != 0 {
				t.Errorf("LCH-R17 while %s can't be read the emails are %q (%v), and %q got one; want them to wait untried", what, stands, err, box.got())
			}
			broken = false
			if _, err := w.RunOnce(); err != nil {
				t.Fatal(err)
			}
			got := box.got()
			slices.Sort(got)
			if fmt.Sprint(got) != "[p1@example.com p2@example.com]" {
				t.Errorf("LCH-R17 once %s can be read %q have the email, want both", what, got)
			}
		})
	}
}
