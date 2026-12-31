package service_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The numbers of a day, and from which on somebody may misuse the service (T66 of phase 6; LCH-R10). What the
// owner's agent is told of them is in hosted_owner_tools_test.go. Every expected number is counted by hand.

// mayMisuse are those that are named, in one line each.
func (w *world) mayMisuse() string {
	w.t.Helper()
	is, err := w.MayMisuse()
	w.must(err)
	var all []string
	for _, one := range is.MostHeld {
		all = append(all, fmt.Sprintf("%s held %d of %d", one.ID, one.Held, one.Messages))
	}
	for _, one := range is.Refused {
		all = append(all, fmt.Sprintf("%s refused %d", one.ID, one.Addresses))
	}
	for _, one := range is.ManyForms {
		all = append(all, fmt.Sprintf("%s made %d", one.ID, one.Forms))
	}
	return strings.Join(all, "\n")
}

// came is the count of a month as it is now.
func (w *world) came(id string, accepted, held int) {
	w.t.Helper()
	w.must(w.CopyTally(id, w.now.Format("2006-01"), service.Tally{Accepted: accepted, Held: held}))
}

// makesForms makes so many forms, each so long after the one before.
func (w *world) makesForms(id string, many int, apart time.Duration) {
	w.t.Helper()
	for n := range many {
		if n > 0 {
			w.now = w.now.Add(apart)
		}
		w.must(w.AddAddress(id, service.AForm, fmt.Sprintf("f%d-%d", w.now.Unix(), n)))
	}
}

// TestSomebodyIsNamedFromSoManyOn, and with one less they are not: half of ten messages held, five forms in an hour, one
// address that refused, each in the last 30 days.
func TestSomebodyIsNamedFromSoManyOn(t *testing.T) { // LCH-R10
	t.Parallel()
	const day = 24 * time.Hour
	for what, tc := range map[string]struct {
		does func(w *world, id string)
		want string
	}{
		"nothing":                     {func(*world, string) {}, ""},
		"nine messages, all held":     {func(w *world, id string) { w.came(id, 0, 9) }, ""},
		"ten messages, one held":      {func(w *world, id string) { w.came(id, 9, 1) }, ""},
		"ten messages, four held":     {func(w *world, id string) { w.came(id, 6, 4) }, ""},
		"ten messages, half held":     {func(w *world, id string) { w.came(id, 5, 5) }, "ID held 5 of 10"},
		"nearly half of very many":    {func(w *world, id string) { w.came(id, 50_001, 50_000) }, ""},
		"just half of an odd number":  {func(w *world, id string) { w.came(id, 5, 6) }, "ID held 6 of 11"},
		"many messages, none held":    {func(w *world, id string) { w.came(id, 40, 0) }, ""},
		"ten over the end of a month": {func(w *world, id string) { w.came(id, 1, 4); w.now = w.now.Add(20 * day); w.came(id, 2, 3) }, "ID held 7 of 10"},
		"ten, on the first of the 30": {func(w *world, id string) { w.came(id, 0, 10); w.now = w.now.Add(29 * day) }, "ID held 10 of 10"},
		"ten, the day before the 30":  {func(w *world, id string) { w.came(id, 0, 10); w.now = w.now.Add(30 * day) }, ""},
		"told twice of the same nine": {func(w *world, id string) { w.came(id, 0, 9); w.came(id, 0, 9) }, ""},
		"four forms at once":          {func(w *world, id string) { w.makesForms(id, 4, 0) }, ""},
		"five forms at once":          {func(w *world, id string) { w.makesForms(id, 5, 0) }, "ID made 5"},
		"five forms in just an hour":  {func(w *world, id string) { w.makesForms(id, 5, 15*time.Minute-time.Second) }, "ID made 5"},
		"five forms in over an hour":  {func(w *world, id string) { w.makesForms(id, 5, 15*time.Minute) }, ""},
		"four forms and four an hour on": {func(w *world, id string) {
			w.makesForms(id, 4, 0)
			w.now = w.now.Add(time.Hour)
			w.makesForms(id, 4, 0)
		}, ""},
		"many waitlists": {func(w *world, id string) {
			for n := range 9 {
				w.must(w.AddAddress(id, service.AWaitlist, fmt.Sprintf("w%d", n)))
			}
		}, ""},
		"one address that refused":     {func(w *world, id string) { w.must(w.CountFailedStep(id, "gone@people.example")) }, "ID refused 1"},
		"a step that failed otherwise": {func(w *world, id string) { w.must(w.CountFailedStep(id, "")) }, ""},
		"one that refused, a month ago": {func(w *world, id string) {
			w.must(w.CountFailedStep(id, "gone@people.example"))
			w.now = w.now.Add(30 * day)
		}, ""},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.Key = []byte("zz-key")
			w.plan(small, settings(50, 4, 5, 14, 6, true))
			id := w.organization("Boxworks", w.account("ada"))
			w.organization("Quiet", w.account("omar"))
			tc.does(w, id)
			if got, want := w.mayMisuse(), strings.ReplaceAll(tc.want, "ID", id); got != want {
				t.Errorf("LCH-R10 with %s there is %q, want %q", what, got, want)
			}
		})
	}
}

// TestWhoHeldTheLargestShareComesFirst, not who held the most: with one that is no misuse left out.
func TestWhoHeldTheLargestShareComesFirst(t *testing.T) { // LCH-R10
	t.Parallel()
	w := newWorld(t)
	of := map[string]string{}
	for name, came := range map[string][2]int{"most of them": {40, 60}, "nearly all": {1, 19}, "a few of many": {9000, 900}, "all of a few": {0, 9}} {
		of[name] = w.organization(name, w.account(strings.ReplaceAll(name, " ", "")))
		w.came(of[name], came[0], came[1])
	}
	if got, want := w.mayMisuse(), of["nearly all"]+" held 19 of 20\n"+of["most of them"]+" held 60 of 100"; got != want {
		t.Errorf("LCH-R10 there is\n%s\nwant\n%s", got, want)
	}
}

// TestTheNumbersOfADayGoAfter62Days, which is longer than a month and than misuse is looked for, and not before. The night
// lets go of them: a count is made for each message, and to look for what is old then would hold everybody up.
func TestTheNumbersOfADayGoAfter62Days(t *testing.T) { // LCH-R10
	t.Parallel()
	w := newWorld(t)
	id := w.organization("Boxworks", w.account("ada"))
	w.came(id, 3, 0) // on the 14th of March
	days := func() string {
		t.Helper()
		var all string
		w.must(w.DB().QueryRow("SELECT coalesce(group_concat(day || ' ' || n, ', '), '') FROM (SELECT day, n FROM daily WHERE what = 'accepted' ORDER BY day)").Scan(&all))
		return all
	}
	w.now = time.Date(2027, time.May, 15, 23, 59, 59, 0, time.UTC) // 62 days later
	w.came(id, 2, 0)
	w.must(w.LetGoOfDays())
	if got, want := days(), "2027-03-14 3, 2027-05-15 2"; got != want {
		t.Errorf("LCH-R10 after 62 days the main database has %q, want %q", got, want)
	}
	w.now = w.now.Add(time.Second)
	w.came(id, 6, 0)
	if got, want := days(), "2027-03-14 3, 2027-05-15 2, 2027-05-16 4"; got != want {
		t.Errorf("LCH-R10 a count lets go of what is old: the main database has %q, want %q", got, want)
	}
	w.must(w.LetGoOfDays())
	if got, want := days(), "2027-05-15 2, 2027-05-16 4"; got != want {
		t.Errorf("LCH-R10 after 63 days the main database has %q, want %q", got, want)
	}
}

// TestAPaymentThatFailedIsOfTheDayStripeSays, whenever its news comes, by UTC, and once however often it comes.
func TestAPaymentThatFailedIsOfTheDayStripeSays(t *testing.T) { // LCH-R10
	t.Parallel()
	at := func(month time.Month, day, hour, minute int) time.Time {
		return time.Date(2027, month, day, hour, minute, 0, 0, time.UTC)
	}
	for what, tc := range map[string]struct {
		failed       []time.Time // each told twice, and paid between two
		today, month int
	}{
		"just now":                             {[]time.Time{at(3, 14, 11, 59)}, 1, 1},
		"in the first minute of the day":       {[]time.Time{at(3, 14, 0, 0)}, 1, 1},
		"in the last minute of the one before": {[]time.Time{at(3, 13, 23, 59)}, 0, 1},
		"today there and yesterday in UTC":     {[]time.Time{at(3, 13, 21, 0).In(time.FixedZone("there", 5*60*60))}, 0, 1},
		"on the first of the month":            {[]time.Time{at(3, 1, 0, 0)}, 0, 1},
		"in the month before":                  {[]time.Time{at(2, 28, 23, 59)}, 0, 0},
		"longer ago than a day is kept":        {[]time.Time{at(1, 2, 12, 0)}, 0, 0},
		"twice, on two days":                   {[]time.Time{at(3, 12, 9, 0), at(3, 14, 9, 0)}, 1, 2},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w, id := soldWorld(t)
			for _, one := range tc.failed {
				s := w.paid("small")
				s.State, s.Failed, s.Invoice = pay.Late, one, "in_1"
				w.standsAs(id, s)
				w.standsAs(id, s)
				w.standsAs(id, w.paid("small"))
			}
			is, err := w.HowItIs()
			w.must(err)
			if is.Today.FailedPayments != tc.today || is.ThisMonth.FailedPayments != tc.month {
				t.Errorf("LCH-R10 a payment failed %s, and there are %d today and %d this month, want %d and %d", what, is.Today.FailedPayments, is.ThisMonth.FailedPayments, tc.today, tc.month)
			}
		})
	}
}

// TestAnAddressThatRefusedIsKeptAsANumber, which says whether two are the same in one organization, and nothing else.
func TestAnAddressThatRefusedIsKeptAsANumber(t *testing.T) { // LCH-R10, LCH-R13, design E12
	t.Parallel()
	w := newWorld(t)
	w.Key = []byte("zz-key")
	one, two := w.organization("One", w.account("ada")), w.organization("Two", w.account("omar"))
	marks := func(id string) (all []string) {
		t.Helper()
		w.must(support.Each(w.DB(), "SELECT DISTINCT CAST(mark AS TEXT) FROM daily WHERE what = 'refused' AND organization_id = '"+id+"' ORDER BY mark", func(row []string) error {
			all = append(all, row[0])
			return nil
		}))
		return all
	}
	const refuses = "zz-refuses@people.example"
	for _, email := range []string{refuses, refuses, "ZZ-Refuses@People.example"} {
		w.must(w.CountFailedStep(one, email))
	}
	first := marks(one)
	if len(first) != 1 || first[0] == "0" {
		t.Fatalf("LCH-R10 one address that refused three times is kept as %q, want one number", first)
	}
	w.must(w.CountFailedStep(two, refuses))
	if there := marks(two); len(there) != 1 || there[0] == first[0] {
		t.Errorf("E12 of the same address another organization has %q, and the first %q: they can be told to write to the same person", there, first)
	}
	w.Key = []byte("zz-another-key") // whoever has a copy and no key can't try addresses out
	w.must(w.CountFailedStep(one, refuses))
	if len(marks(one)) != 2 {
		t.Errorf("E12 the number of an address doesn't hang on the service's secret: %q", marks(one))
	}
	w.must(w.CountFailedStep(one, "zz-other@people.example"))
	if len(marks(one)) != 3 {
		t.Errorf("LCH-R10 another address that refused is kept as %q, want a number of its own", marks(one))
	}
	w.must(w.CountFailedStep("gone", refuses))
	if there := marks("gone"); there != nil {
		t.Errorf("LCH-R10 of an organization that isn't there %q is kept", there)
	}
	files, err := filepath.Glob(filepath.Join(w.dir, "*"))
	w.must(err)
	read := 0
	for _, file := range files {
		if raw, err := os.ReadFile(file); err == nil {
			read += len(raw)
			if strings.Contains(strings.ToLower(string(raw)), "zz-refuses") {
				t.Errorf("E12 %s has the address that refused", filepath.Base(file))
			}
		}
	}
	if read == 0 {
		t.Errorf("no file was read in %s", w.dir)
	}
}
