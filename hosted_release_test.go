package main

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// "Not spam" where a plan has its limits, and how long a held message is kept (T10 of phase 2).

// holdsFor puts held messages that can be read into Acme's form f1, "zz-lead-1" being the
// oldest. Each says its own name.
func (h *hosted) holdsFor(n int) (oldestFirst []string) {
	h.t.Helper()
	h.in(h.acme, func(s *store.Store) {
		for i := range n {
			id := fmt.Sprintf("zz-lead-%d", i+1)
			out, err := s.TakeHeldSubmission(store.Submission{ID: id, FormID: "f1", CreatedAt: time.Now().Add(time.Duration(i-n) * time.Minute),
				Data: map[string]string{"name": "Joe", "message": id + "."}}, 7, 5, nil, store.Allow(time.Now(), 0, n, 14))
			if err != nil || out != store.Held {
				h.t.Fatalf("%s is %q: %v", id, out, err)
			}
			oldestFirst = append(oldestFirst, id)
		}
	})
	return oldestFirst
}

// at says where a message of Acme is.
func (h *hosted) at(id string) (is string) {
	h.t.Helper()
	h.in(h.acme, func(s *store.Store) {
		is = value(h.t, s.DB(), `SELECT coalesce(max(CASE is_held WHEN 0 THEN 'in' WHEN 1 THEN 'held' ELSE 'waits' END), 'gone') FROM submissions WHERE id = ?`, id)
	})
	return is
}

// sentOf waits until the owner has had an email of each of these, and says how many came of
// which. The chat had the same.
func sentOf(t *testing.T, h *hosted, emails func(word string) int, said func() string, ids []string) {
	t.Helper()
	if err := support.Until(fmt.Sprint("an email and a chat message of each of ", ids), func() (bool, string, error) {
		var missing []string
		for _, id := range ids {
			if emails(id+".") == 0 || !strings.Contains(said(), id+".") {
				missing = append(missing, id)
			}
		}
		return len(missing) == 0, fmt.Sprint("missing ", missing), nil
	}); err != nil {
		t.Error(err)
	}
	h.settled()
}

// TestNotSpamOnFortyWithThreePlaces: the three oldest go in, are counted and are sent, and
// the others wait a month.
func TestNotSpamOnFortyWithThreePlaces(t *testing.T) { // ORG-AC21, ORG-R14, limit.release.many
	t.Parallel()
	h, box, said := goesOut(t, 3)
	leads := h.holdsFor(40)
	picked := url.Values{"do": {"restore"}, "ids": slices.Clone(leads)}
	slices.Reverse(picked["ids"]) // as the page has them, the newest first
	ada := h.as(h.ada, h.acme)
	from := time.Now()
	page := ada.lands(must(t, ada.post(ada.root+"/admin/quarantine/picked", picked), http.StatusSeeOther))

	in, wait := 0, 0
	for i, id := range leads {
		is, want := h.at(id), "waits"
		if i < 3 {
			want = "in"
		}
		if is != want {
			t.Errorf("ORG-R14 the message that came as number %d %s, want: %s", i+1, is, want)
		}
		in, wait = in+strings.Count(is, "in"), wait+strings.Count(is, "waits")
	}
	if words := notices(page); in != 3 || wait != 37 || !strings.HasPrefix(words, "3 messages moved to the inbox, 37 wait for room") || !strings.Contains(words, "kept until "+h.keptUntil()) {
		t.Errorf("ORG-AC21 %d went in and %d wait, and the page says %q; want 3 and 37", in, wait, words)
	}
	h.in(h.acme, func(s *store.Store) {
		// A month, whichever it is, is 28 to 31 days.
		first, last := value(t, s.DB(), "SELECT min(waits_until) FROM submissions WHERE is_held = 2"), value(t, s.DB(), "SELECT max(waits_until) FROM submissions WHERE is_held = 2")
		if first < dbconn.Timestamp(from.UTC().AddDate(0, 0, 28)) || last > dbconn.Timestamp(time.Now().UTC().AddDate(0, 0, 31)) {
			t.Errorf("ORG-AC21 those that wait are kept until %s to %s, want a month", first, last)
		}
	})
	h.counts("after it", h.acme, service.Tally{Accepted: 3, Held: 40})
	emails := func(word string) int { return emailed(box, word) }
	sentOf(t, h, emails, said, leads[:3])

	// Sent again, as a browser does that is taken back: nothing is held, and nothing is sent.
	again := ada.lands(ada.post(ada.root+"/admin/quarantine/picked", picked))
	h.settled()
	if words := notices(again); regexp.MustCompile(`\b(3|37|40) `).MatchString(words) {
		t.Errorf("ORG-AC21 pressed again it says %q", words)
	}
	for i, id := range leads {
		if want := map[bool]int{true: 1}[i < 3]; emails(id+".") != want || strings.Count(said(), id+".") != want {
			t.Errorf("ORG-AC21 of number %d there are %d emails and %d chat messages, want %d", i+1, emails(id+"."), strings.Count(said(), id+"."), want)
		}
	}
}

// TestTheBoxOfNotSpamSaysWhatElseHappened: who took a place, what is sent, and what failed. One
// that a person had put among the held was counted when it came, and takes none.
func TestTheBoxOfNotSpamSaysWhatElseHappened(t *testing.T) { // ORG-AC21, ORG-R14, limit.release.many
	t.Parallel()
	const (
		oneSent, moreSent = "Its notification is on its way.", "Notifications that were held back are on their way."
		oneFailed         = "1 submission could not be restored."
		theLast           = "took the last place"
	)
	for what, c := range map[string]struct {
		places, spam  int  // of the month, and so many that the filter held
		byHand, wrong bool // beside them one that a person held, and one whose form is gone
		quiet         bool // the form tells nobody
		says, none    []string
	}{
		"one took the last place":          {places: 1, spam: 2, says: []string{"1 message moved to the inbox, 1 waits for room", "The oldest took the last place of", "The other is kept until", oneSent}, none: []string{moreSent, oneFailed}},
		"two took the last places":         {places: 2, spam: 4, says: []string{"2 messages moved to the inbox, 2 wait for room", "The 2 oldest took the last places of", "The others are kept until", moreSent}, none: []string{oneSent, oneFailed}},
		"one took a place, and one had it": {places: 1, spam: 2, byHand: true, says: []string{"2 messages moved to the inbox, 1 waits for room", "1 of them took the last place of", "The one that waits is kept until"}, none: []string{"oldest", oneFailed}},
		"one had its place":                {spam: 2, byHand: true, says: []string{"1 message moved to the inbox, 2 wait for room", "Those that wait are kept until"}, none: []string{"oldest", theLast, "its way", "their way"}},
		"all wait, and one failed":         {spam: 1, wrong: true, says: []string{"This message waits for room", "has no submissions in its plan", oneFailed}, none: []string{"its way", "their way", theLast}},
		"one went, and one failed":         {places: 1, spam: 2, wrong: true, says: []string{"1 message moved to the inbox, 1 waits for room", theLast, oneSent, oneFailed}},
		"nobody is told":                   {places: 1, spam: 2, quiet: true, says: []string{"1 message moved to the inbox, 1 waits for room"}, none: []string{"its way", "their way"}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			h, _, _ := goesOut(t, c.places)
			ids := h.holdsFor(c.spam)
			h.in(h.acme, func(s *store.Store) {
				run := func(query string, args ...any) {
					t.Helper()
					if _, err := s.DB().Exec(query, args...); err != nil {
						t.Fatal(err)
					}
				}
				if c.quiet {
					run("UPDATE forms SET email_to = '', webhook_url = '' WHERE id = 'f1'")
				}
				if c.byHand {
					if _, err := s.TakeSubmission(store.Submission{ID: "zz-by-hand", FormID: "f1", RawData: `{"message":"x"}`}, store.Allow(time.Now().AddDate(0, 0, -70), 1000, 0, 14)); err != nil { // counted in another month
						t.Fatal(err)
					}
					if _, err := s.HoldByHand("zz-by-hand", "ada", store.Allow(time.Now(), 1000, 0, 14)); err != nil {
						t.Fatal(err)
					}
					ids = append(ids, "zz-by-hand")
				}
				if c.wrong { // its form is gone, and it is not: it can't go back into it
					conn, err := s.DB().Conn(t.Context())
					if err != nil {
						t.Fatal(err)
					}
					defer conn.Close()
					for _, one := range []string{"PRAGMA foreign_keys = OFF",
						"INSERT INTO submissions (id, form_id, data, is_held, held_at) SELECT 'zz-wrong', 'zz-gone', data, 1, held_at FROM submissions WHERE id = 'zz-lead-1'",
						"PRAGMA foreign_keys = ON"} {
						if _, err := conn.ExecContext(t.Context(), one); err != nil {
							t.Fatal(err)
						}
					}
					ids = append(ids, "zz-wrong")
				}
			})
			ada := h.as(h.ada, h.acme)
			page := ada.lands(must(t, ada.post(ada.root+"/admin/quarantine/picked", url.Values{"do": {"restore"}, "ids": ids}), http.StatusSeeOther))
			box := plainly(notice(t, page, "for room"))
			for _, want := range c.says {
				if !regexp.MustCompile(want).MatchString(box.reads()) {
					t.Errorf("ORG-AC21 the box does not say %q: %q", want, box.reads())
				}
			}
			box.saysNone(t, "ORG-AC21", c.none...)
			if is := strings.Contains(box.body, `notice-error`) && strings.Contains(box.body, `role="alert"`); is != c.wrong {
				t.Errorf("ORG-AC11 the box is drawn as something that failed: %v, want %v: %.200s", is, c.wrong, box.body)
			}
			box.asksUs(t, "ORG-AC21", true)
			h.settled()
		})
	}
}

// TestNotSpamOnOne: with the month full it waits, and the page says so; with room it goes in,
// and only then is it sent.
func TestNotSpamOnOne(t *testing.T) { // ORG-AC21, ORG-R14, limit.release.one
	t.Parallel()
	h, box, said := goesOut(t, 0)
	leads := h.holdsFor(2)
	h.hides() // two that can't be read, into another form: to be readable when they are given back
	ada := h.as(h.ada, h.acme)
	gives := func(id string) string {
		t.Helper()
		// The first notice is of what was done; the message that is open next may have one too.
		done, _, _ := strings.Cut(notices(ada.lands(must(t, ada.post(ada.root+"/admin/quarantine/"+id+"/restore", nil), http.StatusSeeOther))), " | ")
		return done
	}
	words := gives(leads[0])
	h.settled()
	if is := h.at(leads[0]); is != "waits" || !regexp.MustCompile(`(?i)\bwaits?\b`).MatchString(words) || onItsWay.MatchString(words) || strings.Contains(words, "Restored") {
		t.Errorf("ORG-AC21 with the month full it is: %s, and the page says %q; want that it waits", is, words)
	}
	if n := emailed(box, ""); n != 0 || said() != "" {
		t.Errorf("ORG-AC21 %d emails were sent of one that waits, and the chat was told %q", n, said())
	}
	h.allows(plan.Change{Messages: number(2)})
	words = gives(leads[1])
	if is := h.at(leads[1]); is != "in" || !onItsWay.MatchString(words) || regexp.MustCompile(`(?i)\bwaits?\b`).MatchString(words) {
		t.Errorf("ORG-AC21 with room it is: %s, and the page says %q; want it in the inbox", is, words)
	}
	sentOf(t, h, func(word string) int { return emailed(box, word) }, said, leads[1:])
	if n := emailed(box, leads[1]+"."); n != 1 || emailed(box, leads[0]+".") != 0 {
		t.Errorf("ORG-AC21 there are %d emails of the one that went in and %d of the one that waits, want 1 and 0", n, emailed(box, leads[0]+"."))
	}
	// One whose text was hidden is a message like any other once it is in.
	gives("dim-1")
	if a := must(t, ada.get(ada.root+"/admin/forms/zz-acme-f/submissions/dim-1"), http.StatusOK); !strings.Contains(a.words, "qq-hidden") {
		t.Errorf("E8 a hidden one that was given back says %q, want what was written", mainOf(a).words)
	}
	h.counts("two given back", h.acme, service.Tally{Accepted: 2, Held: 2})
}

// TestNotSpamWithAPlanThatCanNotBeRead: it stays held and the page says so, for one and for
// several that are picked. That is no way past the limit, and nothing is lost.
func TestNotSpamWithAPlanThatCanNotBeRead(t *testing.T) { // ORG-AC21, E15
	t.Parallel()
	for what, many := range map[string]int{"one": 1, "picked": 3} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			h, box, said := goesOut(t, 0)
			leads := h.holdsFor(many)
			ada := h.as(h.ada, h.acme)
			h.settled()
			session := ada.cookie("formward_session")
			var a answer
			asked, stayed := 0, 0
			dbfail.Watch(t, h.main.DB()).Each(t, func() {
				ada.hold("formward_session", session)
				if many == 1 {
					a = ada.post(ada.root+"/admin/quarantine/"+leads[0]+"/restore", nil)
				} else {
					a = ada.post(ada.root+"/admin/quarantine/picked", url.Values{"do": {"restore"}, "ids": leads})
				}
			}, func(refused string) {
				asked++
				are := map[string]int{}
				for _, id := range leads {
					are[h.at(id)]++
				}
				// The sign-in and the role are asked before it, and then nothing is said of the message.
				if strings.HasPrefix(a.to, ada.root+"/admin/quarantine") {
					ada.hold("formward_session", session)
					words := notices(ada.lands(a))
					switch {
					case are["waits"] == many: // the plan was read, and the month is full
						if !regexp.MustCompile(`(?i)\bwaits?\b`).MatchString(words) {
							t.Errorf("E15 %s: they wait, and the page says %q", refused, words)
						}
					case are["held"] == many:
						stayed++
						if !regexp.MustCompile(`(?i)(?:could not|can't) be read\b.*\bnothing was moved\b`).MatchString(words) {
							t.Errorf("E15 %s: they are held still, and the page says %q", refused, words)
						}
					}
				}
				if are["waits"] != many && are["held"] != many {
					t.Errorf("E15 %s: of %d they are %v, want all held still", refused, many, are)
				}
				h.in(h.acme, func(s *store.Store) { // for the next time
					if _, err := s.DB().Exec("UPDATE submissions SET is_held = 1, waits_until = '', held_at = created_at WHERE instr(id, 'zz-lead-') = 1"); err != nil {
						t.Fatal(err)
					}
				})
			})
			if asked < 4 || stayed == 0 {
				t.Errorf("E15 the main database was refused %d times, and %d times they were held still and the page said so; want at least once", asked, stayed)
			}
			h.settled()
			if n := emailed(box, ""); n != 0 || said() != "" {
				t.Errorf("E15 %d emails were sent, and the chat was told %q", n, said())
			}
		})
	}
}

// daysTold are the numbers of days that a page names.
var daysTold = regexp.MustCompile(`\b\d+ ?d(?:ays?)?\b`)

// TestAHeldOneIsKeptForTheDaysOfThePlan: the page says how many hold now, and one that is
// held already keeps those it had.
func TestAHeldOneIsKeptForTheDaysOfThePlan(t *testing.T) { // ORG-AC23, ORG-AC29, E10
	t.Parallel()
	h := theService(t, withAgents)
	ada, token := h.as(h.ada, h.acme), h.token(h.ada, h.acme)
	// lasts is for how many days a message is kept from when it was held.
	lasts := func(word string) (days string) {
		t.Helper()
		h.in(h.acme, func(s *store.Store) {
			days = value(t, s.DB(), "SELECT CASE held_until WHEN '' THEN 'none' ELSE cast(round(julianday(held_until) - julianday(held_at)) AS integer) END FROM submissions WHERE is_held = 1 AND instr(data, ?) > 0", word)
		})
		return days
	}
	thanked(t, "spam", writes(t, h, 0, "/f/zz-acme-f", chrome, spam+"zz-of-fourteen"))
	if got := lasts("zz-of-fourteen"); got != "14" {
		t.Errorf("ORG-AC23 with 14 days in the plan one is kept for %s", got)
	}
	h.allows(plan.Change{HeldDays: number(9)})
	thanked(t, "spam", writes(t, h, 1, "/f/zz-acme-f", chrome, spam+"zz-of-nine"))
	thanked(t, "a message", writes(t, h, 2, "/f/zz-acme-f", chrome, "message=zz-by-hand"))
	h.in(h.acme, func(s *store.Store) {
		id := value(t, s.DB(), "SELECT id FROM submissions WHERE instr(data, 'zz-by-hand') > 0")
		h.asks(token, "mark_spam", map[string]any{"submission_id": id})
	})
	for word, want := range map[string]string{"zz-of-fourteen": "14", "zz-of-nine": "9", "zz-by-hand": "9"} {
		if got := lasts(word); got != want {
			t.Errorf("E10 with nine days in the plan now, %s is kept for %s, want %s", word, got, want)
		}
	}

	// One came before the days that the page speaks of, and is held still.
	var held, came int
	h.in(h.acme, func(s *store.Store) {
		if _, err := s.DB().Exec("UPDATE submissions SET created_at = datetime(created_at, '-12 days'), held_at = datetime(held_at, '-12 days') WHERE instr(data, 'zz-of-fourteen') > 0"); err != nil {
			t.Fatal(err)
		}
		if err := s.DB().QueryRow("SELECT count(*) FILTER (WHERE is_held = 1), count(*) FROM submissions WHERE instr(data, 'zz-of-fourteen') = 0").Scan(&held, &came); err != nil {
			t.Fatal(err)
		}
	})
	says := func(when, numbers string) {
		t.Helper()
		words := mainOf(must(t, ada.get(ada.root+"/admin/quarantine"), http.StatusOK)).words
		if !regexp.MustCompile(`(?i)deleted after 9 days\b`).MatchString(words) || !strings.Contains(words, numbers) {
			t.Errorf("ORG-AC23 %s the page tells %q, want the nine days of the plan, and %q", when, words, numbers)
		}
		for _, told := range daysTold.FindAllString(regexp.MustCompile(`oldest \d+d`).ReplaceAllString(strings.Split(words, "Select From")[0], ""), -1) {
			if told != "9 days" && told != "9d" {
				t.Errorf("ORG-AC23 %s the page speaks of %q, want the nine days of the plan alone", when, told)
			}
		}
	}
	says("with some held", fmt.Sprintf("Held (9d) %d %d%% of traffic", held, handler.Percent(held, came)))
	// Where they can't be read, no other number stands in for them, and the page says that
	// something is missing.
	inTrouble := func(when string) {
		t.Helper()
		h.settled()
		session, untold := ada.cookie("formward_session"), 0
		var a answer
		dbfail.Watch(t, h.main.DB()).Each(t, func() {
			ada.hold("formward_session", session)
			a = ada.get(ada.root + "/admin/quarantine")
			h.settled()
		}, func(refused string) {
			if a.status != http.StatusOK {
				return
			}
			words, _, _ := strings.Cut(mainOf(a).words, "Select From") // the rows have ages
			for _, told := range daysTold.FindAllString(regexp.MustCompile(`oldest \d+d`).ReplaceAllString(words, ""), -1) {
				if told != "9 days" && told != "9d" {
					t.Errorf("ORG-AC23 %s, %s, the quarantine speaks of %q", when, refused, told)
				}
			}
			if !strings.Contains(words, "9 days") {
				untold++
				if !strings.Contains(a.words, notAll) {
					t.Errorf("ORG-AC23 %s, %s, the quarantine says neither for how long they are kept nor that something is missing", when, refused)
				}
			}
		})
		if untold == 0 {
			t.Errorf("ORG-AC23 %s the page is never shown when the days alone can't be read, so this tests nothing", when)
		}
		ada.hold("formward_session", session)
	}
	inTrouble("with some held")
	ada.post(ada.root+"/admin/quarantine/delete", url.Values{"ids": h.idsHeld()})
	says("with none held", "Quarantine is clear")
	inTrouble("with none held")
}

// idsHeld are the ids of all that Acme holds.
func (h *hosted) idsHeld() (all []string) {
	h.t.Helper()
	h.in(h.acme, func(s *store.Store) {
		all = strings.Fields(value(h.t, s.DB(), "SELECT group_concat(id, ' ') FROM submissions WHERE is_held = 1"))
	})
	return all
}
