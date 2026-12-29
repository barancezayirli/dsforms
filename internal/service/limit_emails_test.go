package service_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Which owner is to be told of which limit of a month (T14 of phase 2, ORG-AC24): noted for each
// owner, claimed before it is sent, and done with once it was sent, was given up, or says nothing
// that is so any more. The whole of it is tested in internal/hosted.

// limited is an organization with two owners.
type limited struct {
	*world
	id    string
	names map[string]string // of the owners, by their ids
	ids   []string
	now   time.Time
	month string
}

func newLimited(t *testing.T) *limited {
	w := newWorld(t)
	ada, ben := w.account("ada"), w.account("ben")
	l := &limited{world: w, id: w.organization("Acme", ada), names: map[string]string{ada.ID: "ada", ben.ID: "ben"}, ids: []string{ada.ID, ben.ID}, now: noon, month: "2027-01"}
	w.joins(l.id, ada, ben, service.Owner)
	w.Now = func() time.Time { return l.now }
	return l
}

// of is the email to an owner about a number of the month.
func (l *limited) of(kind string, number, owner int) service.LimitEmail {
	return service.LimitEmail{Organization: l.id, Month: l.month, Kind: kind, Limit: number, User: l.ids[owner]}
}

func (l *limited) notes(kind string, number int, any bool) {
	l.t.Helper()
	l.must(l.NoteLimit(l.of(kind, number, 0), l.ids, any))
}

// due fails unless these are to be sent, by whoever takes up what failed so often.
func (l *limited) due(when string, tried int, want ...string) {
	l.t.Helper()
	all, err := l.LimitsDue(l.id, tried)
	l.must(err)
	var got []string
	for _, one := range all {
		got = append(got, fmt.Sprintf("%s %d %s", one.Kind, one.Limit, l.names[one.User]))
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		l.t.Errorf("ORG-AC24 %s to be sent are %q, want %q", when, got, want)
	}
}

func (l *limited) claims(when string, e service.LimitEmail, tried int, want bool) {
	l.t.Helper()
	got, err := l.ClaimLimit(e, l.now.Add(10*time.Minute), tried)
	l.must(err)
	if got != want {
		l.t.Errorf("ORG-AC24 %s it is claimed: %v, want %v", when, got, want)
	}
}

func (l *limited) fails(when string, e service.LimitEmail, givenUp int) {
	l.t.Helper()
	got, err := l.LimitFailed(e)
	l.must(err)
	if got != givenUp {
		l.t.Errorf("ORG-AC24 %s given up are %d, want %d", when, got, givenUp)
	}
}

func TestAnEmailOfALimitIsClaimedAndTriedThreeTimes(t *testing.T) { // ORG-AC24, E4
	t.Parallel()
	l := newLimited(t)
	l.notes(service.OverLimit, 9, false)
	ada := l.of(service.OverLimit, 9, 0)
	l.due("at first", 0, "over 9 ada", "over 9 ben")
	l.claims("the first time", ada, 0, true)
	l.claims("while somebody has it", ada, 9, false)
	l.due("while somebody has one", 9, "over 9 ben")
	l.now = noon.Add(10 * time.Minute)
	l.claims("at the last moment of the claim", ada, 0, false)
	l.now = l.now.Add(time.Second)
	l.due("once the claim is over", 0, "over 9 ada", "over 9 ben")
	l.claims("once the claim is over", ada, 0, true)
	l.must(l.UnclaimLimit(ada))
	l.due("given back", 0, "over 9 ada", "over 9 ben")
	for try := 1; try <= 3; try++ {
		l.claims(fmt.Sprint("for try ", try), ada, try-1, true)
		l.fails(fmt.Sprint("after try ", try), ada, map[bool]int{true: 1}[try == 3])
		l.claims(fmt.Sprintf("by who tries less often, after try %d,", try), ada, try-1, false)
		l.due(fmt.Sprint("to who tries less often, after try ", try), try-1, "over 9 ben")
		if try < 3 {
			l.due(fmt.Sprint("at the same moment, after try ", try), try, "over 9 ada", "over 9 ben")
		}
	}
	l.due("after the last", 9, "over 9 ben")
	l.claims("after the last", ada, 9, false)
}

// TestALimitIsNotedAgainWhereNobodyWasTold: one that was told, or tried as often as it may, is not.
func TestALimitIsNotedAgainWhereNobodyWasTold(t *testing.T) { // ORG-AC24
	t.Parallel()
	for name, tc := range map[string]struct {
		was  func(l *limited, ada service.LimitEmail)
		want []string
	}{
		"it was sent":                         {func(l *limited, ada service.LimitEmail) { l.must(l.LimitSent(ada)) }, nil},
		"it was sent, and then it was not so": {func(l *limited, ada service.LimitEmail) { l.must(l.LimitSent(ada)); l.must(l.SettleLimit(ada)) }, nil},
		"it was given up": {func(l *limited, ada service.LimitEmail) {
			l.fails("", ada, 0)
			l.fails("", ada, 0)
			l.fails("", ada, 1)
		}, nil},
		"it was not so any more":            {func(l *limited, ada service.LimitEmail) { l.must(l.SettleLimit(ada)) }, []string{"over 9 ada"}},
		"it failed, and then it was not so": {func(l *limited, ada service.LimitEmail) { l.fails("", ada, 0); l.must(l.SettleLimit(ada)) }, []string{"over 9 ada"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			l := newLimited(t)
			l.notes(service.OverLimit, 9, false)
			tc.was(l, l.of(service.OverLimit, 9, 0))
			l.must(l.LimitSent(l.of(service.OverLimit, 9, 1))) // Ben has his
			l.due(name, 9)
			l.notes(service.OverLimit, 9, false)
			l.due("where "+name+", noted again,", 9, tc.want...)
		})
	}
}

// TestALimitIsNotedForAsManyOwnersAsThereAre: SQLite takes 32,766 values for a statement and no
// more. Only what is asked of them is tested, so all but two are not there.
func TestALimitIsNotedForAsManyOwnersAsThereAre(t *testing.T) { // ORG-AC24, ORG-AC30
	t.Parallel()
	l := newLimited(t)
	l.notes(service.OverLimit, 9, false)
	l.must(l.SettleLimit(l.of(service.OverLimit, 9, 0)))
	l.must(l.LimitSent(l.of(service.OverLimit, 9, 1)))
	l.due("after it was not so any more", 9)
	for i := range 40_000 {
		l.ids = append(l.ids, fmt.Sprint("absent-", i))
	}
	l.notes(service.OverLimit, 9, false)
	l.due("noted again for 40,000 more", 9, "over 9 ada")
}

// TestANewNumberTakesThePlaceOfTheOlder in the write that notes it, of the same month and kind, and
// nothing that is under way brings the older back.
func TestANewNumberTakesThePlaceOfTheOlder(t *testing.T) { // ORG-AC24, E4
	t.Parallel()
	const over, near = service.OverLimit, service.NearLimit
	l := newLimited(t)
	other := *l
	other.id = l.organization("Boxworks", l.account("cleo"))
	other.ids, other.names = l.ids[:1], l.names
	other.notes(over, 9, false)
	february := l.of(over, 9, 0)
	february.Month = "2027-02"
	l.must(l.NoteLimit(february, l.ids[:1], false))
	l.notes(near, 9, false)
	l.notes(over, 9, false)
	ada, ben := l.of(over, 9, 0), l.of(over, 9, 1)
	l.claims("before the new number", ada, 0, true)
	l.claims("before the new number", ben, 0, true)

	l.notes(over, 11, false)
	rest := []string{"over 9 ada", "near 9 ada", "near 9 ben"} // of February, and of the other kind
	both := append([]string{"over 11 ada", "over 11 ben"}, rest...)
	l.due("with a new number", 9, both...)
	_, err := l.LimitFailed(ada)
	l.must(err)
	l.must(l.UnclaimLimit(ben))
	l.due("after two that were under way", 9, both...)
	l.claims("after it failed", ada, 9, false)
	other.due("in another organization", 9, "over 9 ada")

	l.must(l.LimitSent(l.of(over, 11, 0)))
	l.must(l.SettleLimit(l.of(over, 11, 1)))
	l.notes(over, 12, false)
	l.notes(over, 11, false) // which Ada was told, and Ben was not
	l.due("back to a number that one was told", 9, append([]string{"over 11 ben"}, rest...)...)
}

// TestOfAMonthThatEndedNoOtherNumberIsNoted, and going back to one that was told ends what is owed.
func TestOfAMonthThatEndedNoOtherNumberIsNoted(t *testing.T) { // ORG-AC24
	t.Parallel()
	const over = service.OverLimit
	l := newLimited(t)
	l.notes(over, 9, true)
	l.due("where nothing was noted", 0, "over 9 ada", "over 9 ben")
	l.notes(over, 11, true)
	l.due("with another number", 0, "over 9 ada", "over 9 ben")
	for owner := range l.ids {
		l.must(l.LimitSent(l.of(over, 9, owner)))
	}
	l.notes(over, 11, false)
	l.due("that was reached in its month", 0, "over 11 ada", "over 11 ben")
	l.notes(over, 9, true)
	l.due("back to the one that was told", 9)

	l.month = "2026-12"
	l.notes(over, 9, false)
	l.notes(over, 11, false)
	for owner := range l.ids {
		l.must(l.LimitSent(l.of(over, 11, owner)))
	}
	l.notes(over, 9, true) // which was never sent, but of this month they know
	l.due("where another number of it was told", 9)
}

// TestWhatIsNotedTakesNoTurnToWrite: each message from four fifths on asks, and a visitor of any
// organization may be writing.
func TestWhatIsNotedTakesNoTurnToWrite(t *testing.T) { // ORG-AC24, E12
	t.Parallel()
	const over = service.OverLimit
	for name, was := range map[string]func(l *limited){
		"still to be sent": func(*limited) {},
		"sent": func(l *limited) {
			l.must(l.LimitSent(l.of(over, 9, 0)))
			l.must(l.LimitSent(l.of(over, 9, 1)))
		},
		"given up": func(l *limited) {
			for owner := range l.ids {
				for range 3 {
					_, err := l.LimitFailed(l.of(over, 9, owner))
					l.must(err)
				}
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			l := newLimited(t)
			l.notes(over, 9, false)
			was(l)
			dbfail.Watch(t, l.DB()).Wait(1)
			beside, err := support.Open(mainFile(l.dir))
			l.must(err)
			defer beside.Close()
			beside.SetMaxOpenConns(1)
			_, err = beside.Exec("BEGIN IMMEDIATE")
			l.must(err)
			if err := l.NoteLimit(l.of(over, 9, 0), l.ids, false); err != nil {
				t.Errorf("ORG-AC24 one that is %s waits for its turn to write: %v", name, err)
			}
			if err := l.NoteLimit(l.of(over, 11, 0), l.ids, false); err == nil {
				t.Error("a new number is noted while somebody else writes, so this tests nothing")
			}
			_, err = beside.Exec("ROLLBACK")
			l.must(err)
		})
	}
}

// TestAClaimOfAClockThatWasWrongHoldsNoEmail of a limit, nor of a payment, which are claimed alike: the
// clock was ahead as somebody claimed it, and ended before anything was written. No claim lasts longer than
// some minutes, so one that ends hours from now is of a clock that was wrong.
func TestAClaimOfAClockThatWasWrongHoldsNoEmail(t *testing.T) { // ORG-AC24, ACT-AC12, E4
	t.Parallel()
	for ahead, mine := range map[time.Duration]bool{0: false, time.Minute: false, time.Hour: false, 8 * time.Hour: true, 400 * 24 * time.Hour: true} {
		t.Run(ahead.String(), func(t *testing.T) {
			t.Parallel()
			l := newLimited(t)
			l.notes(service.OverLimit, 9, false)
			l.must(l.LimitSent(l.of(service.OverLimit, 9, 1))) // Ben has his
			ada := l.of(service.OverLimit, 9, 0)
			since := noon.Add(-time.Hour)
			l.must(l.NotePayment(l.id, since, l.ids[:1]))
			payment := service.PaymentEmail{Organization: l.id, Since: since, User: l.ids[0]}
			pays := func(when string, want bool) {
				t.Helper()
				got, err := l.ClaimPayment(payment, l.now.Add(10*time.Minute), 9)
				l.must(err)
				if got != want {
					t.Errorf("PAY-R14 %s the email of a payment is claimed: %v, want %v", when, got, want)
				}
			}
			l.now = noon.Add(ahead)
			l.claims("by the clock that was wrong", ada, 9, true)
			pays("by the clock that was wrong", true)
			l.now = noon
			due, owed := []string{}, 0
			if mine {
				due, owed = []string{"over 9 ada"}, 1
			}
			l.due("once the clock is right again", 9, due...)
			payments, err := l.PaymentsDue(l.id, 9)
			l.must(err)
			whose, err := l.PaymentsOwed(9)
			l.must(err)
			if len(payments) != owed || len(whose) != owed {
				t.Errorf("PAY-R14 once the clock is right again %d emails of payments are due, of %d organizations, want %d", len(payments), len(whose), owed)
			}
			l.claims("once the clock is right again", ada, 9, mine)
			pays("once the clock is right again", mine)
		})
	}
}
