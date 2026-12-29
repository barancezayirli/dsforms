package cli

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dirstate"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// aDiskWith has so many bytes free wherever it is asked, or can't say how many.
func aDiskWith(t *testing.T, free uint64, broken error) {
	t.Helper()
	real := freeRoom
	t.Cleanup(func() { freeRoom = real })
	freeRoom = func(string) (uint64, error) { return free, broken }
}

// TestACopyWithoutRoomIsNotPutBack: it takes three times its size, and 100 MB stay for the messages
// that come meanwhile, as where an install restores one on its page. It is asked before anything
// is written.
func TestACopyWithoutRoomIsNotPutBack(t *testing.T) { // ORG-AC31, ACT-AC39
	for _, lost := range []bool{false, true} {
		for _, from := range []string{"the folder", "a file"} {
			t.Run(fmt.Sprintf("from %s, and its database is gone: %v", from, lost), func(t *testing.T) {
				s := newStory(t)
				if lost {
					s.lose()
				}
				made := inside(t, s.given, s.box+".db")
				given := s.given
				if from == "a file" {
					given = made
				}
				info, err := os.Stat(made)
				s.must(err)
				needs := uint64(3*info.Size() + sqlfile.RoomToSpare)
				names, before, copies := s.orgsFolder(), s.everything(), dirstate.Of(t, s.backups)
				for _, free := range []uint64{0, sqlfile.RoomToSpare, needs - 1} {
					aDiskWith(t, free, nil)
					out, errOut, code := run("org", "restore", s.box, given)
					if code != 1 || out != "" || strings.Count(errOut, "\n") != 1 || !regexp.MustCompile(`(?i)\broom\b.*\bdisk\b|\bdisk\b.*\b(room|space)\b`).MatchString(errOut) {
						t.Fatalf("ORG-AC31 with %d bytes free, and %d needed, it ended with %d, %q and %q; want one line that the disk has no room", free, needs, code, out, errOut)
					}
					if got := s.orgsFolder(); !slices.Equal(got, names) {
						t.Errorf("ORG-AC31 refused for the room it leaves %q, want %q", got, names)
					}
					if diff := s.changedSince(before); diff != "" || dirstate.Of(t, s.backups) != copies {
						t.Errorf("ORG-AC31 refused for the room it left something in %q, and changed:\n%s", s.inBackups(), diff)
					}
					if left := namesIn(t, os.Getenv("TMPDIR")); len(left) > 0 {
						t.Errorf("ORG-AC31 refused for the room it leaves %q in the temporary folder", left)
					}
				}
				aDiskWith(t, needs, nil)
				works(t, "org", "restore", s.box, given)
				if diff := isBack(s.was, uncounted(s.kept(s.file(s.box))), nil); diff != "" {
					t.Errorf("ORG-AC31 with room for it Boxworks is not what the copy has:\n%s", diff)
				}
			})
		}
	}
}

// TestACopyIsPutBackWhereTheRoomIsNotKnown: the disk says itself when it is full.
func TestACopyIsPutBackWhereTheRoomIsNotKnown(t *testing.T) { // ORG-AC31
	s := newStory(t)
	aDiskWith(t, 0, errors.New("zz-not-known"))
	works(t, "org", "restore", s.box, s.given)
}

// TestTheCopyOfWhatIsThereNeedsRoomToo: what is there now is copied into the folder of the copies before it is
// replaced, which can be another disk. Where that has no room the command says so as "backup create" does: how much is
// missing, and in which folder.
func TestTheCopyOfWhatIsThereNeedsRoomToo(t *testing.T) { // P4-end N8, ORG-AC31, ACT-AC39
	const mega = 1 << 20
	s := newStory(t)
	// So much larger than the copy that how much is missing says whose size was asked for.
	at := s.file(s.box)
	s.puts(at, "submissions", record{"id": "m-big", "form_id": "f-stays", "data": strings.Repeat("zz ", 1_000_000)})
	s.does(at, "PRAGMA wal_checkpoint(TRUNCATE)")
	info, err := os.Stat(at)
	s.must(err)
	names, before, copies := s.orgsFolder(), s.everything(), dirstate.Of(t, s.backups)
	aDiskWith(t, 0, nil) // which puts the real one back
	for _, free := range []uint64{0, 40 * mega} {
		freeRoom = func(dir string) (uint64, error) {
			if strings.HasPrefix(dir, s.backups) {
				return free, nil
			}
			return 1 << 40, nil
		}
		out, errOut, code := run("org", "restore", s.box, s.given)
		if code != 1 || out != "" || strings.Count(errOut, "\n") != 1 || !regexp.MustCompile(`(?i)\b(room|space)\b`).MatchString(errOut) ||
			!strings.Contains(errOut, s.backups) || !strings.Contains(errOut, "othing was changed") || strings.Contains(errOut, "restore this copy") {
			t.Errorf("N8 with %d bytes free for what is there now it ended with %d, %q and %q; want one line that there is not enough room in %s, and that nothing was changed", free, code, out, errOut, s.backups)
		}
		var is float64
		if m := regexp.MustCompile(`Free at least (\d+(?:\.\d+)?) MB\b`).FindStringSubmatch(errOut); m != nil {
			is, err = strconv.ParseFloat(m[1], 64)
			s.must(err)
		}
		if missing := float64(sqlfile.CopyTimes*info.Size()+sqlfile.RoomToSpare-int64(free)) / mega; is < missing || is > missing+1 {
			t.Errorf("N8 %.1f MB are missing, and it says %q", missing, errOut)
		}
		if got := s.orgsFolder(); !slices.Equal(got, names) || s.noted() {
			t.Errorf("N8 refused it leaves %q, want %q, and is noted: %v", got, names, s.noted())
		}
		if diff := s.changedSince(before); diff != "" || dirstate.Of(t, s.backups) != copies {
			t.Errorf("N8 refused it left something in %q, and changed:\n%s", s.inBackups(), diff)
		}
	}
}
