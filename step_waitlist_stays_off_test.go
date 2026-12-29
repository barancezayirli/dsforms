package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/store"
)

// Whom the owner took off a waitlist stays off, whatever state the step was in that had put them on it
// and whatever brings that step back (T37 of phase 4, its review; AC21, AC22, E4, E10, E38). A new
// message of theirs adds them. step_waitlist_removed_test.go has who left by the link, and a program
// that is killed; hosted_step_waitlist_test.go has the night.

// aStateOf is each state in which a step can be once it has put the person on the list, as the data has it.
var aStateOf = map[string]string{
	"waits for its next try":                "",
	"waits, and its try did not count":      "state = 'waits', tries = 0, said = '', not_before = ''",
	"somebody is at it":                     "state = 'waits', said = '', not_before = '', claimed_until = '%s'",
	"every try was used up":                 "state = 'failed', why = 'tries', tries = 5, not_before = ''",
	"refused for good":                      "state = 'failed', why = 'refused', not_before = ''",
	"it waited in a copy that was restored": "state = 'failed', why = 'copy', said = '', not_before = ''",
	"left out as spam":                      "spam",
	"left out as its step was off":          "state = 'left_out', why = 'off', not_before = ''",
	"left out as the plan had none":         "state = 'left_out', why = 'plan', not_before = ''",
	"done":                                  "done",
}

// comesInto brings the one step of a message into a state of aStateOf.
func comesInto(t *testing.T, s *store.Store, id, state string) {
	t.Helper()
	switch state {
	case "", "done":
	case "spam":
		isMarkedAsSpam(t, s, id)
	default:
		until := time.Now().UTC().Add(store.ClaimedFor).Format("2006-01-02 15:04:05")
		if _, err := s.DB().Exec("UPDATE runs SET " + strings.ReplaceAll(state, "%s", until)); err != nil {
			t.Fatal(err)
		}
	}
}

// aWayOff is how the entry goes. There is no other: nothing takes several off at once, and an agent
// takes nobody off.
var aWayOff = map[string]func(t *testing.T, v *visitor, s *store.Store){
	"removed by the button": func(t *testing.T, v *visitor, s *store.Store) { ownerRemoves(t, v, s, "ada@example.com") },
	"the list deleted and made again": func(t *testing.T, _ *visitor, s *store.Store) {
		if err := errors.Join(s.DeleteWaitlist("w1"), s.CreateWaitlist(confirming("w1"))); err != nil {
			t.Fatal(err)
		}
	},
}

func confirming(id string) store.Waitlist {
	return store.Waitlist{ID: id, Name: "Workshop places", ConfirmSubject: "You are in", ConfirmBody: "Thank you."}
}

// aWayBack is what has a step done once more: its next try, at the time for it, or at a start of the
// program; and what a person presses.
var aWayBack = map[string]struct {
	rounds bool // the program looks for what is due, from the first on
	starts bool // and otherwise once it is started anew
	does   func(t *testing.T, v *visitor, s *store.Store, id string)
}{
	"its next try":   {rounds: true},
	"the next start": {starts: true},
	"\"Try again\"": {does: func(t *testing.T, v *visitor, s *store.Store, id string) {
		run := value(t, s.DB(), "SELECT id FROM runs WHERE submission_id = ?", id)
		for range 2 {
			_ = v.lands(v.post(againAt("", "f1", id, run), nil)) // whether there is still a button is open
		}
	}},
	"\"Not spam\"": {does: func(t *testing.T, v *visitor, s *store.Store, id string) {
		if value(t, s.DB(), "SELECT is_held FROM submissions WHERE id = ?", id) == "0" {
			isMarkedAsSpam(t, s, id)
		}
		must(t, v.post("/admin/quarantine/"+id+"/restore", nil), http.StatusSeeOther)
	}},
}

func isMarkedAsSpam(t *testing.T, s *store.Store, id string) {
	t.Helper()
	if _, err := s.HoldByHand(id, "admin", store.NoLimit()); err != nil {
		t.Fatal(err)
	}
}

func TestWhoWasTakenOffAWaitlistStaysOff(t *testing.T) { // ACT-AC21, ACT-AC22, ACT-AC13, E4, E5, E10, E38
	t.Parallel()
	for state, is := range aStateOf {
		for off, goes := range aWayOff {
			for back, comes := range aWayBack {
				t.Run(state+", "+off+", "+back, func(t *testing.T) {
					t.Parallel()
					onAClockThatStands(t, func(t *testing.T) {
						k := &thanks{says: func(_ string, n int) error {
							if n == 1 && is != "done" {
								return errors.New("451 zz-try again later")
							}
							return nil
						}}
						d := serverDeps{confirms: k, noRounds: !comes.rounds, cfg: config.Config{DBPath: t.TempDir() + "/own.db", RateBurst: 100000, RatePerMinute: 100000}}
						r, s := withItsRounds(t, d)
						if err := s.CreateWaitlist(confirming("w1")); err != nil {
							t.Fatal(err)
						}
						v := admin(t, r)
						aForm(t, s, "f1", "Quote request")
						ofSteps(t, s, "f1", "waitlist w1")
						writesAs(t, r, 1, "ada@example.com")
						time.Sleep(time.Second)
						id := value(t, s.DB(), "SELECT id FROM submissions")
						onIt := func() string { return strings.Join(peopleOf(t, s, "w1"), ", ") }
						if got := onIt(); got != "1 ada@example.com ada" || k.count("ada@example.com") != 1 {
							t.Fatalf("ACT-AC21 after the first try there are %q on the list, and %d confirmations were tried", got, k.count("ada@example.com"))
						}

						comesInto(t, s, id, is)
						goes(t, v, s)
						if comes.does != nil {
							comes.does(t, v, s, id)
						}
						if comes.starts {
							d.noRounds = false
							r, s = withItsRounds(t, d)
						}
						time.Sleep(3 * time.Hour)

						if got := onIt(); got != "" {
							t.Errorf("ACT-AC22 on the list there are %q again, and the owner took them off", got)
						}
						if n := k.count("ada@example.com"); n != 1 {
							t.Errorf("ACT-AC22 the confirmation was tried %d times in all, want no more than before they were taken off", n)
						}
						if stands := standsOf(t, s, "ada@example.com"); (comes.rounds || comes.starts) && strings.HasPrefix(stands, "waits") || strings.HasPrefix(stands, "done") != (is == "done") {
							t.Errorf("ACT-AC22 the step is %q", stands)
						}

						writesAs(t, r, 2, "ada@example.com")
						time.Sleep(3 * time.Hour)
						if got := onIt(); got != "1 ada@example.com ada" {
							t.Errorf("ACT-AC22 after a new message there are %q on the list, want them anew", got)
						}
						if n := k.count("ada@example.com"); n != 2 {
							t.Errorf("ACT-AC22 after a new message the confirmation was tried %d times in all, want one more", n)
						}
					})
				})
			}
		}
	}
}

// TestALineSaysThatTheOwnerTookThemOff, where a step came back and found it so.
func TestALineSaysThatTheOwnerTookThemOff(t *testing.T) { // ACT-AC22, ACT-R6, E38
	t.Parallel()
	for how, comes := range map[string]func(f *putsOnList, id string){
		"\"Not spam\" of one that waited": func(f *putsOnList, id string) {
			f.isSpam(id)
			ownerRemoves(f.t, f.v, f.s, "ada@example.com")
			must(f.t, f.v.post("/admin/quarantine/"+id+"/restore", nil), http.StatusSeeOther)
		},
		"\"Not spam\" of one that a restored copy held": func(f *putsOnList, id string) {
			f.sql("UPDATE runs SET state = 'failed', why = 'copy', said = '', not_before = ''")
			ownerRemoves(f.t, f.v, f.s, "ada@example.com")
			_ = f.v.lands(f.v.post(againAt("", "f1", id, f.run(id, 1)), nil))
		},
	} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			f := newListed(t, 2)
			f.mailSays("451 zz-later")
			id := f.asks("Ada", "ada@example.com")
			f.mailSays("")
			comes(f, id)
			f.ends(id, 1)
			f.hasOn("ACT-AC22", "w1", 2)
			f.wrote("ACT-AC22")
			f.theLine("ACT-AC22", id, 1, 1, "left_out", ownerRemoved)
		})
	}
}

// TestTheOwnerTakesThemOffJustWhileALaterTryIsAtIt, before each query of that try in turn.
func TestTheOwnerTakesThemOffJustWhileALaterTryIsAtIt(t *testing.T) { // ACT-AC21, ACT-AC22, E4, E38
	t.Parallel()
	const rounds = 40
	over := false
	for n := 1; !over; n++ {
		if n > rounds {
			t.Fatalf("more than %d queries", rounds)
		}
		onAClockThatStands(t, func(t *testing.T) {
			k := &thanks{says: func(_ string, n int) error {
				if n == 1 {
					return errors.New("451 zz-try again later")
				}
				return nil
			}}
			r, s := routerWith(t, serverDeps{confirms: k, cfg: config.Config{DBPath: t.TempDir() + "/own.db", RateBurst: 100000, RatePerMinute: 100000}})
			if err := s.CreateWaitlist(confirming("w1")); err != nil {
				t.Fatal(err)
			}
			v := admin(t, r)
			aForm(t, s, "f1", "Quote request")
			ofSteps(t, s, "f1", "waitlist w1")
			writesAs(t, r, 1, "ada@example.com")
			time.Sleep(time.Second)
			if _, err := s.DB().Exec("UPDATE runs SET state = 'failed', why = 'tries', tries = 5, not_before = ''"); err != nil {
				t.Fatal(err)
			}
			id, run := value(t, s.DB(), "SELECT submission_id FROM runs"), value(t, s.DB(), "SELECT id FROM runs")
			hers, other := value(t, s.DB(), "SELECT id FROM waitlist_entries"), colleagueOf(t, s)
			var broke error
			did := false
			q := watchQueries(t, s)
			q.WithWhatIsLeft() // the step goes on beside the answer
			asked := q.During(func(at int) bool {
				if at == n {
					did, broke = true, other.DeleteEntry("w1", hers)
				}
				return false
			}, func() {
				// The page that it leads to is not opened: on this clock the owner's write can't wait for a
				// turn while another query waits to be counted.
				must(t, v.post(againAt("", "f1", id, run), nil), http.StatusSeeOther)
				time.Sleep(time.Hour) // the try is over
			})
			if broke != nil {
				t.Fatalf("before query %d: %v", n, broke)
			}
			if !did {
				over = true
				q.reachedTheStep(t)
				return
			}
			line := happenedOn(mainOf(must(t, v.get("/admin/forms/f1/submissions/"+id), http.StatusOK))).lineOf(t, "ACT-AC22", 1, 1)
			got, sent := peopleOf(t, s, "w1"), k.count("ada@example.com")-1
			if len(got) != 0 {
				t.Errorf("ACT-AC22 taken off before query %d of %d: on the list there are %q", n, asked, got)
			}
			if sent > 1 || n == 1 && sent > 0 {
				t.Errorf("ACT-AC22 taken off before query %d of %d: %d confirmations went out", n, asked, sent)
			}
			// Of one that went out just before it is open whether the line is done.
			if sent == 0 && (line.done || !strings.Contains(line.words, ownerRemoved)) {
				t.Errorf("ACT-AC22 taken off before query %d of %d, with no confirmation: the line reads %q (done: %v), want %q", n, asked, line.words, line.done, ownerRemoved)
			}
		})
	}
}

// inTheirOrder is who sends confirmations that take a second each. It notes whom, and how many were
// under way at one moment.
type inTheirOrder struct {
	mu        sync.Mutex
	now, most int
	to        []string
}

func (k *inTheirOrder) SendLetter(to, _ string, _ letter.Letter) error {
	k.mu.Lock()
	k.now++
	k.most, k.to = max(k.most, k.now), append(k.to, to)
	k.mu.Unlock()
	time.Sleep(time.Second)
	k.mu.Lock()
	k.now--
	k.mu.Unlock()
	return nil
}

// TestThoseGivenBackTogetherAreOnTheListInTheirOrder, with their confirmations one after another, as
// the emails to the owner are: also where the program ended before any step, and the next start does them.
func TestThoseGivenBackTogetherAreOnTheListInTheirOrder(t *testing.T) { // ACT-AC21, E1, E5
	t.Parallel()
	for how, stopped := range map[string]bool{"at once": false, "at the start after a stop": true} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			onAClockThatStands(t, func(t *testing.T) {
				k := &inTheirOrder{}
				d := serverDeps{confirms: k, noRounds: true, cfg: config.Config{DBPath: t.TempDir() + "/own.db", RateBurst: 100000, RatePerMinute: 100000}}
				r, s := withItsRounds(t, d)
				if err := s.CreateWaitlist(confirming("w1")); err != nil {
					t.Fatal(err)
				}
				aForm(t, s, "f1", "Quote request")
				ofSteps(t, s, "f1", "waitlist w1")
				var ids, want, places []string
				for n := range 24 {
					id, who := fmt.Sprintf("held-%02d", n), fmt.Sprintf("p%02d@example.com", n)
					held(t, s, "f1", id, time.Duration(24-n)*time.Minute, map[string]string{"email": who, "message": "look"})
					ids, want, places = append(ids, id), append(want, who), append(places, fmt.Sprintf("%d %s", n+1, who))
				}
				slices.Reverse(ids) // as the page has them, the newest first
				if stopped {
					if _, err := s.ReleaseHeld(ids, store.NoLimit()); err != nil {
						t.Fatal(err)
					}
					d.noRounds = false
					_, s = withItsRounds(t, d)
				} else if a := admin(t, r).post("/admin/quarantine/picked", url.Values{"do": {"restore"}, "ids": ids}); a.status >= http.StatusBadRequest {
					t.Fatalf("they are given back: %d %.300q", a.status, a.words)
				}
				time.Sleep(time.Hour)
				if got := peopleOf(t, s, "w1"); !slices.Equal(got, places) {
					t.Errorf("ACT-AC21 on the list there are\n%q\nwant them in the order in which they came:\n%q", got, places)
				}
				if !slices.Equal(k.to, want) {
					t.Errorf("E5 the confirmations went to\n%q\nwant\n%q", k.to, want)
				}
				if k.most != 1 {
					t.Errorf("E5 %d confirmations were under way at one moment, want one after another", k.most)
				}
			})
		})
	}
}

// TestALineSaysThatTheWaitlistIsGone, where it is deleted while the confirmation of somebody on it is
// still to be sent: the step fails and counts as one that did, also where the owner had removed that
// person before.
func TestALineSaysThatTheWaitlistIsGone(t *testing.T) { // ACT-R11, default
	t.Parallel()
	const removedFirst = "and the owner removed them"
	for state, back := range map[string]string{ // and how it comes back
		"waits for its next try":                  "its next try",
		"waits, and its try did not count":        "its next try",
		"somebody is at it":                       "its next try",
		"every try was used up":                   "\"Try again\"",
		"refused for good":                        "\"Try again\"",
		"it waited in a copy that was restored":   "\"Try again\"",
		"left out as spam":                        "\"Not spam\"",
		"done":                                    "its next try",
		"waits for its next try, " + removedFirst: "its next try",
		"every try was used up, " + removedFirst:  "\"Try again\"",
	} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			onAClockThatStands(t, func(t *testing.T) {
				state, removed := strings.CutSuffix(state, ", "+removedFirst)
				is, comes := aStateOf[state], aWayBack[back]
				k := &thanks{says: func(string, int) error {
					if is != "done" {
						return errors.New("451 zz-try again later")
					}
					return nil
				}}
				r, s := withItsRounds(t, serverDeps{confirms: k, noRounds: !comes.rounds, cfg: config.Config{DBPath: t.TempDir() + "/own.db", RateBurst: 100000, RatePerMinute: 100000}})
				if err := s.CreateWaitlist(confirming("w1")); err != nil {
					t.Fatal(err)
				}
				v := admin(t, r)
				aForm(t, s, "f1", "Quote request")
				step := ofSteps(t, s, "f1", "waitlist w1")[0]
				writesAs(t, r, 1, "ada@example.com")
				time.Sleep(time.Second)
				id := value(t, s.DB(), "SELECT id FROM submissions")
				comesInto(t, s, id, is)
				if got := peopleOf(t, s, "w1"); len(got) != 1 {
					t.Fatalf("ACT-AC21 after the first try there are %q on the list, want Ada", got)
				}
				if removed {
					ownerRemoves(t, v, s, "ada@example.com")
				}
				v.lands(v.post("/admin/waitlists/w1/delete", nil))

				reads := func(when string) stepLine {
					t.Helper()
					line := happenedOn(mainOf(must(t, v.get("/admin/forms/f1/submissions/"+id), http.StatusOK))).lineOf(t, "ACT-R11 "+when, 1, 1)
					if strings.Contains(line.words, ownerRemoved) {
						t.Errorf("ACT-R11 %s the line reads %q, and the list is gone", when, line.words)
					}
					return line
				}
				if is != "spam" { // which is in the quarantine
					reads("at once")
				}
				if comes.does != nil {
					comes.does(t, v, s, id)
				}
				time.Sleep(3 * time.Hour)

				line, stands := reads("later"), standsOf(t, s, "ada@example.com")
				failing, err := s.Failing("f1")
				if err != nil {
					t.Fatal(err)
				}
				if is == "done" {
					if !line.done || !strings.Contains(line.words, numberOn(1)) || failing[step] != 0 {
						t.Errorf("ACT-R11 the line of a step that was done reads %q (done: %v), and %d failed; want what it did", line.words, line.done, failing[step])
					}
					return
				}
				if line.done || !strings.Contains(line.words, listIsGone) || !strings.HasPrefix(stands, "failed") {
					t.Errorf("ACT-R11 the line reads %q (done: %v), and the step is %q; want it failed, with %q", line.words, line.done, stands, listIsGone)
				}
				if failing[step] != 1 {
					t.Errorf("ACT-R11 the form counts %d that failed, want this one", failing[step])
				}
				if n := k.count("ada@example.com"); n != 1 {
					t.Errorf("ACT-R11 a confirmation was tried %d times in all, want none after the list was deleted", n)
				}
			})
		})
	}
}
