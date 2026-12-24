package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"html"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The owners of an organization hear by email that its month is nearly used, and that messages
// wait (T14 of phase 2, ORG-AC24, ORG-R13). The driver is in background_test.go. What is
// expected comes from planning/specs/organizations.md, the epic's T14 and what is drawn
// (planning/design/batch-2, email.account.near and .over). Without another number a month has
// 9 messages: with 8 of them four fifths are used, and the tenth waits.

const (
	oneLeft    = "1 submission left this month"
	oneWaiting = "1 message is waiting for you"
)

// ofLimits is newFolder where the owners are told.
func ofLimits(t testing.TB, n int) *folder {
	t.Helper()
	f := newFolder(t, n)
	f.tells, f.asked = true, "hello@forms.example"
	return f
}

// toEach is what is told when each of these has an email with this subject.
func toEach(subject string, names ...string) (all []string) {
	for _, name := range names {
		all = append(all, "owner "+name+"@people.example "+subject)
	}
	return all
}

// joins has somebody join organization n beside Ada, its first owner.
func (f *folder) joins(n int, name string, role service.Role) {
	f.t.Helper()
	f.by(func(m *service.Main) error {
		ada, err := m.GetUserByUsername("zz-ada@people.example")
		f.must(err)
		who, err := m.CreateAccount(name+"@people.example", "a long passphrase", "2027-01")
		f.must(err)
		raw, _, err := m.CreateInvite(service.Invite{Organization: f.ids[n], Email: who.Username, Role: role, By: ada.ID, Until: f.now().Add(time.Hour)})
		f.must(err)
		_, err = m.Join(raw, who.ID)
		return err
	})
}

// becomes gives somebody another role in organization n.
func (f *folder) becomes(n int, name string, role service.Role) {
	f.t.Helper()
	f.by(func(m *service.Main) error {
		ada, err := m.GetUserByUsername("zz-ada@people.example")
		f.must(err)
		who, err := m.GetUserByUsername(name + "@people.example")
		f.must(err)
		return m.SetRole(f.ids[n], who.ID, role, ada.ID)
	})
}

// called gives organization n a name as it stands in the data, whoever put it there.
func (f *folder) called(n int, name string) {
	f.t.Helper()
	f.sql(-1, fmt.Sprintf("UPDATE organizations SET name = '%s' WHERE id = '%s'", strings.ReplaceAll(name, "'", "''"), f.ids[n]))
}

// toldOwners fails unless these emails went to owners, each once, beside whatever else was told.
func (f *folder) toldOwners(what string, want ...string) {
	f.t.Helper()
	slices.Sort(want)
	if got := f.toOwners(); !slices.Equal(got, want) {
		f.t.Errorf("%s the owners were told:\n%s\nwant:\n%s", what, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func (f *folder) toOwners() []string {
	return slices.DeleteFunc(f.all(), func(line string) bool { return !strings.HasPrefix(line, "owner ") })
}

// some are ids of messages, "m-1" and on, from one number to another.
func some(from, to int) (ids []string) {
	for i := from; i <= to; i++ {
		ids = append(ids, fmt.Sprint("m-", i))
	}
	return ids
}

// take has one message, or a sign-up where its id begins with an s, come to organization n
// through the program, which counts it as a page does.
func (r *running) take(n int, id string) error {
	return r.orgs.Use(context.Background(), r.ids[n], func(o *orgs.Org) error {
		made, there := r.may.Load(o)
		if !there {
			made, _ = r.may.LoadOrStore(o, r.Limits(o))
		}
		limits := made.(*hosted.Limits)
		var err error
		if strings.HasPrefix(id, "s") {
			_, err = o.Store.TakeEntry(signUp(n, id, r.now()), limits.Allowance())
		} else {
			_, err = o.Store.TakeSubmission(message(n, id, r.now()), limits.Allowance())
		}
		limits.Counted()
		return err
	})
}

// takes is take for several, one after another, each with all that follows from it.
func (r *running) takes(n int, ids ...string) {
	r.t.Helper()
	for _, id := range ids {
		r.must(r.take(n, id))
		r.settled()
	}
}

// nights are so many more rounds, each a day later.
func (r *running) nights(n int) {
	r.t.Helper()
	for range n {
		r.later(r.now().Add(day))
		r.round()
	}
}

// TestTheOwnersHearOfALimitTwice: once when four fifths are used, once at the first message
// that waits; each owner by an email of their own, nobody else, and not again.
func TestTheOwnersHearOfALimitTwice(t *testing.T) { // ORG-AC24, ORG-R13
	t.Parallel()
	f := ofLimits(t, 2)
	f.joins(0, "zz-ben", service.Owner)
	f.joins(0, "zz-cleo", service.Admin)
	f.joins(0, "zz-dan", service.Member)
	r := f.starts(setup{})
	r.takes(0, some(1, 7)...)
	f.toldOwners("ORG-AC24 with 7 of 9 used")
	r.takes(0, "s-8") // a sign-up counts as a message does
	near := toEach(oneLeft, "zz-ada", "zz-ben")
	f.toldOwners("ORG-AC24 with 8 of 9 used", near...)
	r.takes(0, "m-9")
	f.toldOwners("ORG-AC24 with 9 of 9 used, and none that waits", near...)
	r.takes(0, "m-10")
	both := append(near, toEach(oneWaiting, "zz-ada", "zz-ben")...)
	f.toldOwners("ORG-AC24 with one that waits", both...)
	r.takes(0, append(some(11, 13), "s-14")...)
	r.nights(3)
	f.toldOwners("ORG-AC24 with more that wait, three nights later", both...)
	for _, one := range f.letters {
		text, page, err := letter.Render(one.Letter)
		f.must(err)
		if said := one.subject + text + page; strings.Contains(said, "people.example") {
			t.Errorf("ORG-AC24 the email to %s has the address of a member in it: %q", one.to, text)
		}
	}
}

// TestWhereOneMessageDoesBothOnlyTheWorseIsTold: the numbers are written by hand, by how many
// messages a month has. With no more than 4 the message that would be four fifths fills it.
func TestWhereOneMessageDoesBothOnlyTheWorseIsTold(t *testing.T) { // ORG-AC24
	t.Parallel()
	for messages, told := range map[int][]string{
		0: {oneWaiting},
		1: {"", oneWaiting},
		4: {"", "", "", "", oneWaiting},
		5: {"", "", "", oneLeft, "", oneWaiting},
	} {
		t.Run(fmt.Sprint(messages, " a month"), func(t *testing.T) {
			t.Parallel()
			f := ofLimits(t, 1)
			f.allows(0, messages)
			r := f.starts(setup{})
			var want []string
			for i, subject := range told {
				r.takes(0, fmt.Sprint("m-", i))
				if subject != "" {
					want = append(want, toEach(subject, "zz-ada")...)
				}
				f.toldOwners(fmt.Sprintf("ORG-AC24 with %d a month, after message %d", messages, i+1), want...)
			}
		})
	}
}

// TestTheNightFindsALimitThatNobodyWasToldOf: the program died between counting a message and
// looking at it.
func TestTheNightFindsALimitThatNobodyWasToldOf(t *testing.T) { // ORG-AC24, E4
	t.Parallel()
	f := ofLimits(t, 4)
	f.comes(0, 9, night.Add(-day), some(1, 8)...)
	f.comes(1, 9, night.Add(-day), some(1, 12)...)
	f.comes(2, 9, night.Add(-day), some(1, 7)...)
	r := f.starts(setup{})
	r.round()
	want := append(toEach(oneLeft, "zz-ada"), toEach("3 messages are waiting for you", "zz-ada")...)
	f.toldOwners("ORG-AC24 the night after", want...)
	r.nights(2)
	f.toldOwners("ORG-AC24 two nights later", want...)
}

// TestTenAtOnceInTwoProgramsAreOneEmail: ten messages cross the limit at one moment, each
// program with half of them, while both have their round.
func TestTenAtOnceInTwoProgramsAreOneEmail(t *testing.T) { // ORG-AC24, E4, E5
	t.Parallel()
	f := ofLimits(t, 1)
	f.joins(0, "zz-ben", service.Owner)
	f.comes(0, 9, night.Add(-day), some(1, 5)...)
	programs := []*running{f.starts(setup{}), f.starts(setup{})}
	var all sync.WaitGroup
	failed := make([]error, 10)
	for i := range failed {
		all.Go(func() { failed[i] = programs[i%2].take(0, fmt.Sprint("m-new-", i)) })
	}
	for _, r := range programs {
		all.Go(func() { r.Round(context.Background()) })
	}
	all.Wait()
	f.must(errors.Join(failed...))
	for _, r := range programs {
		r.settled()
	}
	programs[1].nights(1)
	for _, name := range []string{"zz-ada", "zz-ben"} {
		near, over := 0, 0
		for _, line := range f.asTold() {
			if strings.HasPrefix(line, "owner "+name+"@") {
				near += strings.Count(line, "left this month")
				over += strings.Count(line, "waiting for you")
			}
		}
		if over != 1 || near > 1 {
			t.Errorf("ORG-AC24 %s was told %d times that few are left and %d times that messages wait, want at most once and once: %q", name, near, over, f.asTold())
		}
	}
}

// TestEachLimitOfAMonthIsToldOnce: a bigger one that is used up too is news, whether by new
// messages or by those that were waiting. One that was told already is not.
func TestEachLimitOfAMonthIsToldOnce(t *testing.T) { // ORG-AC24, E6, E9
	t.Parallel()
	f := ofLimits(t, 1)
	r := f.starts(setup{})
	var want []string
	for _, step := range []struct {
		messages int
		comes    []string
		there    string
		told     string
	}{
		{messages: 3, comes: some(1, 5), there: "2 wait", told: oneWaiting},
		{messages: 5, there: "0 wait"},
		{messages: 5, comes: some(6, 6), there: "1 wait", told: oneWaiting},
		{messages: 3, comes: some(7, 7), there: "2 wait"}, // back to an earlier number
		{messages: 5, comes: some(8, 8), there: "3 wait"},
		{messages: 6, there: "2 wait", told: "2 messages are waiting for you"},
		{messages: 20, there: "0 wait"},
		{messages: 10, there: "0 wait", told: "2 submissions left this month"},
	} {
		f.allows(0, step.messages)
		r.looks()
		r.takes(0, step.comes...)
		if step.told != "" {
			want = append(want, toEach(step.told, "zz-ada")...)
		}
		r.round()
		f.is(fmt.Sprintf("with %d a month there", step.messages), f.list(0, "SELECT count(*) || ' wait' FROM submissions WHERE is_held = 2"), step.there)
		f.toldOwners(fmt.Sprintf("ORG-AC24 with %d a month", step.messages), want...)
	}
}

// refuses has the mail server refuse what goes to an owner, while it does, and counts how
// often it was asked, by who it was to and the last words of the subject.
type refuses struct {
	mu    sync.Mutex
	who   string // "" is nobody
	says  error
	tries map[string]int
}

func (f *folder) refusing(who string, says error) *refuses {
	x := &refuses{who: who, says: says, tries: map[string]int{}}
	f.answers(func(line string) error {
		to, isOwner := strings.CutPrefix(line, "owner ")
		if !isOwner {
			return nil
		}
		name, _, _ := strings.Cut(to, "@")
		x.mu.Lock()
		defer x.mu.Unlock()
		x.tries[name]++
		if x.who != "" && strings.HasPrefix(name, x.who) {
			return x.says
		}
		return nil
	})
	return x
}

func (x *refuses) refuse(who string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.who = who
}

func (x *refuses) of(name string) int {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.tries[name]
}

// TestARefusedAddressIsTriedThreeTimes: at once and in the next two rounds, and not at each
// message between them. The other owner hears of it once.
func TestARefusedAddressIsTriedThreeTimes(t *testing.T) { // ORG-AC24
	t.Parallel()
	f := ofLimits(t, 1)
	f.joins(0, "zz-ben", service.Owner)
	f.comes(0, 9, night.Add(-day), some(1, 9)...)
	x := f.refusing("zz-ada", errors.New("550 5.1.1 unknown"))
	r := f.starts(setup{})
	tries := func(when string, ada int) {
		t.Helper()
		if x.of("zz-ada") != ada || x.of("zz-ben") != 1 {
			t.Errorf("ORG-AC24 %s Ada's address was tried %d times and Ben's %d times, want %d and 1", when, x.of("zz-ada"), x.of("zz-ben"), ada)
		}
		f.toldOwners("ORG-AC24 "+when, toEach(oneWaiting, "zz-ben")...)
	}
	r.takes(0, "m-10")
	tries("at once", 1)
	r.takes(0, some(11, 14)...)
	tries("after more messages", 1)
	for n, want := range []int{2, 3, 3, 3} {
		r.nights(1)
		tries(fmt.Sprintf("after round %d", n+1), want)
	}
}

// TestARefusedAddressThatIsTakenAtNight has its email then, and it counts as sent only then.
func TestARefusedAddressThatIsTakenAtNight(t *testing.T) { // ORG-AC24
	t.Parallel()
	f := ofLimits(t, 1)
	f.comes(0, 9, night.Add(-day), some(1, 9)...)
	x := f.refusing("zz-", errors.New("451 later"))
	r := f.starts(setup{})
	r.takes(0, "m-10")
	f.toldOwners("ORG-AC24 while it is refused")
	r.takes(0, "m-11", "m-12")
	x.refuse("")
	r.nights(3)
	f.toldOwners("ORG-AC24 once it is taken, with the numbers of then", toEach("3 messages are waiting for you", "zz-ada")...)
}

// TestAnEmailThatMayHaveArrivedIsNotSentAgain: nobody can find out, and one is enough.
func TestAnEmailThatMayHaveArrivedIsNotSentAgain(t *testing.T) { // ORG-AC24
	t.Parallel()
	f := ofLimits(t, 1)
	x := f.refusing("zz-ada", unsure{})
	r := f.starts(setup{})
	f.comes(0, 9, night, some(1, 10)...)
	r.round()
	r.nights(3)
	if n := x.of("zz-ada"); n != 1 {
		t.Errorf("ORG-AC24 an email that may have arrived was handed over %d times, want once", n)
	}
}

// TestAStopGivesAnEmailBack: whoever starts next sends it at once, and however many stops cut
// it off, no try is counted.
func TestAStopGivesAnEmailBack(t *testing.T) { // ORG-AC24, E13
	t.Parallel()
	f := ofLimits(t, 1)
	f.comes(0, 9, night, some(1, 10)...)
	x := f.refusing("zz-ada", fmt.Errorf("send mail: %w", context.Canceled))
	for range 4 {
		r := f.starts(setup{})
		r.round()
		r.stops()
	}
	if n := x.of("zz-ada"); n != 4 {
		t.Errorf("ORG-AC24 after four starts it was handed over %d times, want at each start", n)
	}
	x.refuse("")
	r := f.starts(setup{})
	r.round()
	f.toldOwners("ORG-AC24 at the start after", toEach(oneWaiting, "zz-ada")...)
}

// TestWhileOneSendsNoOtherDoes: each email takes four minutes, all of them longer than any
// claim, and another program has its round in the middle of each. The clock is synctest's.
func TestWhileOneSendsNoOtherDoes(t *testing.T) { // ORG-AC24, E4
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := ofLimits(t, 1)
		names := []string{"zz-ada", "zz-ben", "zz-cleo", "zz-dan"}
		for _, name := range names[1:] {
			f.joins(0, name, service.Owner)
		}
		f.from(night.Add(6 * time.Hour))
		f.comes(0, 9, f.now(), some(1, 10)...)
		f.answers(func(string) error { time.Sleep(4 * time.Minute); return nil })
		one, other := f.starts(setup{polls: day, atOnce: 1}), f.starts(setup{polls: day, atOnce: 1})
		var all sync.WaitGroup
		all.Go(func() { one.Round(context.Background()) })
		time.Sleep(time.Minute)
		for range 5 {
			all.Go(func() { other.Round(context.Background()) })
			time.Sleep(4 * time.Minute)
		}
		all.Wait()
		time.Sleep(time.Hour)
		synctest.Wait()
		f.toldOwners("ORG-AC24 an hour later", toEach(oneWaiting, names...)...)
		one.stops()
		other.stops()
	})
}

// TestALimitEmailThroughAKill: the program is killed at each of its steps, and the next one
// goes on with what it left.
func TestALimitEmailThroughAKill(t *testing.T) { // ORG-AC24, E4
	t.Parallel()
	f := ofLimits(t, 1)
	f.joins(0, "zz-ben", service.Owner)
	f.comes(0, 9, night.Add(-day), some(1, 10)...)
	killedAtEach(t, f, func(r *running) { r.round() }, func(t *testing.T, f *left) {
		r := f.starts(setup{})
		r.nights(2)
		f.onceEach(toEach(oneWaiting, "zz-ada", "zz-ben")...)
	})
}

// TestTheEmailOfALimitIsTrueWhenItGoesOut: there is more room by the time the second owner's
// would go, and nothing waits any more.
func TestTheEmailOfALimitIsTrueWhenItGoesOut(t *testing.T) { // ORG-AC24
	t.Parallel()
	for name, comes := range map[string]int{"few are left": 8, "one waits": 10} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := ofLimits(t, 1)
			f.joins(0, "zz-ben", service.Owner)
			f.comes(0, 9, night.Add(-time.Hour), some(1, comes)...)
			more := false
			f.answers(func(line string) error {
				if !more && strings.HasPrefix(line, "owner ") {
					more = true
					f.allows(0, 100)
					f.fills(0, func(s *store.Store) error {
						_, err := s.ReleaseWaiting(store.Allow(night, 100, 100, theirDays))
						return err
					})
				}
				return nil
			})
			r := f.starts(setup{atOnce: 1})
			r.round()
			r.nights(2)
			if told := f.toOwners(); len(told) != 1 {
				t.Errorf("ORG-AC24 with room for 100 from the first email on, told were %q; want that one alone", told)
			}
		})
	}
}

// TestAnEmailThatIsNoLongerTrueIsNotTriedAgain: it was refused, and the next night it says
// nothing that is so any more.
func TestAnEmailThatIsNoLongerTrueIsNotTriedAgain(t *testing.T) { // ORG-AC24
	t.Parallel()
	last := time.Date(2027, time.March, 31, 22, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		comes int
		then  func(f *folder, r *running)
		want  string // "" is nothing
	}{
		"few were left, and there is more room":  {comes: 8, then: func(f *folder, _ *running) { f.allows(0, 100) }},
		"few were left, and the month is over":   {comes: 8, then: func(*folder, *running) {}},
		"one waited, and there is more room":     {comes: 10, then: func(f *folder, _ *running) { f.allows(0, 100) }},
		"one waited, and it was deleted":         {comes: 10, then: func(f *folder, _ *running) { f.sql(0, "DELETE FROM submissions WHERE is_held = 2") }},
		"few were left, and now one waits":       {comes: 8, then: func(_ *folder, r *running) { r.takes(0, "m-9", "m-10") }, want: oneWaiting},
		"one waited, and waits in the new month": {comes: 10, then: func(*folder, *running) {}, want: oneWaiting},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := ofLimits(t, 1)
			f.later(last)
			f.comes(0, 9, last, some(1, tc.comes)...)
			x := f.refusing("zz-", errors.New("451 later"))
			r := f.starts(setup{})
			r.round()
			f.toldOwners("ORG-AC24 while it is refused")
			if x.of("zz-ada") != 1 {
				t.Fatalf("ORG-AC24 it was tried %d times, want once", x.of("zz-ada"))
			}
			x.refuse("")
			tc.then(f, r)
			r.nights(3)
			if tc.want == "" {
				f.toldOwners("ORG-AC24 in the next nights")
			} else {
				f.toldOwners("ORG-AC24 in the next nights", toEach(tc.want, "zz-ada")...)
			}
		})
	}
}

// TestANewMonthAloneIsNoNews: old ones wait still, and that was told. What the new month
// reaches itself is told.
func TestANewMonthAloneIsNoNews(t *testing.T) { // ORG-AC24, ORG-D4, E11
	t.Parallel()
	f := ofLimits(t, 1)
	f.later(time.Date(2027, time.March, 28, 9, 0, 0, 0, time.UTC))
	r := f.starts(setup{})
	r.takes(0, some(1, 11)...)
	want := append(toEach(oneLeft, "zz-ada"), toEach(oneWaiting, "zz-ada")...)
	f.toldOwners("ORG-AC24 in March", want...)
	r.nights(6) // to April 3
	r.takes(0, some(12, 18)...)
	f.is("in April there", f.list(0, "SELECT count(*) || ' wait' FROM submissions WHERE is_held = 2"), "2 wait")
	f.toldOwners("ORG-AC24 in April, with 2 of March that wait and 7 of 9 used", want...)
	r.takes(0, "m-19")
	want = append(want, toEach(oneLeft, "zz-ada")...)
	f.toldOwners("ORG-AC24 with 8 used in April", want...)
}

// TestOnlyTheOwnersOfThatMomentAreTold: whoever becomes one later reads it in the app, and
// whoever is none any more is not tried again.
func TestOnlyTheOwnersOfThatMomentAreTold(t *testing.T) { // ORG-AC24
	t.Parallel()
	f := ofLimits(t, 1)
	f.joins(0, "zz-ben", service.Owner)
	f.joins(0, "zz-cleo", service.Admin)
	f.comes(0, 9, night.Add(-time.Hour), some(1, 10)...)
	x := f.refusing("zz-ben", errors.New("451 later"))
	r := f.starts(setup{})
	r.round()
	want := toEach(oneWaiting, "zz-ada")
	f.toldOwners("ORG-AC24 to the two owners, one of whom is refused,", want...)
	f.becomes(0, "zz-cleo", service.Owner)
	f.becomes(0, "zz-ben", service.Member)
	x.refuse("")
	r.takes(0, "m-11")
	r.nights(3)
	f.toldOwners("ORG-AC24 after the owners changed", want...)
}

// TestALimitIsToldOnAPlanWithoutEmails: it is about the account.
func TestALimitIsToldOnAPlanWithoutEmails(t *testing.T) { // ORG-AC25, ORG-R16, ORG-AC24
	t.Parallel()
	f := ofLimits(t, 1)
	no := false
	f.excepts(0, plan.Change{Messages: number(9), Notices: &no, WaitlistMail: &no})
	r := f.starts(setup{})
	r.takes(0, some(1, 10)...)
	f.toldOwners("ORG-AC25 on a plan without emails", append(toEach(oneLeft, "zz-ada"), toEach(oneWaiting, "zz-ada")...)...)
}

// TestALimitThatCanNotBeReadIsToldLater: where the plan can't be read nobody knows of a limit.
func TestALimitThatCanNotBeReadIsToldLater(t *testing.T) { // ORG-AC24, E15
	t.Parallel()
	f := ofLimits(t, 2)
	for n := range 2 {
		f.comes(n, 9, night.Add(-time.Hour), some(1, 8+n*2)...)
		f.excepts(n, plan.Change{Forms: number(20)})
	}
	f.sql(-1, fmt.Sprintf("UPDATE exceptions SET last_day = 'zz' WHERE organization_id = '%s'", f.ids[0]))
	r := f.starts(setup{})
	r.round()
	want := toEach(oneWaiting, "zz-ada")
	f.toldOwners("E15 beside one whose plan can't be read", want...)
	f.excepts(0, plan.Change{Forms: number(20)})
	r.nights(1)
	f.toldOwners("E15 once it can be read", append(want, toEach(oneLeft, "zz-ada")...)...)
}

// bare is a text without the signs around a name.
func bare(s string) string {
	return strings.NewReplacer("\u2068", "", "\u2069", "", "“", "", "”", "").Replace(s)
}

// TestTheWordsOfALimitsEmail are those that are drawn, with the numbers and the day of UTC,
// for one and for many.
func TestTheWordsOfALimitsEmail(t *testing.T) { // ORG-AC32, ORG-AC24, email.account.near, .over
	if !ownprocess.Is(t) { // it sets the time zone
		return
	}
	time.Local = time.FixedZone("zz", -11*3600) // where a day of UTC, and a month, begin on the day before
	december := time.Date(2026, time.December, 18, 20, 0, 0, 0, time.UTC)
	const kept = " We keep each new one for a month, and the first goes on January 18."
	for name, tc := range map[string]struct {
		of, used    int
		waits       []string
		more        int       // copies of the first that waits
		at          time.Time // zero is december
		title, says string    // says is a pattern
	}{
		"near, as drawn": {of: 1000, used: 870, title: "130 submissions left this month",
			says: `Boxworks used 870 of its 1,000 submissions\. New ones over 1,000 are kept for a month, and you can read them once you have more room\.`},
		"near, one left": {of: 5, used: 4, title: "1 submission left this month",
			says: `Boxworks used 4 of its 5 submissions\. New ones over 5 are kept for a month, and you can read them once you have more room\.`},
		"over, as drawn": {of: 1000, used: 1000, waits: []string{"m1"}, more: 41, title: "42 messages are waiting for you",
			says: `Boxworks reached 1,000 submissions this month\.` + regexp.QuoteMeta(kept)},
		"over, more than a thousand": {of: 9, used: 9, waits: []string{"m1"}, more: 1199, title: "1,200 messages are waiting for you",
			says: `Boxworks reached 9 submissions this month\.` + regexp.QuoteMeta(kept)},
		"over, one of each": {of: 1, used: 1, waits: []string{"m1"}, title: "1 message is waiting for you",
			says: `Boxworks reached 1 submission this month\. We keep each new one for a month, and (it|the first) goes on January 18\.`},
		"over, a sign-up": {of: 9, used: 9, waits: []string{"s1"}, title: "1 sign-up is waiting for you",
			says: `Boxworks reached 9 submissions this month\. We keep each new one for a month, and (it|the first) goes on January 18\.`},
		"over, of both": {of: 9, used: 9, waits: []string{"m1", "s1", "m2"}, title: "2 messages and 1 sign-up are waiting for you",
			says: `Boxworks reached 9 submissions this month\.` + regexp.QuoteMeta(kept)},
		"over, a plan with none": {of: 0, waits: []string{"m1", "m2"}, title: "2 messages are waiting for you",
			says: `Boxworks has no (messages|submissions) in its plan\.` + regexp.QuoteMeta(kept)},
		"over, of the month before": {of: 9, used: 9, waits: []string{"m1", "m2"}, at: time.Date(2027, time.January, 1, 3, 30, 0, 0, time.UTC), title: "2 messages are waiting for you",
			says: `Boxworks reached 9 submissions in December\.` + regexp.QuoteMeta(kept)},
	} {
		f := ofLimits(t, 1)
		f.called(0, "Boxworks")
		f.allows(0, tc.of)
		f.sql(0, fmt.Sprintf("INSERT INTO tally (month, accepted) VALUES ('2026-12', %d)", tc.used))
		f.comes(0, tc.of, december, tc.waits...)
		if tc.more > 0 {
			f.many(0, tc.more, tc.waits[0])
		}
		if tc.at.IsZero() {
			tc.at = december
		}
		f.later(tc.at)
		r := f.starts(setup{})
		r.round()
		if len(f.letters) != 1 {
			t.Errorf("ORG-AC32 %s: %d emails, want one", name, len(f.letters))
			continue
		}
		l := f.letters[0]
		if l.subject != tc.title || l.Title != tc.title {
			t.Errorf("ORG-AC32 %s is called %q, with the title %q; want %q", name, l.subject, l.Title, tc.title)
		}
		if !regexp.MustCompile("^" + tc.says + "$").MatchString(bare(l.Intro)) {
			t.Errorf("ORG-AC32 %s says %q, want %s", name, bare(l.Intro), tc.says)
		}
		if l.Foot != "Formward, a home for your website's forms." || l.Brand != "Formward" || !l.Mark {
			t.Errorf("ORG-AC32 %s is of %q, mark %v, and ends with %q; want what every email of the service has", name, l.Brand, l.Mark, l.Foot)
		}
		text, page, err := letter.Render(l.Letter)
		f.must(err)
		if found := regexp.MustCompile(`(?i)upgrad|see plans|\btags?\b|pric`).FindString(text + page[strings.Index(page, "</head>"):]); found != "" {
			t.Errorf("ORG-D6 %s speaks of %q", name, found)
		}
		hosted.SaysTheSame(t, name, l.Letter)
		r.stops()
	}
}

// TestAskUsForMoreInAnEmail leads to an email about the organization, or, where nobody is to be
// asked, to the page of its plan.
func TestAskUsForMoreInAnEmail(t *testing.T) { // ORG-AC32, ORG-D6
	t.Parallel()
	const name = "Söhne & a?bcc=eve@example.org&body=x + 1%"
	for _, asked := range []string{"hello@forms.example", ""} {
		f := ofLimits(t, 1)
		f.asked = asked
		f.called(0, name)
		f.comes(0, 9, night.Add(-day), some(1, 8)...)
		f.starts(setup{}).round()
		if len(f.letters) != 1 || f.letters[0].Button == nil {
			t.Errorf("ORG-D6 with the contact %q there are %d emails, want one, with a button", asked, len(f.letters))
			continue
		}
		button := *f.letters[0].Button
		if asked == "" {
			if want := (letter.Link{Text: "See your plan", URL: "https://forms.example/o/" + f.ids[0] + "/admin/plan"}); button != want {
				t.Errorf("ORG-D6 with nobody to ask the button is %+v, want %+v", button, want)
			}
			continue
		}
		to, err := url.Parse(button.URL)
		f.must(err)
		about := to.Query()
		if button.Text != "Ask us for more" || to.Scheme != "mailto" || to.Opaque != asked || len(about) != 1 || about.Get("subject") != name || strings.Contains(to.RawQuery, "+") {
			t.Errorf("ORG-D6 the button is %+v, want \"Ask us for more\", an email to %s about %q and nothing else", button, asked, name)
		}
	}
}

// TestAHostileNameInTheEmailsOfALimit is a name in quotes, and nothing else.
func TestAHostileNameInTheEmailsOfALimit(t *testing.T) { // ORG-AC32
	t.Parallel()
	f := ofLimits(t, len(hosted.HostileNames))
	f.asked = "" // the button then says whose email it is
	names := slices.Sorted(maps.Values(hosted.HostileNames))
	for n, name := range names {
		f.called(n, name)
		f.comes(n, 9, night, some(1, 8+n%2*2)...) // few are left to one, and one waits at the next
	}
	f.starts(setup{}).round()
	if len(f.letters) != len(names) {
		t.Fatalf("ORG-AC32 %d emails, want one for each of %d", len(f.letters), len(names))
	}
	for _, one := range f.letters {
		n := slices.IndexFunc(f.ids, func(id string) bool { return one.Button != nil && strings.Contains(one.Button.URL, id) })
		if n < 0 {
			t.Errorf("ORG-AC32 the email %q leads to none of them: %+v", one.subject, one.Button)
			continue
		}
		hosted.NameIsQuoted(t, one.subject, one.subject, one.Letter, names[n])
	}
}

// TestAnEmailOfALimitHasNothingOfAVisitor, nor the name of a form.
func TestAnEmailOfALimitHasNothingOfAVisitor(t *testing.T) { // ORG-AC32, E7
	t.Parallel()
	f := ofLimits(t, 1)
	f.called(0, "Boxworks")
	f.comes(0, 9, night.Add(-day), append(some(1, 7), "s-zz")...)
	r := f.starts(setup{})
	r.round()
	f.comes(0, 9, night, append(some(9, 12), "s-zz-two")...)
	r.nights(1)
	if len(f.letters) != 2 {
		t.Fatalf("ORG-AC32 %d emails, want two", len(f.letters))
	}
	for _, one := range f.letters {
		text, page, err := letter.Render(one.Letter)
		f.must(err)
		for _, word := range []string{"zz-", "example.org", "203.0.113", "people.example"} {
			if strings.Contains(one.subject+text+html.UnescapeString(page), word) {
				t.Errorf("E7 the email %q has %q in it: %q", one.subject, word, text)
			}
		}
	}
}

// TestTheLogNamesAnOwnerByID: a mail server says the address it refuses.
func TestTheLogNamesAnOwnerByID(t *testing.T) { // ORG-AC24, ORG-AC34
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	f := ofLimits(t, 1)
	f.comes(0, 9, night.Add(-day), some(1, 10)...)
	f.refusing("zz-", errors.New("550 5.1.1 <zz-ada@people.example>: unknown"))
	r := f.starts(setup{})
	said := ownprocess.Logged(r.round)
	ada := f.list(-1, "SELECT id FROM users")
	if !strings.Contains(said, f.ids[0]) || !strings.Contains(said, ada) || !strings.Contains(said, "550 5.1.1") {
		t.Errorf("ORG-AC24 an email to an owner was refused, and the log says %q; want the organization, the person by id, and why", said)
	}
	for _, word := range []string{"@", "zz-name", "people.example"} {
		if strings.Contains(said, word) {
			t.Errorf("ORG-AC34 the log has %q in it: %s", word, said)
		}
	}
}

// TestAMailServerThatHangsHoldsUpNobody: many are at their limit in one night. The round goes on
// to the others, a visitor's message is stored and counted, and no more emails are under way
// than may be.
func TestAMailServerThatHangsHoldsUpNobody(t *testing.T) { // ORG-AC24, ORG-AC30, E12
	t.Parallel()
	const many, open, atOnce = 14, 6, 2
	f := ofLimits(t, many)
	for n := range many {
		f.comes(n, 9, night.Add(-day), some(1, 11)...)
		f.allows(n, 10) // one of two goes in, and the other waits
	}
	hangs := make(chan struct{})
	let := sync.OnceFunc(func() { close(hangs) })
	defer let()
	f.answers(func(line string) error {
		if strings.HasPrefix(line, "owner ") {
			<-hangs
		}
		return nil
	})
	r := f.starts(setup{open: open, atOnce: atOnce})
	var all sync.WaitGroup
	all.Go(func() { r.Round(context.Background()) })
	defer all.Wait()
	defer let()
	r.must(support.Until("an email to an owner to be under way", func() (bool, string, error) {
		f.outside.mu.Lock()
		defer f.outside.mu.Unlock()
		return f.busy["owner"] > 0, fmt.Sprint(f.busy), nil
	}))
	if err := support.Until("each to be let in while the mail server hangs", func() (bool, string, error) {
		in := 0
		for n := range many {
			if f.list(n, "SELECT count(*) FROM submissions WHERE is_held = 0") == "10" {
				in++
			}
		}
		return in == many, fmt.Sprint(in, " of ", many), nil
	}); err != nil {
		t.Errorf("ORG-AC24 the emails hold up the round: %v", err)
	}
	for _, id := range []string{"m-12", "m-13"} {
		ended := make(chan error, 1)
		go func() { ended <- r.take(many-1, id) }()
		select {
		case err := <-ended:
			f.must(err)
		case <-time.After(support.Hangs):
			t.Fatalf("ORG-AC30 after %v a visitor's message is not stored: the emails hold it up", support.Hangs)
		}
	}
	let()
	all.Wait()
	r.settled()
	var want []string
	for _, one := range f.letters {
		want = append(want, one.subject)
	}
	if len(want) != many || f.most["owner"] > atOnce {
		t.Errorf("ORG-AC24 %d owners were told, %d at one moment; want %d, at most %d at once", len(want), f.most["owner"], many, atOnce)
	}
}

// TestALimitEmailTakesItsTurnWithTheNotices: one organization has thirty notices to send, and
// another's owner is to be told of a limit. An email takes a second of synctest's clock.
func TestALimitEmailTakesItsTurnWithTheNotices(t *testing.T) { // ORG-AC24, ORG-AC20
	t.Parallel()
	const many = 30
	synctest.Test(t, func(t *testing.T) {
		f := ofLimits(t, 2)
		f.from(night.Add(6 * time.Hour))
		for i := range many {
			f.comes(0, 0, f.now(), fmt.Sprint("m-", i))
		}
		f.allows(0, 100)
		f.comes(1, 9, f.now(), some(1, 10)...)
		f.answers(func(string) error { time.Sleep(time.Second); return nil })
		r := f.starts(setup{atOnce: 1, polls: day})
		r.Round(context.Background())
		time.Sleep(time.Hour)
		synctest.Wait()
		told := f.asTold()
		at := slices.Index(told, toEach(oneWaiting, "zz-ada")[0])
		if len(told) != 2*many+1 || at < 0 || at > 10 {
			t.Errorf("ORG-AC24 of %d notices the email of the limit went out as number %d, want it among the first ten of %d", len(told), at+1, 2*many+1)
		}
		if f.most["owner"]+f.most["email"]+f.most["chat"] != 3 {
			t.Errorf("ORG-AC24 with one at a time there were %v at one moment", f.most)
		}
		r.stops()
	})
}

// TestANoticeTakesItsTurnWithTheEmailsOfLimits, the other way round: the owners of thirty are to
// be told of a limit, and one that the night comes to in their middle has a notice to send.
func TestANoticeTakesItsTurnWithTheEmailsOfLimits(t *testing.T) { // ORG-AC20, ORG-AC24
	t.Parallel()
	const many, middle = 31, 15
	synctest.Test(t, func(t *testing.T) {
		f := ofLimits(t, many)
		f.from(night)
		for n := range many {
			if n == middle {
				f.comes(n, 0, f.now().Add(-day), "m1")
				f.allows(n, 100)
				continue
			}
			f.comes(n, 9, f.now().Add(-day), some(1, 10)...)
		}
		f.answers(func(string) error { time.Sleep(time.Second); return nil })
		r := f.starts(setup{open: 50, atOnce: 1, polls: day})
		r.Round(context.Background())
		synctest.Wait()
		told := f.asTold()
		at := slices.Index(told, byEmail(middle, "m1")[0])
		if len(told) != many-1+2 || at < 0 || at > 2*middle {
			t.Errorf("ORG-AC20 of %d emails the notice went out as number %d, want all %d and it among the first %d", len(told), at+1, many+1, 2*middle+1)
		}
		r.stops()
	})
}
