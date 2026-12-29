package main

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/textproto"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
)

// The person is put on the waitlist, and the confirmation does not go out at once (T37 of phase 4;
// AC21, AC22, design E4, E5, E38). Joining and the confirmation are one run: it is tried again
// until they are both done, and does neither twice. The driver is in step_waitlist_test.go.

// writesAs sends a message to f1 by somebody at name@example.com.
func writesAs(t *testing.T, r http.Handler, n int, email string) {
	t.Helper()
	name, _, _ := strings.Cut(email, "@")
	if a := writes(t, r, n, "/f/f1", asJSON, url.Values{"name": {name}, "email": {email}, "message": {"Is there a place left?"}}.Encode()); a.status != http.StatusOK {
		t.Fatalf("a message is answered %d", a.status)
	}
}

// standsOf is how the last step of whoever wrote with this address stands, as followed.stands says it.
func standsOf(t *testing.T, s *store.Store, email string) string {
	t.Helper()
	return value(t, s.DB(), `SELECT trim(state || ' ' || why) || ' ' || tries FROM runs JOIN submissions ON submissions.id = submission_id
		WHERE json_extract(data, '$.email') = ? ORDER BY runs.rowid DESC LIMIT 1`, email)
}

// TestAConfirmationThatDidNotGoIsTriedAgainByTheSameStep after a minute, ten minutes, an hour and six
// hours. The person is on the list from the first try on, once and with the number they had. What
// the mail server may have is not sent again, nor what it will never take.
func TestAConfirmationThatDidNotGoIsTriedAgainByTheSameStep(t *testing.T) { // ACT-AC21, E4, E5, default
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		busy := errors.New("451 zz-try again later")
		k := &thanks{says: func(to string, n int) error {
			switch {
			case to == "once@example.com" && n == 1, to == "always@example.com", to == "leaves@example.com":
				return busy
			case to == "may-be@example.com":
				return mayBeThere{}
			case to == "never@example.com":
				return &textproto.Error{Code: 550, Msg: "zz-no such person"}
			}
			return nil
		}}
		r, s := thanking(t, "", 1, k)
		aForm(t, s, "f1", "Quote request")
		ofSteps(t, s, "f1", "waitlist w1")
		people := []string{"ada@example.com", "once@example.com", "always@example.com", "leaves@example.com", "may-be@example.com", "never@example.com"}
		for n, who := range people {
			writesAs(t, r, n, who)
			time.Sleep(time.Second)
		}
		onIt := []string{"1 ada@example.com ada", "2 once@example.com once", "3 always@example.com always", "4 leaves@example.com leaves", "5 may-be@example.com may-be", "6 never@example.com never"}
		if got := peopleOf(t, s, "w1"); !slices.Equal(got, onIt) {
			t.Errorf("ACT-AC21 after the first try there are %q on the list, want %q", got, onIt)
		}
		for who, want := range map[string]string{"ada@example.com": "done 1", "once@example.com": "waits 1", "may-be@example.com": "done 1", "never@example.com": "failed"} {
			if got := standsOf(t, s, who); !strings.HasPrefix(got, want) {
				t.Errorf("E4 after the first try the step of %s is %q, want %s", who, got, want)
			}
		}
		// Later ones, so that a number that is asked anew would be another.
		writesAs(t, r, 10, "ben@example.com")
		leavesByMail(t, "E38", r, leaveLink(t, s, "w1", "leaves@example.com"))
		time.Sleep(2 * time.Minute) // the minute, and as long as a round is away at most
		if got := k.count("once@example.com"); got != 2 {
			t.Errorf("E4 soon after a minute there were %d tries, want the second", got)
		}
		time.Sleep(24 * time.Hour)
		k.went(t, "ACT-AC21 a day later", map[string]int{"ada@example.com": 1, "ben@example.com": 1, "once@example.com": 2,
			"always@example.com": store.RunTries, "leaves@example.com": 1, "may-be@example.com": 1, "never@example.com": 1})
		onIt[3] += " left"
		if got, want := peopleOf(t, s, "w1"), append(onIt, "7 ben@example.com ben"); !slices.Equal(got, want) {
			t.Errorf("ACT-AC21 a day later there are %q on the list, want %q", got, want)
		}
		for who, want := range map[string]string{"once@example.com": "done 2", "always@example.com": "failed", "leaves@example.com": "left_out"} {
			if got := standsOf(t, s, who); !strings.HasPrefix(got, want) {
				t.Errorf("E4 a day later the step of %s is %q, want %s", who, got, want)
			}
		}
		if n := value(t, s.DB(), owedNow); n != "0" {
			t.Errorf("ACT-AC21 %s confirmations are owed beside the steps, which would send them a second time", n)
		}
		v := admin(t, r)
		for who, want := range map[string]string{"once@example.com": numberOn(2), "leaves@example.com": theyLeft} {
			id := value(t, s.DB(), "SELECT id FROM submissions WHERE json_extract(data, '$.email') = ?", who)
			one := happenedOn(mainOf(must(t, v.get("/admin/forms/f1/submissions/"+id), http.StatusOK))).lineOf(t, "ACT-AC21", 1, 1)
			if !strings.Contains(one.words, want) || strings.Contains(one.words, alreadyOn) {
				t.Errorf("ACT-AC21 the line of %s reads %q, want %q", who, one.words, want)
			}
		}
	})
}

// TestNoConfirmationGoesOutWithoutItsLink: where the link to leave can't be stored the person is on
// the list, and the confirmation goes with a later try, once.
func TestNoConfirmationGoesOutWithoutItsLink(t *testing.T) { // ACT-AC21, ACT-R20, E4
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		k := &thanks{}
		r, s := thanking(t, "", 1, k)
		aForm(t, s, "f1", "Quote request")
		ofSteps(t, s, "f1", "waitlist w1")
		if _, err := s.DB().Exec(noKeyIsStored); err != nil {
			t.Fatal(err)
		}
		writesAs(t, r, 1, "ada@example.com")
		time.Sleep(time.Second)
		k.went(t, "ACT-R20 while no link can be stored", nil)
		if got := peopleOf(t, s, "w1"); !slices.Equal(got, []string{"1 ada@example.com ada"}) {
			t.Errorf("ACT-AC21 on the list there are %q, want Ada", got)
		}
		if _, err := s.DB().Exec("DROP TRIGGER zz"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(24 * time.Hour)
		k.went(t, "ACT-R20 a day later", map[string]int{"ada@example.com": 1})
		if got := standsOf(t, s, "ada@example.com"); !strings.HasPrefix(got, "done") {
			t.Errorf("E4 a day later the step is %q, want done", got)
		}
	})
}

// TestNoFailedQueryLosesThePersonOrWritesTwice: each query of the message and of its step is refused
// once. Whoever was told that their message came is on the list a day later, once, with one
// confirmation, and no step was given up for it.
func TestNoFailedQueryLosesThePersonOrWritesTwice(t *testing.T) { // ACT-AC21, E4, E5
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		k := &thanks{}
		r, s := thanking(t, "", 1, k)
		aForm(t, s, "f1", "Quote request")
		ofSteps(t, s, "f1", "waitlist w1")
		q, want, n := watchQueries(t, s), map[string]int{}, 1
		q.WithWhatIsLeft() // the step goes on beside the answer
		for ; ; n++ {
			if n > 40 {
				t.Fatal("more than 40 queries")
			}
			who, taken := fmt.Sprintf("p%d@example.com", n), false
			asked := q.During(func(at int) bool { return at == n }, func() {
				a := writes(t, r, n, "/f/f1", asJSON, url.Values{"email": {who}, "message": {"Is there a place left?"}}.Encode())
				taken = a.status == http.StatusOK
				time.Sleep(time.Second)
			})
			if taken {
				want[who] = 1
			}
			if asked < n {
				break
			}
		}
		q.reachedTheStep(t)
		if len(want) < 5 {
			t.Fatalf("of %d messages only %d were taken, so this does not reach the step", n, len(want))
		}
		time.Sleep(24 * time.Hour)
		k.went(t, "ACT-AC21 a day later", want)
		if got := value(t, s.DB(), "SELECT count(*) || ' ' || count(DISTINCT email) FROM waitlist_entries"); got != fmt.Sprint(len(want), " ", len(want)) {
			t.Errorf("ACT-AC21 a day later the list has %s lines and people, want %d of each", got, len(want))
		}
		if got := value(t, s.DB(), "SELECT group_concat(DISTINCT state) FROM runs"); got != "done" {
			t.Errorf("E4 a day later the steps are %s, want all done", got)
		}
	})
}

// TestTryAgainSendsOnlyTheConfirmationThatIsMissing: somebody presses it once every try was used up.
func TestTryAgainSendsOnlyTheConfirmationThatIsMissing(t *testing.T) { // ACT-AC21, ACT-AC13, E4
	t.Parallel()
	f := newListed(t, 2)
	f.mailSays("451 zz-later")
	id := f.asks("Ada", "ada@example.com")
	if got := f.stands(id, 1); !strings.HasPrefix(got, "waits") {
		t.Fatalf("E4 the step is %q after the first try, want that it waits for the next", got)
	}
	f.sql("UPDATE runs SET state = 'failed', why = 'tries', tries = 5, not_before = ''")
	f.mailSays("")
	page := f.opens(id)
	for range 2 { // a double press
		f.v.lands(f.pressesOn("ACT-AC13", page, 1, 1))
	}
	f.ends(id, 1)
	f.v.lands(f.pressesOn("ACT-AC13", page, 1, 1)) // of the page that is still open
	f.ends(id, 1)
	f.hasOn("ACT-AC21", "w1", 2, "3 ada@example.com Ada")
	f.wrote("ACT-AC21", "ada@example.com: Hi Ada, you are number 3.")
	f.theLine("ACT-AC21", id, 1, 1, "done", numberOn(3))
}

// addsUntilCutOff is a program at its data file whose form puts people on a waitlist, killed or stopped in
// order while the confirmation of ada@example.com, the third on the list, is with the mail server
// (at, of silentFrom). box has what that server got.
func addsUntilCutOff(t *testing.T, at string, killed bool) (p *program, box *postbox.Box) {
	t.Helper()
	p = installed(t, cutting)
	p.sql(t, "INSERT INTO forms (id, name) VALUES ('zz', 'Quote request')",
		"INSERT INTO waitlists (id, name, confirm_subject, confirm_body) VALUES ('wl', 'Places', 'You are in', 'You are number {{position}}.')",
		"INSERT INTO waitlist_entries (id, waitlist_id, email, data, ip) VALUES ('e1', 'wl', 'p1@example.com', '{}', '')",
		"INSERT INTO steps (id, form_id, place, kind, is_on, target) VALUES ('s1', 'zz', 1, 'waitlist', 1, 'wl')")
	box, reached := silentFrom(t, at)
	p.last = mailingBy(box)
	site := p.start(t)
	asks := func(n int, email string) {
		t.Helper()
		if a := sends(site, "/f/zz", n, url.Values{"email": {email}, "message": {"Is there a place left?"}}); a.err != nil || a.status != http.StatusOK {
			t.Fatalf("a message: %+v", a)
		}
	}
	asks(1, "first@example.com") // the mail server keeps the second email
	p.until(t, "the first confirmation", func() (bool, string) { return len(box.Got()) == 1, fmt.Sprint(len(box.Got())) })
	asks(2, "ada@example.com")
	p.until(t, "the second confirmation to be that far", func() (bool, string) { return reached.Load(), "not yet" })
	if killed {
		p.stop()
		p.sql(t, "UPDATE runs SET claimed_until = datetime('now', '-1 second') WHERE claimed_until <> ''") // the ten minutes are over
	} else {
		p.stops(t, site, syscall.SIGTERM)
		p.ends(t)
	}
	return p, box
}

// doesTheRest starts the program again, with a mail server that takes every email, and ends it once
// no step waits.
func doesTheRest(t *testing.T, p *program) (after *postbox.Box) {
	t.Helper()
	after = postbox.Open(t)
	p.path, p.last = patient.path(t), mailingBy(after)
	site := p.start(t)
	db := openRead(t, p.data(newData))
	p.until(t, "no step to wait", func() (bool, string) {
		n := value(t, db, "SELECT count(*) FROM runs WHERE state = 'waits'")
		return n == "0", n + " do"
	})
	db.Close()
	p.stops(t, site, syscall.SIGTERM)
	p.endsWithAllDone(t)
	return after
}

// TestAStepThatIsCutOffPutsThePersonOnTheListOnce: the program is killed or stopped in order while
// the confirmation is with the mail server, which has said nothing, or has it all and not answered.
// After the next start the same step goes on: the person keeps the place, and the confirmation is
// not lost.
func TestAStepThatIsCutOffPutsThePersonOnTheListOnce(t *testing.T) { // ACT-AC21, ACT-AC14, E5
	t.Parallel()
	for when, at := range map[string]string{"before a word was said": "", "before it had answered": "."} {
		for how, killed := range map[string]bool{"killed": true, "stopped": false} {
			t.Run(how+" "+when, func(t *testing.T) {
				t.Parallel()
				p, box := addsUntilCutOff(t, at, killed)
				const onIt = "SELECT email FROM waitlist_entries ORDER BY rowid"
				want := []string{"p1@example.com", "first@example.com", "ada@example.com"}
				if got := p.rows(t, onIt); !slices.Equal(got, want) {
					t.Errorf("ACT-AC21 after it ended there are %q on the list, want %q", got, want)
				}

				after := doesTheRest(t, p)
				if got := p.rows(t, onIt); !slices.Equal(got, want) {
					t.Errorf("ACT-AC21 after the next start there are %q on the list, want %q", got, want)
				}
				if got := p.rows(t, "SELECT state FROM runs"); !slices.Equal(got, []string{"done", "done"}) {
					t.Errorf("E5 after the next start the steps are %q, want both done", got)
				}
				had, again := 0, lettersTo(after, "ada@example.com")
				for _, one := range slices.Concat(box.Got(), box.Held(), again) {
					if one.To[0] == "ada@example.com" {
						had++
					}
				}
				// What the mail server had whole goes again after the start, as with each step (E5).
				if most := map[string]int{"": 1, ".": 2}[at]; had < 1 || had > most {
					t.Errorf("E5 the confirmation went out %d times, want it not lost, and at most %d", had, most)
				}
				for _, one := range again {
					if text := one.Open(t).Text; !strings.Contains(text, "You are number 3.") {
						t.Errorf("ACT-AC21 after the next start the confirmation says %q, want the number 3", text)
					}
				}
			})
		}
	}
}

// TestInWhateverOrderThingsComeWhoLeftStaysOut: people write, sign up, leave and are removed by the
// owner in any order. A message never puts back who left, and never writes to them; it puts anybody
// else on the list once, with one confirmation. Only their own sign-up brings somebody back.
func TestInWhateverOrderThingsComeWhoLeftStaysOut(t *testing.T) { // ACT-AC22, ACT-AC21, E24, E38
	t.Parallel()
	const seeds, events = 12, 40
	var added, leftOut atomic.Int32
	t.Cleanup(func() {
		if added.Load() < 2*seeds || leftOut.Load() < 2*seeds {
			t.Errorf("of the messages %d added somebody or found them there, and %d met who had left, so this shows little", added.Load(), leftOut.Load())
		}
	})
	for seed := range uint64(seeds) {
		t.Run(fmt.Sprint("seed ", seed), func(t *testing.T) {
			t.Parallel()
			onAClockThatStands(t, func(t *testing.T) {
				random, k := rand.New(rand.NewPCG(seed, 37)), &thanks{}
				r, s := routerWith(t, serverDeps{confirms: k, cfg: config.Config{RateBurst: 100000, RatePerMinute: 100000}})
				if err := s.CreateWaitlist(store.Waitlist{ID: "w1", Name: "Workshop places", ConfirmSubject: "You are in", ConfirmBody: "Thank you."}); err != nil {
					t.Fatal(err)
				}
				aForm(t, s, "f1", "Quote request")
				ofSteps(t, s, "f1", "waitlist w1")
				type person struct{ on, out, row bool } // on the list; they left it; the list has a line of them
				all, letters := map[string]*person{}, map[string]int{}
				var story []string
				for n := range events {
					who := []string{"ada@example.com", "ben@example.com", "eve@example.com"}[random.IntN(3)]
					spelled := []string{who, strings.ToUpper(who[:1]) + who[1:], strings.ToUpper(who)}[random.IntN(3)]
					p := all[who]
					if p == nil {
						p = &person{}
						all[who] = p
					}
					what := []string{"a message", "a message", "a message", "signs up", "leaves", "leaves", "is removed"}[random.IntN(7)]
					want := ""
					switch what {
					case "a message":
						writesAs(t, r, n, spelled)
						switch {
						case p.on:
							want = "done"
						case p.out:
							want = "left_out"
						default:
							want, p.on, p.row = "done", true, true
							letters[who]++
						}
						if want == "done" {
							added.Add(1)
						} else {
							leftOut.Add(1)
						}
					case "signs up":
						if a := writes(t, r, n, "/w/w1", asJSON, url.Values{"email": {spelled}}.Encode()); a.status != http.StatusOK {
							t.Fatalf("a sign-up is answered %d", a.status)
						}
						if !p.on {
							letters[who]++
						}
						p.on, p.out, p.row = true, false, true
					case "leaves":
						if !p.on {
							continue
						}
						leavesByMail(t, "E38", r, leaveLink(t, s, "w1", spelled))
						p.on, p.out = false, true
					case "is removed":
						if !p.row {
							continue
						}
						if err := s.DeleteEntry("w1", value(t, s.DB(), "SELECT id FROM waitlist_entries WHERE email = ? COLLATE NOCASE", who)); err != nil {
							t.Fatal(err)
						}
						p.on, p.row = false, false
					}
					story = append(story, spelled+" "+what)
					time.Sleep(25 * time.Hour) // what was begun is over, and the emails of a day are other ones
					if want != "" {
						if got := standsOf(t, s, spelled); !strings.HasPrefix(got, want) {
							t.Fatalf("ACT-AC22 after %q the step is %q, want %s", story, got, want)
						}
					}
					rows, on := 0, 0
					for who, p := range all {
						lines := value(t, s.DB(), "SELECT count(*) || ' ' || coalesce(sum(left_at = ''), 0) FROM waitlist_entries WHERE email = ? COLLATE NOCASE", who)
						if want := fmt.Sprint(b2i(p.row), " ", b2i(p.on)); lines != want {
							t.Fatalf("ACT-AC22 after %q the list has of %s %q (lines, and on it), want %q", story, who, lines, want)
						}
						isOut(t, fmt.Sprintf("E38 after %q", story), s, "w1", who, p.out)
						rows, on = rows+b2i(p.row), on+b2i(p.on)
					}
					k.went(t, fmt.Sprintf("E38 after %q", story), letters)
					if t.Failed() {
						t.FailNow()
					}
				}
			})
		})
	}
}

func b2i(is bool) int {
	if is {
		return 1
	}
	return 0
}
