package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/date"
	"github.com/barancezayirli/formward/internal/legal"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Emails that go to many (T65 of phase 6): new terms and another text about privacy to everybody with an account, a new
// company that helps and a text of the operator's to owners. Each goes out once, wherever the program stops or is killed,
// and one address that is refused holds up no other. The driver is in background_test.go. What is expected comes from the
// spec (LCH-R3, LCH-R5), E5 and E22 of the design and the epic's T65; what an email says in full is in
// hosted_terms_test.go of the root.

// theTexts are four texts whose terms and privacy hold from these days.
func theTexts(terms, privacy time.Time) []legal.Page {
	page := func(path, title string, from time.Time) legal.Page {
		version := from.Format("2006-01-02")
		return legal.Page{Path: path, Title: title, Version: version, From: from, Day: date.WithYear(from), Changed: "zz-changed " + title + " " + version,
			HTML: template.HTML("<p>zz-text " + title + " " + version + "</p>"),
			Text: title + "\n\nFrom " + date.WithYear(from) + "\n\nzz-text " + title + " " + version + "\n"}
	}
	return []legal.Page{page("/terms", "Terms", terms), page("/privacy", "Privacy", privacy), page("/acceptable-use", "Acceptable use", before), page("/data", "Who is responsible for the data", before)}
}

var (
	before = night.AddDate(-1, 0, 0).Truncate(day)
	soon   = night.AddDate(0, 0, 40).Truncate(day)
	usual  = []legal.Helper{{Name: "zz-Servers", Place: "Farland", For: "the computer", Messages: true}, {Name: "zz-Mail", Place: "Otherland", For: "emails", Messages: true}}
	added  = legal.Helper{Name: "zz-Copies", Place: "Fourthland", For: "a second place", Messages: true}
)

// ofTexts is ofLimits with the texts that everybody there has accepted, and the companies of before, once the service has
// seen them: nobody is told of what was there at the first start.
func ofTexts(t testing.TB, n int) *folder {
	t.Helper()
	f := ofLimits(t, n)
	f.texts, f.helpers = theTexts(before, before), usual
	f.joins(0, "zz-ben", service.Owner)
	f.joins(0, "zz-cleo", service.Admin)
	f.joins(0, "zz-dan", service.Member)
	f.allAccept()
	r := f.starts(setup{})
	r.looks()
	r.stops()
	f.toldThese("of what was there at the first start")
	return f
}

// allAccept has everybody with an account accept the terms of now.
func (f *folder) allAccept() {
	f.sql(-1, "UPDATE terms_accepted SET version = '"+f.texts[0].Version+"'")
}

// addresses are whom the emails of the service went to, one after another in the order of the alphabet, without
// "@people.example".
func (f *folder) addresses() (all []string) {
	for _, line := range f.toOwners() {
		to, _, _ := strings.Cut(strings.TrimPrefix(line, "owner "), "@people.example ")
		all = append(all, to)
	}
	slices.Sort(all)
	return all
}

// toldThese fails unless each of these had one email, and nobody else any.
func (f *folder) toldThese(what string, names ...string) {
	f.t.Helper()
	slices.Sort(names)
	if got := f.addresses(); !slices.Equal(got, names) {
		f.t.Errorf("LCH-R5 %s these were told: %q, want each once: %q", what, got, names)
	}
}

// toldEach is toldThese after a program was killed: one that was handed over right before may have gone out twice.
func (f *left) toldEach(names ...string) {
	f.t.Helper()
	last, _, _ := strings.Cut(strings.TrimPrefix(f.last, "owner "), "@people.example ")
	unsure := f.at-f.sent <= lost
	times := map[string]int{}
	for _, one := range f.addresses() {
		times[one]++
	}
	for _, one := range names {
		if n := times[one]; n != 1 && !(unsure && one == last && n == 2) {
			f.t.Errorf("LCH-R5 %s was told %d times, want once", one, n)
		}
		delete(times, one)
	}
	if len(times) > 0 {
		f.t.Errorf("LCH-R5 these were told too: %v", times)
	}
}

// refuses has the mail server refuse what goes to these, always.
func (f *folder) refuses(names ...string) {
	f.answers(func(line string) error {
		for _, one := range names {
			if strings.HasPrefix(line, "owner "+one+"@") {
				return errors.New("550 5.1.1 <" + one + "@people.example>: unknown")
			}
		}
		return nil
	})
}

// account is that of somebody, by the name before the "@".
func (f *folder) account(name string) (u access.User) {
	f.t.Helper()
	f.by(func(m *service.Main) (err error) { u, err = m.GetUserByUsername(name + "@people.example"); return err })
	return u
}

// theMany are the emails that go to many: what happened, by what the program is started with then or by what somebody did,
// and who is told.
var theMany = map[string]struct {
	happens func(f *folder)
	to      []string
}{
	"new terms":                  {func(f *folder) { f.texts = theTexts(soon, before) }, []string{"zz-ada", "zz-ben", "zz-cleo", "zz-dan"}},
	"another text on privacy":    {func(f *folder) { f.texts = theTexts(before, soon) }, []string{"zz-ada", "zz-ben", "zz-cleo", "zz-dan"}},
	"a new company that helps":   {func(f *folder) { f.helpers = append(slices.Clip(usual), added) }, []string{"zz-ada", "zz-ben"}},
	"a text of the operator's":   {func(f *folder) { f.tellsAll("zz-Subject", "zz-words", "") }, []string{"zz-ada", "zz-ben"}},
	"a text for those of a plan": {func(f *folder) { f.tellsAll("zz-Subject", "zz-words", "theirs") }, []string{"zz-ada", "zz-ben"}},
}

// tellsAll is what the command does.
func (f *folder) tellsAll(subject, text, plan string) (people int, already bool) {
	f.t.Helper()
	f.by(func(m *service.Main) (err error) {
		people, already, err = m.Tell(service.Telling{Subject: subject, Text: text, Plan: plan})
		return err
	})
	return people, already
}

// TestEachOfManyIsToldOnce: Ada owns two organizations and is one person. Later looks, starts and nights tell nobody again.
func TestEachOfManyIsToldOnce(t *testing.T) { // LCH-R3, LCH-R5, E5, E22
	t.Parallel()
	for what, one := range theMany {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			f := ofTexts(t, 2)
			one.happens(f)
			r := f.starts(setup{})
			r.looks()
			f.toldThese("within a minute", one.to...)
			r.looks()
			r.nights(4)
			r.stops()
			r = f.starts(setup{})
			r.looks()
			f.toldThese("after four nights and a start", one.to...)
		})
	}
}

// TestKilledAtEachStepOfTellingMany: the next start tells who is left.
func TestKilledAtEachStepOfTellingMany(t *testing.T) { // LCH-R3, LCH-R5, E5, E22
	t.Parallel()
	for what, one := range theMany {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			f := ofTexts(t, 1)
			one.happens(f)
			killedAtEach(t, f, func(r *running) { r.looks() }, func(t *testing.T, f *left) {
				r := f.starts(setup{})
				r.looks()
				r.nights(2)
				f.toldEach(one.to...)
			})
		})
	}
}

// TestOneRefusedAddressHoldsUpNoOther of those that many get: it is tried again at night, so often as any email of the
// service, and the log names nobody's address.
func TestOneRefusedAddressHoldsUpNoOther(t *testing.T) { // LCH-R3, LCH-R5, E5
	t.Parallel()
	for what, one := range theMany {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			f := ofTexts(t, 1)
			one.happens(f)
			// Whoever comes first is the one, so that others come after.
			refused, tries := "", 0
			f.answersInTurn(func(line string) error {
				if refused == "" {
					refused, _, _ = strings.Cut(strings.TrimPrefix(line, "owner "), "@")
				}
				if strings.HasPrefix(line, "owner "+refused+"@") {
					tries++
					return errors.New("550 5.1.1 unknown")
				}
				return nil
			})
			r := f.starts(setup{})
			r.looks()
			if tries == 0 {
				t.Fatal("LCH-R5 nobody was told of anything, so nobody could be refused")
			}
			others := slices.DeleteFunc(slices.Clone(one.to), func(name string) bool { return name == refused })
			f.toldThese("with one refused", others...)
			r.looks()
			if tries != 1 {
				t.Errorf("LCH-R5 the refused one is tried %d times within the first minutes, want once: the night is for that", tries)
			}
			r.nights(mailedAtMost + 2)
			if tries != mailedAtMost {
				t.Errorf("LCH-R5 the refused one is tried %d times in all, want %d", tries, mailedAtMost)
			}
			f.toldThese("after the nights", others...)
		})
	}
}

// TestARefusedOneOfManyIsToldTheNextNight, once, when the server takes it again.
func TestARefusedOneOfManyIsToldTheNextNight(t *testing.T) { // LCH-R3, LCH-R5
	t.Parallel()
	for what, one := range theMany {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			f := ofTexts(t, 1)
			one.happens(f)
			f.refuses("zz-ada")
			r := f.starts(setup{})
			r.looks()
			f.answers(nil)
			r.nights(3)
			f.toldThese("once it is taken", one.to...)
		})
	}
}

// TestNobodyHearsOfItWhoIsGoneByThen: between the first try and the next they deleted their account, own nothing any more,
// or have accepted the terms.
func TestNobodyHearsOfItWhoIsGoneByThen(t *testing.T) { // LCH-R3, LCH-R5
	t.Parallel()
	for what, one := range theMany {
		for how, goes := range map[string]func(f *folder){
			"their account is deleted": func(f *folder) {
				ben := f.account("zz-ben")
				f.by(func(m *service.Main) error { return m.DeleteUser(ben.ID) })
			},
			"they own it no more": func(f *folder) { f.becomes(0, "zz-ben", service.Member) },
			"they have accepted": func(f *folder) {
				f.sql(-1, "UPDATE terms_accepted SET version = '"+f.texts[0].Version+"' WHERE user_id = '"+f.account("zz-ben").ID+"'")
			},
		} {
			// Each email asks only what it is about.
			if everybody := len(one.to) > 2; how == "they own it no more" && everybody || how == "they have accepted" && what != "new terms" {
				continue
			}
			t.Run(what+", and "+how, func(t *testing.T) {
				t.Parallel()
				f := ofTexts(t, 1)
				one.happens(f)
				f.refuses("zz-ben")
				r := f.starts(setup{})
				r.looks()
				f.answers(nil)
				goes(f)
				r.nights(3)
				f.toldThese("once Ben is out of it", slices.DeleteFunc(slices.Clone(one.to), func(name string) bool { return name == "zz-ben" })...)
			})
		}
	}
}

// TestWhoIsToldOfNewTerms: not who waits to verify their address, which may be anybody's, nor who has accepted them.
func TestWhoIsToldOfNewTerms(t *testing.T) { // LCH-R5, E5
	t.Parallel()
	f := ofTexts(t, 1)
	f.texts = theTexts(soon, before)
	f.by(func(m *service.Main) error {
		_, _, err := m.SignUp("zz-waits@people.example", "a long passphrase", "2026-01-01", f.now().Add(2*day))
		return err
	})
	f.by(func(m *service.Main) error {
		_, err := m.CreateAccount("zz-new@people.example", "a long passphrase", f.texts[0].Version)
		return err
	})
	r := f.starts(setup{})
	r.looks()
	f.toldThese("of the new terms", "zz-ada", "zz-ben", "zz-cleo", "zz-dan")
}

// TestNobodyIsToldOfNewTermsMoreThan60DaysAhead: the terms promise so much and no more. On that day they are.
func TestNobodyIsToldOfNewTermsMoreThan60DaysAhead(t *testing.T) { // LCH-R3, E5
	t.Parallel()
	far := night.AddDate(0, 0, 70).Truncate(day)
	for what, texts := range map[string][]legal.Page{"new terms": theTexts(far, before), "another text on privacy": theTexts(before, far)} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			f := ofTexts(t, 1)
			f.texts = texts
			r := f.starts(setup{})
			r.looks()
			r.nights(8)
			r.looks()
			f.toldThese("62 days ahead")
			r.nights(4)
			r.looks()
			f.toldThese("58 days ahead", "zz-ada", "zz-ben", "zz-cleo", "zz-dan")
		})
	}
}

// daysNamed are the days that the emails so far name, each with whom it was told to.
func (f *folder) daysNamed() map[string][]string {
	f.t.Helper()
	all := map[string][]string{}
	f.outside.mu.Lock()
	defer f.outside.mu.Unlock()
	for _, one := range f.letters {
		name, _, _ := strings.Cut(one.to, "@")
		day := regexp.MustCompile(`[A-Z][a-z]+ \d{1,2}, \d{4}`).FindString(fmt.Sprintf("%+v", one.Letter))
		all[day] = append(all[day], name)
	}
	return all
}

// TestAllOwnersReadTheSameDayOfANewCompany, 35 days after it is noted, so that whoever is told some nights later, since the
// mail server refused it first, is still told 30 days before.
func TestAllOwnersReadTheSameDayOfANewCompany(t *testing.T) { // LCH-R3, E22
	t.Parallel()
	const slack = 35
	f := ofTexts(t, 1)
	f.helpers = append(slices.Clip(usual), added)
	f.refuses("zz-ada")
	r := f.starts(setup{})
	r.looks()
	r.nights(1)
	r.stops()
	f.answers(nil)
	r = f.starts(setup{}) // which finds it noted
	r.looks()
	r.nights(1)
	f.toldThese("of the new company", "zz-ada", "zz-ben")
	named := f.daysNamed()
	if len(named) != 1 {
		t.Fatalf("LCH-R3 the emails name these days: %v, want the same in all", named)
	}
	for day := range named {
		from, err := time.Parse("January 2, 2006", day)
		if err != nil || from.Before(night.AddDate(0, 0, slack-1)) || from.After(night.AddDate(0, 0, slack+1)) {
			t.Errorf("LCH-R3 noted on %s it begins on %q, want %d days later", date.WithYear(night), day, slack)
		}
	}
}

// TestWhoIsToldTooLateIsToldAllTheSame: the service stood still, or the mail server did, until less than 30 days are left.
// They are told, and one line of the log says how many. For new terms that can't be: their day is 30 days after the email.
func TestWhoIsToldTooLateIsToldAllTheSame(t *testing.T) { // LCH-R3
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	late := regexp.MustCompile(`(?m)^.*\b30 days\b.*$`)
	for _, one := range []struct {
		what string
		days int // that nothing goes out
		to   []string
		many string // in the line of the log, "" for no line
	}{
		{"a new company that helps", 1, []string{"zz-ada", "zz-ben"}, ""},
		{"a new company that helps", 10, []string{"zz-ada", "zz-ben"}, `\b2\b`},
		{"another text on privacy", 1, []string{"zz-ada", "zz-ben", "zz-cleo", "zz-dan"}, ""},
		{"another text on privacy", 20, []string{"zz-ada", "zz-ben", "zz-cleo", "zz-dan"}, `\b4\b`},
		{"new terms", 20, []string{"zz-ada", "zz-ben", "zz-cleo", "zz-dan"}, ""},
	} {
		f := ofTexts(t, 1)
		theMany[one.what].happens(f)
		f.refuses(one.to...)
		r := f.starts(setup{})
		what := fmt.Sprintf("LCH-R3 %s, %d days later", one.what, one.days)
		if said := ownprocess.Logged(r.looks); late.MatchString(said) {
			t.Errorf("%s: nobody was told yet, and the log says %q", what, said)
		}
		r.stops()
		f.toldThese(what + ", before")
		f.answers(nil)
		f.later(f.now().Add(time.Duration(one.days-1) * day))
		r = f.starts(setup{})
		said := ownprocess.Logged(func() { r.looks(); r.nights(1) })
		f.toldThese(what, one.to...)
		lines := late.FindAllString(said, -1)
		if one.many == "" && len(lines) != 0 || one.many != "" && (len(lines) != 1 || !regexp.MustCompile(one.many).MatchString(lines[0])) || strings.Contains(said, "@") {
			t.Errorf("%s: of 30 days the log says %q, want one line with %q, and nobody's address", what, lines, one.many)
		}
		r.stops()
	}
}

// TestTheLogSaysThatAPrivacyTextComesTooSoon, at the start with it: its day has to be 30 days ahead, or nobody is told in time.
func TestTheLogSaysThatAPrivacyTextComesTooSoon(t *testing.T) { // LCH-R3
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	tooSoon := regexp.MustCompile(`(?mi)^.*privacy.*\b30 days\b.*$`)
	for what, one := range map[string]struct {
		ahead int
		is    bool
	}{"20 days ahead": {20, true}, "29 days ahead": {29, true}, "40 days ahead": {40, false}, "already in force, as at any start": {-365, false}} {
		f := ofTexts(t, 1)
		f.texts = theTexts(before, night.AddDate(0, 0, one.ahead).Truncate(day))
		var r *running
		said := ownprocess.Logged(func() { r = f.starts(setup{}); r.looks() })
		if tooSoon.MatchString(said) != one.is {
			t.Errorf("LCH-R3 with a text %s the log says at the start %q; want a line on privacy and its 30 days: %v", what, said, one.is)
		}
		r.stops()
		// Everybody was told by then, in time or not.
		f.later(f.now().Add(15 * day))
		if said = ownprocess.Logged(func() { r = f.starts(setup{}); r.looks() }); tooSoon.MatchString(said) {
			t.Errorf("LCH-R3 with a text %s, 15 days later, the log says %q; it was told", what, said)
		}
		r.stops()
	}
}

// TestWhoConfirmsAfterAPrivacyChangeIsToldToo: they read the text of before as they signed up. Until they have confirmed
// they may be anybody and are told nothing; whoever signs up after the change has read the new text.
func TestWhoConfirmsAfterAPrivacyChangeIsToldToo(t *testing.T) { // LCH-R3
	t.Parallel()
	f := ofTexts(t, 1)
	signsUp := func(name string) (link string) {
		f.by(func(m *service.Main) (err error) {
			_, link, err = m.SignUp(name+"@people.example", "a long passphrase", f.texts[0].Version, f.now().Add(4*day))
			return err
		})
		return link
	}
	confirms := func(link string) {
		f.by(func(m *service.Main) error { _, err := m.Verify(link); return err })
	}
	waits, _ := signsUp("zz-waits"), signsUp("zz-never")
	f.texts = theTexts(before, soon)
	r := f.starts(setup{})
	r.looks()
	r.nights(2)
	all := []string{"zz-ada", "zz-ben", "zz-cleo", "zz-dan"}
	f.toldThese("before they confirmed", all...)
	later := signsUp("zz-later")
	confirms(waits)
	confirms(later)
	r.looks()
	f.toldThese("once they confirmed", append(all, "zz-waits")...)
	r.looks()
	r.nights(3)
	f.toldThese("some nights later", append(all, "zz-waits")...)
}

// TestAnAnnouncementOfNoKnownKindIsSentToNobody: a later version may have noted it. It is done with, and no email goes out
// that nobody wrote.
func TestAnAnnouncementOfNoKnownKindIsSentToNobody(t *testing.T) { // LCH-R3
	t.Parallel()
	f := ofTexts(t, 1)
	f.sql(-1, "PRAGMA ignore_check_constraints = ON; INSERT INTO announcements (id, kind, subject, text) VALUES ('zz-kind-1', 'zz-kind', 'zz-subject', 'zz-words'); "+
		"INSERT INTO announced_to (announcement, user_id) SELECT 'zz-kind-1', id FROM users")
	r := f.starts(setup{})
	r.looks()
	r.nights(1)
	f.toldThese("of no known kind")
	if left := f.list(-1, "SELECT count(*) FROM announced_to WHERE announcement = 'zz-kind-1' AND (settled = 0 OR sent = 1)"); left != "0" {
		t.Errorf("LCH-R3 %s of them are not done with, or stand there as sent", left)
	}
}

// TestTheLogSaysHowManyCouldNotBeTold, once they are given up, and by no address.
func TestTheLogSaysHowManyCouldNotBeTold(t *testing.T) { // LCH-R5
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	f := ofTexts(t, 1)
	f.texts = theTexts(soon, before)
	f.refuses("zz-ben", "zz-dan")
	r := f.starts(setup{})
	many := regexp.MustCompile(`(?m)^.*\b2\b.*could not be told.*$`)
	said := ownprocess.Logged(func() { r.looks(); r.nights(mailedAtMost - 2) })
	if strings.Contains(said, "could not be told") {
		t.Errorf("LCH-R5 before the last try the log says that they could not be told: %q", said)
	}
	said = ownprocess.Logged(func() { r.nights(1) })
	if !many.MatchString(said) || strings.Contains(said, "@") {
		t.Errorf("LCH-R5 two of four were refused %d times, and the log says %q; want a line with 2 who could not be told, and no address", mailedAtMost, said)
	}
}

// TestOfTwoNewVersionsTheNewestIsTold: what is left of the first is not sent any more.
func TestOfTwoNewVersionsTheNewestIsTold(t *testing.T) { // LCH-R5
	t.Parallel()
	f := ofTexts(t, 1)
	f.texts = theTexts(soon, before)
	f.refuses("zz-ada", "zz-cleo", "zz-dan")
	r := f.starts(setup{})
	r.looks()
	r.stops()
	f.toldThese("of the first", "zz-ben")
	f.answers(nil)
	f.texts = theTexts(soon.AddDate(0, 0, 10), before)
	newest := f.texts[0]
	r = f.starts(setup{})
	r.looks()
	r.nights(2)
	f.toldThese("of both", "zz-ada", "zz-ben", "zz-ben", "zz-cleo", "zz-dan")
	for _, one := range f.letters[1:] {
		all := fmt.Sprintf("%+v", one)
		if !strings.Contains(all, newest.Changed) || strings.Contains(all, soon.Format("2006-01-02")) {
			t.Errorf("LCH-R5 %s is told of another version than the newest: %.400s", one.to, all)
		}
	}
}

// TestACompanyThatWentIsNothingToTell, nor is another order of them; and one more after that is told by itself.
func TestACompanyThatWentIsNothingToTell(t *testing.T) { // LCH-R3, E22
	t.Parallel()
	f := ofTexts(t, 1)
	for what, now := range map[string][]legal.Helper{"one went": usual[:1], "in another order": {usual[1], usual[0]}} {
		f.helpers = now
		r := f.starts(setup{})
		r.looks()
		r.stops()
		f.toldThese(what)
	}
	f.helpers = append(slices.Clip(usual), added)
	r := f.starts(setup{})
	r.looks()
	r.stops()
	more := legal.Helper{Name: "zz-Bank", Place: "Fifthland", For: "money"}
	f.helpers = append(f.helpers, more)
	r = f.starts(setup{})
	r.looks()
	f.toldThese("two, one after the other", "zz-ada", "zz-ada", "zz-ben", "zz-ben")
	for n, one := range f.letters {
		all := fmt.Sprintf("%+v", one.Letter)
		if strings.Contains(all, added.Name) != (n < 2) || strings.Contains(all, more.Name) != (n >= 2) {
			t.Errorf("LCH-R3 email %d names another company than the new one: %.300s", n+1, all)
		}
	}
}

// TestATextIsForThoseOfAPlan, and whoever has it isn't sent the same one again, by the same command or a wider one.
func TestATextIsForThoseOfAPlan(t *testing.T) { // LCH-R3
	t.Parallel()
	f := ofTexts(t, 2)
	f.joins(1, "zz-eve", service.Owner)
	f.allAccept()
	f.by(func(m *service.Main) error { return m.PutOnPlan(f.ids[1], "first") })
	// Ada owns both, Ben the first, and Eve the second.
	if people, already := f.tellsAll("zz-Fewer", "zz-words", "first"); people != 2 || already {
		t.Errorf("LCH-R3 for those on the first plan it is for %d, already %v; want 2", people, already)
	}
	r := f.starts(setup{})
	r.looks()
	f.toldThese("those on the plan", "zz-ada", "zz-eve")
	if _, already := f.tellsAll("zz-Fewer", "zz-words", "first"); !already {
		t.Error("LCH-R3 the same text again isn't known")
	}
	r.looks()
	f.toldThese("by the same command again", "zz-ada", "zz-eve")
	f.tellsAll("zz-Fewer", "zz-words", "")
	r.looks()
	f.toldThese("by the same text for all", "zz-ada", "zz-ben", "zz-eve")
	if people, already := f.tellsAll("zz-Fewer", "zz-other words", ""); people != 3 || already {
		t.Errorf("LCH-R3 another text is for %d, already %v; want 3", people, already)
	}
	r.looks()
	f.toldThese("by another text", "zz-ada", "zz-ada", "zz-ben", "zz-ben", "zz-eve", "zz-eve")
}

// TestTheMinuteAndTheNightTellNobodyTwice, though both are at it at the same moment: whom one is writing to, the other
// leaves out.
func TestTheMinuteAndTheNightTellNobodyTwice(t *testing.T) { // LCH-R5, LCH-R3
	t.Parallel()
	for what, one := range theMany {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			f := ofTexts(t, 1)
			one.happens(f)
			// The first email is under way until the other of the two sends one.
			var emails atomic.Int32
			other := make(chan struct{})
			f.answers(func(line string) error {
				if !strings.HasPrefix(line, "owner ") {
					return nil
				}
				switch emails.Add(1) {
				case 1:
					select {
					case <-other:
					case <-time.After(support.Hangs):
						t.Error("LCH-R5 the minute and the night were not at it at once, so this tests nothing")
					}
				case 2:
					close(other)
				}
				return nil
			})
			r := f.starts(setup{})
			r.LookAtChanges(context.Background())
			r.Round(context.Background())
			r.settled()
			f.toldThese("by the minute and the night at once", one.to...)
		})
	}
}

// TestWhatWaitsIsLetInWhileManyAreTold: thousands of emails take hours, and a mail server may say nothing at all. What the
// service does each minute and each night goes on beside them.
func TestWhatWaitsIsLetInWhileManyAreTold(t *testing.T) { // LCH-R5, ORG-AC30
	t.Parallel()
	for when, does := range map[string]func(r *running){
		"each minute": func(r *running) { r.LookAtChanges(context.Background()) },
		"at night":    func(r *running) { r.Round(context.Background()) },
	} {
		t.Run(when, func(t *testing.T) {
			t.Parallel()
			f := ofTexts(t, 1)
			f.comes(0, 9, night.Add(-day), some(1, 10)...) // the last one waits
			f.texts = theTexts(soon, before)
			// Only the emails to many hang. A night waits for the others at its end, such as the one of the limit that this
			// organization is at (TestAMailServerThatHangsHoldsUpNobody).
			hangs, told := make(chan struct{}), make(chan struct{})
			let, begins := sync.OnceFunc(func() { close(hangs) }), sync.OnceFunc(func() { close(told) })
			f.answers(func(line string) error {
				if strings.HasPrefix(line, "owner ") && strings.Contains(line, "terms") {
					begins()
					<-hangs
				}
				return nil
			})
			r := f.starts(setup{})
			var all sync.WaitGroup
			defer func() { let(); all.Wait(); r.settled() }()
			all.Go(func() { does(r) })
			select {
			case <-told:
			case <-time.After(support.Hangs):
				t.Fatalf("LCH-R5 %s: after %v nobody is told of the new terms", when, support.Hangs)
			}
			f.allows(0, 100)
			ended := make(chan struct{})
			go func() { all.Wait(); does(r); close(ended) }()
			select {
			case <-ended:
			case <-time.After(support.Hangs):
				t.Fatalf("LCH-R5 %s: after %v the service still waits for the emails", when, support.Hangs)
			}
			if in := f.list(0, "SELECT count(*) FROM submissions WHERE is_held = 0"); in != "10" {
				t.Errorf("LCH-R5 %s: of 10 messages %s are in, while many are told", when, in)
			}
		})
	}
}

// TestTheLogNamesNobodyWhoIsToldOfNewTerms, but by their id, with why it was refused.
func TestTheLogNamesNobodyWhoIsToldOfNewTerms(t *testing.T) { // LCH-R5
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	f := ofTexts(t, 1)
	f.texts = theTexts(soon, before)
	f.refuses("zz-ben")
	ben := f.account("zz-ben")
	r := f.starts(setup{})
	said := ownprocess.Logged(r.looks)
	if !strings.Contains(said, ben.ID) || !strings.Contains(said, "550 5.1.1") {
		t.Errorf("LCH-R5 one was refused, and the log says %q; want the person by id, and why", said)
	}
	if strings.Contains(said, "@") {
		t.Errorf("LCH-R5 the log has an address: %q", said)
	}
}

// TestTheEmailAboutPrivacySaysWhatChanges, from which day, and where it is read. Nobody has to agree to it.
func TestTheEmailAboutPrivacySaysWhatChanges(t *testing.T) { // LCH-R5, E5
	t.Parallel()
	f := ofTexts(t, 1)
	f.texts = theTexts(before, soon)
	r := f.starts(setup{})
	r.looks()
	if len(f.letters) == 0 {
		t.Fatal("LCH-R5 nobody is told that the page about privacy changes")
	}
	all := fmt.Sprintf("%+v %+v", f.letters[0], f.letters[0].Button) // where it leads stands behind an address of its own
	for _, words := range []string{f.texts[1].Changed, date.WithYear(soon), "/privacy"} {
		if !strings.Contains(all, words) {
			t.Errorf("LCH-R5 the email about privacy has no %q: %.600s", words, all)
		}
	}
	if strings.Contains(strings.ToLower(all), "accept") || strings.Contains(all, "zz-text Terms") {
		t.Errorf("E5 the email about privacy asks to accept something: %.600s", all)
	}
}

// aCrowd is a service with so many more people, who all accepted the terms of before.
func aCrowd(t *testing.T, many int) (f *folder, names []string) {
	t.Helper()
	f = ofTexts(t, 1)
	from := f.account("zz-ada").ID
	numbers := fmt.Sprintf("WITH RECURSIVE one(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM one WHERE n < %d) ", many)
	f.sql(-1, "BEGIN",
		"INSERT INTO terms_accepted (user_id, version, accepted_at) "+numbers+"SELECT printf('many-%05d', n), version, accepted_at FROM terms_accepted, one WHERE user_id = '"+from+"'",
		"INSERT INTO users (id, username, password, is_default_password) "+numbers+"SELECT printf('many-%05d', n), printf('many-%05d@people.example', n), password, 0 FROM users, one WHERE id = '"+from+"'",
		"COMMIT")
	names = []string{"zz-ada", "zz-ben", "zz-cleo", "zz-dan"}
	for n := range many {
		names = append(names, fmt.Sprintf("many-%05d", n+1))
	}
	return f, names
}

// manyAreTold stops the program in the middle, as a new version of it does, and has the next one go on.
func manyAreTold(t *testing.T, many int) {
	f, names := aCrowd(t, many)
	f.texts = theTexts(soon, before)
	r := f.starts(setup{})
	sent := 0
	f.answersInTurn(func(string) error {
		if sent++; sent == many/3 {
			r.work.Stop()
		}
		return nil
	})
	r.looks()
	r.stops()
	first := len(f.addresses())
	if first < many/3 || first >= many {
		t.Fatalf("LCH-R5 %d of %d were told before the stop, so nothing is left for after it", first, many)
	}
	f.answers(nil)
	r = f.starts(setup{})
	const looks = 100 // one each 45 seconds: a little more than an hour
	for n := 0; n < looks && len(f.addresses()) < len(names); n++ {
		r.looks()
		r.later(r.now().Add(45 * time.Second))
	}
	f.toldThese(fmt.Sprintf("of %d, after a stop,", many), names...)
	r.looks()
	r.nights(1)
	f.toldThese(fmt.Sprintf("of %d, a night later,", many), names...)
}

func TestManyAreToldThoughItStopsInBetween(t *testing.T) { t.Parallel(); manyAreTold(t, 60) } // LCH-R5, E5

// TestSlow_FiveThousandAreToldThoughItStopsInBetween is the size that the service is made for.
func TestSlow_FiveThousandAreToldThoughItStopsInBetween(t *testing.T) { // LCH-R5, E5
	t.Parallel()
	manyAreTold(t, 5000)
}
