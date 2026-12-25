package hosted

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"
)

// TestWhatTheLogSaysOfAFailedExport has the reason, and no path of the computer, name of a file
// of ours or address of a person.
func TestWhatTheLogSaysOfAFailedExport(t *testing.T) { // PAY-AC33
	t.Parallel()
	for _, err := range []error{
		&fs.PathError{Op: "open", Path: "/var/zz-data/exports/zz-id.part", Err: errors.New("no space left on device")},
		&os.LinkError{Op: "rename", Old: "/zz-data/zz-id.part", New: "/zz-data/zz-id.zip", Err: errors.New("no space left on device")},
		errors.New(`open database: stat C:\zz-data\zz-id.db: no space left on device for zz-ada@people.example`),
	} {
		got := withoutPaths(err)
		if strings.Contains(got, "zz-") || !strings.Contains(got, "no space left on device") {
			t.Errorf("the log says %q of %q", got, err)
		}
	}
}
