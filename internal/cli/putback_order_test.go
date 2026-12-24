package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
)

// In which order a restore does what it does, and what is left when it ends in the middle: the
// rows first, and for them nobody but this organization waits. Then the turn of the main
// database, the addresses, and the end of both, the organization's first.

// written is how many bytes a restore has written so far, apart from the database it goes into,
// which SQLite brings up to date when the write is over.
func (s *story) written() (bytes int64) {
	s.t.Helper()
	for _, folder := range []string{filepath.Dir(s.file(s.box)), s.backups} {
		s.must(filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && path != s.file(s.box) && !strings.HasSuffix(path, "-shm") {
				var info fs.FileInfo
				if info, err = d.Info(); err == nil {
					bytes += info.Size()
				}
			}
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}))
	}
	return bytes
}

// TestNobodyElseWaitsWhileTheRowsAreWritten: a large organization takes minutes, and everybody
// signs in, and every other organization works, in the main database. The turn of that one, once
// it is taken, is kept to the end, so whoever has it at one row had it at all before.
func TestNobodyElseWaitsWhileTheRowsAreWritten(t *testing.T) { // ORG-AC31, ORG-AC30
	for name, lost := range map[string]bool{"into its database": false, "for one whose database is gone": true} {
		t.Run(name, func(t *testing.T) {
			s := newStory(t)
			// Sign-ups with 4 MB, which is more than SQLite keeps in its memory until the end. No
			// word of them is searched for, which is most of the time that a message takes.
			const many = 2000
			given := inside(t, s.given, s.box+".db")
			s.does(given, fmt.Sprintf(`WITH RECURSIVE n(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM n WHERE n < %d)
				INSERT INTO waitlist_entries (id, waitlist_id, email, data) SELECT 'e-many' || n, 'w-stays', n || '@people.example', printf('%%.2000c', 'z') FROM n`, many))
			if lost {
				s.lose()
			}
			orgs, work := filepath.Dir(s.file(s.box)), os.Getenv("TMPDIR")
			people, others, copies := 0, 0, 0
			var atARow, atTheEnd int64 // what was written by then
			held := func(when string) bool {
				err := turnAt(t, s.main())
				if err != nil {
					t.Errorf("ORG-AC31 %s nobody else can write to the main database: %v", when, err)
				}
				return err != nil
			}
			var out, errOut string
			var code int
			last := ""
			moments{
				open: func(path string) error { // of the copies, once they are written
					if strings.HasPrefix(path, s.backups) || strings.HasPrefix(path, work) {
						copies++
						held("as " + path + " is opened")
					}
					return nil
				},
				row: func(path, table string) {
					if filepath.Dir(path) != orgs || table == "tally" { // the counts are of the main database
						return
					}
					if table == "waitlist_entries" {
						people++
					}
					if t.Failed() || table == last && people%500 != 0 || strings.HasPrefix(table, "submissions_") { // those of the search
						return
					}
					last, atARow = table, s.written()
					if held(fmt.Sprintf("at a row of %s, after %d sign-ups,", table, people)) || others == 5 {
						return
					}
					others++
					_, err := s.CreateSession(s.mia, time.Hour)
					s.must(err)
					s.adds(s.acme, service.AForm, fmt.Sprint("f-theirs", others))
					s.must(s.MailDue(s.pub, later))
				},
				commit: func(path string) bool {
					if path == s.main() {
						atTheEnd = s.written()
					}
					return false
				},
			}.during(func() { out, errOut, code = run("org", "restore", s.box, s.given) })
			if code != 0 {
				t.Fatalf("ORG-AC31 it ended with %d, %q and %q", code, out, errOut)
			}
			if n := s.says(s.file(s.box), "SELECT count(*) FROM waitlist_entries WHERE id LIKE 'e-many%'"); n != fmt.Sprint(many) {
				t.Errorf("ORG-AC31 %s of %d sign-ups are back", n, many)
			}
			if people < many || others < 5 || copies == 0 {
				t.Errorf("%d sign-ups were seen as they were written, others wrote %d times, and %d copies were opened: this tests little", people, others, copies)
			}
			// What SQLite still has in its memory it writes at the end: 2 MB.
			if atARow < 4<<20 || atTheEnd-atARow > atTheEnd/4 {
				t.Errorf("ORG-AC31 at the last row %d KB were written, and %d KB when the main database was: nobody else writes there meanwhile", atARow>>10, atTheEnd>>10)
			}
		})
	}
}

// TestAnAddressThatCanNotBeNotedRefusesTheWholeRestore: whatever the reason is, nothing is
// changed. In place without its addresses, no run of the command could ever finish it.
func TestAnAddressThatCanNotBeNotedRefusesTheWholeRestore(t *testing.T) { // ORG-AC31, ORG-AC10
	const none = "of a form without an id"
	for name, takes := range map[string]string{
		"of a form that comes":        "id NOT IN ('', 'f-lost')",
		"of a waitlist that was gone": "id NOT IN ('', 'w-back')",
		"of a form that goes":         "id <> '' AND (id <> 'f-new' OR gone = 0)",
		none:                          "",
	} {
		for _, lost := range []bool{false, true} {
			if lost && name == "of a form that goes" {
				continue // what was made since is in no file
			}
			t.Run(fmt.Sprintf("%s, and its database is gone: %v", name, lost), func(t *testing.T) {
				s := newStory(t)
				if lost {
					s.lose()
				}
				if name == none {
					s.puts(inside(t, s.given, s.box+".db"), "forms", record{"id": "", "name": "zz"})
				} else {
					s.takesAddresses("id <> ''", takes)
				}
				names := s.orgsFolder()
				s.failsToPutBack(s.given, "")
				if now := s.orgsFolder(); len(now) != len(names) || s.noted() {
					t.Errorf("ORG-AC31 the folder of the organizations has %q, and had %q; it is noted as cut off: %v", now, names, s.noted())
				}
				// Nothing was changed, so what the next one does is the same for all.
				if name != "of a form that comes" {
					return
				}
				s.takesAddresses(takes, "id <> ''")
				if lost {
					s.isPutBackLost(names)
				} else {
					s.isPutBack("once they can be noted")
				}
			})
		}
	}
}

// takesAddresses changes the rule by which the main database takes an address.
func (s *story) takesAddresses(from, to string) {
	s.t.Helper()
	quoted := func(rule string) string { return "CHECK (" + strings.ReplaceAll(rule, "'", "''") + ")" }
	s.does(s.main(), "PRAGMA writable_schema = ON; UPDATE sqlite_master SET sql = replace(sql, '"+quoted(from)+"', '"+quoted(to)+"') WHERE name = 'addresses'; PRAGMA writable_schema = RESET")
	if is := s.says(s.main(), "SELECT sql FROM sqlite_master WHERE name = 'addresses'"); !strings.Contains(is, "CHECK ("+to+")") {
		s.t.Fatalf("the rule is not in %s", is)
	}
}

// endsInPlace is a restore whose copy is in place, and of which the main database's part was
// not made: the last write to it is refused.
func (s *story) endsInPlace(lost bool) (errOut string) {
	s.t.Helper()
	copies, refused, code := len(s.inBackups()), 0, 0
	refusesCommits(func(path string) bool {
		if path != s.main() {
			return false
		}
		if _, err := os.Lstat(s.file(s.box)); lost && err != nil || !lost && len(s.inBackups()) == copies {
			return false
		}
		refused++
		return true
	}, func() { _, errOut, code = run("org", "restore", s.box, s.given) })
	if refused == 0 || code != 1 || !strings.Contains(errOut, "in place") || !strings.Contains(errOut, "same command again") || !s.noted() {
		s.t.Fatalf("ORG-AC31 with %d writes to the main database refused it ended with %d and %q, and is noted: %v", refused, code, errOut, s.noted())
	}
	return errOut
}

// TestARestoreThatIsInPlaceIsFinishedAndNotMadeAgain: what came in between stays, whatever copy
// is given. It ends there, says so, and names the copy of what was replaced, as the first run
// did. The same command once more puts the copy back a second time.
func TestARestoreThatIsInPlaceIsFinishedAndNotMadeAgain(t *testing.T) { // ORG-AC31
	for name, tc := range map[string]struct{ lost, another bool }{
		"":                               {},
		"and another copy is given":      {another: true},
		"and there had been no database": {lost: true},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStory(t)
			given := s.given
			if tc.another {
				s.at(later.Add(-time.Minute))
				given = s.copies() // of what was there before
				s.at(later)
			}
			if tc.lost {
				s.lose()
			}
			errOut := s.endsInPlace(tc.lost)
			keeps := ""
			if !tc.lost {
				keeps = s.kepts(errOut)
				if diff := differs(s.since, content(s.kept(keeps))); diff != "" {
					t.Errorf("ORG-AC31 the copy it names is not of what was there:\n%s", diff)
				}
			}
			between := record{"id": "m-between", "form_id": "f-stays", "data": `{"message":"zz-between"}`}
			s.puts(s.file(s.box), "submissions", between)
			copies := s.inBackups()
			s.at(later.Add(time.Minute))
			s.saysItIsFinished(works(t, "org", "restore", s.box, given), keeps)
			is := s.kept(s.file(s.box))
			is.where(t, "submissions", "m-between")
			if tc.lost {
				is = uncounted(is)
			}
			months := monthsNow
			if tc.lost {
				months = nil
			}
			if diff := isBack(s.was, without(is, "m-between"), months); diff != "" {
				t.Errorf("ORG-AC31 finished, Boxworks is not what the first copy has:\n%s", diff)
			}
			if got := s.addresses(); lostAddresses(got) != lostAddresses(addressesThen) || !tc.lost && got != addressesThen {
				t.Errorf("ORG-AC31 finished, its addresses are %s, want %s", got, addressesThen)
			}
			if got := s.inBackups(); len(got) != len(copies) {
				t.Errorf("ORG-AC31 finished, there are the copies %q, and before %q", got, copies)
			}

			s.at(later.Add(2 * time.Minute))
			said := works(t, "org", "restore", s.box, s.given)
			if strings.Contains(said, "cut off") || !strings.Contains(said, "Put back organization") {
				t.Errorf("ORG-AC31 run once more it says %q, want that it put it back", said)
			}
			if there := s.says(s.file(s.box), "SELECT id FROM submissions WHERE id = 'm-between'"); there != "" {
				t.Error("ORG-AC31 run once more it put nothing back")
			}
			s.kept(s.kepts(said)).where(t, "submissions", "m-between")
		})
	}
}

// TestASecondRestoreThatIsNotMade: that an earlier one was made is not taken for this one's.
func TestASecondRestoreThatIsNotMade(t *testing.T) { // ORG-AC31
	s := newStory(t)
	s.putsBack(s.given)
	s.puts(s.file(s.box), "submissions", record{"id": "m-after", "form_id": "f-stays", "data": "{}"})
	s.at(later.Add(time.Hour))
	before, copies := s.everything(), s.inBackups()
	var errOut string
	var code int
	refusesCommits(func(path string) bool { return path == s.file(s.box) && len(s.inBackups()) > len(copies) },
		func() { _, errOut, code = run("org", "restore", s.box, s.given) })
	if code != 1 || !strings.Contains(errOut, "nothing was changed") || strings.Contains(errOut, "in place") {
		t.Errorf("ORG-AC31 a second one whose write is refused ended with %d and %q", code, errOut)
	}
	if diff := s.changedSince(before); diff != "" || len(s.inBackups()) != len(copies) || s.noted() {
		t.Errorf("ORG-AC31 it leaves %q, is noted: %v, and changed:\n%s", s.inBackups(), s.noted(), diff)
	}
}

// cutsOff is a restore that is killed once it is noted, before anything is changed.
func (s *story) cutsOff() {
	s.t.Helper()
	p := beginsTo(s.t, point{there: cutPath(s.dir, s.box)}, "org", "restore", s.box, s.given)
	p.arrives()
	p.kill()
	if !s.noted() {
		s.t.Fatal("it ended before it was noted")
	}
}

// TestTheNoteOfARestoreThatWasCutOff is the service's account's alone; it is never written over in
// its place, where a program that is stopped would leave a half; and it stays until a restore is
// made, also when the next one fails.
func TestTheNoteOfARestoreThatWasCutOff(t *testing.T) { // ORG-AC31
	s := newStory(t)
	s.cutsOff()
	note := cutPath(s.dir, s.box)
	info, err := os.Lstat(note)
	s.must(err)
	if info.Mode() != 0o600 {
		t.Errorf("L1 the note has the rights %v, want -rw-------", info.Mode())
	}
	was, err := os.ReadFile(note)
	s.must(err)
	other := filepath.Join(t.TempDir(), "same file")
	s.must(os.Link(note, other))
	copies := len(s.inBackups())
	errOut, is := "", ""
	refusesCommits(func(path string) bool {
		if path != s.file(s.box) || len(s.inBackups()) == copies {
			return false
		}
		content, err := os.ReadFile(other) // while the next one has a note of its own
		is = string(content)
		if err != nil {
			t.Error(err)
		}
		return true
	}, func() { _, errOut, _ = run("org", "restore", s.box, s.given) })
	if !strings.Contains(errOut, "nothing was changed") || !s.noted() {
		t.Errorf("ORG-AC31 the next one, which fails, says %q, and the note of the first is there: %v", errOut, s.noted())
	}
	if is != string(was) {
		t.Errorf("ORG-AC31 the note was written over in its place: %q, and was %q", is, was)
	}
	if said := s.isPutBack("after a cut off one and a failed one"); !strings.Contains(said, "cut off") || !strings.Contains(said, "nothing was changed") {
		t.Errorf("ORG-AC31 it says %q, and not that one was cut off", said)
	}
	if s.noted() {
		t.Error("ORG-AC31 it was put back, and is still noted as cut off")
	}
}

// TestARestoreThatCanNotBeNoted is not made, at whatever moment the note can't be written: put
// there without one, and stopped before its end, nobody would know that something is left to do.
func TestARestoreThatCanNotBeNoted(t *testing.T) { // ORG-AC31
	for name, once := range map[string]bool{"from the start": false, "once what is there is copied": true} {
		t.Run(name, func(t *testing.T) {
			s := newStory(t)
			next := cutPath(s.dir, s.box) + ".next" // it is written there first
			block := func() { s.must(os.MkdirAll(filepath.Join(next, "zz"), 0o700)) }
			real := rename
			t.Cleanup(func() { rename = real })
			if once {
				rename = func(from, to string) error { defer block(); return real(from, to) }
			} else {
				block()
			}
			copies := len(s.inBackups())
			var out, errOut string
			var code int
			refusesCommits(func(path string) bool { return path == s.main() && len(s.inBackups()) > copies },
				func() { out, errOut, code = run("org", "restore", s.box, s.given) })
			rename = real
			s.must(os.RemoveAll(next))
			s.failed("without a note", out, errOut, code)
			put := s.state("without a note", s.kept(s.file(s.box)))
			if put && !once {
				t.Error("ORG-AC31 what can't be noted is made")
			}
			if said := s.isPutBack("once it can be noted"); put {
				s.saysItIsFinished(said, s.kepts(said))
			}
		})
	}
}

// TestOneRestoreWaitsForTheOther from its start: what is noted of one at work is not taken for
// the note of one that was cut off, nor what it has begun for a rest.
func TestOneRestoreWaitsForTheOther(t *testing.T) { // ORG-AC31
	for name, lost := range map[string]bool{"its database is there": false, "its database is gone": true} {
		t.Run(name, func(t *testing.T) {
			s := newStory(t)
			if lost {
				s.lose()
			}
			first := beginsTo(t, point{there: cutPath(s.dir, s.box)}, "org", "restore", s.box, s.given)
			first.arrives()
			// What it is given is the first that a restore opens once no other is at work.
			staged := filepath.Join(os.Getenv("TMPDIR"), "*", "staged.db")
			second := beginsTo(t, point{there: staged, in: staged}, "org", "restore", s.box, s.given)
			second.waitsOrEnds()
			if second.ended || second.says(arrived) {
				t.Error("ORG-AC31 a second one goes on while the first is at work")
			}
			first.goesOn()
			second.goesOn()
			for _, one := range []*process{first, second} {
				if out, errOut, code := one.ends(); code != 0 || strings.Contains(out, "cut off") {
					t.Errorf("ORG-AC31 one of two ended with %d, %q and %q, and none was cut off", code, out, errOut)
				}
			}
			is, months := s.kept(s.file(s.box)), monthsNow
			if lost {
				is, months = uncounted(is), nil
			}
			if diff := isBack(s.was, is, months); diff != "" {
				t.Errorf("ORG-AC31 after both Boxworks is not what the copy has:\n%s", diff)
			}
		})
	}
}
