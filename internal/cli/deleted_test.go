package cli

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/store"
)

// A copy of the service, and an organization that its owner deletes (T29 of phase 3): before the
// copy, where a restore of it was cut off once, and while the copy is made. The deletion itself is
// tested in internal/hosted/removing_test.go.

// isDeletedBy is what the page of an owner does, with all that is done behind it.
func (s *story) isDeletedBy(id string, owner access.User) {
	s.t.Helper()
	one, err := s.Organization(id)
	s.must(err)
	b := s.background()
	s.must(b.Delete(context.Background(), id, one.Name, owner.ID))
	b.settled()
	if all, err := s.BeingDeleted(); err != nil || len(all) != 0 {
		s.t.Fatalf("PAY-AC37 after a deletion there is left to do %v, %v", all, err)
	}
}

// ofIt is every path below these folders with an id in it, but for whole copies of the service.
func (s *story) ofIt(id string, folders ...string) (all []string) {
	s.t.Helper()
	for _, folder := range folders {
		s.must(filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
			switch {
			case err != nil:
				return err
			case d.IsDir() && strings.HasPrefix(d.Name(), wholeName):
				return filepath.SkipDir
			case strings.Contains(d.Name(), id):
				all = append(all, path)
			}
			return nil
		}))
	}
	return all
}

// isACopyWithout makes the next copy of the service, which has to be a whole one of these alone.
func (s *story) isACopyWithout(what, gone string, there ...string) {
	s.t.Helper()
	out, errOut, code := run("backup", "create")
	if code != 0 || !strings.Contains(out, "Backup created: ") || errOut != "" {
		s.t.Fatalf("PAY-D13 %s the next copy ends with %d, %q and %q; want a whole one", what, code, out, errOut)
	}
	_, folder, _ := strings.Cut(strings.TrimSpace(out), "Backup created: ")
	s.copyIsOf(what, folder, gone, there...)
}

func (s *story) copyIsOf(what, folder, gone string, there ...string) {
	s.t.Helper()
	s.isWhole(folder, there)
	if _, err := os.Stat(organizationFile(folder, gone)); !errors.Is(err, fs.ErrNotExist) {
		s.t.Errorf("PAY-AC37 %s the copy has a file of the one that is gone: %v", what, err)
	}
	if ids := s.says(filepath.Join(folder, "service.db"), "SELECT id FROM organizations"); strings.Contains(ids, gone) {
		s.t.Errorf("PAY-AC37 %s the copy has %q, and one of them is gone", what, ids)
	}
}

// TestADeletionTakesTheNoteOfACutOffRestoreAway: else no copy of the service would be whole again,
// and what it advises, to finish the restore, nobody could do. The copy of what was replaced, which
// that note names, goes too where it is the organization's. Nothing of another one goes.
func TestADeletionTakesTheNoteOfACutOffRestoreAway(t *testing.T) { // PAY-AC37, PAY-D13, ORG-AC31, design E18
	for name, cuts := range map[string]func(s *story){
		"before anything was changed":  func(s *story) { s.cutsOff() },
		"after its copy was put there": func(s *story) { s.endsInPlace(false) },
		"as the note was written": func(s *story) {
			s.cutsOff()
			s.must(os.WriteFile(cutPath(s.dir, s.box)+".next", []byte(`{"mark":`), 0o600))
		},
		"with a note that can't be read": func(s *story) {
			s.cutsOff()
			s.must(os.WriteFile(cutPath(s.dir, s.box), []byte("zz"), 0o600))
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStory(t)
			cuts(s)
			note, _, _ := readCut(s.dir, s.box)
			if name == "after its copy was put there" {
				if _, err := os.Stat(note.Kept); err != nil {
					t.Fatalf("the note names no copy of what was replaced: %+v, %v", note, err)
				}
			}
			s.isDeletedBy(s.box, s.ada)
			if left := s.ofIt(s.box, s.dir); len(left) > 0 {
				t.Errorf("PAY-AC37 of the one that is gone there is still %q", left)
			}
			if note.Kept != "" {
				if _, err := os.Stat(note.Kept); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("PAY-AC37 the copy that the note names, %s, is still there: %v", note.Kept, err)
				}
			}
			s.at(later.Add(time.Minute))
			s.isACopyWithout("after a restore that was cut off "+name, s.box, s.acme, s.pub)
		})
	}
}

// TestADeletionTakesNothingThatTheNoteOnlyNames: whatever stands in the note, another
// organization's copy, a whole copy of the service and the service itself stay. So does another
// one's own note.
func TestADeletionTakesNothingThatTheNoteOnlyNames(t *testing.T) { // PAY-AC37, ORG-R6, ORG-AC31
	for name, names := range map[string]func(s *story) string{
		"another one's copy": func(s *story) string {
			other := filepath.Join(s.backups, replacedName+s.acme+"-2027-03-01-120000.db")
			content, err := os.ReadFile(s.file(s.acme))
			s.must(errors.Join(err, os.WriteFile(other, content, 0o600)))
			s.must(store.SetLabel(other, store.Label{Organization: s.acme, Made: later}))
			return other
		},
		"another one's database": func(s *story) string { return s.file(s.acme) },
		"the main database":      func(s *story) string { return s.main() },
		"the copy it was given":  func(s *story) string { return filepath.Join(s.given, "service.db") },
	} {
		t.Run(name, func(t *testing.T) {
			s := newStory(t)
			named := names(s)
			s.must(writeCut(s.dir, s.box, cutNote{Mark: 5, Kept: named}))
			s.must(writeCut(s.dir, s.acme, cutNote{Mark: 6}))
			s.isDeletedBy(s.box, s.ada)
			if _, err := os.Stat(named); err != nil {
				t.Errorf("ORG-R6 %s went with it: %v", name, err)
			}
			if left := s.ofIt(s.box, s.dir); len(left) > 0 {
				t.Errorf("PAY-AC37 of the one that is gone there is still %q", left)
			}
			if _, there, err := readCut(s.dir, s.acme); !there || err != nil {
				t.Errorf("ORG-R6 the note of another one went with it: %v, %v", there, err)
			}
			s.must(removeCut(s.dir, s.acme))
			s.at(later.Add(time.Minute))
			s.isACopyWithout("where the note names "+name, s.box, s.acme, s.pub)
		})
	}
}

// TestACopyWhileOneIsDeleted: it had listed the organization, and comes to its database when that
// is gone. The copy is whole: it is of a moment after the deletion. A file that is gone of one that
// nobody deletes is still said.
func TestACopyWhileOneIsDeleted(t *testing.T) { // PAY-AC37, PAY-D13, ORG-AC31, design E18
	for name, tc := range map[string]struct {
		deletes func(s *story, id string, owner access.User)
		now     bool // the one whose database is being copied, and not one that comes later
		broken  bool // that is no deletion
	}{
		"it is gone": {deletes: (*story).isDeletedBy},
		"its files are gone, and its rows are not": {deletes: func(s *story, id string, owner access.User) {
			one, err := s.Organization(id)
			s.must(err)
			s.must(s.DeleteOrganization(id, one.Name, owner.ID))
			s.losesFile(id)
		}},
		"it is gone as it is copied":        {deletes: (*story).isDeletedBy, now: true},
		"nobody deletes it, and no file is": {deletes: func(s *story, id string, _ access.User) { s.losesFile(id) }, broken: true},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStory(t)
			s.at(later.Add(time.Minute))
			copied := filepath.Join(s.backups, ".unfinished-*", "orgs", "*.db")
			had := s.inBackups()
			p := beginsTo(t, point{there: copied, in: copied}, "backup", "create")
			p.arrives()
			under, err := filepath.Glob(copied)
			if err != nil || len(under) != 1 {
				t.Fatalf("while the first is copied there are %q, %v", under, err)
			}
			first := strings.TrimSuffix(filepath.Base(under[0]), ".db")
			owners := map[string]access.User{s.box: s.ada, s.acme: s.mia, s.pub: s.eve}
			gone := first
			for id := range owners {
				if !tc.now && id != first {
					gone = id
				}
			}
			tc.deletes(s, gone, owners[gone])
			p.goesOn()
			out, errOut, code := p.ends()
			now := slices.DeleteFunc(s.inBackups(), func(one string) bool { return slices.Contains(had, one) })
			if len(now) != 1 {
				t.Fatalf("PAY-D13 it left %q, want one copy; it ended with %d, %q and %q", now, code, out, errOut)
			}
			if tc.broken {
				if code != 1 || !strings.Contains(errOut, "not whole") || !strings.Contains(errOut, gone) {
					t.Errorf("ORG-AC31 with a file that nobody deleted gone it ends with %d, %q and %q", code, out, errOut)
				}
				return
			}
			if code != 0 || errOut != "" || strings.Contains(out, gone) || !strings.HasPrefix(now[0], wholeName) {
				t.Errorf("PAY-D13 where %s it ends with %d, %q and %q, and the copy is %s; want a whole one", name, code, out, errOut, now[0])
			}
			var there []string
			for id := range owners {
				if id != gone {
					there = append(there, id)
				}
			}
			folder := filepath.Join(s.backups, now[0])
			s.isWhole(folder, there)
			if _, err := os.Stat(organizationFile(folder, gone)); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("PAY-AC37 where %s the copy has its file: %v", name, err)
			}
		})
	}
}

// losesFile deletes the database of an organization, and nothing else.
func (s *story) losesFile(id string) {
	s.t.Helper()
	for _, ending := range store.Files() {
		if err := os.Remove(s.file(id) + strings.TrimPrefix(ending, ".db")); err != nil && !errors.Is(err, fs.ErrNotExist) {
			s.t.Fatal(err)
		}
	}
}
