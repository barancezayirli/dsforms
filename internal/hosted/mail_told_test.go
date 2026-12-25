package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The owners hear that the emails of the month are nearly used, and that they are (T19 of phase
// 3, PAY-AC20), as they do of its messages. The driver is in background_test.go, and the
// owners' part of it in limit_mail_test.go. The words are the choice of this file, after what is
// drawn of an email about a limit and of a plan's page with all emails used (plan.extra.over).

// emailsAbout has so many messages come in, each of which is emailed where an email is left.
func (r *running) emailsAbout(messages int) {
	r.t.Helper()
	for range messages {
		r.writesIn(0, "zz-new")
		r.settled()
	}
}

func emailsLeft(n int) string {
	if n == 1 {
		return "1 email left this month"
	}
	return fmt.Sprint(n, " emails left this month")
}

func allUsed(n int) string {
	if n == 1 {
		return "The 1 email of March is used"
	}
	return fmt.Sprintf("The %d emails of March are used", n)
}

// TestTheOwnersHearThatEmailsAreNearlyUsedAndThatTheyAre: at four fifths, rounded up, and at the
// last. Each owner has one for each, nobody else any, and where one email reaches both, only the
// second goes out.
func TestTheOwnersHearThatEmailsAreNearlyUsedAndThatTheyAre(t *testing.T) { // PAY-AC20, PAY-R18
	t.Parallel()
	for name, tc := range map[string]struct {
		has, used, more int
		says            []string
	}{
		"not yet four fifths":       {10, 0, 7, nil},
		"four fifths":               {10, 7, 1, []string{emailsLeft(2)}},
		"four fifths and one more":  {10, 7, 2, []string{emailsLeft(2)}},
		"four fifths, rounded up":   {7, 4, 2, []string{emailsLeft(1)}}, // 5.6 are 6
		"one before that":           {7, 4, 1, nil},
		"both, one after the other": {10, 7, 3, []string{emailsLeft(2), allUsed(10)}},
		"beyond the last":           {10, 7, 9, []string{emailsLeft(2), allUsed(10)}},
		"both at once":              {2, 0, 2, []string{allUsed(2)}},
		"one alone":                 {1, 0, 3, []string{allUsed(1)}},
		"none in the plan":          {0, 0, 3, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := ofLimits(t, 1)
			f.joins(0, "zz-ben", service.Owner)
			f.joins(0, "zz-cleo", service.Admin)
			f.hasEmails(0, tc.has)
			f.usedUp(0, tc.used)
			r := f.starts(setup{})
			r.emailsAbout(tc.more)
			var want []string
			for _, says := range tc.says {
				want = append(want, toEach(says, "zz-ada", "zz-ben")...)
			}
			f.toldOwners("PAY-AC20 "+name, want...)
			r.nights(2)
			f.toldOwners("PAY-AC20 two nights after "+name, want...)
			f.countsEmails("PAY-AC20, PAY-R17 "+name+", with the emails to the owners not counted", 0, min(tc.has, tc.used+tc.more))
			r.stops()
		})
	}
}

// TestWithMoreEmailsTheOwnersHearAgainOnlyWhenThoseAreNearlyUsed.
func TestWithMoreEmailsTheOwnersHearAgainOnlyWhenThoseAreNearlyUsed(t *testing.T) { // PAY-AC20
	t.Parallel()
	f := ofLimits(t, 1)
	f.hasEmails(0, 5)
	f.usedUp(0, 3)
	r := f.starts(setup{})
	r.emailsAbout(2)
	told := toEach(emailsLeft(1), "zz-ada")
	told = append(told, toEach(allUsed(5), "zz-ada")...)
	f.toldOwners("PAY-AC20 of five", told...)

	f.hasEmails(0, 10)
	r.looks()
	r.nights(1)
	r.emailsAbout(2) // seven
	f.toldOwners("PAY-AC20 with ten, of which seven are used", told...)
	r.emailsAbout(1)
	told = append(told, toEach(emailsLeft(2), "zz-ada")...)
	f.toldOwners("PAY-AC20 with ten, of which eight are used", told...)
	r.emailsAbout(4)
	told = append(told, toEach(allUsed(10), "zz-ada")...)
	f.toldOwners("PAY-AC20 with all ten used", told...)
	r.nights(2)
	f.toldOwners("PAY-AC20 two nights later", told...)
	r.stops()
}

// TestTheOwnersHearOfTheEmailsOfThisMonthAlone: a night finds what nobody was told of, unless the
// month is over. What a waitlist used is told as well.
func TestTheOwnersHearOfTheEmailsOfThisMonthAlone(t *testing.T) { // PAY-AC20
	t.Parallel()
	t.Run("by a night", func(t *testing.T) {
		t.Parallel()
		f := ofLimits(t, 1)
		f.hasEmails(0, 5)
		f.usedUp(0, 5) // and the program was stopped before it told of it
		r := f.starts(setup{})
		r.nights(1)
		f.toldOwners("PAY-AC20 by the next night", toEach(allUsed(5), "zz-ada")...)
		r.stops()
	})
	t.Run("in the next month", func(t *testing.T) {
		t.Parallel()
		f := ofLimits(t, 1)
		f.hasEmails(0, 5)
		f.usedUp(0, 5)
		f.later(time.Date(2027, time.April, 1, 3, 30, 0, 0, time.UTC))
		r := f.starts(setup{})
		r.round()
		r.nights(1)
		f.toldOwners("PAY-AC20 of a month that is over")
		r.stops()
	})
	t.Run("in the next month, after the mail server refused it", func(t *testing.T) {
		t.Parallel()
		f := ofLimits(t, 1)
		f.hasEmails(0, 5)
		f.usedUp(0, 4)
		x := f.refusing("zz-ada", errors.New("451 later"))
		r := f.starts(setup{})
		r.emailsAbout(1)
		if x.of("zz-ada") == 0 {
			t.Error("the owner was not written to in March, so this tests nothing")
		}
		x.refuse("")
		f.later(time.Date(2027, time.April, 1, 3, 30, 0, 0, time.UTC))
		f.usedUp(0, 5) // all of April too
		r.round()
		r.nights(1)
		f.toldOwners("PAY-AC20 of April, and not of the month that is over", toEach("The 5 emails of April are used", "zz-ada")...)
		r.stops()
	})
	t.Run("by an email to a waitlist", func(t *testing.T) {
		t.Parallel()
		f := ofLimits(t, 1)
		f.hasEmails(0, 5)
		f.usedUp(0, 1)
		f.writes(0, 9)
		f.due(f.now(), 0)
		r := f.starts(setup{})
		r.SendMail(context.Background())
		r.settled()
		r.nights(1)
		got := f.toOwners()
		if !slices.Contains(got, toEach(allUsed(5), "zz-ada")[0]) || len(got) > 2 {
			t.Errorf("PAY-AC20 an email to a waitlist used the last, and the owners were told %q", got)
		}
		r.stops()
	})
}

// TestWhatIsSaidOfEmailsIsTrueWhenItGoesOut: by the time the second owner's would go, the last
// was used, or there are many more.
func TestWhatIsSaidOfEmailsIsTrueWhenItGoesOut(t *testing.T) { // PAY-AC20
	t.Parallel()
	for name, tc := range map[string]struct {
		then func(f *folder)
		both []string // what both hear by the next night
	}{
		"the last are used":   {func(f *folder) { f.usedUp(0, 1) }, toEach(allUsed(5), "zz-ada", "zz-ben")},
		"there are many more": {func(f *folder) { f.hasEmails(0, 100) }, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := ofLimits(t, 1)
			f.joins(0, "zz-ben", service.Owner)
			f.hasEmails(0, 5)
			f.usedUp(0, 3)
			first := ""
			f.answersInTurn(func(line string) error {
				if first == "" && strings.HasPrefix(line, "owner ") {
					first = line
					tc.then(f)
				}
				return nil
			})
			r := f.starts(setup{})
			r.emailsAbout(1)
			r.nights(1)
			if !strings.HasSuffix(first, " "+emailsLeft(1)) {
				t.Errorf("PAY-AC20 the first that an owner heard is %q", first)
			}
			f.toldOwners("PAY-AC20 when "+name, append(tc.both, first)...)
			r.stops()
		})
	}
}

// TestTheLastEmailThatIsRefusedUsesNothing: so nobody is told that all are used, until the next
// one takes its place.
func TestTheLastEmailThatIsRefusedUsesNothing(t *testing.T) { // PAY-AC20, PAY-AC18
	t.Parallel()
	f := ofLimits(t, 1)
	f.hasEmails(0, 5)
	f.usedUp(0, 4)
	var refuses atomic.Bool
	refuses.Store(true)
	f.answers(func(line string) error {
		if refuses.Load() && strings.HasPrefix(line, "email ") {
			return errors.New("451 later")
		}
		return nil
	})
	r := f.starts(setup{still: true})
	r.emailsAbout(1)
	for _, line := range f.toOwners() {
		if strings.Contains(line, "used") {
			t.Errorf("PAY-AC20 the last email was refused, and the owners were told %q", line)
		}
	}
	f.countsEmails("PAY-AC18 with the last one refused", 0, 4)
	refuses.Store(false)
	r.emailsAbout(1)
	if got := f.toOwners(); !slices.Contains(got, toEach(allUsed(5), "zz-ada")[0]) {
		t.Errorf("PAY-AC20 then the last email went out, and the owners were told %q", got)
	}
	r.stops()
}

// TestWhatTheEmailsAboutEmailsSay: how many are used of how many, what happens to a new message,
// when it starts again, and the way to more. No plan, no price, and nothing of the messages' own
// limit.
func TestWhatTheEmailsAboutEmailsSay(t *testing.T) { // PAY-AC20, PAY-R18, ORG-D6
	t.Parallel()
	for name, tc := range map[string]struct {
		used  int
		title string
		says  []string
	}{
		"near": {1599, emailsLeft(400), []string{"Boxworks used 1,600 of its 2,000 emails"}},
		"used": {1999, "The 2,000 emails of March are used", []string{"New messages still arrive in the inbox", "April 1"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := ofLimits(t, 1)
			f.called(0, "Boxworks")
			f.hasEmails(0, 2000)
			f.by(func(m *service.Main) error { // once by the program's own way, and then the number
				if _, ok, err := m.TakeEmail(f.ids[0]); err != nil || !ok {
					return errors.Join(err, errors.New("none was left"))
				}
				_, err := m.DB().Exec("UPDATE emails_used SET emails = ?", tc.used)
				return err
			})
			r := f.starts(setup{})
			r.emailsAbout(1)
			if len(f.letters) != 1 {
				t.Fatalf("PAY-AC20 there are %d emails to the owner, want one", len(f.letters))
			}
			l := f.letters[0]
			if l.subject != tc.title || l.Title != tc.title {
				t.Errorf("PAY-AC20 it is called %q, with the title %q; want %q", l.subject, l.Title, tc.title)
			}
			for _, says := range tc.says {
				if !strings.Contains(bare(l.Intro), says) {
					t.Errorf("PAY-AC20 it says %q, want %q in it", bare(l.Intro), says)
				}
			}
			if l.Button == nil || l.Button.Text != "Ask us for more" || !strings.HasPrefix(l.Button.URL, "mailto:hello@forms.example?subject=Boxworks") {
				t.Errorf("ORG-D6 its button is %+v, want one to ask for more", l.Button)
			}
			text, _, err := letter.Render(l.Letter)
			f.must(err)
			if found := regexp.MustCompile(`(?i)upgrad|see plans|pric|submissions?|waiting for you`).FindString(text); found != "" {
				t.Errorf("PAY-AC20 it speaks of %q: %s", found, text)
			}
			hosted.SaysTheSame(t, name, l.Letter)
			r.stops()
		})
	}
}

// TestTheTwoLimitsOfAMonthAreToldApart: messages and emails reach four fifths with one message,
// and the owner has an email of each. That messages wait is told whatever the emails say.
func TestTheTwoLimitsOfAMonthAreToldApart(t *testing.T) { // PAY-AC20, PAY-AC22, ORG-AC24
	t.Parallel()
	byTheClock(t, 1, func(t *testing.T, f *folder) { // by which messages come
		f.tells, f.asked = true, "hello@forms.example"
		f.excepts(0, plan.Change{Messages: number(5), Emails: number(5)})
		f.fills(0, func(s *store.Store) error {
			_, err := s.DB().Exec("INSERT INTO tally (month, accepted) VALUES ('2027-03', 3)")
			return err
		})
		f.usedUp(0, 3)
		r := f.starts(setup{})
		r.emailsAbout(1)
		support.Passes(day)
		r.Round(context.Background()) // which looks at the messages too
		support.Passes(time.Minute)
		want := append(toEach(oneLeft, "zz-ada"), toEach(emailsLeft(1), "zz-ada")...)
		f.toldOwners("PAY-AC20 with four of five of each", want...)
		r.emailsAbout(1)
		r.takes(0, "m-over")
		want = append(append(want, toEach(allUsed(5), "zz-ada")...), toEach(oneWaiting, "zz-ada")...)
		f.toldOwners("PAY-AC20 with all of each used, and one that waits", want...)
		f.countsEmails("PAY-AC22 with none of the owners' counted", 0, 5)
		r.stops()
	})
}
