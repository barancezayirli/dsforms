package cli

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dirstate"
)

// What "formward org restore" is given: a file that somebody may have written, or be writing.

// TestACopyWithAWrongValueIsRefused: a value that is not one of its column. SQLite keeps it, and a
// page that meets one breaks, for good. One of each kind goes the whole way here, and each state
// that is a word, which the schema itself knows; every column with every kind is asked in
// TestEveryColumnRefusesAValueThatIsNotItsOwn, where the store looks at a copy.
func TestACopyWithAWrongValueIsRefused(t *testing.T) { // ORG-AC31, E3
	o := newOffices(t)
	made := inside(t, o.copies(), o.box+".db")
	o.goesOn()
	before, copies := o.everything(), dirstate.Of(t, o.backups)
	content, err := os.ReadFile(made)
	o.must(err)
	for of, value := range map[string]string{
		"forms.spam_threshold": "'zz'", "submissions.spam_score": "1.5", "waitlist_entries.email": "x'00ff'",
		"broadcasts.created_at": "'2027-02-31 25:00:00'", "submissions.is_held": "3", "steps.waits": "2", "tags.by_agent": "'zz'", "tags.tagged_at": "'zz'",
		"freebie_files.bytes": "'zz'", "form_fields.kind": "'zz'", "filter_rules.kind": "'zz'", "filter_rules.type": "'zz'", "broadcasts.status": "'zz'", "deliveries.status": "'zz'",
	} {
		table, column, _ := strings.Cut(of, ".")
		given := filepath.Join(t.TempDir(), "given.db")
		o.must(os.WriteFile(given, content, 0o600))
		o.does(given, "PRAGMA foreign_keys = OFF; PRAGMA ignore_check_constraints = ON; UPDATE "+table+
			" SET "+column+" = "+value+" WHERE rowid = (SELECT max(rowid) FROM "+table+")")
		out, errOut, code := run("org", "restore", o.box, given)
		if code != 1 || out != "" || strings.Count(errOut, "\n") != 1 || !strings.Contains(errOut, "damaged") {
			t.Errorf("ORG-AC31 with %s in %s it ended with %d, %q and %q, want one line that it is damaged", value, of, code, out, errOut)
		}
	}
	if diff := o.changedSince(before); diff != "" || dirstate.Of(t, o.backups) != copies {
		t.Errorf("ORG-AC31 those that were refused left something in %q, and changed:\n%s", o.inBackups(), diff)
	}
	o.putsBack(made) // every right value is one
}

// TestWhatIsGivenIsOpenedOnce: it is somebody else's file, and can become another between two
// looks at it. What was looked at is what is put back, and nothing is waited for.
func TestWhatIsGivenIsOpenedOnce(t *testing.T) { // ORG-AC31
	for name, becomes := range map[string]func(s *story, path, evil string) error{
		"a link to another": func(_ *story, path, evil string) error { return os.Symlink(evil, path) },
		"a pipe":            func(_ *story, path, _ string) error { return syscall.Mkfifo(path, 0o600) },
	} {
		t.Run(name, func(t *testing.T) {
			// Once it was read whole, for certain; and as early as a look from outside sees that it was
			// opened, which on a busy computer can be after the end.
			for _, early := range []bool{false, true, true} {
				s := newStory(t)
				given := inside(t, s.given, s.box+".db")
				bytes, err := os.ReadFile(given)
				s.must(err)
				evil := filepath.Join(t.TempDir(), "evil.db")
				s.must(os.WriteFile(evil, bytes, 0o600))
				s.puts(evil, "forms", record{"id": "f-evil", "name": "zz-evil"})
				work := os.Getenv("TMPDIR")
				staged := filepath.Join(work, "*", "staged.db")
				var p *process
				if early {
					p = begins(t, "org", "restore", s.box, s.given)
					p.halts([]string{work}, func() bool { return len(namesIn(t, work)) == 0 })
					if p.ended {
						continue
					}
				} else {
					p = beginsTo(t, point{there: staged, in: staged}, "org", "restore", s.box, s.given)
					p.arrives()
				}
				s.must(os.Remove(given))
				s.must(becomes(s, given, evil))
				if early {
					p.signal(syscall.SIGCONT)
				} else {
					p.goesOn()
				}
				p.endsSoon(10 * time.Second)
				if !p.ended {
					p.kill()
					t.Fatal("ORG-AC31 it waits for a pipe that nobody writes to")
				}
				if s.says(s.file(s.box), "SELECT id FROM forms WHERE id = 'f-evil'") != "" {
					t.Fatal("ORG-AC31 what a link led to was put back, which came after the file was looked at")
				}
				out, errOut, code := p.said()
				if put := differs(s.since, content(s.kept(s.file(s.box)))) != ""; put != (code == 0) {
					t.Errorf("ORG-AC31 it was put back: %v, and it ended with %d, %q and %q", put, code, out, errOut)
				}
			}
		})
	}
}

// TestAFolderThatIsPutTogetherIsRefused: one whose databases are in a folder that a link leads
// to, and a file that is no file.
func TestAFolderThatIsPutTogetherIsRefused(t *testing.T) { // ORG-AC31
	o := newOffices(t)
	made := o.copies()
	o.goesOn()
	folder := t.TempDir()
	o.must(os.CopyFS(folder, os.DirFS(made)))
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	o.must(os.Rename(filepath.Join(folder, "orgs"), elsewhere))
	o.must(os.Symlink(elsewhere, filepath.Join(folder, "orgs")))
	o.failsToPutBack(folder, "is a link")

	// A path of a socket is short.
	short, err := os.MkdirTemp(os.Getenv(forThisRun), "s")
	o.must(err)
	socket := filepath.Join(short, "s")
	l, err := net.Listen("unix", socket)
	o.must(err)
	defer l.Close()
	o.failsToPutBack(socket, "is not a copy of an organization")
}

// TestAFaultOfTheComputerIsNotBlamedOnTheCopy: whoever is told that their only copy is damaged may
// throw it away.
func TestAFaultOfTheComputerIsNotBlamedOnTheCopy(t *testing.T) { // ORG-AC31
	s := newStory(t)
	s.must(s.Close())
	before, copies := s.everything(), s.inBackups()
	work, err := filepath.EvalSymlinks(os.Getenv("TMPDIR"))
	s.must(err)
	for n := 1; ; n++ {
		opened := 0
		var out, errOut string
		var code int
		failsToOpen(cannotRead, func(path string) bool {
			if !strings.HasPrefix(path, work) && !strings.HasPrefix(path, os.Getenv("TMPDIR")) {
				return false
			}
			opened++
			return opened == n
		}, func() { out, errOut, code = run("org", "restore", s.box, s.given) })
		if opened < n {
			if n < 4 {
				t.Fatalf("the copy that it works on was opened %d times: this does not reach it", opened)
			}
			return
		}
		when := fmt.Sprintf("with a disk that fails as the copy is opened for the time %d", n)
		if code != 1 || out != "" || !strings.Contains(errOut, "could not be read") && !strings.Contains(errOut, "nothing was changed") {
			t.Errorf("ORG-AC31 %s it ended with %d, %q and %q", when, code, out, errOut)
		}
		for _, blames := range []string{"is damaged", "is not a copy", "does not say whose", "newer version"} {
			if strings.Contains(errOut, blames) {
				t.Errorf("ORG-AC31 %s it says %q, and the copy is a sound one", when, errOut)
			}
		}
		if diff := s.changedSince(before); diff != "" || len(s.inBackups()) != len(copies) || len(namesIn(t, work)) > 0 {
			t.Fatalf("ORG-AC31 %s it leaves %q and %q, and changed:\n%s", when, s.inBackups(), namesIn(t, work), diff)
		}
	}
}

// TestARestoreThatSomebodyHoldsUp: another program was halted where nobody can begin to read a
// database of the service, and SQLite gives up after ten seconds. That is a busy database like
// any other: it is asked again, and whoever is refused is told so, in words that say what to do,
// and nothing was changed.
func TestARestoreThatSomebodyHoldsUp(t *testing.T) { // ORG-AC31
	for n := 1; ; n++ {
		s := newStory(t)
		s.must(s.Close())
		before, copies := s.everything(), s.inBackups()
		opened, of := 0, ""
		var out, errOut string
		var code int
		failsToOpen(heldUp, func(path string) bool {
			if path != s.main() && path != s.file(s.box) {
				return false
			}
			if opened++; opened == n {
				of = filepath.Base(path)
			}
			return opened == n
		}, func() { out, errOut, code = run("org", "restore", s.box, s.given) })
		if opened < n {
			if n < 4 {
				t.Fatalf("they were opened %d times: this does not reach it", opened)
			}
			return
		}
		when := fmt.Sprintf("held up as it opens %s, the time %d,", of, n)
		if strings.Contains(out+errOut, heldUp.Error()) {
			t.Errorf("ORG-AC31 %s it says %q, which tells nobody what to do", when, out+errOut)
		}
		if code == 0 {
			if diff := isBack(s.was, s.kept(s.file(s.box)), monthsNow); diff != "" {
				t.Errorf("ORG-AC31 %s it ended well, and Boxworks is not what the copy has:\n%s", when, diff)
			}
			continue
		}
		if code != 1 || !strings.Contains(errOut, "busy") || !strings.Contains(errOut, "try again") {
			t.Errorf("ORG-AC31 %s it ended with %d, %q and %q; want that the database is busy", when, code, out, errOut)
		}
		if diff := s.changedSince(before); diff != "" || !slices.Equal(s.inBackups(), copies) || s.noted() {
			t.Errorf("ORG-AC31 %s it leaves %q, is noted: %v, and changed:\n%s", when, s.inBackups(), s.noted(), diff)
		}
	}
}
