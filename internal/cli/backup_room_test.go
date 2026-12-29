package cli

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/store"
)

// TestABackupIsNotBegunWithoutRoom: the command asks for the same room as the page (TestACopyIsNotBegunWithoutRoom), and
// says it the same way: three times the data in the temporary folder, and what stays free for the messages.
func TestABackupIsNotBegunWithoutRoom(t *testing.T) { // ACT-AC39, GRD-AC11, planning/progress/phase-4/T41-copies.md
	in := newInstall(t)
	in.open(t, func(s *store.Store) {
		// So much that three times it is more than a rounding.
		if _, err := s.DB().Exec("CREATE TABLE zz_much (b BLOB)"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.DB().Exec("INSERT INTO zz_much VALUES (randomblob(3000000))"); err != nil {
			t.Fatal(err)
		}
	})
	temp, folder := ownTemp(t), t.TempDir()
	t.Setenv("BACKUP_LOCAL_DIR", folder)
	info, err := os.Stat(in.path)
	if err != nil {
		t.Fatal(err)
	}
	const mega = 1 << 20
	needs := uint64(sqlfile.CopyTimes*info.Size() + sqlfile.RoomToSpare)
	refused := func(where string) (says string) {
		t.Helper()
		out, errOut, code := run("backup", "create")
		if code != 1 || out != "" || strings.Count(errOut, "\n") != 1 || !regexp.MustCompile(`(?i)\b(room|space)\b`).MatchString(errOut) || !strings.Contains(errOut, "temporary folder") ||
			regexp.MustCompile(`(?i)\bfull\b|restore|unchanged`).MatchString(errOut) {
			t.Errorf("ACT-AC39 %s: it ended with %d, %q and %q; want one line that there is not enough room in the temporary folder", where, code, out, errOut)
		}
		if made := namesIn(t, folder); len(made) > 0 {
			t.Errorf("ACT-AC39 %s: the folder of the backups holds %q", where, made)
		}
		if left := namesIn(t, temp); len(left) > 0 {
			t.Errorf("ACT-AC39 %s: the temporary folder holds %q", where, left)
		}
		return errOut
	}
	for what, room := range map[string]uint64{"no room at all": 0, "room for the copy alone": uint64(info.Size()) + mega, "room for three times it": uint64(3*info.Size()) + mega, "nearly enough": needs - mega} {
		aDiskWith(t, room, nil)
		says := refused(what)
		var is float64
		if m := regexp.MustCompile(`Free at least (\d+(?:\.\d+)?) MB\b`).FindStringSubmatch(says); m != nil {
			is, _ = strconv.ParseFloat(m[1], 64)
		}
		if missing := float64(needs-room) / mega; is < missing || is > missing+1 {
			t.Errorf("ACT-AC39 %s: %.1f MB are missing, and it says %q", what, missing, says)
		}
	}

	var asked []string
	freeRoom = func(dir string) (uint64, error) { // aDiskWith puts the real one back
		asked = append(asked, dir)
		return needs + mega, nil
	}
	works(t, "backup", "create")
	for _, dir := range asked {
		if dir != temp && filepath.Dir(dir) != temp {
			t.Errorf("ACT-AC39 the room is asked of %q, want of the temporary folder %q", dir, temp)
		}
	}
	if len(asked) == 0 {
		t.Error("ACT-AC39 nobody asked how much room there is")
	}
	for _, name := range namesIn(t, folder) {
		if err := os.Remove(filepath.Join(folder, name)); err != nil {
			t.Fatal(err)
		}
	}

	// The disk fills while the copy is made: it is stripped of the tokens, and what that sets off has no number left,
	// which SQLite says as it says a full disk (SQLITE_FULL).
	works(t, "token", "create", "ada", "laptop", "read")
	in.open(t, func(s *store.Store) {
		for _, does := range []string{
			"CREATE TABLE zz_full (id INTEGER PRIMARY KEY AUTOINCREMENT)", "INSERT INTO zz_full VALUES (9223372036854775807)",
			"CREATE TRIGGER zz_fills BEFORE DELETE ON api_tokens BEGIN INSERT INTO zz_full (id) VALUES (NULL); END",
		} {
			if _, err := s.DB().Exec(does); err != nil {
				t.Fatal(err)
			}
		}
	})
	refused("full meanwhile")
	aDiskWith(t, 0, errors.New("zz-not-known"))
	refused("full meanwhile, and nobody could say it before")
}

// TestABackupIsMadeWhereTheRoomIsNotKnown: the disk says itself when it is full.
func TestABackupIsMadeWhereTheRoomIsNotKnown(t *testing.T) { // ACT-AC39
	newInstall(t)
	ownTemp(t)
	folder := t.TempDir()
	t.Setenv("BACKUP_LOCAL_DIR", folder)
	aDiskWith(t, 0, errors.New("zz-not-known"))
	works(t, "backup", "create")
	if made := namesIn(t, folder); len(made) != 1 {
		t.Errorf("ACT-AC39 the folder of the backups holds %q, want one", made)
	}
}
