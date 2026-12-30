package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/ownprocess"
)

// What goes wrong after a copy is made, while it is still unfinished: as it is told whose it is, and
// as it gets its name.

// labelling is that moment of the copy that which names: do is called before the label is
// committed, and says if that is refused.
func labelling(which func(path string) bool, do func() (refuse bool)) moments {
	told := map[string]bool{}
	return moments{
		row: func(path, table string) {
			if table == "formward_copy" && which(path) {
				told[path] = true
			}
		},
		commit: func(path string) bool { return told[path] && do() },
	}
}

// TestACopyOfWhatIsThereThatIsNotFinishedLeavesNothing, and nothing is replaced.
func TestACopyOfWhatIsThereThatIsNotFinishedLeavesNothing(t *testing.T) { // T32, ORG-AC31
	begin := func(t *testing.T) (*offices, string, func(path string) bool) {
		o := newOffices(t)
		given := o.copies()
		o.goesOn()
		return o, given, func(path string) bool { return filepath.Dir(path) == o.backups }
	}
	t.Run("its label is refused", func(t *testing.T) {
		o, given, unfinished := begin(t)
		n := 0
		labelling(unfinished, func() bool { n++; return true }).during(func() { o.failsToPutBack(given, "say whose the copy is") })
		if n != 1 {
			t.Errorf("the label was refused %d times, want once", n)
		}
	})
	t.Run("SQLite leaves files beside it", func(t *testing.T) {
		o, given, unfinished := begin(t)
		n := 0
		labelling(unfinished, func() bool {
			n++
			there, err := filepath.Glob(filepath.Join(o.backups, ".unfinished-*.db"))
			o.must(err)
			for _, copied := range there {
				o.must(errors.Join(os.WriteFile(copied+"-wal", []byte("zz"), 0o600), os.WriteFile(copied+"-shm", []byte("zz"), 0o600)))
			}
			return len(there) == 1
		}).during(func() { o.failsToPutBack(given, "say whose the copy is") })
		if n != 1 {
			t.Errorf("the label was refused %d times, want once", n)
		}
	})
	t.Run("the disk is full by then", func(t *testing.T) {
		if !ownprocess.Is(t) { // the limit is one for a whole process
			return
		}
		o, given, unfinished := begin(t)
		back := func() {}
		labelling(unfinished, func() bool { back = ownprocess.FilesUpTo(t, 0); return false }).during(func() {
			before, copies := o.everything(), o.inBackups()
			_, errOut, code := run("org", "restore", o.box, given)
			back()
			if code != 1 || !strings.Contains(errOut, "say whose the copy is") {
				t.Errorf("ORG-AC31 it ended with %d and %q, want 1, as the label is written", code, errOut)
			}
			if diff := o.changedSince(before); diff != "" {
				t.Errorf("ORG-AC31 it changed something:\n%s", diff)
			}
			if after := o.inBackups(); strings.Join(after, " ") != strings.Join(copies, " ") {
				t.Errorf("ORG-AC31 it leaves %q in the folder of the copies, which had %q", after, copies)
			}
		})
	})
	t.Run("its name is refused", func(t *testing.T) {
		o, given, unfinished := begin(t)
		real, n := rename, 0
		t.Cleanup(func() { rename = real })
		rename = func(from, to string) error {
			if unfinished(from) {
				n++
				return &os.LinkError{Op: "rename", Old: from, New: to, Err: errors.New("zz refused")}
			}
			return real(from, to)
		}
		o.failsToPutBack(given, "zz refused")
		if n != 1 {
			t.Errorf("a name was refused %d times, want once", n)
		}
	})
}

// TestACopyOfTheServiceHasNothingHalfMade: the copy of one organization is made, and can't be told whose
// it is. The others are there, whole, and nothing of that one.
func TestACopyOfTheServiceHasNothingHalfMade(t *testing.T) { // T32, ORG-AC31
	o := newOffices(t)
	var errOut string
	var code int
	n := 0
	labelling(func(path string) bool {
		return filepath.Base(path) == o.box+".db" && strings.HasPrefix(path, o.backups)
	}, func() bool { n++; return true }).during(func() { _, errOut, code = run("backup", "create") })
	left := o.inBackups()
	if n != 1 || code != 1 || !strings.Contains(errOut, o.box) || len(left) != 1 || !strings.HasPrefix(left[0], "not-whole-") {
		t.Fatalf("ORG-AC31 refused %d times it ended with %d and %q, and the folder has %q; want one that is not whole, and who is not in it", n, code, errOut, left)
	}
	folder := filepath.Join(o.backups, left[0])
	o.isWhole(folder, []string{o.acme, o.pub})
	o.hasOnly(folder, o.acme, o.pub)
}

// TestWhyACopyFailedIsSaidWhereWhatIsLeftStaysToo: the copy of one organization can't be told whose it is, and
// what stands beside it can't be taken away. Whoever asked reads the first, which is what they can mend.
func TestWhyACopyFailedIsSaidWhereWhatIsLeftStaysToo(t *testing.T) { // T32, ORG-AC31
	o := newOffices(t)
	copied := filepath.Join(o.backups, "*", "orgs", o.box+".db")
	var out, errOut string
	var code int
	labelling(func(path string) bool { is, err := filepath.Match(copied, path); o.must(err); return is }, func() bool {
		there, err := filepath.Glob(copied)
		o.must(err)
		for _, one := range there {
			o.must(os.MkdirAll(filepath.Join(one+"-shm", "zz"), 0o700))
		}
		return len(there) == 1
	}).during(func() { out, errOut, code = run("backup", "create") })
	if code != 1 || !strings.Contains(errOut, "say whose the copy is") || !strings.Contains(errOut, o.box+".db-shm") || strings.Contains(out, "created") {
		t.Errorf("ORG-AC31 it ended with %d, %q and %q; want 1, why the copy failed, and what is left", code, out, errOut)
	}
	if left := o.whole(); len(left) > 0 {
		t.Errorf("ORG-AC31 it leaves %q, which has the name of a whole copy", left)
	}
}
