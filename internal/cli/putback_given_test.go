package cli

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dirstate"
)

// What "formward org restore" is given: a file that somebody may have written, or be writing.

// TestACopyWithAWrongValueIsRefused, whichever column it is in: a text where a number is, a
// number or bytes where a text is, a date that is none, and a state that there is not. SQLite
// keeps all of these, and a page that meets one breaks, for good. The columns are those
// of the database itself, so a new one is asked too.
func TestACopyWithAWrongValueIsRefused(t *testing.T) { // ORG-AC31, E3
	o := newOffices(t)
	made := inside(t, o.copies(), o.box+".db")
	o.goesOn()
	states := map[string]string{ // and a number or a word that is none of them
		"submissions.read": "2", "submissions.is_held": "3", "submissions.notified": "2", "submissions.unread_text": "2", "submissions.chat_notice": "3",
		"waitlist_entries.confirm_owed": "2", "filter_rules.kind": "'zz'", "filter_rules.type": "'zz'", "broadcasts.status": "'zz'", "deliveries.status": "'zz'",
	}
	before, copies := o.everything(), dirstate.Of(t, o.backups)
	taken, asked, stated := []string{}, 0, 0
	tries := func(what, table, column, value string) {
		t.Helper()
		asked++
		given := filepath.Join(t.TempDir(), "given.db")
		content, err := os.ReadFile(made)
		o.must(err)
		o.must(os.WriteFile(given, content, 0o600))
		o.does(given, "PRAGMA foreign_keys = OFF; PRAGMA ignore_check_constraints = ON; UPDATE "+table+
			" SET "+column+" = "+value+" WHERE rowid = (SELECT max(rowid) FROM "+table+")")
		out, errOut, code := run("org", "restore", o.box, given)
		if code == 0 {
			taken = append(taken, table+"."+column+" with "+what)
			return
		}
		if out != "" || strings.Count(errOut, "\n") != 1 || !strings.Contains(errOut, "damaged") {
			t.Errorf("ORG-AC31 with %s in %s.%s it says %q and %q, want one line that it is damaged", what, table, column, out, errOut)
		}
	}
	for table := range comesBack {
		for _, one := range strings.Fields(o.says(made, "SELECT name || ':' || upper(type) FROM pragma_table_info(?)", table)) {
			column, kind, _ := strings.Cut(one, ":")
			if table == "spam_signals" && column == "id" {
				continue // the number of the row itself: SQLite takes no other
			}
			switch kind {
			case "INTEGER":
				tries("a word", table, column, "'zz'")
				tries("half a number", table, column, "1.5")
				tries("bytes", table, column, "x'00ff'")
			case "TEXT":
				tries("bytes", table, column, "x'00ff'")
			case "DATETIME":
				tries("a word", table, column, "'zz'")
				tries("no such day", table, column, "'2027-02-31 25:00:00'")
				tries("a number", table, column, "17")
				tries("bytes", table, column, "x'00ff'")
			default:
				t.Errorf("%s.%s is of the type %s, and nothing is known of it here", table, column, kind)
			}
			if value, ok := states[table+"."+column]; ok {
				stated++
				tries("a state that there is not", table, column, value)
			}
		}
	}
	if len(taken) > 0 {
		t.Fatalf("ORG-AC31 of %d copies with a wrong value %d were put back:\n%s", asked, len(taken), strings.Join(taken, "\n"))
	}
	if stated != len(states) || asked < 100 {
		t.Errorf("of %d states %d were asked, and %d values in all", len(states), stated, asked)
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
			for range 3 { // on a busy computer it can have been read by the first look
				s := newStory(t)
				given := inside(t, s.given, s.box+".db")
				bytes, err := os.ReadFile(given)
				s.must(err)
				evil := filepath.Join(t.TempDir(), "evil.db")
				s.must(os.WriteFile(evil, bytes, 0o600))
				s.puts(evil, "forms", record{"id": "f-evil", "name": "zz-evil"})
				work := os.Getenv("TMPDIR")
				p := begins(t, "org", "restore", s.box, s.given)
				p.halts([]string{work}, func() bool { return len(namesIn(t, work)) == 0 })
				if p.ended {
					continue
				}
				s.must(os.Remove(given))
				s.must(becomes(s, given, evil))
				p.signal(syscall.SIGCONT)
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
		failsToOpen(func(path string) bool {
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
