package backup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/store"
)

// TestARestoreThatIsKilled is F6: at whatever moment the program is stopped, the next
// start has the old data, or the new, whole, with what was told to be stored before,
// and takes writes. The moments are told by how much more is written into the folder,
// so that they are spread over the whole of it on any computer.
func TestARestoreThatIsKilled(t *testing.T) {
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	before, upload := made{word: old, messages: 50}, made{word: restored, messages: 250}
	staged := []string{"upload.db", "upload.db-journal", "upload.db-wal", "upload.db-shm"} // a start removes them
	dir := t.TempDir()
	for name, m := range map[string]made{"live.db": before, "upload.db": upload} {
		m.at(t, filepath.Join(dir, name))
	}
	// run is one restore. It is killed when moment says so of what the folder grew by.
	run := func(t *testing.T, moment func(grown int64) bool) (undone bool) {
		t.Helper()
		killed := false
		folder := t.TempDir()
		for _, name := range []string{"live.db", "upload.db"} {
			content, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(folder, name), content, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		path := filepath.Join(folder, "live.db")
		p := startProgram(t, path)
		if err := p.does("write before-it"); err != nil {
			t.Fatal(err)
		}
		size := func() (all int64) {
			entries, err := os.ReadDir(folder)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				if info, err := e.Info(); err == nil {
					all += info.Size()
				}
			}
			return all
		}
		start, ended := size(), make(chan error, 1)
		go func() { ended <- p.does("restore " + filepath.Join(folder, "upload.db")) }()
		for done := false; !done && !killed; {
			select {
			case err := <-ended:
				if err != nil {
					t.Fatalf("F6 the restore: %v", err)
				}
				done = true
			default:
				if killed = moment(size() - start); killed {
					p.kill()
				}
			}
		}
		if !killed {
			p.end()
		}
		s, err := store.Open(path)
		if err != nil {
			t.Fatalf("F6 the start after it: %v", err)
		}
		now := upload // killed or not, the restore can have been through
		if _, err := s.GetForm(old); err == nil && killed {
			now = before
			if since := now.holds(t, "after it was killed", s); !since["before-it"] {
				t.Error("F6 a write from before the restore is lost")
			}
		}
		now.serves(t, s, path, staged...)
		return now == before
	}

	var most int64
	run(t, func(grown int64) bool { most = max(most, grown); return false })
	const moments = 8
	var hit atomic.Int32
	t.Run("moments", func(t *testing.T) {
		for i := range moments {
			at := most * int64(i) / moments
			t.Run(fmt.Sprintf("F6 at %d of %d", i, moments), func(t *testing.T) {
				t.Parallel()
				t.Logf("after %d of %d bytes", at, most)
				if run(t, func(grown int64) bool { return grown >= at }) {
					hit.Add(1)
				}
			})
		}
	})
	if hit.Load() == 0 {
		t.Error("each was killed too late, so this tested nothing")
	}
}

// TestARestoreWithNoRoomForIt is F6: the system refuses to let a file grow, as a full
// disk does. The upload is halved in on the smallest size that is enough, so the last
// refusals come as late as there can be any. After each the old data is served and
// takes writes. The limit holds for a whole process.
func TestARestoreWithNoRoomForIt(t *testing.T) {
	if !ownprocess.Is(t) {
		return
	}
	before, upload := made{word: old, messages: 5}, made{word: restored, messages: 40}
	live, path, uploaded := data(t, before, upload)
	first, err := Export(live.DB())
	if err != nil {
		t.Fatal(err)
	}
	put := func(from string) {
		t.Helper()
		content, err := os.ReadFile(from)
		if err != nil {
			t.Fatal(err)
		}
		// In a folder of its own, as Stage has it: a refusal can leave a log beside the last one.
		uploaded = filepath.Join(t.TempDir(), "upload.db")
		if err := os.WriteFile(uploaded, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	source := filepath.Join(t.TempDir(), "source.db")
	if err := os.Rename(uploaded, source); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(source)
	if err != nil {
		t.Fatal(err)
	}
	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
		t.Fatal(err)
	}
	none := limit.Cur
	most := func(size uint64) {
		limit.Cur = size
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
			t.Fatal(err)
		}
	}
	refused, enough := uint64(info.Size())/2, uint64(info.Size())*3/2
	works := func(size uint64) bool {
		put(source)
		most(size)
		err := Restore(live, uploaded)
		most(none)
		when := fmt.Sprintf("with room for %d bytes", size)
		if err != nil {
			if !errors.Is(err, ErrRejected) || !errors.Is(err, ErrNotAttempted) {
				t.Errorf("F6 %s it says %v, which blames the upload", when, err)
			}
			before.holds(t, when, live)
			if err := errors.Join(writeForm(live, "now"), live.DeleteForm("now")); err != nil {
				t.Errorf("F6 %s, refused: %v", when, err)
			}
			return false
		}
		upload.holds(t, when, live)
		put(first)
		if err := Restore(live, uploaded); err != nil {
			t.Fatalf("F6 the second restore: %v", err)
		}
		return true
	}
	if works(refused) {
		t.Fatal("the room makes no difference, so this tests nothing")
	}
	for !works(enough) { // what a restore needs beside the upload is its own business
		if refused, enough = enough, 2*enough; enough > 64<<20 {
			t.Fatalf("F6 room for %d bytes is not enough", refused)
		}
	}
	for enough-refused > 512 && !t.Failed() {
		if half := (refused + enough) / 2; works(half) {
			enough = half
		} else {
			refused = half
		}
	}
	before.serves(t, live, path)
}
