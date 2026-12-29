package main

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

// The owner removes the person, or the person leaves by the link, after the step put them on the
// waitlist and before the confirmation went out (T37 of phase 4; AC21, AC22, E4, E5, E38). The later
// try puts nobody back and sends nothing. The driver is in step_waitlist_test.go.

// ownerRemoved are the words of such a line, beside theyLeft: like it, not done, without "Try again".
const ownerRemoved = "Removed from the list"

// meanwhile are the ways off a waitlist, and what the line of the step says of each.
var meanwhile = map[string]struct {
	leaves, removed bool
	says            string
}{
	"removed":               {removed: true, says: ownerRemoved},
	"left":                  {leaves: true, says: theyLeft},
	"left and then removed": {leaves: true, removed: true, says: theyLeft},
}

// ownerRemoves has the owner remove somebody on the page of the waitlist.
func ownerRemoves(t *testing.T, v *visitor, s *store.Store, email string) {
	t.Helper()
	id := value(t, s.DB(), "SELECT id FROM waitlist_entries WHERE waitlist_id = 'w1' AND email = ?", email)
	must(t, v.post("/admin/waitlists/w1/entries/"+id+"/delete", nil), http.StatusFound)
}

// TestALaterTryPutsNobodyBack: it comes by itself, a minute after the mail server refused the
// confirmation for now. A new message puts back whom the owner removed, as before, and not who left.
func TestALaterTryPutsNobodyBack(t *testing.T) { // ACT-AC21, ACT-AC22, E4, E38
	t.Parallel()
	for how, off := range meanwhile {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			onAClockThatStands(t, func(t *testing.T) {
				k := &thanks{says: func(to string, n int) error {
					if to != "sent@example.com" && n == 1 {
						return errors.New("451 zz-try again later")
					}
					return nil
				}}
				r, s := thanking(t, "", 1, k)
				v := admin(t, r)
				aForm(t, s, "f1", "Quote request")
				ofSteps(t, s, "f1", "waitlist w1")
				people := []string{"sent@example.com", "ada@example.com", "soon@example.com", "stays@example.com"}
				for n, who := range people {
					writesAs(t, r, n, who)
					time.Sleep(time.Second)
				}
				line := func(when, who string) (says string, done, again bool) {
					t.Helper()
					id := value(t, s.DB(), "SELECT id FROM submissions WHERE json_extract(data, '$.email') = ? ORDER BY rowid LIMIT 1", who)
					one := happenedOn(mainOf(must(t, v.get("/admin/forms/f1/submissions/"+id), http.StatusOK))).lineOf(t, "ACT-AC22 "+when, 1, 1)
					return one.words, one.done, one.again != nil
				}
				for _, who := range people[:3] {
					if off.leaves {
						leavesByMail(t, "E38", r, leaveLink(t, s, "w1", who))
					}
					if off.removed {
						ownerRemoves(t, v, s, who)
					}
				}
				writesAs(t, r, 10, "soon@example.com") // writes again before the later try of the first message
				time.Sleep(24 * time.Hour)

				isOn := func(when string, want ...string) {
					t.Helper()
					var got []string
					for _, one := range peopleOf(t, s, "w1") {
						if !strings.HasSuffix(one, " left") {
							_, one, _ = strings.Cut(one, " ")
							got = append(got, one)
						}
					}
					if !slices.Equal(got, want) {
						t.Errorf("ACT-AC22 %s these are on the list: %q, want %q", when, got, want)
					}
				}
				// Of "soon" the second message is a new one: its own first confirmation goes out.
				if off.leaves {
					isOn("a day later", "stays@example.com stays")
					k.went(t, "ACT-AC22 a day later", map[string]int{"sent@example.com": 1, "ada@example.com": 1, "soon@example.com": 1, "stays@example.com": 2})
				} else {
					isOn("a day later", "stays@example.com stays", "soon@example.com soon")
					k.went(t, "ACT-AC22 a day later", map[string]int{"sent@example.com": 1, "ada@example.com": 1, "soon@example.com": 2, "stays@example.com": 2})
				}
				if says, done, again := line("a day later", "ada@example.com"); !strings.Contains(says, off.says) || done || again {
					t.Errorf("ACT-AC22 a day later the line reads %q (done: %v, \"Try again\": %v), want %q of one that is not done", says, done, again, off.says)
				}
				if got := standsOf(t, s, "ada@example.com"); !strings.HasPrefix(got, "left_out") {
					t.Errorf("ACT-AC22 a day later the step is %q, want it left out", got)
				}
				if says, done, _ := line("a day later", "sent@example.com"); !strings.Contains(says, numberOn(1)) || !done {
					t.Errorf("ACT-R11 the line of a step that was done before reads %q (done: %v), want what it did", says, done)
				}

				writesAs(t, r, 11, "ada@example.com")
				time.Sleep(24 * time.Hour)
				if off.leaves {
					isOn("after a new message", "stays@example.com stays")
					if got := k.count("ada@example.com"); got != 1 {
						t.Errorf("E38 who left got %d confirmations tried, want the one from before", got)
					}
					return
				}
				isOn("after a new message", "stays@example.com stays", "soon@example.com soon", "ada@example.com ada")
				if got := k.count("ada@example.com"); got != 2 {
					t.Errorf("ACT-AC22 after a new message the confirmation was tried %d times in all, want one more", got)
				}
				if got := standsOf(t, s, "ada@example.com"); !strings.HasPrefix(got, "done") {
					t.Errorf("ACT-AC22 the step of the new message is %q, want done", got)
				}
			})
		})
	}
}

// TestTryAgainPutsNobodyBack: every try was used up, the person went off the list, and somebody
// presses the button of a page that is open since before, twice.
func TestTryAgainPutsNobodyBack(t *testing.T) { // ACT-AC21, ACT-AC22, ACT-AC13, E38
	t.Parallel()
	for how, off := range meanwhile {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			f := newListed(t, 2)
			f.mailSays("451 zz-later")
			id := f.asks("Ada", "ada@example.com")
			f.hasOn("ACT-AC21 after the first try", "w1", 2, "3 ada@example.com Ada")
			f.sql("UPDATE runs SET state = 'failed', why = 'tries', tries = 5, not_before = ''")
			f.mailSays("")
			if off.leaves {
				leavesByMail(t, "E38", f.r, leaveLink(t, f.s, "w1", "ada@example.com"))
			}
			if off.removed {
				ownerRemoves(t, f.v, f.s, "ada@example.com")
			}
			before := everythingOf(t, f.s, "w1")
			for range 2 {
				_ = f.v.lands(f.v.post(againAt("", "f1", id, f.run(id, 1)), nil)) // whether there is still a button is open
				f.ends(id, 1)
			}
			if now := everythingOf(t, f.s, "w1"); now != before {
				t.Errorf("ACT-AC22 after \"Try again\" the list is\n%s\nwas\n%s", now, before)
			}
			f.wrote("ACT-AC22 after \"Try again\"")
			f.theLine("ACT-AC22 after \"Try again\"", id, 1, 1, "left_out", off.says)

			next := f.asks("Ada", "ada@example.com")
			if off.leaves {
				f.wrote("E38 to who left")
				f.theLine("E38 after a new message", next, 1, 1, "left_out", theyLeft)
				return
			}
			f.hasOn("ACT-AC22 after a new message", "w1", 2, "3 ada@example.com Ada")
			f.wrote("ACT-AC22 after a new message", "ada@example.com: Hi Ada, you are number 3.")
			f.theLine("ACT-AC22 after a new message", next, 1, 1, "done", numberOn(3))
			f.theLine("ACT-AC22 of the first message", id, 1, 1, "left_out", off.says)
		})
	}
}

// TestTheNextStartPutsNobodyBack: the program was killed or stopped with the person on the list and
// the confirmation not sent, and they go off it before the step goes on.
func TestTheNextStartPutsNobodyBack(t *testing.T) { // ACT-AC21, ACT-AC22, ACT-AC14, E5, E38
	t.Parallel()
	for how, off := range meanwhile {
		for ended, killed := range map[string]bool{"killed": true, "stopped": false} {
			t.Run(ended+", "+how, func(t *testing.T) {
				t.Parallel()
				p, _ := addsUntilCutOff(t, "", killed)
				s, err := store.Open(p.data(newData))
				if err != nil {
					t.Fatal(err)
				}
				defer s.Close()
				hers := value(t, s.DB(), "SELECT coalesce(max(id), '') FROM waitlist_entries WHERE email = 'ada@example.com'")
				if hers == "" {
					t.Fatal("ACT-AC21 the first try did not put her on the list")
				}
				if off.leaves {
					key, err := s.LeaveKey("wl", "ada@example.com")
					if err == nil {
						err = s.Leave("wl", key, time.Now())
					}
					if err != nil {
						t.Fatal(err)
					}
				}
				if off.removed {
					if err := s.DeleteEntry("wl", hers); err != nil {
						t.Fatal(err)
					}
				}
				if err := s.Close(); err != nil {
					t.Fatal(err)
				}

				after := doesTheRest(t, p)
				want := []string{"p1@example.com", "first@example.com"}
				if got := p.rows(t, "SELECT email FROM waitlist_entries WHERE left_at = '' ORDER BY rowid"); !slices.Equal(got, want) {
					t.Errorf("ACT-AC22 after the next start there are %q on the list, want %q", got, want)
				}
				if got := lettersTo(after, "ada@example.com"); len(got) != 0 {
					t.Errorf("ACT-AC22 after the next start she got %d emails, want none", len(got))
				}
				if got := p.rows(t, "SELECT state FROM runs ORDER BY rowid"); !slices.Equal(got, []string{"done", "left_out"}) {
					t.Errorf("ACT-AC22 after the next start the steps are %q, want hers left out", got)
				}
			})
		}
	}
}
