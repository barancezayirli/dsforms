package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"
)

// A copy from before somebody left is put back (T40 of phase 4, E54): they stay out, and the links
// in the emails that went out since still work. What the pages and the command do with it is in
// leave_restore_test.go of the program.

// putsBack are the two ways in which a copy takes the place of the data.
var putsBack = map[string]func(b *box, copied string) error{
	"on an install": func(b *box, copied string) error { return b.CopyFrom(copied) },
	"on the hosted service": func(b *box, copied string) error {
		r := Restoring{Store: b.Store}
		r.Put = func(path string) error {
			_, err := r.Replace(path, func() error { return nil }, func(_, _ []Named) (Replacement, error) { return Replacement{}, nil })
			return err
		}
		return errors.Join(r.BringUpToDate(copied), r.Usable(copied), r.CopyFrom(copied))
	},
}

// copied is a copy of the data as it is now.
func (b *box) copied() (path string) {
	b.t.Helper()
	path = filepath.Join(b.t.TempDir(), "copied.db")
	_, err := b.DB().Exec("VACUUM INTO ?", path)
	b.must(err)
	return path
}

func eachPutBack(t *testing.T, do func(t *testing.T, b *box, back func(copied string))) {
	for how, put := range putsBack {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			b, _ := inFile(t)
			do(t, b, func(copied string) {
				t.Helper()
				b.must(put(b, copied))
			})
		})
	}
}

func TestWhoLeftSinceTheCopyStaysOut(t *testing.T) { // ACT-R21, E54
	t.Parallel()
	eachPutBack(t, func(t *testing.T, b *box, back func(string)) {
		b.onTheList(ada, Hannah, ben, cem, "dan@x.example")
		bens := b.keyOf(ben) // his email went out before the copy
		b.leaves("dan@x.example")
		copied := b.copied()

		hannahs := b.leaves(Hannah) // her first email went out since, and she left by it
		cems := b.keyOf(cem)        // his too, and he stayed
		b.must(b.Leave("w1", bens, b.later()))
		left := b.now
		back(copied)

		b.want("ACT-R21 the list", b.onIt(), "1 "+ada+", 2 "+Hannah+" left, 3 "+ben+" left, 4 "+cem+", 5 dan@x.example left")
		b.want("ACT-R21 an email goes to", b.getIt(), ada+" "+cem)
		people, err := b.ListEntriesPaged("w1", 9, 0)
		b.must(err)
		if len(people) != 5 || !people[2].LeftAt.Equal(left) {
			t.Errorf("ACT-R21 it says that one left at %v, want %v", people[2].LeftAt, left)
		}
		// The links of all of them, in emails from before the copy and since.
		b.want("ACT-R20 the link of an email", b.keyOf(cem), cems)
		b.must(b.Leave("w1", cems, b.later()))
		b.must(b.JoinAgain("w1", hannahs))
		b.must(b.JoinAgain("w1", bens))
		b.want("ACT-R21 an email goes to", b.getIt(), ada+" "+Hannah+" "+ben)
		for _, spelled := range []string{inSmalls, ben} {
			b.want("ACT-R21 "+spelled+" has left", b.hasLeft(spelled), false)
		}
	})
}

// TestWhoLeftAndWasRemovedSinceTheCopyGetsNothing: in the copy they are on the list, as somebody
// who never left.
func TestWhoLeftAndWasRemovedSinceTheCopyGetsNothing(t *testing.T) { // ACT-R21, E54, E55
	t.Parallel()
	eachPutBack(t, func(t *testing.T, b *box, back func(string)) {
		b.onTheList(ada, Hannah, ben)
		copied := b.copied()
		b.leaves(Hannah)
		people, err := b.ListEntriesPaged("w1", 9, 0)
		b.must(err)
		b.must(b.DeleteEntry("w1", people[1].ID))
		b.signsUp(cem) // who came and left since is in no copy
		b.leaves(cem)
		back(copied)
		b.want("ACT-R21 an email goes to", b.getIt(), ada+" "+ben)
		for _, who := range []string{inSmalls, cem} {
			b.want("ACT-R21 "+who+" has left", b.hasLeft(who), true)
			b.want("ACT-R21 a step adds "+who, b.signsUpWith(who, NoLimit(), AStep), Joined{Left: true})
		}
	})
}

func TestTwoSpellingsStayOutAfterACopyIsPutBack(t *testing.T) { // ACT-R21, E54, E38
	t.Parallel()
	eachPutBack(t, func(t *testing.T, b *box, back func(string)) {
		bothSpellings(b)
		copied := b.copied()
		b.leaves(inSmalls)
		back(copied)
		b.want("ACT-R21 an email goes to", b.getIt(), ben)
	})
}

// TestACopyIntoOtherData: in an install or an organization that has none of these lists nothing can
// know who left since, and what the copy knows is there.
func TestACopyIntoOtherData(t *testing.T) { // ACT-R21, E54
	t.Parallel()
	for how, put := range putsBack {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			b, _ := inFile(t)
			b.onTheList(ada, Hannah, ben)
			adas, hannahs := b.keyOf(ada), b.leaves(Hannah)
			copied := b.copied()
			b.leaves(ben)

			path := filepath.Join(t.TempDir(), "empty.db")
			s, err := OpenWork(path)
			b.must(err)
			t.Cleanup(func() { s.Close() })
			other := &box{Store: s, t: t, now: b.now}
			other.must(put(other, copied))
			other.want("ACT-R21 the list", other.onIt(), "1 "+ada+", 2 "+Hannah+" left, 3 "+ben)
			other.must(other.JoinAgain("w1", hannahs))
			other.must(other.Leave("w1", adas, other.later()))
			other.want("ACT-R21 an email goes to", other.getIt(), Hannah+" "+ben)
		})
	}
}

// TestACopyThatIsRefusedChangesNoLeaving: the write that puts it in ends half way.
func TestACopyThatIsRefusedChangesNoLeaving(t *testing.T) { // ACT-R21
	t.Parallel()
	b, _ := inFile(t)
	b.onTheList(ada, ben)
	copied := b.copied()
	key := b.leaves(ada)
	r, no := Restoring{Store: b.Store}, errors.New("no")
	_, err := r.Replace(copied, func() error { return nil }, func(_, _ []Named) (Replacement, error) { return Replacement{}, no })
	if !errors.Is(err, no) {
		t.Fatal(err)
	}
	b.want("ACT-R21 the list", b.onIt(), "1 "+ada+" left, 2 "+ben)
	b.want("ACT-R20 the link", fmt.Sprint(b.JoinAgain("w1", key)), "<nil>")
}
