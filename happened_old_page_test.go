package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// "Try again" pressed on a page that is older than what is so now (review H1 and H2 of T35 of phase 4;
// after-a-submit.md R7 and AC13, design E7, E8, E10, E11): whatever became of the message, of the run and
// of the step meanwhile, at an install and on the hosted service. What changes between the reading and the
// note of one press is in internal/handler/happened_test.go.

// anOldPage is where it is pressed.
type anOldPage struct {
	*others
	v    *visitor
	root string
	in   func(func(s *store.Store))
	form func(id string)
	// at is the address of a server of the test, as a step has it.
	at string
}

var oldPages = map[string]func(t *testing.T) anOldPage{
	"at an install": func(t *testing.T) anOldPage {
		f := newFollowed(t)
		return anOldPage{f.others, f.v, "", func(do func(*store.Store)) { do(f.s) }, func(id string) { aForm(t, f.s, id, "Quote request") }, f.URL}
	},
	"on the hosted service": func(t *testing.T) anOldPage {
		f := newTellsAcme(t, nil)
		ada := f.as(f.ada, f.acme)
		return anOldPage{f.others, ada, ada.root, func(do func(*store.Store)) { f.in(f.acme, do) },
			func(id string) { f.addsForm(f.acme, store.Form{ID: id, Name: "Contact"}) }, "http://hook.example"}
	},
}

// What a press is answered.
const (
	itIsTried    = "Tried again."
	itWasSent    = "It was sent before."
	itIsSent     = "It is being sent already."
	itIsOff      = "This step is switched off. Nothing was sent."
	itWasRemoved = "This step was removed. Nothing was sent."
	nothingSent  = "Nothing was sent."
)

// theRun is how a run stands when the page is old, as the row of one that has failed becomes it.
var theRun = map[string]string{
	"has failed":            "",
	"is tried":              "state = 'waits', why = '', said = '', ended_at = '', tries = 5, claimed_until = datetime('now', '+9 minutes')",
	"waits for a later try": "state = 'waits', why = '', said = 'It was not taken', ended_at = '', tries = 2, not_before = datetime('now', '+1 hour')",
	"was done":              "state = 'done', why = '', said = 'Sent', ended_at = '2026-12-22 05:06:07'",
	"was left out":          "state = 'left_out', why = 'off', said = 'The step is switched off', ended_at = '2026-12-22 05:06:07'",
}

// theStep is what became of its step, and theMessage of its message.
var (
	theStep = map[string]func(s *store.Store, one store.Step) error{
		"is on":       func(*store.Store, store.Step) error { return nil },
		"is off":      func(s *store.Store, one store.Step) error { one.On = false; return s.SaveStep(one) },
		"was removed": func(s *store.Store, one store.Step) error { return s.RemoveStep(one.ID) },
		"was made one to Discord": func(s *store.Store, one store.Step) error {
			one.Kind, one.Target = store.StepDiscord, one.Target+"-discord"
			return s.SaveStep(one)
		},
	}
	theMessage = map[string]func(s *store.Store, id string) error{
		"is in the inbox": func(*store.Store, string) error { return nil },
		"is held": func(s *store.Store, id string) error {
			_, err := s.HoldByHand(id, "admin", store.NoLimit())
			return err
		},
		"was deleted": func(s *store.Store, id string) error { return s.DeleteSubmission(id) },
	}
)

// answersTo is what whoever presses is told, and whether something is sent.
func answersTo(run, step string) (says string, sent bool) {
	gone := map[string]string{"is off": itIsOff, "was removed": itWasRemoved}[step]
	switch {
	case run == "was done":
		return itWasSent, false
	case run == "is tried":
		return itIsSent, false
	case run == "waits for a later try" && gone != "": // it will be left out when its time comes
		return gone, false
	case run == "waits for a later try":
		return itIsSent, false
	case gone != "":
		return gone, false
	case run == "was left out": // while the step was off. It has no button any more
		return nothingSent, false
	}
	return itIsTried, true
}

// TestAnOldTryAgainSaysWhatIsSoNow: one that is tried says so and is sent once, to whom the step names now.
// Any other press sends nothing, says why, and leaves the reason and the time of the last try as they were.
func TestAnOldTryAgainSaysWhatIsSoNow(t *testing.T) { // ACT-AC13, ACT-R7, E7, E8, E10, E11
	t.Parallel()
	for where, begins := range oldPages {
		t.Run(where, func(t *testing.T) {
			t.Parallel()
			p, n := begins(t), 0
			for message, becomes := range theMessage {
				for run, stands := range theRun {
					for step, changes := range theStep {
						n++
						t.Run("the message "+message+", the run "+run+", the step "+step, func(t *testing.T) {
							p.pressedLate(t, fmt.Sprint("zz-form-", n), message != "is in the inbox", run, step, func(s *store.Store, id string, one store.Step) error {
								if stands != "" {
									if _, err := s.DB().Exec("UPDATE runs SET "+stands+" WHERE submission_id = ?", id); err != nil {
										return err
									}
								}
								if err := changes(s, one); err != nil {
									return err
								}
								return becomes(s, id)
							})
						})
					}
				}
			}
		})
	}
}

// oneFailed is a message of a new form whose one step, to Slack, has failed long ago.
func (p anOldPage) oneFailed(t *testing.T, form string) (id string, one store.Step) {
	t.Helper()
	id = "of-" + form
	p.form(form)
	p.in(func(s *store.Store) {
		var err error
		if one, err = s.AddStep(store.Step{FormID: form, Kind: store.StepSlack, On: true, Target: p.at + "/" + form}); err != nil {
			t.Fatal(err)
		}
		accepted(t, s, form, id, time.Hour, map[string]string{"message": "Tea boxes"})
		if _, err := s.DB().Exec("UPDATE runs SET state = 'failed', why = 'refused', tries = 1, said = 'It was not taken', ended_at = '2026-12-21 04:20:00' WHERE submission_id = ?", id); err != nil {
			t.Fatal(err)
		}
	})
	return id, one
}

// opens gives the one line of its page.
func (p anOldPage) opens(t *testing.T, form, id string) stepLine {
	t.Helper()
	return happenedOn(mainOf(must(t, p.v.get(p.root+"/admin/forms/"+form+"/submissions/"+id), http.StatusOK))).lineOf(t, "ACT-AC11", 1, 1)
}

// pressedLate opens a message of a form of its own whose one step failed, has all become something else,
// and presses the button of the page that is still open.
func (p anOldPage) pressedLate(t *testing.T, form string, away bool, run, step string, becomes func(s *store.Store, id string, one store.Step) error) {
	t.Helper()
	path := "/" + form
	id, one := p.oneFailed(t, form)
	opens := func() stepLine { t.Helper(); return p.opens(t, form, id) }
	row := func() (is string) {
		p.in(func(s *store.Store) {
			is = value(t, s.DB(), "SELECT coalesce(group_concat(kind || ' ' || state || ' ' || why || ' ' || said || ' ' || tries || ' ended ' || ended_at || ' from ' || not_before || ' claimed ' || claimed_until), 'none') FROM runs WHERE submission_id = ?", id)
		})
		return is
	}
	old := opens()
	if old.again == nil || !strings.Contains(old.words, "Dec 21, 04:20") {
		t.Fatalf("ACT-AC13 the line of one that failed reads %q (a button: %v), so this shows nothing", old.words, old.again != nil)
	}
	p.in(func(s *store.Store) {
		if err := becomes(s, id, one); err != nil {
			t.Fatal(err)
		}
	})
	before, words := row(), ""
	if !away {
		words = opens().words
	}
	pressed := p.v.post(old.again.action, old.again.values)
	page := p.v.lands(pressed)

	says, sent := answersTo(run, step)
	if away {
		sent = false
		if page.status != http.StatusNotFound || !notInTheInbox.MatchString(page.words) {
			t.Errorf("E10 it is answered %d with %q, want 404 and that the message is not in the inbox", page.status, mainOf(page).words)
		}
	} else {
		told := notices(page)
		if !strings.Contains(told, says) {
			t.Errorf("ACT-AC13 it is told %q, want %q", told, says)
		}
		if step != "is off" && strings.Contains(told, itIsOff) || step != "was removed" && strings.Contains(told, itWasRemoved) {
			t.Errorf("ACT-AC13 it is told %q, and the step %s", told, step)
		}
		if refused := strings.Contains(told, nothingSent); (pressed.wentWrong() != "") != refused {
			t.Errorf("ACT-AC13 %q is told as something that went wrong: %v, want that only where nothing was sent", told, !refused)
		}
	}
	if !sent {
		if now := row(); now != before {
			t.Errorf("ACT-AC13 the run was %q and is %q, want it as it was, with its reason and its time", before, now)
		}
		if !away {
			if now := opens().words; now != words {
				t.Errorf("ACT-AC13 the line read %q and reads %q, want it as it was", words, now)
			}
		}
		if n := p.times(path) + p.times(path+"-discord"); n != 0 {
			t.Errorf("ACT-AC13 %d went out, want none", n)
		}
		return
	}
	support.Comes(t, "the end of the try", func() (any, bool) { is := row(); return is, strings.Contains(is, " done ") })
	to, other, name := path, path+"-discord", "Slack"
	if step == "was made one to Discord" {
		to, other, name = other, to, "Discord"
	}
	if p.times(to) != 1 || p.times(other) != 0 {
		t.Errorf("E8 %d went to what the step names now and %d to what it named before, want 1 and none", p.times(to), p.times(other))
	}
	if now := opens(); !now.done || !strings.HasPrefix(now.words, "Posted to "+name) {
		t.Errorf("E8 of one that went to %s the line reads %q (done: %v)", name, now.words, now.done)
	}
}

// TestALineSaysThatItIsTriedOnlyWhileSomebodyIsAtIt (review H3 and H4): a claim that ran out is nobody's, and
// so is one of a clock that was wrong. A time to come is that of the next try.
func TestALineSaysThatItIsTriedOnlyWhileSomebodyIsAtIt(t *testing.T) { // ACT-AC11, ACT-R6, E5
	t.Parallel()
	const trying, waits, again = "Trying now", "Waits to be tried", "Next try at "
	for where, begins := range oldPages {
		t.Run(where, func(t *testing.T) {
			t.Parallel()
			p := begins(t)
			id, _ := p.oneFailed(t, "zz-form")
			next := time.Now().UTC().Add(70 * time.Minute)
			for what, one := range map[string]struct {
				tries                 int
				said, claimed, before string
				says                  string // of these three. "" is none that says that it is tried now or when it will be
			}{
				"at its first try":                     {1, "", "+9 minutes", "", trying},
				"at a later try":                       {3, "It was not taken", "+9 minutes", "", trying},
				"asked for, and nobody is at it yet":   {5, "", "", "", waits},
				"asked for, and to be tried later":     {5, "", "", "+1 minutes", waits},
				"at a try that nobody lived to finish": {1, "", "-1 minutes", "", waits},
				"claimed by a clock that was wrong":    {1, "", "+9 hours", "", waits},
				"failed, and is tried again later":     {2, "It was not taken", "", next.Format(time.DateTime), again + atHour(next)},
				"failed, and is due":                   {2, "It was not taken", "", "-1 minutes", ""},
				"never tried":                          {0, "", "", "", ""},
			} {
				moment := func(of string) string {
					if of == "" || strings.HasPrefix(of, "2") {
						return "'" + of + "'"
					}
					return "datetime('now', '" + of + "')"
				}
				p.in(func(s *store.Store) {
					if _, err := s.DB().Exec("UPDATE runs SET state = 'waits', why = '', ended_at = '', tries = ?, said = ?, claimed_until = "+moment(one.claimed)+", not_before = "+moment(one.before)+" WHERE submission_id = ?", one.tries, one.said, id); err != nil {
						t.Fatal(err)
					}
				})
				line := p.opens(t, "zz-form", id)
				for _, words := range []string{trying, waits, again} {
					if strings.Contains(line.words, words) && !strings.HasPrefix(one.says, words) && (one.says != "" || words != waits) {
						t.Errorf("ACT-AC11 one that is %s reads %q, and %q is wrong", what, line.words, words)
					}
				}
				if !strings.Contains(line.words, one.says) || strings.Contains(line.words, "Tried again") || line.done || line.again != nil {
					t.Errorf("ACT-AC11 one that is %s reads %q (done: %v, a button: %v), want %q, and nothing to press", what, line.words, line.done, line.again != nil, one.says)
				}
			}
		})
	}
}

// TestOneThatWasCutOffMayHaveArrived (review H5): whoever was at the last try did not live to say what came of
// it, so nobody may read that nothing was sent.
func TestOneThatWasCutOffMayHaveArrived(t *testing.T) { // ACT-AC11, ACT-R6, E5
	t.Parallel()
	for where, begins := range oldPages {
		t.Run(where, func(t *testing.T) {
			t.Parallel()
			p := begins(t)
			id, _ := p.oneFailed(t, "zz-form")
			p.in(func(s *store.Store) {
				run := value(t, s.DB(), "SELECT id FROM runs WHERE submission_id = ?", id)
				if mine, err := s.AgainRun(run, time.Now()); !mine || err != nil {
					t.Fatalf("it can't be tried again: %v, %v", mine, err)
				}
				for _, at := range []time.Time{time.Now().Add(-time.Hour), time.Now()} { // the second finds the claim of the first over
					if _, _, _, err := s.ClaimRun(run, at); err != nil {
						t.Fatal(err)
					}
				}
			})
			if line := p.opens(t, "zz-form", id); !strings.Contains(line.words, "It was cut off, so it may have arrived") || strings.Contains(line.words, "Each try") || line.again == nil {
				t.Errorf("E5 one that was cut off reads %q (a button: %v), want that it may have arrived", line.words, line.again != nil)
			}
		})
	}
}
