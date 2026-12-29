package cli

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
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
