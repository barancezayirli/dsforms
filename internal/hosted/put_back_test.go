package hosted_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The whole service is put back from a copy, as docs/hosted.md says it is done, and with the statements that stand there. Of each
// suspension since the copy the service then knows what it did and when, and nobody's payment goes back for it. The drivers
// are in look_test.go and suspended_money_test.go.

var (
	itsPart  = regexp.MustCompile(`(?s)\n### Putting the whole service back\n(.*?)(?:\n##|\z)`)
	itsBlock = regexp.MustCompile(`(?s)sqlite3 "\$HOSTED_DIR/service\.db" <<'SQL'\n(.*?)\n *SQL\n`)
)

// theGuides are the statements of the guide, for a folder that was moved away.
func theGuides(t testing.TB, moved string) string {
	t.Helper()
	guide, err := os.ReadFile("../../docs/hosted.md")
	if err != nil {
		t.Fatal(err)
	}
	part := itsPart.FindSubmatch(guide)
	if part == nil {
		t.Fatal("LCH-R14 docs/hosted.md has no part Putting the whole service back")
	}
	blocks := itsBlock.FindAllSubmatch(part[1], -1)
	if len(blocks) != 1 {
		t.Fatalf("LCH-R14 that part has %d blocks for sqlite3, want one", len(blocks))
	}
	const itsPath = "/path/to/the/moved/folder"
	statements := string(blocks[0][1])
	if n := strings.Count(statements, itsPath); n != 1 {
		t.Fatalf("LCH-R14 they name the moved folder %d times, want once", n)
	}
	var out []string
	for _, line := range strings.Split(statements, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), ".") { // that is for the program sqlite3 alone
			out = append(out, line)
		}
	}
	return strings.Replace(strings.Join(out, "\n"), itsPath, moved, 1)
}

// copiesAll ends the program, takes a copy of the whole folder and starts again. putBack moves the folder away that there is by
// then, puts the copy in its place, runs the statements of the guide so many times, and starts.
func (s *shop) copiesAll(r *running) (again *running, putBack func(r *running, times int) *running) {
	s.t.Helper()
	closes := func(r *running) {
		s.t.Helper()
		r.stops()
		if s.aside != nil {
			s.must(s.aside.Close())
			s.aside = nil
		}
	}
	closes(r)
	kept := filepath.Join(s.t.TempDir(), "copy")
	s.must(os.CopyFS(kept, os.DirFS(s.dir)))
	return s.opens(), func(r *running, times int) *running {
		s.t.Helper()
		closes(r)
		moved := filepath.Join(s.t.TempDir(), "moved")
		s.must(os.Rename(s.dir, moved))
		s.must(os.CopyFS(s.dir, os.DirFS(kept)))
		for range times {
			s.takesOver(moved)
		}
		return s.opens()
	}
}

// takesOver runs the statements once, on one connection, as sqlite3 does.
func (s *shop) takesOver(moved string) {
	s.t.Helper()
	db, err := support.Open(s.file(-1))
	s.must(err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(theGuides(s.t, moved)); err != nil {
		s.t.Fatalf("LCH-R14 the statements of the guide: %v", err)
	}
}

// deedsHere is how organization n stands, and what the log says of it, in its order.
func (s *shop) deedsHere(n int) string {
	s.t.Helper()
	is, err := s.reading().Suspended(s.ids[n])
	s.must(err)
	stands := "open"
	if !is.At.IsZero() {
		stands = "closed, " + is.Why
	}
	return stands + "; " + strings.Join(s.logged(n), ", ")
}

// afterIt is all that a test looks at once the service goes on: how organization 0 stands, what Stripe has of it and of the
// other one, and what was sent since the start.
func (s *shop) afterIt(customers, subscriptions []string, deeds, toRunner int) string {
	s.t.Helper()
	return fmt.Sprintf("%s | paused %v | %s | the other %s, paused %v | owners are told %q, whoever runs it %d times", s.deedsHere(0), s.isPausedThere(subscriptions[0]),
		s.money(customers[0]), s.money(customers[1]), s.isPausedThere(subscriptions[1]), s.ofDeeds()[deeds:], len(s.written())-toRunner)
}

// TestTheServiceIsPutBackAsTheGuideSays, over what was suspended and opened since the copy. Each case comes out otherwise where the
// statements of the guide are not run, and just so where they are run twice.
func TestTheServiceIsPutBackAsTheGuideSays(t *testing.T) { // LCH-R14, LCH-R13, design E8
	t.Parallel()
	const (
		closed, open  = "closed, " + itsReason + "; ", "open; "
		stops, starts = "suspend done, stop charges done", "restore done, charge again done"
		quiet         = "the other 3 taken, 0 back, paused false | owners are told [], whoever runs it 0 times"
		away          = 2 * day // after the copy the first deed
	)
	suspended := func(s *shop, r *running) { s.suspends(0); r.turn() }
	opened := func(s *shop, r *running) { s.restores(0); r.turn() }
	nothing := func(*shop, *running) {}
	for name, one := range map[string]struct {
		before, soon, later func(s *shop, r *running) // the copy, in March after it, and on 10 April
		want                string                    // on 1 May
	}{
		"opened, and paid for since": {suspended, opened, nothing,
			open + stops + ", " + starts + " | paused false | 3 taken, 0 back | " + quiet},
		"suspended": {nothing, suspended, nothing,
			closed + stops + " | paused true | 1 taken, 0 back | " + quiet},
		"suspended, and opened again": {nothing, suspended, opened,
			open + stops + ", " + starts + " | paused false | 2 taken, 0 back | " + quiet},
		"opened, paid for and suspended again": {suspended, opened, suspended,
			closed + stops + ", " + starts + ", " + stops + " | paused true | 2 taken, 0 back | " + quiet},
	} {
		for times, what := range []string{"without them", "as it says", "twice"} {
			t.Run(name+", "+what, func(t *testing.T) {
				t.Parallel()
				s, r, customers, subscriptions := bothPay(t)
				one.before(s, r)
				r, putBack := s.copiesAll(r)
				s.at(march.Add(away))
				one.soon(s, r)
				s.leapsTo(r, aprilThe(10, 12, 0))
				one.later(s, r)
				s.at(aprilThe(12, 12, 0))
				deeds, toRunner := len(s.ofDeeds()), len(s.written())
				if deeds == 0 {
					t.Fatal("nobody was told of a deed, so this tests nothing of a second email")
				}
				r = putBack(r, times)
				r.turn()
				s.goesOnTo(r, aprilThe(14, 12, 0))
				s.leapsTo(r, mayFirst)
				got := s.afterIt(customers, subscriptions, deeds, toRunner)
				if times == 0 && got == one.want {
					t.Errorf("without the statements it comes out the same, so this tests nothing of them: %s", got)
				}
				if times > 0 && got != one.want {
					t.Errorf("LCH-R14 put back, there is\n%s, want\n%s", got, one.want)
				}
			})
		}
	}
}

// TestADeletedOrganizationThatACopyBringsBackStandsAsItsLinesSay: it is there again, as the guide says, and open or closed as it was
// when it was deleted. Nothing is taken or given back for that, and nobody is told. Of an open one its owner can buy a plan
// again, which stays. A closed one has no page to buy on (TestAPageOfASuspendedOrganizationWithoutAReason).
func TestADeletedOrganizationThatACopyBringsBackStandsAsItsLinesSay(t *testing.T) { // LCH-R14, PAY-AC37
	t.Parallel()
	const stops, starts = "suspend done, stop charges done", "restore done, charge again done"
	for how, one := range map[string]struct {
		before, suspended, opened bool // before the copy, or after it
		want                      string
	}{
		"never suspended":                   {want: "open; "},
		"suspended before the copy":         {before: true, want: "closed, " + itsReason + "; " + stops},
		"suspended since":                   {suspended: true, want: "closed, ; " + stops}, // the copy has no reason
		"suspended and opened since":        {suspended: true, opened: true, want: "open; " + stops + ", " + starts},
		"suspended before, opened since":    {before: true, opened: true, want: "open; " + stops + ", " + starts},
		"suspended before, and again since": {before: true, opened: true, suspended: true, want: "closed, " + itsReason + "; " + stops + ", " + starts + ", " + stops},
	} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			s, r, customers, subscriptions := bothPay(t)
			does := func(it func(int)) {
				s.at(s.now().Add(time.Hour))
				it(0)
				r.turn()
			}
			if one.before {
				does(s.suspends)
			}
			r, putBack := s.copiesAll(r)
			s.at(march.Add(2 * day))
			if one.before && one.opened {
				does(s.restores)
			}
			if one.suspended {
				does(s.suspends)
			}
			if !one.before && one.opened {
				does(s.restores)
			}
			open := strings.HasPrefix(one.want, "open")
			if open { // it can only be deleted once it is cancelled
				s.cancels(subscriptions[0])
				s.hears(r)
				r.turn()
			}
			s.must(r.deletes(0))
			r.settled()
			r.turn()
			r.nobodyFinds("deleted", 0)
			deeds, toRunner := len(s.ofDeeds()), len(s.written())
			r = putBack(r, 1)
			r.turn()
			s.is("LCH-R14 it is", s.deedsHere(0), one.want)
			shut, err := hosted.IsSuspended(s.reading(), s.ids[0])
			s.must(err)
			if shut == open {
				t.Errorf("LCH-R14 its pages are closed: %v, want %v", shut, !open)
			}
			s.goesOnTo(r, march.Add(5*day))
			is, money := "canceled", "1 taken, 0 back"
			if open {
				s.is("before anything is bought there are", s.money(customers[0]), money)
				s.buysAgain(0, customers[0], "small")
				s.hears(r)
				r.turn()
				is, money = "canceled active", "2 taken, 0 back"
				s.is("LCH-R14 with a plan that was bought again it has", s.gets(0), onSmall)
				s.is("LCH-R14 with it there are", s.money(customers[0]), money)
				money = "4 taken, 0 back" // and on two times a 1st
			}
			s.goesOnTo(r, aprilFirst)
			s.leapsTo(r, mayFirst)
			s.is("PAY-AC37 what it paid is", s.ofThem(0), is)
			s.is("LCH-R14 of it there are", s.money(customers[0]), money)
			s.is("LCH-R14 of the other there are", s.money(customers[1]), "3 taken, 0 back")
			s.is("LCH-R14 on 1 May it is", s.deedsHere(0), one.want)
			if told := s.ofDeeds()[deeds:]; len(told) > 0 || len(s.written()) != toRunner {
				t.Errorf("LCH-R14 its owners are told %q, and whoever runs the service %q", told, s.written()[toRunner:])
			}
		})
	}
}

// TestTheLogMayNameAnOrganizationThatNobodyHas: one that was made since the copy. The nights go by without an error, and nobody
// is told of it. The log is only added to, as before.
func TestTheLogMayNameAnOrganizationThatNobodyHas(t *testing.T) { // LCH-R13, LCH-R14
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	s, r, customers, subscriptions := bothPay(t)
	r, putBack := s.copiesAll(r)
	s.by(func(m *service.Main) error {
		made, err := m.CreateOrganization("Third", s.ada)
		s.ids = append(s.ids, made.ID)
		return err
	})
	s.suspends(2)
	r.turn()
	s.restores(2)
	s.suspends(2)
	r.turn()
	deeds, toRunner := len(s.ofDeeds()), len(s.written())
	s.at(march.Add(2 * day))
	r = putBack(r, 1)
	s.is("what the log says of it", strings.Join(s.logged(2)[:1], ""), "suspend done") // or this tests nothing
	said := ownprocess.Logged(func() { r.turn(); s.goesOnTo(r, march.Add(6*day)) })
	nights := 0
	for line := range strings.Lines(said) {
		if strings.Contains(line, "night: organizations 2, failed 0,") {
			nights++
		} else if strings.TrimSpace(line) != "" {
			t.Errorf("LCH-R13 the program says %q", line)
		}
	}
	if nights < 3 {
		t.Errorf("there were %d nights, so this tests nothing: %s", nights, said)
	}
	s.is("LCH-R14 there is", s.afterIt(customers, subscriptions, deeds, toRunner),
		"open;  | paused false | 1 taken, 0 back | the other 1 taken, 0 back, paused false | owners are told [], whoever runs it 0 times")
	for _, change := range []string{"UPDATE service_log SET did = 'zz'", "DELETE FROM service_log"} {
		err := func() error {
			db, err := support.Open(s.file(-1))
			s.must(err)
			defer db.Close()
			_, err = db.Exec(change)
			return err
		}()
		if err == nil || !strings.Contains(err.Error(), service.ErrLogStays.Error()) {
			t.Errorf("LCH-R13 after it was put back %q is answered %v, want that %v", change, err, service.ErrLogStays)
		}
	}
}
