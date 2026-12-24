package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// What a restore that was killed left: files with every message of an organization, and one
// that is half way.

// ages makes everything in these folders so old, but for whole copies.
func (s *story) ages(age time.Duration, folders ...string) {
	s.t.Helper()
	when := time.Now().Add(-age)
	for _, folder := range folders {
		s.must(filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
			if err != nil || path == folder {
				return err
			}
			if strings.HasPrefix(d.Name(), wholeName) && folder == s.backups {
				return filepath.SkipDir
			}
			return os.Chtimes(path, when, when)
		}))
	}
}

// rests is what is in the folder of the copies that has not its name yet, and what is in the
// temporary folder.
func (s *story) rests() (all []string) {
	s.t.Helper()
	all = slices.DeleteFunc(s.inBackups(), func(name string) bool { return !strings.HasPrefix(name, ".") })
	return append(all, namesIn(s.t, os.Getenv("TMPDIR"))...)
}

// atWork is a restore that is halted while it has a copy to work on and one that it makes of
// what is there now.
func atWork(t *testing.T, s *story) (p *process, missed string) {
	t.Helper()
	p = begins(t, "org", "restore", s.box, s.given)
	p.halts([]string{s.backups}, func() bool {
		return !slices.ContainsFunc(s.rests(), func(name string) bool { return strings.HasPrefix(name, ".") })
	})
	if p.ended || len(s.rests()) != 2 {
		return p, "it was not seen while it made its copy"
	}
	return p, ""
}

// TestWhatAKilledRestoreLeftIsCleared by the next copy of the service and by the next restore: in
// the folder of the copies an hour later, and in the temporary folder a day later, like the
// snapshots of a backup. That one is the whole computer's, and nobody can know whether what is
// there is of another service, whose restore is at work. Never from under one that is at work.
func TestWhatAKilledRestoreLeftIsCleared(t *testing.T) { // ORG-AC31
	for name, again := range map[string]func(s *story){
		"by a copy of the service": func(s *story) { run("backup", "create") }, // what it says is for another test
		"by a restore":             func(s *story) { s.putsBack(s.given) },
	} {
		t.Run(name, func(t *testing.T) {
			untilEnough(t, func(s *story) string {
				p, missed := atWork(t, s)
				p.kill()
				if missed != "" {
					return missed
				}
				left, temporary := s.rests(), namesIn(t, os.Getenv("TMPDIR"))
				if len(temporary) != 1 || len(left) != 2 {
					t.Fatalf("it left %q, of it %q in the temporary folder; want one more in the folder of the copies", left, temporary)
				}
				for n, at := range []struct {
					age  time.Duration
					want []string
				}{{50 * time.Minute, left}, {61 * time.Minute, temporary}, {23 * time.Hour, temporary}, {25 * time.Hour, nil}} {
					s.ages(at.age, s.backups, os.Getenv("TMPDIR"))
					s.at(later.Add(time.Duration(n+1) * time.Minute))
					again(s)
					if got := s.rests(); !slices.Equal(got, at.want) {
						t.Errorf("ORG-AC31 after %v there is %q, want %q; it had left %q", at.age, got, at.want, left)
					}
				}
				return ""
			})
		})
	}
	t.Run("not from one at work", func(t *testing.T) {
		untilEnough(t, func(s *story) string {
			p, missed := atWork(t, s)
			if missed != "" {
				return missed
			}
			s.ages(23*time.Hour, s.backups, os.Getenv("TMPDIR"))
			has := s.rests()
			s.at(later.Add(time.Minute))
			if _, errOut, code := run("backup", "create"); code != 0 {
				t.Errorf("ORG-AC31 a copy beside a restore at work ended with %d and %q", code, errOut)
			}
			if got := s.rests(); !slices.Equal(got, has) {
				t.Errorf("ORG-AC31 a restore at work had %q, and has %q", has, got)
			}
			p.signal(syscall.SIGCONT)
			if out, errOut, code := p.ends(); code != 0 {
				t.Errorf("ORG-AC31 it ended with %d, %q and %q", code, out, errOut)
			}
			return ""
		})
	})
}

// TestACopyWhileARestoreIsCutOff is not a whole one: the organization can be without the addresses
// of its forms, or be what its owner wants to have replaced. It says whose it is, and what to run.
func TestACopyWhileARestoreIsCutOff(t *testing.T) { // ORG-AC31
	for name, cuts := range map[string]func(s *story){
		"before anything was changed":  func(s *story) { s.cutsOff() },
		"after its copy was put there": func(s *story) { s.endsInPlace(false) },
	} {
		t.Run(name, func(t *testing.T) {
			s := newStory(t)
			cuts(s)
			s.at(later.Add(time.Minute))
			whole := s.whole()
			out, errOut, code := run("backup", "create")
			if code != 1 || strings.Contains(out, "created") || !strings.Contains(errOut, "not whole") ||
				!strings.Contains(errOut, s.box) || !strings.Contains(errOut, "org restore") {
				t.Errorf("ORG-AC31 it ended with %d, %q and %q; want that it is not whole, whose restore was cut off, and what to run", code, out, errOut)
			}
			for _, other := range []string{s.acme, s.pub} {
				if strings.Contains(out+errOut, other) {
					t.Errorf("ORG-AC31 it names one that is copied: %q %q", out, errOut)
				}
			}
			if got := s.whole(); !slices.Equal(got, whole) {
				t.Errorf("ORG-AC31 there are the whole copies %q, and were %q", got, whole)
			}
			i := slices.IndexFunc(s.inBackups(), func(name string) bool { return strings.HasPrefix(name, "not-whole-") })
			if i < 0 {
				t.Fatalf("ORG-AC31 the others are in no copy: %q", s.inBackups())
			}
			s.isWhole(filepath.Join(s.backups, s.inBackups()[i]), []string{s.acme, s.pub})
			s.isPutBack("run again")
			s.at(later.Add(2 * time.Minute))
			s.isWhole(s.copies(), []string{s.box, s.acme, s.pub})
		})
	}
}
