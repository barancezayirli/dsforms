package plan_test

import (
	"fmt"
	"maps"
	"math"
	"math/big"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/plan"
)

// The numbers here are made up: no plan of the service is in this repository (ORG-D5).
var (
	small = plan.Plan{Name: "Small", Forms: 2, Users: 4, Messages: 6, HeldDays: 8, Agents: true}
	large = plan.Plan{Name: "Big", Forms: 30, Users: 40, Messages: 70, HeldDays: 21, Emails: 90, Agents: true, Twenty: true, Freebie: true, OwnName: true}
)

func set[T any](v T) *T { return &v }

// settings is every setting of a Change, by the name of its field. The tests ask
// the type, so a setting that is added later is in each of them.
func settings() []reflect.StructField { return reflect.VisibleFields(reflect.TypeFor[plan.Change]()) }

// says is c with one setting said: v, or left out when v is nil.
func says(c plan.Change, field string, v any) plan.Change {
	f := reflect.ValueOf(&c).Elem().FieldByName(field)
	f.SetZero()
	if v != nil {
		f.Set(reflect.New(f.Type().Elem()))
		f.Elem().Set(reflect.ValueOf(v))
	}
	return c
}

// all is a change that says everything p has.
func all(p plan.Plan) (c plan.Change) {
	for _, f := range settings() {
		c = says(c, f.Name, reflect.ValueOf(p).FieldByName(f.Name).Interface())
	}
	return c
}

func isNumber(f reflect.StructField) bool { return f.Type == reflect.TypeFor[*int]() }

// inEachZone runs a check on a computer that stands on UTC, east and west of it. The
// zone is one for the whole program, so such a test is not parallel: Go runs it
// before those that are.
func inEachZone(t *testing.T, check func(*testing.T)) {
	before := time.Local
	t.Cleanup(func() { time.Local = before })
	for _, zone := range []*time.Location{time.UTC, time.FixedZone("east", 14*3600), time.FixedZone("west", -11*3600)} {
		time.Local = zone
		t.Run(zone.String(), check)
	}
}

// refusesOnly checks that err names these settings and no other, however it writes them.
func refusesOnly(t *testing.T, err error, names ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("it was taken, want a refusal that names %s", names)
	}
	said := strings.NewReplacer(" ", "", "-", "", "_", "").Replace(strings.ToLower(err.Error()))
	var named []string
	for _, n := range append(settings(), reflect.StructField{Name: "LastDay"}) {
		if strings.Contains(said, strings.ToLower(n.Name)) {
			named = append(named, n.Name)
		}
	}
	if !slices.Equal(named, names) {
		t.Errorf("the refusal %q names %v, want only %s", err, named, names)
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
		{Name: "Big", Forms: math.MaxInt, Users: 1, Messages: 1, HeldDays: 1, Emails: math.MaxInt},
	} {
		got, err := plan.New(want.Name, all(want))
		if err != nil || got != want {
			t.Errorf("New gave %+v, %v; want %+v", got, err, want)
		}
	}
}

func TestAPlanWithASettingLeftOutIsNoPlan(t *testing.T) { // ORG-AC17
	t.Parallel()
	for _, f := range settings() {
		t.Run(f.Name, func(t *testing.T) {
			got, err := plan.New("Big", says(all(large), f.Name, nil))
			refusesOnly(t, err, f.Name)
			if got != (plan.Plan{}) {
				t.Errorf("a refused plan came back as %+v", got)
			}
		})
	}
}

// TestAPlanSaysEverySettingThatIsLeftOut in one go, or whoever makes one is told of them one
// by one.
func TestAPlanSaysEverySettingThatIsLeftOut(t *testing.T) { // ORG-AC16, L2
	t.Parallel()
	every := settings()
	for which := range 1 << len(every) { // each bit is a setting that is left out
		var left []string
		c := all(large)
		for i, f := range every {
			if which&(1<<i) != 0 {
				left = append(left, f.Name)
				c = says(c, f.Name, nil)
			}
		}
		if len(left) == 0 {
			continue
		}
		_, err := plan.New("Big", c)
		refusesOnly(t, err, left...)
	}
}

func TestANumberOutOfBoundsIsRefused(t *testing.T) { // ORG-AC17, ORG-R14
	t.Parallel()
	day := at(t, "2027-03-10T12:00:00Z")
	numbers := 0
	for _, f := range settings() {
		if !isNumber(f) {
			continue
		}
		numbers++
		refused, taken := []int{-1, math.MinInt}, []int{0, 1, 3650}
		if f.Name == "HeldDays" {
			refused = append(refused, 3651, math.MaxInt)
		} else {
			taken = append(taken, 3651, math.MaxInt)
		}
		for _, n := range refused {
			t.Run(fmt.Sprint(f.Name, n), func(t *testing.T) {
				got, err := plan.New("Big", says(all(large), f.Name, n))
				refusesOnly(t, err, f.Name)
				if got != (plan.Plan{}) {
					t.Errorf("a refused plan came back as %+v", got)
				}
				one := says(plan.Change{}, f.Name, n)
				refusesOnly(t, one.Check(), f.Name)
				e, err := plan.NewException(one, day)
				refusesOnly(t, err, f.Name)
				if e != (plan.Exception{}) {
					t.Errorf("a refused exception came back as %+v", e)
				}
			})
		}
		for _, n := range taken {
			if err := says(plan.Change{}, f.Name, n).Check(); err != nil {
				t.Errorf("%d for %s was refused: %v", n, f.Name, err)
			}
			if _, err := plan.New("Big", says(all(large), f.Name, n)); err != nil {
				t.Errorf("a plan with %d for %s was refused: %v", n, f.Name, err)
			}
		}
	}
	if numbers == 0 {
		t.Fatal("no number was found among the settings")
	}
	if err := (plan.Change{}).Check(); err != nil {
		t.Errorf("a change that leaves everything as it is was refused: %v", err)
	}
}

func TestAnExceptionNeedsALastDay(t *testing.T) { // ORG-AC17
	t.Parallel()
	more := plan.Change{Forms: set(9)}
	e, err := plan.NewException(more, time.Time{})
	refusesOnly(t, err, "LastDay")
	if e != (plan.Exception{}) {
		t.Errorf("a refused exception came back as %+v", e)
	}
	e, err = plan.NewException(more, at(t, "2027-01-31T09:00:00Z"))
	if err != nil {
		t.Fatalf("an exception with a last day was refused: %v", err)
	}
	with := small
	with.Forms = 9
	for now, want := range map[string]plan.Plan{"2027-01-31T23:59:59Z": with, "2027-02-01T00:00:00Z": small} {
		if got := plan.Effective(small, nil, e, at(t, now)).Plan; got != want {
			t.Errorf("at %s: %+v, want %+v", now, got, want)
		}
	}
}

// Each setting of a Plan can be said by a Change, and is where a Change says it, so
// that no setting added later is forgotten in one of the two.
func TestEverySettingIsKnownEverywhere(t *testing.T) { // ORG-AC17, ORG-R10
	t.Parallel()
	inPlan := map[string]reflect.Type{}
	for _, f := range reflect.VisibleFields(reflect.TypeFor[plan.Plan]()) {
		if f.Name != "Name" {
			inPlan[f.Name] = reflect.PointerTo(f.Type)
		}
	}
	inChange := map[string]reflect.Type{}
	for _, f := range settings() {
		inChange[f.Name] = f.Type
	}
	if len(inPlan) == 0 || !maps.Equal(inPlan, inChange) {
		t.Fatalf("a Plan has the settings %v, a Change says %v", inPlan, inChange)
	}
	day := at(t, "2027-03-10T12:00:00Z")
	for _, f := range settings() {
		var v any = true
		if isNumber(f) {
			v = 9
		}
		var want plan.Plan
		reflect.ValueOf(&want).Elem().FieldByName(f.Name).Set(reflect.ValueOf(v))
		e := plan.Exception{Change: says(plan.Change{}, f.Name, v), LastDay: day}
		if got := plan.Effective(plan.Plan{}, nil, e, day).Plan; got != want {
			t.Errorf("an exception for %s alone gives %+v, want %+v", f.Name, got, want)
		}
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
		{"emails", plan.Change{Emails: set(9)}, func(p *plan.Plan) { p.Emails = 9 }},
		{"no agents", plan.Change{Agents: set(false)}, func(p *plan.Plan) { p.Agents = false }},
		{"Twenty", plan.Change{Twenty: set(true)}, func(p *plan.Plan) { p.Twenty = true }},
		{"the freebie", plan.Change{Freebie: set(true)}, func(p *plan.Plan) { p.Freebie = true }},
		{"their own name", plan.Change{OwnName: set(true)}, func(p *plan.Plan) { p.OwnName = true }},
		{"fewer forms", plan.Change{Forms: set(1)}, func(p *plan.Plan) { p.Forms = 1 }},
		{"no messages at all", plan.Change{Messages: set(0)}, func(p *plan.Plan) { p.Messages = 0 }},
		{"a number and a switch", plan.Change{Users: set(5), Agents: set(false)}, func(p *plan.Plan) { p.Users, p.Agents = 5, false }},
		{"everything but the name", all(large), func(p *plan.Plan) { *p = large; p.Name = "Small" }},
	} {
		want := small
		tt.want(&want)
		if got := plan.Effective(small, nil, plan.Exception{Change: tt.change, LastDay: day}, day).Plan; got != want {
			t.Errorf("%s: %+v, want %+v", tt.name, got, want)
		}
	}
	if got := plan.Effective(small, nil, plan.Exception{}, day).Plan; got != small {
		t.Errorf("without an exception: %+v, want the plan %+v", got, small)
	}
}

func TestAnExceptionIsForOneOrganizationAlone(t *testing.T) { // ORG-AC17
	t.Parallel()
	now := at(t, "2027-03-10T12:00:00Z")
	shared := small
	more := plan.Exception{Change: plan.Change{Forms: set(9)}, LastDay: now}
	for _, tt := range []struct {
		org       string
		exception plan.Exception
		forms     int
	}{{"first", plan.Exception{}, 2}, {"second", more, 9}, {"third", plan.Exception{}, 2}, {"first again", plan.Exception{}, 2}} {
		want := small
		want.Forms = tt.forms
		if got := plan.Effective(shared, nil, tt.exception, now).Plan; got != want {
			t.Errorf("the %s organization has %+v, want %+v", tt.org, got, want)
		}
	}
}

func TestAnExceptionHoldsThroughItsLastDayInUTC(t *testing.T) {
	inEachZone(t, anExceptionHoldsThroughItsLastDayInUTC)
} // ORG-AC17

func anExceptionHoldsThroughItsLastDayInUTC(t *testing.T) {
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
		if got := plan.Effective(small, nil, e, at(t, tt.now)).Plan; got != want {
			t.Errorf("%s: last day %s, now %s: %+v, want %+v", tt.name, tt.lastDay, tt.now, got, want)
		}
	}
	forgotten := plan.Exception{Change: plan.Change{Forms: set(9)}}
	if got := plan.Effective(small, nil, forgotten, at(t, "2027-01-31T00:00:00Z")).Plan; got != small {
		t.Errorf("an exception without a last day holds: %+v, want the plan", got)
	}
}

// Design E10: what is there stays, and nothing new fits until it is under the plan again.
func TestWhenAnExceptionIsOverTheRoomIsThatOfASmallerPlan(t *testing.T) {
	inEachZone(t, whenAnExceptionIsOverTheRoomIsThatOfASmallerPlan)
} // ORG-AC17

func whenAnExceptionIsOverTheRoomIsThatOfASmallerPlan(t *testing.T) {
	e := plan.Exception{Change: plan.Change{Forms: set(9)}, LastDay: at(t, "2027-01-31T00:00:00Z")}
	used := plan.Usage{Forms: 7}
	before := plan.Effective(small, nil, e, at(t, "2027-01-31T23:59:59Z")).Room(plan.Forms, used)
	if before != (plan.Room{Limit: plan.Forms, Used: 7, Of: 9}) || before.Full() || before.Fits(5) != 2 {
		t.Errorf("on the last day: %+v, full %v, %d of 5 fit; want 7 of 9 and 2", before, before.Full(), before.Fits(5))
	}
	after := plan.Effective(small, nil, e, at(t, "2027-02-01T00:00:00Z")).Room(plan.Forms, used)
	if after != (plan.Room{Limit: plan.Forms, Used: 7, Of: 2}) || !after.Full() || after.Fits(5) != 0 {
		t.Errorf("the day after: %+v, full %v, %d of 5 fit; want 7 of 2 and none", after, after.Full(), after.Fits(5))
	}
}

func TestTheMonthIsTheCalendarMonthInUTC(t *testing.T) {
	inEachZone(t, theMonthIsTheCalendarMonthInUTC)
} // ORG-R12, ORG-AC17

func theMonthIsTheCalendarMonthInUTC(t *testing.T) {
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
		if got := (plan.InForce{Plan: small}).Room(want.Limit, used); got != want {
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
		p := plan.InForce{Plan: plan.Plan{Name: "Big", Forms: tt.of, Users: tt.of, Messages: tt.of, Emails: tt.of}}
		used := plan.Usage{Forms: tt.used, Users: tt.used, Messages: tt.used, Held: tt.used, Emails: tt.used}
		for _, l := range []plan.Limit{plan.Forms, plan.Users, plan.Messages, plan.Held, plan.Emails} {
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
		r := plan.InForce{Plan: plan.Plan{Name: "Big", Messages: tt.of}}.Room(plan.Messages, plan.Usage{Messages: tt.used})
		if got := r.Fits(tt.n); got != tt.want {
			t.Errorf("%s: %d of %d used, %d of %d fit, want %d", tt.name, tt.used, tt.of, got, tt.n, tt.want)
		}
	}
}

func TestAPlanOfThreeMessages(t *testing.T) { // ORG-AC17, ORG-AC24
	t.Parallel()
	p := plan.InForce{Plan: plan.Plan{Name: "Small", Messages: 3}}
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
		r := plan.InForce{Plan: plan.Plan{Name: "Big", Messages: of}}.Room(plan.Messages, plan.Usage{Messages: used})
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
		for _, l := range []plan.Limit{plan.Forms, plan.Users, plan.Messages, plan.Held, plan.Emails} {
			r := plan.NoLimits{}.Room(l, plan.Usage{Forms: n, Users: n, Messages: n, Held: n, Emails: n})
			if !r.Unlimited() || r.Limit != l || r.Used != n {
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
	p := plan.InForce{Plan: plan.Plan{Name: "Big", Forms: math.MaxInt, Users: math.MaxInt, Messages: math.MaxInt, Emails: math.MaxInt}}
	for _, l := range []plan.Limit{plan.Forms, plan.Users, plan.Messages, plan.Held, plan.Emails} {
		if r := p.Room(l, plan.Usage{}); r.Unlimited() || r.Of != math.MaxInt || r.Full() {
			t.Errorf("%s: %+v, full %v; want a limit with room", l, r, r.Full())
		}
		r := p.Room(l, plan.Usage{Forms: math.MaxInt, Users: math.MaxInt, Messages: math.MaxInt, Held: math.MaxInt, Emails: math.MaxInt})
		if r.Unlimited() || !r.Full() || r.Fits(1) != 0 {
			t.Errorf("%s, all used: %+v, full %v, %d of 1 fits; want full", l, r, r.Full(), r.Fits(1))
		}
	}
}

func TestNothingIsOpenByAccident(t *testing.T) { // ORG-AC17
	t.Parallel()
	for name, r := range map[string]plan.Room{
		"a Room nobody filled in":     {},
		"a plan nobody filled in":     plan.InForce{}.Room(plan.Forms, plan.Usage{}),
		"a limit the plan can't know": plan.InForce{Plan: large}.Room("rooms", plan.Usage{}),
		"no limit named":              plan.InForce{Plan: large}.Room("", plan.Usage{}),
	} {
		if r.Unlimited() || !r.Full() || r.Near() || r.Fits(1) != 0 {
			t.Errorf("%s: %+v, full %v, near %v, %d of 1 fits; want full", name, r, r.Full(), r.Near(), r.Fits(1))
		}
	}
}

// The stored plan has no answer: what is asked is the plan with its exception.
func TestOnlyWhatIsInForceAnswers(t *testing.T) { // ORG-AC17, ORG-R10
	t.Parallel()
	for of, want := range map[reflect.Type]bool{
		reflect.TypeFor[*plan.Plan]():    false, // a pointer has the methods of both
		reflect.TypeFor[plan.InForce]():  true,
		reflect.TypeFor[plan.NoLimits](): true,
	} {
		if _, has := of.MethodByName("Room"); has != want {
			t.Errorf("%v has a method Room: %v, want %v", of, has, want)
		}
	}
}

func TestARoomCantBeGivenNoLimitFromOutside(t *testing.T) { // ORG-AC17, ORG-R18
	t.Parallel()
	var open []string
	for _, f := range reflect.VisibleFields(reflect.TypeFor[plan.Room]()) {
		if f.IsExported() {
			open = append(open, f.Name)
		}
	}
	if want := []string{"Limit", "Used", "Of"}; !slices.Equal(open, want) {
		t.Errorf("a Room can be given %v, want only %v", open, want)
	}
}

func TestAllLimitsAreAllThereAre(t *testing.T) { // ORG-AC17, ORG-R15
	t.Parallel()
	declared := slices.Sorted(maps.Values(astcheck.Constants(t, ".", "Limit")))
	var listed []string
	for _, l := range plan.AllLimits {
		listed = append(listed, string(l))
	}
	slices.Sort(listed)
	if !slices.Equal(listed, declared) {
		t.Errorf("AllLimits has %v, the source declares %v", listed, declared)
	}
}

// Every use has a number of its own here, so a limit that is measured by another's
// use, or that no answer knows, is seen.
func TestEachLimitIsAnsweredByItsOwnUse(t *testing.T) { // ORG-AC17, ORG-R15
	t.Parallel()
	var used plan.Usage
	var want []int
	fields := reflect.ValueOf(&used).Elem()
	for i := range fields.NumField() {
		fields.Field(i).SetInt(int64(i + 1))
		want = append(want, i+1)
	}
	for name, room := range map[string]func(plan.Limit, plan.Usage) plan.Room{
		"a plan":    plan.InForce{Plan: large}.Room,
		"no limits": plan.NoLimits{}.Room,
	} {
		var got []int
		for _, l := range plan.AllLimits {
			r := room(l, used)
			if r.Limit != l || r.Full() {
				t.Errorf("%s: %s is answered with %+v, full %v", name, l, r, r.Full())
			}
			got = append(got, r.Used)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s: the limits are measured by the uses %v, want each once: %v", name, got, want)
		}
	}
}
