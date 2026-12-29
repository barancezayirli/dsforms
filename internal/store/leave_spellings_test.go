package store

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// A person is one, however their address is written (T40 of phase 4, its review): when a copy is put
// back in which it stands in other capitals than here, and when a link is looked up. The driver is
// in leave_test.go, and the two ways to put a copy back are in leave_restore_test.go.

// capitals are the ways in which an address is written here.
var capitals = map[string]func(string) string{
	"as a name is": func(who string) string { return strings.ToUpper(who[:1]) + who[1:] },
	"in small":     strings.ToLower,
	"in capitals":  strings.ToUpper,
}

// removed takes somebody off w1, as its owner does.
func (b *box) removed(email string) {
	b.t.Helper()
	people, err := b.ListEntriesPaged("w1", 1000, 0)
	b.must(err)
	at := slices.IndexFunc(people, func(e WaitlistEntry) bool { return e.Email == email })
	if at < 0 {
		b.t.Fatalf("%s is not on the list: %s", email, b.onIt())
	}
	b.must(b.DeleteEntry("w1", people[at].ID))
}

// alsoAs is a second spelling on w1, as an old list can have it.
func (b *box) alsoAs(email string) {
	b.t.Helper()
	b.must2("INSERT INTO waitlist_entries (id, waitlist_id, email, data) VALUES ('also " + email + "', 'w1', '" + email + "', '{}')")
}

// owes are the people who are owed their confirmation.
func (b *box) owes() string {
	b.t.Helper()
	ids, _, err := b.OwedEntries(0)
	b.must(err)
	people, err := b.ListEntriesPaged("w1", 1000, 0)
	b.must(err)
	var all []string
	for _, e := range people {
		if slices.Contains(ids, e.ID) {
			all = append(all, e.Email)
		}
	}
	return strings.Join(all, " ")
}

// TestWhoLeftStaysOutHoweverTheCopySpellsThem: whatever became of somebody since the copy, under
// this spelling or another, the copy has them as they are here: out, or on the list.
func TestWhoLeftStaysOutHoweverTheCopySpellsThem(t *testing.T) { // ACT-R21, E38, E54
	t.Parallel()
	since := []struct {
		who  string // the part before the @
		does func(b *box, copied, now string) (key string)
		out  bool
	}{
		{"removed-then-left", func(b *box, copied, now string) string {
			b.removed(copied)
			b.signsUp(now)
			return b.leaves(now)
		}, true},
		{"left-and-removed-again", func(b *box, copied, now string) string {
			b.removed(copied)
			b.signsUp(now)
			b.leaves(now)
			b.removed(now)
			return ""
		}, true},
		{"left-by-the-other-spelling", func(b *box, copied, now string) string {
			if now != copied {
				b.alsoAs(now)
			}
			return b.leaves(now)
		}, true},
		{"left-and-is-back", func(b *box, copied, now string) string {
			b.removed(copied)
			b.signsUp(now)
			key := b.leaves(now)
			b.signsUp(now)
			return key
		}, false},
		{"back-by-the-other-spelling", func(b *box, copied, now string) string {
			if now != copied {
				b.alsoAs(now)
			}
			key := b.leaves(now)
			b.must(b.JoinAgain("w1", key))
			return key
		}, false},
		{"removed-and-is-back", func(b *box, copied, now string) string {
			b.removed(copied)
			b.signsUp(now)
			return b.keyOf(now)
		}, false},
	}
	for inCopy, asCopied := range capitals {
		for here, asNow := range capitals {
			t.Run(inCopy+" in the copy, "+here+" here", func(t *testing.T) {
				t.Parallel()
				eachPutBack(t, func(t *testing.T, b *box, back func(string)) {
					spelled := func(who string) (copied, now string) {
						return asCopied(who + "@x.example"), asNow(who + "@x.example")
					}
					var all, on []string
					for _, one := range since {
						copied, _ := spelled(one.who)
						all = append(all, copied)
						if !one.out {
							on = append(on, copied)
						}
					}
					b.onTheList(append(all, ada)...)
					b.must2("UPDATE waitlist_entries SET confirm_owed = 1")
					copy := b.copied()
					keys := map[string]string{}
					for _, one := range since {
						copied, now := spelled(one.who)
						keys[one.who] = one.does(b, copied, now)
					}
					back(copy)

					get := strings.Join(append(on, ada), " ")
					b.want("ACT-R21 an email goes to", b.getIt(), get)
					owed := b.owes()
					for _, one := range since {
						copied, now := spelled(one.who)
						for _, email := range []string{copied, now} {
							b.want("ACT-R21 "+email+" has left", b.hasLeft(email), one.out)
						}
						if one.out && strings.Contains(owed, copied) {
							t.Errorf("ACT-AC45 %s, who left, is owed a confirmation", copied)
						}
						if keys[one.who] == "" {
							continue
						}
						// The link of the emails that went out since is still theirs.
						is, err := b.Linked("w1", keys[one.who])
						if err != nil || !strings.EqualFold(is.Email, copied) || is.LeftAt.IsZero() == one.out {
							t.Errorf("ACT-R20 the link of %s is of %q who left at %v, %v; want theirs, and that they left: %v", now, is.Email, is.LeftAt, err, one.out)
						}
					}
				})
			})
		}
	}
}

// TestALinkFromBeforeTheCopyOutlastsAnotherSpelling: the row in the copy has a link of its own,
// which is in emails that went out, and keeps it.
func TestALinkFromBeforeTheCopyOutlastsAnotherSpelling(t *testing.T) { // ACT-R20, E54
	t.Parallel()
	eachPutBack(t, func(t *testing.T, b *box, back func(string)) {
		b.onTheList(ada, Hannah)
		before := b.keyOf(Hannah)
		copied := b.copied()
		b.removed(Hannah)
		b.signsUp(inSmalls)
		b.leaves(inSmalls)
		back(copied)
		b.want("ACT-R21 an email goes to", b.getIt(), ada)
		b.want("ACT-R20 by the link from before the copy", fmt.Sprint(b.JoinAgain("w1", before)), "<nil>")
		b.want("ACT-R21 an email goes to", b.getIt(), ada+" "+Hannah)
	})
}

// TestWhoLeftBeforeTheCopyIsOutThoughTheyJoinedAgain, as the guide says: the copy has them as
// somebody who left, and their link is there to join by.
func TestWhoLeftBeforeTheCopyIsOutThoughTheyJoinedAgain(t *testing.T) { // ACT-R21, E54
	t.Parallel()
	eachPutBack(t, func(t *testing.T, b *box, back func(string)) {
		b.onTheList(ada, Hannah, ben)
		hers, bens := b.leaves(Hannah), b.leaves(ben)
		copied := b.copied()
		b.signsUp(inSmalls)
		b.must(b.JoinAgain("w1", bens))
		back(copied)
		b.want("ACT-R21 an email goes to", b.getIt(), ada)
		b.must(b.JoinAgain("w1", hers))
		b.want("ACT-R21 an email goes to", b.getIt(), ada+" "+Hannah)
	})
}

// TestBothSpellingsOfACopyStayOut: here only one of them is left, and that one leaves.
func TestBothSpellingsOfACopyStayOut(t *testing.T) { // ACT-R21, E38, E54
	t.Parallel()
	for _, stays := range []string{Hannah, inSmalls} {
		t.Run("here is "+stays, func(t *testing.T) {
			t.Parallel()
			eachPutBack(t, func(t *testing.T, b *box, back func(string)) {
				bothSpellings(b)
				copied := b.copied()
				b.removed(map[string]string{Hannah: inSmalls, inSmalls: Hannah}[stays])
				key := b.leaves(stays)
				back(copied)
				b.want("ACT-R21 an email goes to", b.getIt(), ben)
				b.want("ACT-R21 she has left", b.hasLeft(Hannah), true)
				b.want("ACT-R20 her link", fmt.Sprint(b.JoinAgain("w1", key)), "<nil>")
				b.want("ACT-R21 an email goes to", b.getIt(), Hannah+" "+ben)
			})
		})
	}
}

// TestTheLinksOfOnePersonSayTheSame: each spelling has a link of its own, and all of them say
// whether the person left, whichever they left by and however they came back.
func TestTheLinksOfOnePersonSayTheSame(t *testing.T) { // ACT-R21, ACT-AC46, E38, E39
	t.Parallel()
	spelled := []string{Hannah, inSmalls, strings.ToUpper(Hannah)} // the oldest first
	ways := map[string]func(b *box, keys map[string]string){
		"by signing up": func(b *box, _ map[string]string) { b.signsUp(inSmalls) },
	}
	for _, email := range spelled {
		ways["by the link of "+email] = func(b *box, keys map[string]string) { b.must(b.JoinAgain("w1", keys[email])) }
	}
	for _, by := range spelled {
		for way, comes := range ways {
			t.Run(by+" leaves and is back "+way, func(t *testing.T) {
				t.Parallel()
				b := inMemoryBox(t)
				b.onTheList(spelled[0])
				b.alsoAs(spelled[1])
				b.alsoAs(spelled[2])
				keys := map[string]string{}
				for _, email := range spelled {
					keys[email] = b.keyOf(email)
				}
				says := func(when string, out bool) {
					t.Helper()
					for _, email := range spelled {
						is, err := b.Linked("w1", keys[email])
						b.must(err)
						b.want("ACT-R21 "+when+" the link of "+email+" says that they left", !is.LeftAt.IsZero(), out)
						b.want("ACT-R21 "+when+" "+email+" has left", b.hasLeft(email), out)
					}
				}
				says("at first", false)
				b.must(b.Leave("w1", keys[by], b.later()))
				says("after leaving", true)
				comes(b, keys)
				says("once they are back", false)
				b.want("ACT-R21 an email goes to", b.getIt(), Hannah)
				b.must(b.Leave("w1", keys[by], b.later()))
				says("after leaving again", true)
				b.want("ACT-R21 an email goes to", b.getIt(), "nobody")
			})
		}
	}
}

// ofTheWholeList is a step that goes through everybody on a waitlist, or on all of them. A query
// can give the table a name of its own.
var ofTheWholeList = regexp.MustCompile(`^SCAN (?:[a-z_]+$|\S+ USING)|^SEARCH .*\(waitlist_id=\?\)$`)

// TestALinkIsFoundWithoutReadingTheList: whoever has it or not, a look at it, leaving by it and
// joining again cost the same however many are on the list.
func TestALinkIsFoundWithoutReadingTheList(t *testing.T) { // ACT-AC43, ACT-AC44, E40
	t.Parallel()
	b, path := inFile(t)
	b.onTheList(ada, ben)
	key := b.keyOf(ada)
	for what, ask := range map[string]func(w *box) error{
		"a link that somebody has": func(w *box) error { return second(w.Linked("w1", key)) },
		"a link that nobody has": func(w *box) error {
			if _, err := w.Linked("w1", "nobody-has-this"); !errors.Is(err, ErrNotFound) {
				return fmt.Errorf("it says %v", err)
			}
			return nil
		},
		"leaving":       func(w *box) error { return w.Leave("w1", key, b.now) },
		"joining again": func(w *box) error { return w.JoinAgain("w1", key) },
	} {
		w, asks := b.working(path)
		b.must(ask(w))
		read := 0
		for _, q := range asks.asked {
			if !strings.Contains(q.text, "waitlist_entries") {
				continue
			}
			for _, step := range b.steps(q) {
				read++
				if ofTheWholeList.MatchString(step) {
					t.Errorf("ACT-AC43 %s: %q goes through everybody on the list", what, step)
				}
			}
		}
		if read == 0 {
			t.Errorf("ACT-AC43 %s: no sign-up was read, so this looks at nothing", what)
		}
	}
}
