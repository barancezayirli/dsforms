package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

// What stands at the foot of the email that confirms a sign-up (T71 of phase 6): on the hosted service who sends it, and
// their postal address once they gave one, as at the foot of an email to the whole list. On an install the address alone,
// where one is kept. What is expected comes from what the acceptable use and the privacy page say (LCH-R3), LCH-R16 and
// LCH-R17. Each of the ways in which such an email goes out is tried.

// joinsBy are those ways on the service, each for an address that isn't on the list yet.
var joinsBy = map[string]func(f *joinsAcme, email string){
	"typed on the website": func(f *joinsAcme, email string) {
		f.n++
		thanked(f.t, "a sign-up", writes(f.t, f.hosted, 300+f.n, "/w/w1", chrome, "email="+strings.ReplaceAll(email, "@", "%40")))
		f.settled()
	},
	"by a step of a form": func(f *joinsAcme, email string) { f.asks(email) },
	"tried later": func(f *joinsAcme, email string) {
		f.spring(email)
		f.owes(email)
		f.round()
	},
}

// owes has Acme owe a confirmation from before.
func (f *joinsAcme) owes(email string) {
	f.t.Helper()
	f.in(f.acme, func(s *store.Store) {
		if _, err := s.DB().Exec("UPDATE waitlist_entries SET confirm_owed = 1 WHERE waitlist_id = 'w1' AND email = ?", email); err != nil {
			f.t.Fatal(err)
		}
	})
}

func (f *joinsAcme) round() {
	f.behind.Round(context.Background())
	f.settled()
}

// writesFrom has Ada write to everyone on w1, with this address typed beside it.
func (f *joinsAcme) writesFrom(subject, postal string) {
	f.t.Helper()
	ada := f.as(f.ada, f.acme)
	must(f.t, sendsLetter(f.t, ada, ada.at(toSpring), writtenOn(subject, postal)), http.StatusFound)
}

func TestEveryConfirmationNamesWhoeverSendsIt(t *testing.T) { // LCH-R3, LCH-R17
	t.Parallel()
	for how, joins := range joinsBy {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			f := newJoinsAcme(t, 100)
			joins(f, "first@people.example")
			hasAtItsFoot(t, "LCH-R3 without an address it goes all the same,", mailTo(t, f.box, "first@people.example", 1), joinedSpring, acmeName)

			if how == "tried later" { // owed since before the address was given, and sent after it
				f.spring("between@people.example")
				f.owes("between@people.example")
			}
			f.writesFrom("zz-doors", aPostalAddress)
			lines := []string{acmeName, "1 Sample Street", "00000 Exampletown"}
			hasAtItsFoot(t, "LCH-R17 the email to the whole list,", mailTo(t, f.box, "first@people.example", 2), joinedSpring, lines...)
			joins(f, "second@people.example")
			hasAtItsFoot(t, "LCH-R3 once there is an address,", mailTo(t, f.box, "second@people.example", 1), joinedSpring, lines...)
			if how == "tried later" {
				var it bool
				for _, m := range lettersTo(f.box, "between@people.example") {
					if e := m.Open(t); e.Subject == "You are in" {
						it = true
						hasAtItsFoot(t, "LCH-R3 owed since before,", e, joinedSpring, lines...)
					}
				}
				if !it {
					t.Error("LCH-R3 the confirmation that was owed since before never went out")
				}
			}

			f.writesFrom("zz-moved", anotherPostal)
			joins(f, "third@people.example")
			hasAtItsFoot(t, "LCH-R3 with another address,", mailTo(t, f.box, "third@people.example", 1), joinedSpring, acmeName, "PO Box 12", "00000 Otherville")
		})
	}
}

// TestAConfirmationHasNothingOfAnotherOrganization: neither its name nor its address.
func TestAConfirmationHasNothingOfAnotherOrganization(t *testing.T) { // LCH-R3, LCH-R17
	t.Parallel()
	f := newJoinsAcme(t, 100)
	f.letterOfIsOver(f.hosted.box)
	f.writesFrom("zz-doors", aPostalAddress)
	f.addsWaitlist(f.hosted.box, store.Waitlist{ID: "zz-b1", Name: "Autumn", ConfirmSubject: "You are in", ConfirmBody: "Thank you."})
	thanked(t, "a sign-up", writes(t, f.hosted, 399, "/w/zz-b1", chrome, "email=other%40people.example"))
	e := mailTo(t, f.box, "other@people.example", 1)
	hasAtItsFoot(t, "LCH-R3 of the other one,", e, "You get this because you joined Autumn", boxName)
	for _, word := range []string{acmeName, "Sample Street"} {
		if strings.Contains(e.Text, word) {
			t.Errorf("LCH-R3 the other organization's confirmation has %q", word)
		}
	}
}

// waysOnAnInstall are the ways of an install: the paths that somebody writes to, and whether the first try is refused.
var waysOnAnInstall = map[string]struct {
	step, later bool
}{
	"typed on the website":       {},
	"typed, and tried later":     {later: true},
	"by a step of a form":        {step: true},
	"by a step, and tried later": {step: true, later: true},
}

// TestAConfirmationOfAnInstallHasItsAddressAndNoName: as an email to the whole list, which has a name of nobody there.
func TestAConfirmationOfAnInstallHasItsAddressAndNoName(t *testing.T) { // LCH-R3, LCH-R16, LCH-R17
	t.Parallel()
	for how, way := range waysOnAnInstall {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			onAClockThatStands(t, func(t *testing.T) {
				k := &thanks{says: func(_ string, n int) error {
					if way.later && n == 1 {
						return errors.New("451 zz-try again later")
					}
					return nil
				}}
				r, s := thanking(t, "", 1, k)
				aForm(t, s, "f1", "Quote request")
				ofSteps(t, s, "f1", "waitlist w1")
				tries := 1
				if way.later {
					tries = 2
				}
				for n, postal := range []string{"", aPostalAddress, anotherPostal, ""} {
					who := fmt.Sprintf("p%d@example.com", n)
					// An address is kept with an email to the whole list, which nobody sends here.
					if n > 0 {
						if _, err := s.BroadcastToWaitlist(store.Broadcast{ID: fmt.Sprint("b", n), WaitlistID: "w1", Subject: "News", Body: "Soon.", Postal: &postal}, nil); err != nil {
							t.Fatal(err)
						}
					}
					joinsInstall(t, r, n, way.step, who)
					time.Sleep(time.Hour)
					if got, want := k.footOf(who), "|"+postal; k.count(who) != tries || got != want {
						t.Errorf("LCH-R3 with the address %q the confirmation is sent %d times and has %q at its foot, want %d and %q", postal, k.count(who), got, tries, want)
					}
				}
			})
		})
	}
}

func joinsInstall(t *testing.T, r http.Handler, n int, step bool, who string) {
	t.Helper()
	if step {
		writesAs(t, r, n, who)
		return
	}
	if a := writes(t, r, n, "/w/w1", asJSON, "email="+strings.ReplaceAll(who, "@", "%40")); a.status != http.StatusOK {
		t.Fatalf("a sign-up is answered %d", a.status)
	}
}

func (k *thanks) footOf(to string) string {
	k.Lock()
	defer k.Unlock()
	return k.feet[to]
}

// TestAConfirmationWaitsForWhatStandsAtItsFoot: the address can't be read, as a database is that is busy for too long. None
// goes out without it, the visitor is told the same, and once it can be read it goes, whole and once. The email to a whole list
// does the same (TestAnEmailWaitsForWhatStandsAtItsFoot).
func TestAConfirmationWaitsForWhatStandsAtItsFoot(t *testing.T) { // LCH-R3, LCH-R17
	t.Parallel()
	for _, step := range []bool{false, true} {
		t.Run(fmt.Sprint("by a step: ", step), func(t *testing.T) {
			t.Parallel()
			onAClockThatStands(t, func(t *testing.T) {
				k := &thanks{}
				r, s := thanking(t, "", 1, k)
				aForm(t, s, "f1", "Quote request")
				ofSteps(t, s, "f1", "waitlist w1")
				does := func(query string) {
					t.Helper()
					if _, err := s.DB().Exec(query); err != nil {
						t.Fatal(err)
					}
				}
				joinsInstall(t, r, 0, step, "before@example.com")
				time.Sleep(time.Second)
				postal := aPostalAddress
				if _, err := s.BroadcastToWaitlist(store.Broadcast{ID: "b1", WaitlistID: "w1", Subject: "News", Body: "Soon.", Postal: &postal}, nil); err != nil {
					t.Fatal(err)
				}
				does("ALTER TABLE settings RENAME TO zz_settings")
				joinsInstall(t, r, 1, step, "ada@example.com")
				time.Sleep(30 * time.Second)
				if n := k.count("ada@example.com"); n != 0 {
					t.Errorf("LCH-R3 while the address can't be read %d confirmations go out, with %q at the foot", n, k.footOf("ada@example.com"))
				}
				does("ALTER TABLE zz_settings RENAME TO settings")
				time.Sleep(24 * time.Hour)
				if n, foot := k.count("ada@example.com"), k.footOf("ada@example.com"); n != 1 || foot != "|"+aPostalAddress {
					t.Errorf("LCH-R3 once it can be read %d confirmations went out, the last with %q at its foot; want one, with the address", n, foot)
				}
			})
		})
	}
}

// TestAConfirmationOfTheServiceWaitsForItsAddress is the same on the service, however it goes out.
func TestAConfirmationOfTheServiceWaitsForItsAddress(t *testing.T) { // LCH-R3, LCH-R17
	t.Parallel()
	for how, joins := range joinsBy {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			f := newJoinsAcme(t, 100)
			f.writesFrom("zz-doors", aPostalAddress)
			mailTo(t, f.box, "p1@example.org", 1)
			f.settled()
			name := func(from, to string) {
				t.Helper()
				f.in(f.acme, func(s *store.Store) {
					if _, err := s.DB().Exec("ALTER TABLE " + from + " RENAME TO " + to); err != nil {
						t.Fatal(err)
					}
				})
			}
			name("settings", "zz_settings")
			joins(f, "ada@people.example")
			if n := len(lettersTo(f.box, "ada@people.example")); n != 0 {
				t.Errorf("LCH-R3 while the address can't be read %d confirmations go out", n)
			}
			name("zz_settings", "settings")
			for range 3 {
				f.later(time.Hour)
				f.round()
			}
			all := lettersTo(f.box, "ada@people.example")
			if len(all) != 1 {
				t.Fatalf("LCH-R3 once it can be read %d confirmations went out, want one", len(all))
			}
			hasAtItsFoot(t, "LCH-R3 once it can be read,", all[0].Open(t), joinedSpring, acmeName, "1 Sample Street", "00000 Exampletown")
		})
	}
}
