package store

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/screen"
)

func TestAPeriodBeginsAtMidnightInUTCWithTodayAsItsLastDay(t *testing.T) { // GRD-R16
	t.Parallel()
	east, west := time.FixedZone("east", 13*3600), time.FixedZone("west", -11*3600)
	for _, tt := range []struct {
		name string
		days int
		now  time.Time
		want string
	}{
		{"at noon", 7, time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC), "2026-12-15"},
		{"at midnight", 7, time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC), "2026-12-15"},
		{"just after midnight", 30, time.Date(2026, 12, 21, 0, 0, 5, 0, time.UTC), "2026-11-22"},
		{"just before midnight", 30, time.Date(2026, 12, 20, 23, 59, 59, 999, time.UTC), "2026-11-21"},
		{"over a new year", 7, time.Date(2027, 1, 1, 0, 0, 5, 0, time.UTC), "2026-12-26"},
		{"over a leap day", 30, time.Date(2028, 3, 1, 8, 0, 0, 0, time.UTC), "2028-02-01"},
		{"over a february without one", 30, time.Date(2027, 3, 1, 8, 0, 0, 0, time.UTC), "2027-01-31"},
		{"90 days", 90, time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC), "2026-09-23"},
		{"today alone", 1, time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC), "2026-12-21"},
		{"no days is today alone, as the chart has it", 0, time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC), "2026-12-21"},
		{"a server in the east, where it is tomorrow", 7, time.Date(2026, 12, 22, 0, 30, 0, 0, east), "2026-12-15"},
		{"a server in the west, where it is yesterday", 7, time.Date(2026, 12, 20, 23, 30, 0, 0, west), "2026-12-15"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := firstDay(tt.days, tt.now).UTC().Format(time.RFC3339Nano); got != tt.want+"T00:00:00Z" {
				t.Errorf("GRD-R16 %d days before %s begin at %s, want %sT00:00:00Z", tt.days, tt.now, got, tt.want)
			}
		})
	}
}

// counted is what each query over the last days counts.
type counted struct {
	ChartAccepted, ChartHeld int // the bars together
	Held, Total              int // HeldSince
	Signals                  int // TopSpamSignals: one for each held message here
	Cards                    int // the small charts of all forms together
}

// TestEveryNumberOverTheLastDaysCountsTheDaysOfTheChart sets the zone of the
// whole program, so it is not parallel: Go runs it before those that are.
func TestEveryNumberOverTheLastDaysCountsTheDaysOfTheChart(t *testing.T) { // GRD-R16
	before := time.Local
	t.Cleanup(func() { time.Local = before })
	for _, zone := range []*time.Location{time.UTC, time.FixedZone("east", 14*3600), time.FixedZone("west", -11*3600)} {
		time.Local = zone
		for _, days := range []int{1, 7, 30, 90} {
			var got counted
			for { // Again when midnight passes between writing and counting.
				today := time.Now().UTC().Truncate(24 * time.Hour)
				got = countAround(t, today.AddDate(0, 0, -(days-1)), days)
				if time.Now().UTC().Truncate(24 * time.Hour).Equal(today) {
					break
				}
			}
			// Before the first day: 4 accepted, 8 held. From its first second on: 1 and 2, and now 1 and 2.
			want := counted{ChartAccepted: 2, ChartHeld: 4, Held: 4, Total: 6, Signals: 4, Cards: 2}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("GRD-R16 a server in %s, the last %d days: %+v, want %+v", zone, days, got, want)
			}
		}
	}
}

// countAround writes messages just before a period begins, in its first second
// and now, and counts them.
func countAround(t *testing.T, begins time.Time, days int) counted {
	t.Helper()
	s := mustNew(t)
	defer s.Close()
	seedForm(t, s, "f1")
	n := 0
	write := func(at time.Time, accepted, held int) {
		t.Helper()
		for range accepted {
			n++
			seedSubmission(t, s, fmt.Sprint("a", n), "f1", at)
		}
		for range held {
			n++
			signals := []SpamSignal{{Check: screen.CheckMarkup, Field: "message", Match: "[url=", Weight: 6}}
			if _, err := s.TakeHeldSubmission(heldFixture(fmt.Sprint("h", n), "f1", 6, at), 6, 6, signals, NoLimit()); err != nil {
				t.Fatal(err)
			}
		}
	}
	write(begins.Add(-time.Second), 1, 2)
	write(begins.Add(-20*time.Hour), 3, 6)
	write(begins, 1, 2)
	write(time.Now(), 1, 2)

	var got counted
	perDay, err := s.SubmissionsPerDay(days, access.AllForms())
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range perDay {
		got.ChartAccepted += d.Accepted
		got.ChartHeld += d.Held
	}
	if got.Held, got.Total, err = s.HeldSince(days, access.AllForms()); err != nil {
		t.Fatal(err)
	}
	signals, err := s.TopSpamSignals(days, access.AllForms())
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range signals {
		got.Signals += g.Hits
	}
	cards, err := s.SubmissionsPerFormPerDay(days)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range cards["f1"] {
		got.Cards += d
	}
	return got
}
