package plan_test

import (
	"fmt"
	"math"
	"math/big"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/plan"
)

// The numbers here are made up: no plan of the service is in this repository (ORG-D5).
var (
	small = plan.Plan{Name: "Small", Forms: 2, Users: 4, Messages: 6, HeldDays: 8, Agents: true}
	large = plan.Plan{Name: "Big", Forms: 30, Users: 40, Messages: 70, HeldDays: 21, Notices: true, WaitlistMail: true, Agents: true}
)

func set[T any](v T) *T { return &v }

// all is a change that says everything p has.
func all(p plan.Plan) plan.Change {
	return plan.Change{
		Forms: set(p.Forms), Users: set(p.Users), Messages: set(p.Messages), HeldDays: set(p.HeldDays),
		Notices: set(p.Notices), WaitlistMail: set(p.WaitlistMail), Agents: set(p.Agents),
	}
}

var numbers = map[string]func(*plan.Change) **int{
	"forms":    func(c *plan.Change) **int { return &c.Forms },
	"users":    func(c *plan.Change) **int { return &c.Users },
	"messages": func(c *plan.Change) **int { return &c.Messages },
	"helddays": func(c *plan.Change) **int { return &c.HeldDays },
}

var switches = map[string]func(*plan.Change) **bool{
	"notices":      func(c *plan.Change) **bool { return &c.Notices },
	"waitlistmail": func(c *plan.Change) **bool { return &c.WaitlistMail },
	"agents":       func(c *plan.Change) **bool { return &c.Agents },
}

// refusesOnly checks that err names one setting and no other, however it writes it.
func refusesOnly(t *testing.T, err error, name string) {
	t.Helper()
	if err == nil {
		t.Fatalf("it was taken, want a refusal that names %s", name)
	}
	said := strings.NewReplacer(" ", "", "-", "", "_", "").Replace(strings.ToLower(err.Error()))
	var named []string
	for n := range numbers {
		if strings.Contains(said, n) {
			named = append(named, n)
		}
	}
	for n := range switches {
		if strings.Contains(said, n) {
			named = append(named, n)
		}
	}
	if !slices.Equal(named, []string{name}) {
		t.Errorf("the refusal %q names %v, want only %s", err, named, name)
	}
}

func at(t *testing.T, when string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339Nano, when)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestAPlanIsWhatWasSet(t *testing.T) { // ORG-AC17, ORG-R10
	t.Parallel()
	for _, want := range []plan.Plan{
		small,
		large,
		{Name: "Small"}, // every number 0, every switch off: none of anything, and still a plan
		{Name: "Big", Forms: math.MaxInt, Users: 1, Messages: 1, HeldDays: 1, WaitlistMail: true},
	} {
		got, err := plan.New(want.Name, all(want))
		if err != nil || got != want {
			t.Errorf("New gave %+v, %v; want %+v", got, err, want)
		}
	}
}

func TestAPlanWithASettingLeftOutIsNoPlan(t *testing.T) { // ORG-AC17
	t.Parallel()
	refused := func(name string, c plan.Change) {
		t.Run(name, func(t *testing.T) {
			got, err := plan.New("Big", c)
			refusesOnly(t, err, name)
			if got != (plan.Plan{}) {
				t.Errorf("a refused plan came back as %+v", got)
			}
		})
	}
	for name, field := range numbers {
		c := all(large)
		*field(&c) = nil
		refused(name, c)
	}
	for name, field := range switches {
		c := all(large)
		*field(&c) = nil
		refused(name, c)
	}
}

func TestANumberBelowZeroIsRefused(t *testing.T) { // ORG-AC17
	t.Parallel()
	for name, field := range numbers {
		for _, n := range []int{-1, math.MinInt} {
			t.Run(fmt.Sprint(name, n), func(t *testing.T) {
				c := all(large)
				*field(&c) = &n
				got, err := plan.New("Big", c)
				refusesOnly(t, err, name)
				if got != (plan.Plan{}) {
					t.Errorf("a refused plan came back as %+v", got)
				}
				var one plan.Change
				*field(&one) = &n
				refusesOnly(t, one.Check(), name)
			})
		}
		var none plan.Change
		*field(&none) = set(0)
		if err := none.Check(); err != nil {
			t.Errorf("0 for %s was refused: %v", name, err)
		}
	}
	if err := (plan.Change{}).Check(); err != nil {
		t.Errorf("a change that leaves everything as it is was refused: %v", err)
	}
}

func TestAnExceptionChangesOnlyWhatItNames(t *testing.T) { // ORG-AC17, ORG-R10
	t.Parallel()
	day := at(t, "2027-03-10T12:00:00Z")
	for _, tt := range []struct {
		name   string
		change plan.Change
		want   func(*plan.Plan)
	}{
		{"nothing", plan.Change{}, func(p *plan.Plan) {}},
		{"more forms", plan.Change{Forms: set(9)}, func(p *plan.Plan) { p.Forms = 9 }},
		{"more people", plan.Change{Users: set(9)}, func(p *plan.Plan) { p.Users = 9 }},
		{"more messages", plan.Change{Messages: set(9)}, func(p *plan.Plan) { p.Messages = 9 }},
		{"more days", plan.Change{HeldDays: set(9)}, func(p *plan.Plan) { p.HeldDays = 9 }},
		{"notices", plan.Change{Notices: set(true)}, func(p *plan.Plan) { p.Notices = true }},
		{"emails to waitlists", plan.Change{WaitlistMail: set(true)}, func(p *plan.Plan) { p.WaitlistMail = true }},
		{"no agents", plan.Change{Agents: set(false)}, func(p *plan.Plan) { p.Agents = false }},
		{"fewer forms", plan.Change{Forms: set(1)}, func(p *plan.Plan) { p.Forms = 1 }},
		{"no messages at all", plan.Change{Messages: set(0)}, func(p *plan.Plan) { p.Messages = 0 }},
		{"a number and a switch", plan.Change{Users: set(5), Notices: set(true)}, func(p *plan.Plan) { p.Users, p.Notices = 5, true }},
		{"everything but the name", all(large), func(p *plan.Plan) { *p = large; p.Name = "Small" }},
	} {
		want := small
		tt.want(&want)
		if got := plan.Effective(small, plan.Exception{Change: tt.change, LastDay: day}, day); got != want {
			t.Errorf("%s: %+v, want %+v", tt.name, got, want)
		}
	}
	if got := plan.Effective(small, plan.Exception{}, day); got != small {
		t.Errorf("without an exception: %+v, want the plan %+v", got, small)
	}
}

func TestAnExceptionIsForOneOrganizationAlone(t *testing.T) { // ORG-AC17
	t.Parallel()
	now := at(t, "2027-03-10T12:00:00Z")
	shared := small
	extra := plan.Exception{Change: plan.Change{Forms: set(9)}, LastDay: now}
	for _, tt := range []struct {
		org       string
		exception plan.Exception
		forms     int
	}{{"first", plan.Exception{}, 2}, {"second", extra, 9}, {"third", plan.Exception{}, 2}, {"first again", plan.Exception{}, 2}} {
		want := small
		want.Forms = tt.forms
		if got := plan.Effective(shared, tt.exception, now); got != want {
			t.Errorf("the %s organization has %+v, want %+v", tt.org, got, want)
		}
	}
}

func TestAnExceptionHoldsThroughItsLastDayInUTC(t *testing.T) { // ORG-AC17
	t.Parallel()
	for _, tt := range []struct {
		name, lastDay, now string
		holds              bool
	}{
		{"long before", "2027-01-31T00:00:00Z", "2026-12-31T10:00:00Z", true},
		{"the day before", "2027-01-31T00:00:00Z", "2027-01-30T23:59:59Z", true},
		{"the first moment of the day", "2027-01-31T00:00:00Z", "2027-01-31T00:00:00Z", true},
		{"in the day", "2027-01-31T00:00:00Z", "2027-01-31T15:00:00Z", true},
		{"the last moment of the day", "2027-01-31T00:00:00Z", "2027-01-31T23:59:59.999999999Z", true},
		{"the first moment after", "2027-01-31T00:00:00Z", "2027-02-01T00:00:00Z", false},
		{"a year after, on an earlier date", "2027-01-31T00:00:00Z", "2028-01-02T00:00:00Z", false},
		{"the last day of a year", "2027-12-31T00:00:00Z", "2028-01-01T00:00:00Z", false},
		{"the day itself is a 29th of February", "2028-02-29T00:00:00Z", "2028-02-29T23:00:00Z", true},
		{"after a 29th of February", "2028-02-29T00:00:00Z", "2028-03-01T00:00:00Z", false},
		{"the last day has a time, and it is later", "2027-01-31T09:00:00Z", "2027-01-31T22:00:00Z", true},
		{"the last day has a time, a day later", "2027-01-31T09:00:00Z", "2027-02-01T08:00:00Z", false},
		{"now is tomorrow east of UTC", "2027-01-31T00:00:00Z", "2027-02-01T01:00:00+02:00", true},
		{"now is still today west of UTC", "2027-01-31T00:00:00Z", "2027-01-31T20:00:00-05:00", false},
		{"the last day is given east of UTC", "2027-02-01T01:00:00+02:00", "2027-02-01T00:00:00Z", false},
		{"the last day is given west of UTC", "2027-01-30T20:00:00-05:00", "2027-01-31T23:00:00Z", true},
	} {
		want := small
		if tt.holds {
			want.Forms, want.Agents = 9, false
		}
		e := plan.Exception{Change: plan.Change{Forms: set(9), Agents: set(false)}, LastDay: at(t, tt.lastDay)}
		if got := plan.Effective(small, e, at(t, tt.now)); got != want {
			t.Errorf("%s: last day %s, now %s: %+v, want %+v", tt.name, tt.lastDay, tt.now, got, want)
		}
	}
	forgotten := plan.Exception{Change: plan.Change{Forms: set(9)}}
	if got := plan.Effective(small, forgotten, at(t, "2027-01-31T00:00:00Z")); got != small {
		t.Errorf("an exception without a last day holds: %+v, want the plan", got)
	}
}

// Design E10: what is there stays, and nothing new fits until it is under the plan again.
func TestWhenAnExceptionIsOverTheRoomIsThatOfASmallerPlan(t *testing.T) { // ORG-AC17
	t.Parallel()
	e := plan.Exception{Change: plan.Change{Forms: set(9)}, LastDay: at(t, "2027-01-31T00:00:00Z")}
	used := plan.Usage{Forms: 7}
	before := plan.Effective(small, e, at(t, "2027-01-31T23:59:59Z")).Room(plan.Forms, used)
	if before != (plan.Room{Limit: plan.Forms, Used: 7, Of: 9}) || before.Full() || before.Fits(5) != 2 {
		t.Errorf("on the last day: %+v, full %v, %d of 5 fit; want 7 of 9 and 2", before, before.Full(), before.Fits(5))
	}
	after := plan.Effective(small, e, at(t, "2027-02-01T00:00:00Z")).Room(plan.Forms, used)
	if after != (plan.Room{Limit: plan.Forms, Used: 7, Of: 2}) || !after.Full() || after.Fits(5) != 0 {
		t.Errorf("the day after: %+v, full %v, %d of 5 fit; want 7 of 2 and none", after, after.Full(), after.Fits(5))
	}
}

func TestTheMonthIsTheCalendarMonthInUTC(t *testing.T) { // ORG-R12, ORG-AC17
	t.Parallel()
	for _, tt := range []struct{ now, month, next string }{
		{"2026-12-31T23:59:59.999999999Z", "2026-12", "2027-01-01T00:00:00Z"},
		{"2027-01-01T00:00:00Z", "2027-01", "2027-02-01T00:00:00Z"},
		{"2027-01-31T12:00:00Z", "2027-01", "2027-02-01T00:00:00Z"}, // there is no 31st of February to go on to
		{"2027-02-28T23:59:59Z", "2027-02", "2027-03-01T00:00:00Z"},
		{"2028-02-29T00:00:00Z", "2028-02", "2028-03-01T00:00:00Z"},
		{"2027-01-01T05:00:00+13:00", "2026-12", "2027-01-01T00:00:00Z"},
		{"2026-12-31T20:00:00-08:00", "2027-01", "2027-02-01T00:00:00Z"},
	} {
		if got := plan.Month(at(t, tt.now)); got != tt.month {
			t.Errorf("%s is in the month %q, want %q", tt.now, got, tt.month)
		}
		if got := plan.NextMonth(at(t, tt.now)); got.Format(time.RFC3339Nano) != tt.next {
			t.Errorf("after %s the counts start again at %s, want %s", tt.now, got.Format(time.RFC3339Nano), tt.next)
		}
	}
}

func TestEachAnswerNamesItsLimitAndHasItsNumber(t *testing.T) { // ORG-AC17, ORG-R15, ORG-D2
	t.Parallel()
	used := plan.Usage{Forms: 1, Users: 3, Messages: 5, Held: 7}
	for _, want := range []plan.Room{
		{Limit: plan.Forms, Used: 1, Of: 2},
		{Limit: plan.Users, Used: 3, Of: 4},
		{Limit: plan.Messages, Used: 5, Of: 6},
		{Limit: plan.Held, Used: 7, Of: 6}, // as many as the plan has messages, never the days
	} {
		if got := small.Room(want.Limit, used); got != want {
			t.Errorf("%s: %+v, want %+v", want.Limit, got, want)
		}
	}
}

func TestTheEdgesOfALimit(t *testing.T) { // ORG-AC17, ORG-AC18, ORG-AC24
	t.Parallel()
	for _, tt := range []struct {
		of, used   int
		near, full bool
	}{
		{0, 0, false, true}, // full, never near
		{0, 1, false, true},
		{1, 0, false, false},
		{1, 1, true, true},
		{1, 2, true, true},
		{2, 1, false, false},
		{2, 2, true, true},
		{3, 2, false, false}, // four fifths of 3 are reached by the third
		{3, 3, true, true},
		{4, 3, false, false},
		{4, 4, true, true},
		{5, 3, false, false},
		{5, 4, true, false}, // exactly four fifths
		{5, 5, true, true},
		{6, 4, false, false},
		{6, 5, true, false},
		{6, 6, true, true},
		{6, 7, true, true}, // a plan that got smaller than the use
		{11, 8, false, false},
		{11, 9, true, false},
		{70, 0, false, false},
		{70, 55, false, false},
		{70, 56, true, false},
		{70, 69, true, false},
		{70, 70, true, true},
		{70, 900, true, true},
	} {
		p := plan.Plan{Name: "Big", Forms: tt.of, Users: tt.of, Messages: tt.of}
		used := plan.Usage{Forms: tt.used, Users: tt.used, Messages: tt.used, Held: tt.used}
		for _, l := range []plan.Limit{plan.Forms, plan.Users, plan.Messages, plan.Held} {
			r := p.Room(l, used)
			if r.Near() != tt.near || r.Full() != tt.full {
				t.Errorf("%s, %d of %d: near %v, full %v; want %v, %v", l, tt.used, tt.of, r.Near(), r.Full(), tt.near, tt.full)
			}
			if r.Used != tt.used || r.Of != tt.of {
				t.Errorf("%s says %d of %d, want %d of %d", l, r.Used, r.Of, tt.used, tt.of)
			}
		}
	}
}

func TestAsManyAsFitAndNoMore(t *testing.T) { // ORG-AC17, ORG-AC18, ORG-AC19, ORG-D4
	t.Parallel()
	for _, tt := range []struct {
		name              string
		of, used, n, want int
	}{
		{"ten for two places", 70, 68, 10, 2},
		{"forty picked, three places left", 70, 67, 40, 3},
		{"exactly as many as there is room for", 70, 60, 10, 10},
		{"one more than there is room for", 70, 60, 11, 10},
		{"two for the last place", 70, 69, 2, 1},
		{"one when it is full", 70, 70, 1, 0},
		{"over a smaller plan", 6, 9, 5, 0},
		{"a plan of 0", 0, 0, 1, 0},
		{"none asked for", 70, 0, 0, 0},
		{"fewer than none asked for", 70, 0, -3, 0},
		{"fewer than none when it is over", 6, 9, -1, 0},
	} {
		r := plan.Plan{Name: "Big", Messages: tt.of}.Room(plan.Messages, plan.Usage{Messages: tt.used})
		if got := r.Fits(tt.n); got != tt.want {
			t.Errorf("%s: %d of %d used, %d of %d fit, want %d", tt.name, tt.used, tt.of, got, tt.n, tt.want)
		}
	}
}

func TestAPlanOfThreeMessages(t *testing.T) { // ORG-AC17, ORG-AC24
	t.Parallel()
	p := plan.Plan{Name: "Small", Messages: 3}
	accepted := 0
	for i, want := range []struct{ waits, nearAfter bool }{{false, false}, {false, false}, {false, true}, {true, true}, {true, true}} {
		waits := p.Room(plan.Messages, plan.Usage{Messages: accepted}).Full()
		if !waits {
			accepted++
		}
		near := p.Room(plan.Messages, plan.Usage{Messages: accepted}).Near()
		if waits != want.waits || near != want.nearAfter {
			t.Errorf("message %d: waits %v, near after it %v; want %v, %v", i+1, waits, near, want.waits, want.nearAfter)
		}
	}
	if accepted != 3 {
		t.Errorf("%d were accepted, want 3", accepted)
	}
}

// Whatever the numbers are, full, near and what fits agree with the sums done in
// numbers that have no end.
func TestTheAnswersHoldForEveryNumber(t *testing.T) { // ORG-AC17
	t.Parallel()
	check := func(of, used, n int) {
		r := plan.Plan{Name: "Big", Messages: of}.Room(plan.Messages, plan.Usage{Messages: used})
		b := func(v int) *big.Int { return big.NewInt(int64(v)) }
		left := new(big.Int).Sub(b(of), b(used))
		full := left.Sign() <= 0
		near := of > 0 && new(big.Int).Mul(b(used), b(5)).Cmp(new(big.Int).Mul(b(of), b(4))) >= 0
		fits := 0
		if !full && n > 0 {
			fits = n
			if left.Cmp(b(n)) < 0 {
				fits = int(left.Int64())
			}
		}
		if r.Full() != full || r.Near() != near || r.Fits(n) != fits {
			t.Fatalf("%d of %d: full %v, near %v, %d of %d fit; want %v, %v, %d", used, of, r.Full(), r.Near(), r.Fits(n), n, full, near, fits)
		}
	}
	for of := range 130 {
		for used := range 140 {
			for _, n := range []int{0, 1, 7, 200} {
				check(of, used, n)
			}
		}
	}
	const most = math.MaxInt
	edges := []int{0, 1, most / 5, most/5 + 1, most / 4, most/4 + 1, most / 2, most/5*4 - 1, most / 5 * 4, most/5*4 + 1, most/5*4 + 2, most - 1, most}
	for _, of := range append([]int{math.MinInt, -1}, edges...) { // below zero can only be a broken row: it has room for nothing
		for _, used := range edges {
			for _, n := range edges {
				check(of, used, n)
			}
		}
	}
}

func TestSelfHostedHasNoLimits(t *testing.T) { // ORG-AC17, ORG-R18
	t.Parallel()
	for _, n := range []int{0, 1, 1000000, math.MaxInt} {
		for _, l := range []plan.Limit{plan.Forms, plan.Users, plan.Messages, plan.Held} {
			r := plan.NoLimits{}.Room(l, plan.Usage{Forms: n, Users: n, Messages: n, Held: n})
			if !r.Unlimited || r.Limit != l || r.Used != n {
				t.Errorf("%s with %d used: %+v, want no limit", l, n, r)
			}
			if r.Full() || r.Near() {
				t.Errorf("%s with %d used: full %v, near %v; want neither", l, n, r.Full(), r.Near())
			}
			if r.Fits(1) != 1 || r.Fits(40) != 40 || r.Fits(math.MaxInt) != math.MaxInt || r.Fits(0) != 0 || r.Fits(-1) != 0 {
				t.Errorf("%s with %d used: not all that is asked for fits", l, n)
			}
		}
	}
}

func TestABigNumberIsStillALimit(t *testing.T) { // ORG-AC17
	t.Parallel()
	p := plan.Plan{Name: "Big", Forms: math.MaxInt, Users: math.MaxInt, Messages: math.MaxInt}
	for _, l := range []plan.Limit{plan.Forms, plan.Users, plan.Messages, plan.Held} {
		if r := p.Room(l, plan.Usage{}); r.Unlimited || r.Of != math.MaxInt || r.Full() {
			t.Errorf("%s: %+v, full %v; want a limit with room", l, r, r.Full())
		}
		r := p.Room(l, plan.Usage{Forms: math.MaxInt, Users: math.MaxInt, Messages: math.MaxInt, Held: math.MaxInt})
		if r.Unlimited || !r.Full() || r.Fits(1) != 0 {
			t.Errorf("%s, all used: %+v, full %v, %d of 1 fits; want full", l, r, r.Full(), r.Fits(1))
		}
	}
}

func TestNothingIsOpenByAccident(t *testing.T) { // ORG-AC17
	t.Parallel()
	for name, r := range map[string]plan.Room{
		"a Room nobody filled in":     {},
		"a plan nobody filled in":     plan.Plan{}.Room(plan.Forms, plan.Usage{}),
		"a limit the plan can't know": large.Room("rooms", plan.Usage{}),
		"no limit named":              large.Room("", plan.Usage{}),
	} {
		if r.Unlimited || !r.Full() || r.Near() || r.Fits(1) != 0 {
			t.Errorf("%s: %+v, full %v, near %v, %d of 1 fits; want full", name, r, r.Full(), r.Near(), r.Fits(1))
		}
	}
}
