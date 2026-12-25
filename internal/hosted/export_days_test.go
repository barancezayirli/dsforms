package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// How long a file with everything of an organization is there, and what the night removes (T28,
// PAY-AC35).

// TestAFileIsThereUntilTheEndOfItsLastDay, whether or not a night has removed it since. The first
// night after that day does.
func TestAFileIsThereUntilTheEndOfItsLastDay(t *testing.T) { // PAY-AC35
	t.Parallel()
	f := newFolder(t, 1)
	z := f.zips(new(numbered), nil)
	z.makes(0)
	last := time.Date(2027, time.March, 22, 23, 59, 59, 0, time.UTC)
	for _, at := range []struct {
		when                     time.Time
		stands, afterThat, inAll string
	}{
		{night.AddDate(0, 0, 7), "file 1", "file 1", "file 1.zip"},
		{last, "file 1", "file 1", "file 1.zip"},
		{last.Add(time.Second), "", "", ""},
	} {
		f.later(at.when)
		f.is("PAY-AC35 at "+at.when.String()+" it stands", z.stands(0), at.stands)
		z.zips.Sweep(f.now())
		f.is("PAY-AC35 after a night at "+at.when.String()+" it stands", z.stands(0), at.afterThat)
		f.is("PAY-AC35 and on the disk there is", f.inFolder(), at.inAll)
	}
	f.is("PAY-AC35 of the file is still noted", f.list(-1, "SELECT id FROM exports"), "")
}

// TestAFailureIsForgottenAfterAWeek: the page then offers to prepare one, as to anybody.
func TestAFailureIsForgottenAfterAWeek(t *testing.T) { // PAY-AC33
	t.Parallel()
	f := newFolder(t, 1)
	z := f.zips(new(numbered), func(o *hosted.ExportOptions) {
		o.Room = func(string) (uint64, error) { return 0, nil }
	})
	z.makes(0)
	for _, at := range []struct {
		when time.Time
		want string
	}{{night.AddDate(0, 0, 7), "failed"}, {night.AddDate(0, 0, 7).Add(time.Second), ""}} {
		z.zips.Sweep(at.when)
		f.is("PAY-AC33 after a night at "+at.when.String()+" it stands", z.stands(0), at.want)
	}
}

// TestTheNightRemovesWhatIsNobodys: files that no row speaks of. One that is being made stays with
// what is written of it, so does one that is ready, and what is no file of ours. One that can't be
// removed keeps none of the others.
func TestTheNightRemovesWhatIsNobodys(t *testing.T) { // PAY-AC35, PAY-AC37
	t.Parallel()
	f := newFolder(t, 2)
	came, goes := make(chan struct{}), make(chan struct{})
	w := new(numbered)
	z := f.zips(w, nil)
	z.makes(0)
	exports := filepath.Join(f.dir, "exports")
	f.must(os.MkdirAll(filepath.Join(exports, "a.zip", "in it"), 0o700)) // which can't be removed
	for name, says := range map[string]string{"b.part": "half of one", "c.zip": "one of before", "notes.txt": "somebody's notes"} {
		f.must(os.WriteFile(filepath.Join(exports, name), []byte(says), 0o600))
	}
	w.then = func(context.Context, int64, string) error { close(came); <-goes; return nil }
	z.asks(1)
	support.Within(t, support.Hangs, came, "the other file to be begun")
	z.zips.Sweep(f.now())
	_, err := os.Stat(filepath.Join(exports, "a.zip"))
	f.must(err)
	f.must(os.RemoveAll(filepath.Join(exports, "a.zip")))
	f.is("PAY-AC35 while one is made there are after the night", f.inFolder(), "file .part, file 1.zip, somebody's notes.txt")
	close(goes)
	z.settled()
	z.zips.Sweep(f.now())
	f.is("PAY-AC35 and once it is there", f.inFolder(), "file 1.zip, file 2.zip, somebody's notes.txt")
}

// TestAFileWhoseRowStaysIsRemovedAnotherNight: the row can't be deleted at the first.
func TestAFileWhoseRowStaysIsRemovedAnotherNight(t *testing.T) { // PAY-AC35, E15
	t.Parallel()
	f := newFolder(t, 1)
	z := f.zips(new(numbered), nil)
	z.makes(0)
	f.later(night.AddDate(0, 0, 9))
	f.sql(-1, "CREATE TRIGGER zz_full BEFORE DELETE ON exports BEGIN SELECT RAISE(ABORT, 'no room on the disk'); END")
	z.zips.Sweep(f.now())
	f.is("PAY-AC35 while its row can't be deleted it stands", z.stands(0), "")
	f.is("E15 and is noted", f.list(-1, "SELECT state FROM exports"), "ready")
	f.sql(-1, "DROP TRIGGER zz_full")
	z.zips.Sweep(f.now())
	f.is("PAY-AC35 another night leaves", f.inFolder()+f.list(-1, "SELECT state FROM exports"), "")
}

// TestAFolderThatCanNotBeReadIsNoEmptyOne: whether the file is there can't be said. So the page
// says neither that there is none nor where the folder is, and it is there again afterwards. One
// that is gone, or no folder at all, has no file.
func TestAFolderThatCanNotBeReadIsNoEmptyOne(t *testing.T) { // PAY-AC35, E15
	t.Parallel()
	f := newFolder(t, 1)
	z := f.zips(new(numbered), nil)
	z.makes(0)
	exports := filepath.Join(f.dir, "exports")
	f.must(os.Rename(exports, exports+".away"))
	f.is("PAY-AC35 with the folder gone it stands", z.stands(0), "")
	f.must(os.WriteFile(exports, nil, 0o600))
	f.is("PAY-AC35 with a file in the place of the folder it stands", z.stands(0), "")
	f.must(os.Remove(exports))
	f.must(os.Symlink(exports, exports)) // it leads to itself, so nothing can be read there
	if is, err := z.zips.Of(f.ids[0]); err == nil || errors.Is(err, os.ErrNotExist) || strings.Contains(err.Error(), f.dir) {
		t.Errorf("E15 with a folder that can't be read it stands %+v, %v; want an error that names no path", is, err)
	}
	z.zips.Sweep(f.now())
	f.must(os.Remove(exports))
	f.must(os.Rename(exports+".away", exports))
	f.is("PAY-AC35 once it can be read it stands", z.stands(0), "file 1")
}

// TestAStartAndEachNightSeeToTheFiles: a start takes up what was cut off, and a night removes what
// is over. The first night after more than a week does not, since the clock may be wrong.
func TestAStartAndEachNightSeeToTheFiles(t *testing.T) { // PAY-AC33, PAY-AC35
	t.Parallel()
	f := newFolder(t, 1)
	z := f.zips(new(numbered), nil)
	_, _, err := z.base.AskExport(f.ids[0], z.ada)
	f.must(err)
	service := hosted.NewBackground(hosted.BackgroundOptions{Main: z.base, Orgs: z.orgs, Work: z.work, Now: f.now, Exports: z.zips})
	service.Start()
	z.settled()
	f.is("PAY-AC33 after a start it stands", z.stands(0), "file 1")
	for _, at := range []struct {
		days int
		left string
	}{{9, "file 1.zip"}, {10, ""}} {
		f.later(night.AddDate(0, 0, at.days))
		service.Round(context.Background())
		z.settled()
		f.is(fmt.Sprintf("PAY-AC35 after the night %d days later on the disk there is", at.days), f.inFolder(), at.left)
	}
}
