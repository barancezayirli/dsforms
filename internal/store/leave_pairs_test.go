package store

import (
	"strings"
	"testing"
)

// An old list has somebody in two spellings, and a copy from before is put back (T40 of phase 4, the
// second look): each row of the copy is as the same row is here. The driver is in leave_test.go,
// and the spellings are in leave_spellings_test.go.

// TestTwoSpellingsAreAfterACopyAsTheyWereBefore: whichever two they are, and whatever the person did
// since, who left gets nothing and who came back gets one.
func TestTwoSpellingsAreAfterACopyAsTheyWereBefore(t *testing.T) { // ACT-R21, E38, E39, E54
	t.Parallel()
	const both, one, none = "both", "one", "none"
	since := []struct {
		who  string // the part before the @
		does func(b *box, older, younger string, keys [2]string)
		get  string // of the older and the younger
	}{
		{"never-left", func(*box, string, string, [2]string) {}, both},
		{"left-by-the-older", func(b *box, _, _ string, keys [2]string) { b.must(b.Leave("w1", keys[0], b.later())) }, none},
		{"left-by-the-younger", func(b *box, _, _ string, keys [2]string) { b.must(b.Leave("w1", keys[1], b.later())) }, none},
		{"back-by-the-older", func(b *box, _, _ string, keys [2]string) {
			b.must(b.Leave("w1", keys[0], b.later()))
			b.must(b.JoinAgain("w1", keys[0]))
		}, one},
		{"back-by-the-younger", func(b *box, _, _ string, keys [2]string) {
			b.must(b.Leave("w1", keys[1], b.later()))
			b.must(b.JoinAgain("w1", keys[1]))
		}, one},
		{"back-by-signing-up", func(b *box, _, younger string, keys [2]string) {
			b.must(b.Leave("w1", keys[0], b.later()))
			b.signsUp(younger)
		}, one},
		{"back-and-left-again", func(b *box, older, _ string, keys [2]string) {
			b.must(b.Leave("w1", keys[1], b.later()))
			b.signsUp(older)
			b.must(b.Leave("w1", keys[0], b.later()))
		}, none},
	}
	for first, asOlder := range capitals {
		for second, asYounger := range capitals {
			if first == second {
				continue // the list has no address twice
			}
			t.Run(first+", and "+second, func(t *testing.T) {
				t.Parallel()
				eachPutBack(t, func(t *testing.T, b *box, back func(string)) {
					var older, younger []string
					for _, s := range since {
						older, younger = append(older, asOlder(s.who+"@x.example")), append(younger, asYounger(s.who+"@x.example"))
					}
					b.onTheList(append(older, ada)...)
					for _, email := range younger {
						b.alsoAs(email)
					}
					copied := b.copied()
					var get, later []string
					all := map[string][2]string{}
					for i, s := range since {
						keys := [2]string{b.keyOf(older[i]), b.keyOf(younger[i])}
						all[s.who] = keys
						s.does(b, older[i], younger[i], keys)
						if s.get != none {
							get = append(get, older[i])
						}
						if s.get == both {
							later = append(later, younger[i])
						}
					}
					want := strings.Join(append(append(get, ada), later...), " ")
					b.want("ACT-R21 before the copy an email goes to", b.getIt(), want)
					list := b.onIt()
					back(copied)
					b.want("ACT-R21 after the copy an email goes to", b.getIt(), want)
					b.want("ACT-R21 after the copy the list", b.onIt(), list)
					for i, s := range since {
						for _, email := range []string{older[i], younger[i]} {
							b.want("ACT-R21 "+email+" has left", b.hasLeft(email), s.get == none)
						}
						for _, key := range all[s.who] {
							is, err := b.Linked("w1", key)
							b.must(err)
							b.want("ACT-R20 a link of "+s.who+" says that they left", !is.LeftAt.IsZero(), s.get == none)
						}
					}
				})
			})
		}
	}
}
