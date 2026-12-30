package store

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
)

// Two at the same moment, and whatever comes in whatever order: the database decides, so
// never more are let in than there is room for, and each is counted once.

// atOnce has things done at the same moment, each by a program of its own that has the same
// file open.
func atOnce(b *box, path string, things ...func(s *Store) error) {
	b.t.Helper()
	open := func() *Store {
		s, err := OpenWork(path)
		b.must(err)
		b.t.Cleanup(func() { s.Close() })
		return s
	}
	for n, err := range dbfail.Together(b.t, b.Store, open, things...) {
		if err != nil {
			b.t.Errorf("ORG-AC19 number %d is answered with %v", n, err)
		}
	}
}

func TestTenForTwoPlaces(t *testing.T) { // ORG-AC19, design E5
	t.Parallel()
	for _, tc := range []struct{ all, room int }{{2, 1}, {10, 2}} {
		for round := range 3 {
			t.Run(fmt.Sprintf("%d for %d, round %d", tc.all, tc.room, round), func(t *testing.T) {
				t.Parallel()
				b, path := inFile(t)
				a := b.limits(tc.room, tc.room)
				outcomes, held := make([]Outcome, tc.all), make([]Outcome, tc.all)
				var things []func(s *Store) error
				for i := range tc.all {
					id := fmt.Sprint("x", i)
					if i%2 == 0 {
						things = append(things, func(s *Store) (err error) {
							outcomes[i], err = s.TakeSubmission(b.typed(id, "f1"), a)
							return err
						})
					} else { // a waitlist has a part of the same places
						things = append(things, func(s *Store) error {
							j, err := s.TakeEntry(b.person(id, "w1"), a)
							if outcomes[i] = InInbox; j.Waits {
								outcomes[i] = Waits
							}
							return err
						})
					}
					things = append(things, func(s *Store) (err error) {
						held[i], err = s.TakeHeldSubmission(b.typed("h"+id, "f2"), 9, 6, reasons, a)
						return err
					})
				}
				atOnce(b, path, things...)
				count := func(all []Outcome, want Outcome) (n int) {
					for _, one := range all {
						if one == want {
							n++
						}
					}
					return n
				}
				what := fmt.Sprintf("%d at once for %d", tc.all, tc.room)
				b.want("ORG-AC19 "+what+": let in, waiting", []int{count(outcomes, InInbox), count(outcomes, Waits)}, []int{tc.room, tc.all - tc.room})
				b.want("ORG-AC21 "+what+": readable, hidden", []int{count(held, Held), count(held, HeldHidden)}, []int{tc.room, tc.all - tc.room})
				tally, err := b.Tally("2027-03")
				b.must(err)
				b.want("ORG-AC27 "+what+": the count", tally, Tally{tc.room, tc.room})
				b.want("ORG-AC19 "+what+": waiting", b.waiting(), tc.all-tc.room)
			})
		}
	}
}

// TestNotSpamTwiceAtTheSameMoment, beside a new message for the same last place.
func TestNotSpamTwiceAtTheSameMoment(t *testing.T) { // ORG-AC21, ORG-R12
	t.Parallel()
	for range 5 {
		b, path := inFile(t)
		b.spam("h1", 9)
		a := b.limits(1, 9)
		var one, two Released
		var other Outcome
		atOnce(b, path,
			func(s *Store) (err error) { one, err = s.ReleaseHeld([]string{"h1"}, a); return err },
			func(s *Store) (err error) { two, err = s.ReleaseHeld([]string{"h1"}, a); return err },
			func(s *Store) (err error) { other, err = s.TakeSubmission(b.typed("m1", "f1"), a); return err })
		let, wait := len(one.In)+len(two.In), one.Waiting+two.Waiting
		if let+wait != 1 || (other == InInbox) == (let == 1) {
			t.Errorf("ORG-AC21 given back %s and %s, and the new one %q; want one of the two messages in the inbox, and h1 given out once", short(one), short(two), other)
		}
		if got := b.sees(); !strings.HasSuffix(got, "1 wait; 1/1") {
			t.Errorf("ORG-R12 there is %q, want one waiting and one counted", got)
		}
	}
}

// TestLettingInTwiceAtTheSameMoment, as new ones arrive: together never more than there is
// room for, and each is given out once.
func TestLettingInTwiceAtTheSameMoment(t *testing.T) { // ORG-AC20, design E9
	t.Parallel()
	for range 5 {
		b, path := inFile(t)
		for i := range 6 {
			if id := fmt.Sprint("m", i); i%2 == 0 {
				b.comes(id, 0)
			} else {
				b.joins(id, 0)
			}
		}
		a := b.limits(4, 9)
		var rounds [3]LetIn
		var fresh [2]Outcome
		var things []func(s *Store) error
		for i := range rounds {
			things = append(things, func(s *Store) (err error) { rounds[i], err = s.ReleaseWaiting(a); return err })
		}
		for i := range fresh {
			things = append(things, func(s *Store) (err error) {
				fresh[i], err = s.TakeSubmission(b.typed(fmt.Sprint("new", i), "f1"), a)
				return err
			})
		}
		atOnce(b, path, things...)
		var in []string
		for _, round := range rounds {
			in = append(in, subIDs(round.Messages)...)
			for _, e := range round.Entries {
				in = append(in, e.ID)
			}
		}
		slices.Sort(in)
		new := 0
		for _, one := range fresh {
			if one == InInbox {
				new++
			}
		}
		b.want("ORG-AC20 let in, each once and the oldest", in, []string{"m0", "m1", "m2", "m3"}[:4-new])
		tally, err := b.Tally("2027-03")
		b.must(err)
		b.want("ORG-AC20 the count", tally, "4/0")
		b.want("ORG-AC20 waiting", b.waiting(), 4)
	}
}

// TestLetInOrDeletedNeverBoth: more room comes as the month of a message ends. What is given
// out to be sent is in the inbox.
func TestLetInOrDeletedNeverBoth(t *testing.T) { // ORG-AC20, ORG-AC23
	t.Parallel()
	for range 5 {
		b, path := inFile(t)
		b.comes("m1", 0)
		b.joins("p1", 0)
		b.now = b.now.AddDate(0, 2, 0)
		var in LetIn
		var gone int
		atOnce(b, path,
			func(s *Store) (err error) { gone, err = s.DropWaiting(b.now); return err },
			func(s *Store) (err error) { in, err = s.ReleaseWaiting(b.limits(9, 9)); return err })
		got := b.sees()
		if !(gone == 0 && short(in) == "m1|p1" && got == "in m1; held ; people p1; 0 wait; 0/0") &&
			!(gone == 2 && short(in) == "|" && got == "in ; held ; people ; 0 wait; 0/0") {
			t.Errorf("ORG-AC20 %d are deleted, %s let in, and there is %q", gone, short(in), got)
		}
	}
}

func TestOneAddressTwiceAtTheSameMoment(t *testing.T) { // ORG-D3
	t.Parallel()
	b, path := inFile(t)
	var got [4]Joined
	var things []func(s *Store) error
	for i := range got {
		e := b.person(fmt.Sprint("p", i), "w1")
		e.Email = []string{"mia@example.com", "Mia@example.com"}[i%2]
		things = append(things, func(s *Store) (err error) { got[i], err = s.TakeEntry(e, b.limits(0, 0)); return err })
	}
	atOnce(b, path, things...)
	new := 0
	for _, j := range got {
		if !j.Already {
			new++
		}
		if j.Position != 1 || !j.Waits {
			t.Errorf("ORG-D3 one is told %+v, want position 1 and that it waits", j)
		}
	}
	b.want("ORG-D3 new, waiting", []int{new, b.waiting()}, []int{1, 1})
}

// TestWhatWasAnsweredIsInTheFile: another program that opens it finds the message and the
// count, though the first was never closed.
func TestWhatWasAnsweredIsInTheFile(t *testing.T) { // ORG-AC27, design E4
	t.Parallel()
	b, path := inFile(t)
	b.comes("m1", 2)
	b.joins("p1", 2)
	b.comes("m2", 2)
	b.spam("h1", 1)
	b.spam("h2", 1)
	s, err := OpenWork(path)
	b.must(err)
	defer s.Close()
	other := &box{Store: s, t: t, now: b.now}
	b.want("ORG-AC27 the other sees", other.sees(), "in m1; held h1 h2?; people p1; 1 wait; 2/1")
}

// TestWhateverHappensEachIsCountedOnce, in 150 steps of every kind, by chance: the counts of
// all months are together as many as were ever in an inbox or on a list, no month has more
// than the most there was room for, and nothing is gone that nobody deleted.
func TestWhateverHappensEachIsCountedOnce(t *testing.T) { // ORG-AC27, ORG-R12, ORG-AC19, ORG-D4
	t.Parallel()
	all := access.AllForms()
	for seed := range uint64(3) {
		t.Run(fmt.Sprint("seed ", seed), func(t *testing.T) {
			t.Parallel()
			b := inMemoryBox(t)
			chance := rand.New(rand.NewPCG(seed, 10))
			const most = 9
			room, readable := 3, 2
			seen, opened, stored := map[string]bool{}, map[string]bool{}, map[string]bool{}
			var steps []string
			ids := func(query string) []string {
				return strings.Fields(value(t, b.Store, "SELECT coalesce(group_concat(id, ' '), '') FROM "+query))
			}
			some := func(from []string) []string {
				chance.Shuffle(len(from), func(i, j int) { from[i], from[j] = from[j], from[i] })
				return from[:min(len(from), 1+chance.IntN(3))]
			}
			gone := func(was []string) {
				for _, id := range was {
					delete(stored, id)
				}
			}
			for n := range 150 {
				b.later()
				a, id := b.limits(room, readable), fmt.Sprint("x", n)
				did := ""
				switch pick := chance.IntN(20); {
				case pick < 5:
					out, err := b.TakeSubmission(b.typed(id, "f1"), a)
					b.must(err)
					stored[id], did = true, "a message "+string(out)
				case pick < 8:
					out, err := b.TakeHeldSubmission(b.typed(id, "f2"), 9, 6, reasons, a)
					b.must(err)
					stored[id], did = true, "spam "+string(out)
				case pick < 10:
					j, err := b.TakeEntry(b.person(id, "w1"), a)
					b.must(err)
					stored[id], did = true, fmt.Sprintf("a sign-up %+v", j)
				case pick < 12:
					for _, one := range some(ids("submissions WHERE is_held = 0")) {
						b.must(second(b.HoldByHand(one, "ada", a)))
						did += "by hand " + one + " "
					}
				case pick < 14:
					did = "not spam " + short(must2(b.ReleaseHeld(some(ids("submissions WHERE is_held = 1")), a)))
				case pick == 14:
					picked := some(ids("submissions WHERE is_held = 0"))
					for _, one := range picked {
						b.must(b.DeleteSubmission(one))
					}
					gone(picked)
					did = "deleted " + strings.Join(picked, " ")
				case pick == 15:
					picked := some(ids("submissions WHERE is_held = 1"))
					b.must(second(b.DeleteHeld(picked, all)))
					gone(picked)
					did = "deleted held " + strings.Join(picked, " ")
				case pick == 16:
					room = chance.IntN(most + 1)
					did = fmt.Sprint("room for ", room)
				case pick == 17:
					did = "let in " + short(must2(b.ReleaseWaiting(a)))
				case pick == 18:
					b.now = b.now.AddDate(0, 0, 9)
					did = "nine days"
				default:
					before := ids("submissions")
					before = append(before, ids("waitlist_entries")...)
					b.must(second(b.DropWaiting(b.now)))
					b.must(second(b.DropHeld(b.now)))
					after := append(ids("submissions"), ids("waitlist_entries")...)
					before = slices.DeleteFunc(before, func(id string) bool { return slices.Contains(after, id) })
					gone(before)
					did = "the night deletes " + strings.Join(before, " ")
				}
				steps = append(steps, did)

				inbox, err := b.ListSubmissionsFiltered("", ReadAny, TagFilter{}, all, 1000, 0)
				b.must(err)
				for _, sub := range inbox {
					seen[sub.ID] = true
				}
				people, err := b.ListEntries("w1")
				b.must(err)
				for _, e := range people {
					seen[e.ID] = true
				}
				held, err := b.HeldSubmissions(all, 1000, 0)
				b.must(err)
				for _, sub := range held {
					if !sub.Hidden && !seen[sub.ID] {
						opened[sub.ID] = true
					}
				}
				counted, heldToo := 0, 0
				for month := noon; !month.After(b.now.AddDate(0, 1, 0)); month = month.AddDate(0, 1, 0) {
					tally, err := b.Tally(month.Format("2006-01"))
					b.must(err)
					counted, heldToo = counted+tally.Accepted, heldToo+tally.Held
					if tally.Accepted > most || tally.Held > readable {
						t.Errorf("ORG-AC19 %s has %v, and there was never room for more than %d and %d", month.Format("2006-01"), tally, most, readable)
					}
				}
				there := len(inbox) + len(people) + len(held) + b.waiting()
				if counted != len(seen) || heldToo != len(opened) || there != len(stored) {
					t.Fatalf("ORG-AC27 seed %d: counted are %d and %d held, but %d were in the inbox or on a list and %d could be read held; %d are there, want %d. The last steps:\n%s",
						seed, counted, heldToo, len(seen), len(opened), there, len(stored), strings.Join(steps[max(0, len(steps)-12):], "\n"))
				}
			}
			if len(seen) < 12 || len(opened) < 3 {
				t.Errorf("seed %d: %d came in and %d could be read held, so this tests little", seed, len(seen), len(opened))
			}
		})
	}
}
