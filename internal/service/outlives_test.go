package service_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
)

// seconds is what is noted of second subscriptions, in its order.
func (w *world) seconds() string {
	w.t.Helper()
	all, err := w.Seconds()
	w.must(err)
	var out []string
	for _, one := range all {
		out = append(out, fmt.Sprintf("%s of %s in %s since %s, paid back %v (%d %s), told %v", one.Subscription, one.Customer, one.Organization, one.At.UTC().Format("15:04"), one.PaidBack, one.Back.Amount, one.Back.Currency, one.Told))
	}
	return strings.Join(out, "; ")
}

// TestWhatIsLeftToDoWithASecondOneIsKept, each step apart and also after a start, until all of
// it is done (review M2 and M4 of T21).
func TestWhatIsLeftToDoWithASecondOneIsKept(t *testing.T) { // PAY-AC32, design E6
	t.Parallel()
	w := newWorld(t)
	id := w.organization("Acme", w.account("ada"))
	began := w.now
	a := service.Second{Subscription: "sub_a", Customer: "cus_a", Organization: id}
	b := service.Second{Subscription: "sub_b", Customer: "cus_b", Organization: id}
	usd := pay.Money{Amount: 110, Currency: "usd"}
	is := func(when string, want ...string) {
		t.Helper()
		same(t, "design E6 "+when+" there is", w.seconds(), strings.Join(want, "; "))
	}
	noted := func(name string, after time.Duration, back, told bool) string {
		sum := "0 "
		if back {
			sum = "110 usd"
		}
		return fmt.Sprintf("sub_%s of cus_%s in %s since %s, paid back %v (%s), told %v", name, name, id, began.Add(after).UTC().Format("15:04"), back, sum, told)
	}
	is("at first")
	w.must(w.NoteSecond(b))
	w.now = began.Add(time.Hour)
	w.must(w.NoteSecond(a))
	is("with two", noted("b", 0, false, false), noted("a", time.Hour, false, false))
	w.must(w.SecondPaidBack("sub_b", usd))
	w.must(w.NoteSecond(b)) // whoever comes here again after a stop notes it again, and finds the first
	is("with one paid back", noted("b", 0, true, false), noted("a", time.Hour, false, false))
	w.must(w.SecondTold("sub_a"))
	is("with the other told of", noted("b", 0, true, false), noted("a", time.Hour, false, true))
	w.must(w.Close())
	w.Main = w.opened()
	is("after a start", noted("b", 0, true, false), noted("a", time.Hour, false, true))
	w.must(w.SecondTold("sub_b"))
	is("with one done", noted("a", time.Hour, false, true))
	w.must(w.NoteSecond(b))
	is("done and noted once more", noted("a", time.Hour, false, true))
	w.must(w.NoSecond("sub_a"))
	is("with the other one standing itself")
	w.must(w.NoteSecond(a)) // paid beside a third one, later
	is("a second one again", noted("a", time.Hour, false, false))
	w.must(w.SecondPaidBack("sub_never_was", usd))
	w.must(w.SecondTold("sub_never_was"))
	w.must(w.NoSecond("sub_never_was"))
	is("after words about one that never was", noted("a", time.Hour, false, false))
}

// TestWhatWasToldIsKept, for each trouble apart, until it is over.
func TestWhatWasToldIsKept(t *testing.T) { // PAY-AC30, PAY-AC32, review M4
	t.Parallel()
	w := bare(t)
	is := func(when string, one, other bool) {
		t.Helper()
		for trouble, want := range map[string]bool{"one": one, "other": other} {
			if got, err := w.Warned(trouble); err != nil || got != want {
				t.Errorf("PAY-AC32 %s, that they know of the trouble %q is %v, %v, want %v", when, trouble, got, err, want)
			}
		}
	}
	is("at first", false, false)
	for range 2 {
		w.must(w.NoteWarned("one"))
	}
	is("told of one", true, false)
	w.must(w.Close())
	w.Main = w.opened()
	is("after a start", true, false)
	w.must(w.NoteWarned("other"))
	w.must(w.WarningOver("one"))
	is("with one over", false, true)
	w.must(w.WarningOver("one"))
	w.must(w.NoteWarned("one"))
	is("with it back", true, true)
}

// TestANoteKeepsNothingThatNobodyReads: from when on two were paid at once is worked out from the
// payments, so no row has it.
func TestANoteKeepsNothingThatNobodyReads(t *testing.T) { // PAY-AC32, third review M4
	t.Parallel()
	w := bare(t)
	var columns string
	w.must(w.DB().QueryRow("SELECT group_concat(name, ' ') FROM pragma_table_info('second_subscriptions')").Scan(&columns))
	if !strings.Contains(columns, "noted_at") || strings.Contains(" "+columns+" ", " since ") {
		t.Errorf("PAY-AC32 the note of a second subscription has the columns %q, want none of since when", columns)
	}
}
