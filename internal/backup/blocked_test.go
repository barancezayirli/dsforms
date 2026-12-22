package backup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/store"
)

// cannotBeRemoved are the ways in which something at a name stays there, each with
// what takes it away again. The second has to be a real one, since a restore may ask
// the system in any way, and not every system lets a user do it.
var cannotBeRemoved = map[string]func(t *testing.T, name string) (clear func()){
	aFolder: func(t *testing.T, name string) func() {
		if err := errors.Join(os.Mkdir(name, 0o700), os.WriteFile(filepath.Join(name, "theirs"), []byte("theirs"), 0o600)); err != nil {
			t.Fatal(err)
		}
		return func() { os.RemoveAll(name) }
	},
	aFixedFile: func(t *testing.T, name string) func() {
		on, off := []string{"chflags", "uchg", name}, []string{"chflags", "nouchg", name}
		if _, err := exec.LookPath(on[0]); err != nil {
			on, off = []string{"chattr", "+i", name}, []string{"chattr", "-i", name}
		}
		made := false
		if _, err := os.Lstat(name); errors.Is(err, fs.ErrNotExist) {
			made = true
			if err := os.WriteFile(name, []byte("left"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if said, err := exec.Command(on[0], on[1:]...).CombinedOutput(); err != nil {
			t.Skipf("this user can't make a file that stays: %v: %s", err, said)
		}
		clear := func() {
			_ = exec.Command(off[0], off[1:]...).Run()
			if made {
				os.Remove(name)
			}
		}
		t.Cleanup(clear) // or the folder of the test would stay
		return clear
	},
}

const aFolder, aFixedFile = "a folder with something in it", "a file that nobody may change"

// TestWhatBlocksARestoreIsFoundBeforeAnythingMoves is F3: a restore gives the data file
// and what is beside it other names. When something that can't be removed has one of
// those, the restore is refused while nothing has moved: found later, it could neither be
// finished nor undone. The service goes on and takes writes, the message names what is in
// the way and says to move or remove it, and after that the next restore works. It
// replaces rename, so it is not parallel.
func TestWhatBlocksARestoreIsFoundBeforeAnythingMoves(t *testing.T) {
	for _, part := range []string{"", "-journal", "-wal", "-shm"} {
		for _, what := range []string{aFolder, aFixedFile} {
			blocked(t, rollbackSuffix+part, what)
		}
	}
}

// TestADataFileThatCannotMoveIsRefusedOrUndone is F3 for the names that an undoing gives
// back: the data file or one beside it can't be moved. Only the move itself can tell, so
// the restore is refused, or undone with every file back; the old data is served and
// takes writes, and after that the next restore works. The other names are never a
// folder while the server has the file open. A journal that nobody may change is left
// out, since SQLite waits five seconds for it and then refuses.
func TestADataFileThatCannotMoveIsRefusedOrUndone(t *testing.T) {
	blocked(t, "-journal", aFolder)
	for _, part := range []string{"", "-wal", "-shm"} {
		blocked(t, part, aFixedFile)
	}
}

func blocked(t *testing.T, part, what string) {
	t.Run(fmt.Sprintf("F3 FILE%s is %s", part, what), func(t *testing.T) {
		live, dbPath, upload := restoreFixture(t)
		if err := live.CreateForm(store.Form{ID: "before", Name: "before"}); err != nil {
			t.Fatal(err)
		}
		kept, err := os.ReadFile(upload)
		if err != nil {
			t.Fatal(err)
		}
		was, err := os.Stat(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		clear := cannotBeRemoved[what](t, dbPath+part)

		var moved []string
		realRename := rename
		defer func() { rename = realRename }()
		rename = func(from, to string) error {
			err := realRename(from, to)
			if err == nil {
				moved = append(moved, filepath.Base(from)+" to "+filepath.Base(to))
			}
			return err
		}
		err = Import(live, upload, dbPath)
		rename = realRename
		aside := strings.HasPrefix(part, rollbackSuffix)
		refused := errors.Is(err, ErrRejected) && errors.Is(err, ErrNotAttempted)
		if undone := errors.Is(err, ErrRolledBack); !refused && (aside || !undone) {
			t.Errorf("the restore ended with %v, want it refused, and not for the upload", err)
		}
		if refused && len(moved) != 0 {
			t.Errorf("by then this had moved: %q", moved)
		}
		if is, err := os.Stat(dbPath); err != nil || !os.SameFile(is, was) {
			t.Errorf("another file, or none, is in the data file's place: %v", err)
		}
		if left, err := filepath.Glob(dbPath + rollbackSuffix + "*"); !aside && (err != nil || len(left) != 0) {
			t.Errorf("this is not back: %q, %v", left, err)
		}
		if err != nil && aside { // of the others SQLite says by itself what it can't do
			named := regexp.MustCompile(`(?i)\b(re)?move ` + `[^.]*` + regexp.QuoteMeta(dbPath+part) + `(\s|[.,;]?$|[.,;]\s)`)
			if !named.MatchString(err.Error()) {
				t.Errorf("it does not say to move or remove %s:\n%v", dbPath+part, err)
			}
		}

		// What has another name is not in the service's way.
		write := func() {
			t.Helper()
			if err := live.CreateForm(store.Form{ID: "after", Name: "after"}); err != nil {
				t.Fatalf("the service takes no writes: %v", err)
			}
		}
		if aside {
			write()
			clear()
		} else {
			clear()
			write()
		}
		if got := formIDs(t, live); len(got) != 3 || !got["f1"] || !got["before"] || !got["after"] {
			t.Errorf("the service has %v, want what it had and what was written after", got)
		}

		if err := os.WriteFile(upload, kept, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := Import(live, upload, dbPath); err != nil {
			t.Fatalf("with that out of the way the next restore ended with %v", err)
		}
		holds(t, live, dbPath, []string{"f2"})
	})
}
