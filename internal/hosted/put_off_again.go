package hosted

import (
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
)

// What can't be finished yet is not asked of Stripe at every round: it is put off, by gaps that
// grow. What is chosen anew is due at once, and news of a customer has it looked at all the same.

var tryGaps = []time.Duration{45 * time.Second, 2 * time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour}

const (
	// stillOnItsWay is how long a bigger plan can be on its way to Stripe unanswered. Before it
	// is over, one that Stripe doesn't show was not "never asked".
	stillOnItsWay = time.Minute
	// What was chosen has to be at Stripe before the month turns there. From lastHours before
	// that no gap is longer than nearTurn, and in the lastHour it is tried at every round.
	// nearTurn leaves room for the round that finds it due, so that it is tried within five
	// minutes.
	lastHours, nearTurn = 12 * time.Hour, 5*time.Minute - 45*time.Second
	lastHour            = time.Hour
	// So short before the month turns at Stripe, what was chosen is noted also where what waits
	// for the bank can't be closed: else a month is charged that nobody wanted. It is longer than
	// lastHours, so that a look comes inside it however often a row was put off (putOffChange).
	unclosedHours = 24 * time.Hour
)

// youngUntil is how often the news that led to a failure still has it looked at, before the gaps
// of the row alone decide.
const youngUntil = 2

// young marks the failure of something that has been tried so seldom: its news is kept.
type young struct{ error }

func (y young) Unwrap() error { return y.error }

// seldom is err as young where it was tried so often before.
func seldom(tried int, err error) error {
	if err != nil && tried < youngUntil {
		return young{err}
	}
	return err
}

// dueAgain is when something that has been tried so often is tried again.
func (b *Background) dueAgain(tried int, forGood bool) time.Time {
	if forGood { // once a night is enough
		return nextRound(b.now())
	}
	return b.now().Add(tryGaps[min(tried, len(tryGaps)-1)])
}

// putOffChange sets when a change that is still there is due again. A moment from which on more
// can be done of it is not slept through.
func (b *Background) putOffChange(organization string, change service.PaidChange, forGood bool) (before int, _ error) {
	// What waits for the bank, or for its month to turn, is not asked for by the clock until
	// then, so it has no gap: nothing is written of it.
	now := b.now()
	if change.Page != "" && change.Until.After(now) || change.Kind == service.ChangeHeld && change.Turn.After(now) {
		return 0, nil
	}
	chosen, tried, put, err := b.o.Main.ChangeTried(organization, change.Key)
	// A press and the look after it try at one moment: until a change is due, that is one try.
	if err != nil || put.After(now) {
		return tried, err
	}
	due := b.dueAgain(tried, forGood)
	moments := []time.Time{change.Until}
	if !change.Turn.IsZero() {
		moments = append(moments, pay.MonthBegins(change.Turn), change.Turn)
	}
	if change.Kind == service.ChangeMore {
		moments = append(moments, chosen.Add(stillOnItsWay))
	}
	for _, at := range moments {
		if at.After(now) && at.Before(due) {
			due = at
		}
	}
	if left := change.Turn.Sub(now); left > 0 {
		latest := change.Turn.Add(-lastHours)
		switch {
		case left <= lastHour:
			latest = now.Add(tryGaps[0])
		case left <= lastHours:
			latest = now.Add(nearTurn)
		}
		if latest.Before(due) {
			due = latest
		}
	}
	return tried, b.o.Main.PutOffChange(organization, change.Key, due)
}
