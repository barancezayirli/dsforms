package hosted_test

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The files with everything of an organization (T28 of phase 3), against the service itself and
// without a page: how one is made, and what a fault leaves. What a stop leaves is in
// export_cut_off_test.go, the night and the days of a file in export_days_test.go, and its email
// in export_told_test.go. A whole program is asked the same in hosted_export_test.go.

// zipping is a program that makes such files.
type zipping struct {
	*running
	zips *hosted.Exports
	ada  string // who owns every organization
}

const itIsReady = "Your export is ready"

// numbered writes "file 1", "file 2" and so on, one for each file that is begun.
type numbered struct {
	begun atomic.Int64
	// then is done when a file has its first word. Its error is that of the making.
	then func(ctx context.Context, n int64, id string) error
}

func (w *numbered) write(ctx context.Context, to io.Writer, _ *service.Main, id string, _ *store.Store) error {
	n := w.begun.Add(1)
	if _, err := fmt.Fprint(to, "file "); err != nil {
		return err
	}
	if w.then != nil {
		if err := w.then(ctx, n, id); err != nil {
			return err
		}
	}
	_, err := fmt.Fprint(to, n)
	return err
}

// zips is a start of the program, whose files w writes, nil as the program does. change is what a test has otherwise.
func (f *folder) zips(w *numbered, change func(o *hosted.ExportOptions)) *zipping {
	f.t.Helper()
	r := f.starts(setup{still: true})
	o := hosted.ExportOptions{Main: r.base, Orgs: r.orgs, Work: r.work, Dir: f.dir,
		Accounts: hosted.New(hosted.Options{Store: r.base, Mailer: owners{f.outside}, Work: r.work, BaseURL: "https://forms.example/", Now: f.now})}
	if w != nil {
		o.TakeOut = w.write
	}
	if change != nil {
		change(&o)
	}
	ada, err := r.base.GetUserByUsername("zz-ada@people.example")
	f.must(err)
	return &zipping{running: r, zips: hosted.NewExports(o), ada: ada.ID}
}

// asks has Ada ask for the file of organization n, and waits for nothing.
func (z *zipping) asks(n int) {
	z.t.Helper()
	z.must(z.zips.Ask(z.ids[n], z.ada))
}

// makes is asks, and then all that it began.
func (z *zipping) makes(n int) {
	z.t.Helper()
	z.asks(n)
	z.settled()
}

// stands is what the page of organization n would say: "making", "failed", and what is in the
// file that can be had.
func (z *zipping) stands(n int) string {
	z.t.Helper()
	is, err := z.zips.Of(z.ids[n])
	z.must(err)
	var says []string
	if is.Making != nil {
		says = append(says, "making")
	}
	if is.Failed {
		says = append(says, "failed")
	}
	if is.Ready != nil {
		file, err := z.zips.Open(*is.Ready)
		z.must(err)
		all, err := io.ReadAll(file)
		z.must(errors.Join(err, file.Close()))
		if is.Ready.Size != int64(len(all)) {
			z.t.Errorf("PAY-AC33 the file is said to have %d bytes, and has %d", is.Ready.Size, len(all))
		}
		says = append(says, string(all))
	}
	return strings.Join(says, ", ")
}

// inFolder is the files that are kept, as "file 1.zip": what is in each, and its ending.
func (f *folder) inFolder() string {
	f.t.Helper()
	entries, err := os.ReadDir(filepath.Join(f.dir, "exports"))
	if !errors.Is(err, os.ErrNotExist) {
		f.must(err)
	}
	all := []string{}
	for _, one := range entries {
		in, err := os.ReadFile(filepath.Join(f.dir, "exports", one.Name()))
		f.must(err)
		all = append(all, string(in)+filepath.Ext(one.Name()))
	}
	slices.Sort(all)
	return strings.Join(all, ", ")
}

// rowOf is the row of the newest file of organization n.
func (z *zipping) rowOf(n int) service.Export {
	z.t.Helper()
	all, err := z.base.ExportsOf(z.ids[n])
	z.must(err)
	if len(all) == 0 {
		z.t.Fatalf("organization %d has no file, so this tests nothing", n)
	}
	return all[0]
}

// TestAFileIsThereWithItsNameItsSizeAndItsLastDay, one email says so, and the next one takes its
// place on the disk too.
func TestAFileIsThereWithItsNameItsSizeAndItsLastDay(t *testing.T) { // PAY-AC33, PAY-AC35
	t.Parallel()
	f := newFolder(t, 2)
	z := f.zips(new(numbered), nil) // the room is that of the disk
	f.is("PAY-AC33 before anybody asked it stands", z.stands(0), "")
	z.makes(0)
	f.is("PAY-AC33 it stands", z.stands(0), "file 1")
	f.is("PAY-AC34 that of the other one stands", z.stands(1), "")
	is, err := z.zips.Of(f.ids[0])
	f.must(err)
	if x := is.Ready; x.Name != "zz-name-0-2027-03-15.zip" || !x.Until.Equal(time.Date(2027, time.March, 22, 23, 59, 59, 0, time.UTC)) {
		t.Errorf("PAY-AC35 the file is %q until %v; want the name and the day it was made, until the end of the seventh day after it", x.Name, x.Until)
	}
	f.hasTold("PAY-AC33", "owner zz-ada@people.example "+itIsReady)
	for path, want := range map[string]os.FileMode{"exports": 0o700, "exports/" + is.Ready.ID + ".zip": 0o600} {
		info, err := os.Stat(filepath.Join(f.dir, path))
		f.must(err)
		if info.Mode().Perm() != want {
			t.Errorf("PAY-AC35 %s can be read by others: %v", path, info.Mode())
		}
	}
	z.makes(0)
	f.is("PAY-AC33 after the next one it stands", z.stands(0), "file 2")
	f.is("PAY-AC33 and on the disk there is", f.inFolder(), "file 2.zip")
}

// TestAFileAsTheProgramMakesIt: with the real contents, the room that the disk has, and no clock but
// the computer's.
func TestAFileAsTheProgramMakesIt(t *testing.T) { // PAY-AC33, PAY-AC34
	t.Parallel()
	f := newFolder(t, 1)
	z := f.zips(nil, func(o *hosted.ExportOptions) { o.Main.Now = nil })
	days := []string{time.Now().UTC().AddDate(0, 0, 7).Format(time.DateOnly)}
	z.makes(0)
	days = append(days, time.Now().UTC().AddDate(0, 0, 7).Format(time.DateOnly)) // it may be midnight meanwhile
	is, err := z.zips.Of(f.ids[0])
	f.must(err)
	if is.Ready == nil || is.Failed || !slices.Contains(days, is.Ready.Until.Format(time.DateOnly)) {
		t.Fatalf("PAY-AC33 it stands %+v, want a file until %v", is, days)
	}
	whole, err := zip.OpenReader(filepath.Join(f.dir, "exports", is.Ready.ID+".zip"))
	f.must(err)
	defer whole.Close()
	var names []string
	for _, one := range whole.File {
		names = append(names, one.Name)
	}
	if all := strings.Join(names, " "); !strings.Contains(all, "about.txt") || !strings.Contains(all, "forms.csv") {
		t.Errorf("PAY-AC34 in the file there are %q", names)
	}
}

// TestTheOldOneCanBeHadUntilTheNewOneIsThere, and whoever asks meanwhile begins no second one.
func TestTheOldOneCanBeHadUntilTheNewOneIsThere(t *testing.T) { // PAY-AC33, E20
	t.Parallel()
	f := newFolder(t, 1)
	came, goes := make(chan struct{}), make(chan error)
	w := &numbered{then: func(_ context.Context, n int64, _ string) error {
		if n == 1 {
			return nil
		}
		came <- struct{}{}
		return <-goes
	}}
	z := f.zips(w, nil)
	z.makes(0)
	for _, end := range []struct {
		err  error
		want string
	}{{errors.New("a page is damaged"), "failed, file 1"}, {nil, "file 3"}} {
		z.asks(0)
		support.Within(t, support.Hangs, came, "the new file to be begun")
		f.is("E20 while it is made it stands", z.stands(0), "making, file 1")
		z.asks(0)
		goes <- end.err
		z.settled()
		f.is(fmt.Sprintf("E20 after it ended with %v it stands", end.err), z.stands(0), end.want)
	}
	if n := w.begun.Load(); n != 3 {
		t.Errorf("PAY-AC33 %d files were begun, want 3", n)
	}
	f.is("E20 in the end there is", f.inFolder(), "file 3.zip")
}

// TestAFileThatCanNotBeMadeFails, wherever its making breaks: no part of it is left, nobody is
// told that it is there, and the next one is made once the trouble is over.
func TestAFileThatCanNotBeMadeFails(t *testing.T) { // PAY-AC33, E20
	t.Parallel()
	exports := func(f *folder) string { return filepath.Join(f.dir, "exports") }
	for what, tt := range map[string]struct {
		writes func(ctx context.Context, to io.Writer) error // in place of the file; nil writes it
		room   func(f *folder) (uint64, error)
		before func(f *folder) error
		mended func(f *folder) error
	}{
		"it can't be written":   {writes: func(context.Context, io.Writer) error { return syscall.ENOSPC }},
		"a bug":                 {writes: func(context.Context, io.Writer) error { panic("zz") }},
		"it can't be kept":      {writes: func(_ context.Context, to io.Writer) error { return to.(io.Closer).Close() }}, //nolint:forcetypeassert // it is a file
		"the room is not known": {room: func(*folder) (uint64, error) { return 0, errors.New("no such disk") }},
		"there is no room":      {room: func(*folder) (uint64, error) { return 100 << 20, nil }},
		"its folder goes away":  {room: func(f *folder) (uint64, error) { return 1 << 50, os.RemoveAll(exports(f)) }},
		"its folder can't be made": {before: func(f *folder) error { return os.WriteFile(exports(f), nil, 0o600) },
			mended: func(f *folder) error { return os.Remove(exports(f)) }},
		// Whether what was written is on the disk to stay can't be asked then.
		"its folder can't be read": {writes: func(_ context.Context, to io.Writer) error {
			return os.Chmod(filepath.Dir(to.(*os.File).Name()), 0o300)
		},
			mended: func(f *folder) error { return os.Chmod(exports(f), 0o700) }},
		"its database is away": {before: func(f *folder) error { return os.Rename(f.file(0), f.file(0)+".away") },
			mended: func(f *folder) error { return os.Rename(f.file(0)+".away", f.file(0)) }},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			if what == "its folder can't be read" && os.Geteuid() == 0 {
				t.Skip("root reads every folder")
			}
			f := newFolder(t, 1)
			var fine atomic.Bool
			w := new(numbered)
			z := f.zips(w, func(o *hosted.ExportOptions) {
				o.TakeOut = func(ctx context.Context, to io.Writer, m *service.Main, id string, own *store.Store) error {
					if err := w.write(ctx, to, m, id, own); err != nil || fine.Load() || tt.writes == nil {
						return err
					}
					return tt.writes(ctx, to)
				}
				o.Room = func(string) (uint64, error) {
					if fine.Load() || tt.room == nil {
						return 1 << 50, nil
					}
					return tt.room(f)
				}
			})
			if tt.before != nil {
				f.must(tt.before(f))
			}
			for range 2 { // as often as somebody presses "Try again"
				z.makes(0)
				f.is("PAY-AC33 it stands", z.stands(0), "failed")
			}
			if tt.mended != nil {
				f.must(tt.mended(f))
			}
			f.is("PAY-AC33 on the disk is left", f.inFolder(), "")
			f.hasTold("PAY-AC33 of a file that failed")

			fine.Store(true)
			z.makes(0)
			want := fmt.Sprint("file ", w.begun.Load())
			f.is("PAY-AC33 once the trouble is over it stands", z.stands(0), want)
			f.is("PAY-AC33 and on the disk there is", f.inFolder(), want+".zip")
			f.hasTold("PAY-AC33 then", "owner zz-ada@people.example "+itIsReady)
		})
	}
}

// TestAPlaceThatIsTakenOnTheDisk: a folder stands where the file has to be, before it is whole or
// afterwards. It fails, and says so.
func TestAPlaceThatIsTakenOnTheDisk(t *testing.T) { // PAY-AC33, E20
	t.Parallel()
	for _, ending := range []string{".part", ".zip"} {
		t.Run(ending, func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 1)
			z := f.zips(new(numbered), nil)
			x, _, err := z.base.AskExport(f.ids[0], z.ada)
			f.must(err)
			taken := filepath.Join(f.dir, "exports", x.ID+ending)
			f.must(os.MkdirAll(filepath.Join(taken, "in it"), 0o700))
			z.zips.Recover()
			z.settled()
			f.is("PAY-AC33 it stands", z.stands(0), "failed")
			f.hasTold("PAY-AC33 of a file that failed")
			f.must(os.RemoveAll(taken))
			f.is("PAY-AC33 on the disk is left", f.inFolder(), "")
		})
	}
}

// TestTheRoomOnTheDiskIsCountedOnce: a file is begun where the disk has as much as its database
// takes and 100 MB more, beside what another one that is being made has still to write. One byte
// less is too little.
func TestTheRoomOnTheDiskIsCountedOnce(t *testing.T) { // E20, review 5
	t.Parallel()
	const spare = 104857600 // 100 MB
	for what, tt := range map[string]struct {
		written func(first int64) int64 // of the other one, by what its database takes; nil is no other one
		owed    func(first int64) int64
	}{
		"alone":                               {nil, func(int64) int64 { return 0 }},
		"another has written nothing":         {func(int64) int64 { return 0 }, func(first int64) int64 { return first }},
		"another has written a part":          {func(int64) int64 { return 5000 }, func(first int64) int64 { return first - 5000 }},
		"another is larger than its database": {func(first int64) int64 { return 3 * first }, func(int64) int64 { return 0 }},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 2)
			f.fills(0, func(s *store.Store) error { // so that the two differ
				_, err := s.DB().Exec("CREATE TABLE zz_much AS SELECT randomblob(200000) AS much")
				return err
			})
			size := func(n int) (bytes int64) {
				f.fills(n, func(s *store.Store) (err error) { bytes, err = store.Size(s); return err })
				return bytes
			}
			first, second := size(0), size(1)
			var free atomic.Uint64
			free.Store(1 << 50)
			came, goes := make(chan struct{}), make(chan struct{})
			w := new(numbered)
			z := f.zips(w, func(o *hosted.ExportOptions) {
				o.Room = func(string) (uint64, error) { return free.Load(), nil }
				o.TakeOut = func(ctx context.Context, to io.Writer, m *service.Main, id string, own *store.Store) error {
					if id != f.ids[0] {
						return w.write(ctx, to, m, id, own)
					}
					_, err := to.Write(make([]byte, tt.written(first)))
					came <- struct{}{}
					<-goes
					return err
				}
			})
			if tt.written != nil {
				z.asks(0)
				support.Within(t, support.Hangs, came, "the first to be under way")
			}
			enough := uint64(second + tt.owed(first) + spare)
			ends := func(want string) {
				t.Helper()
				z.asks(1)
				support.Comes(t, "the second to end", func() (any, bool) { is := z.stands(1); return is, !strings.Contains(is, "making") })
				f.is(fmt.Sprintf("E20 with %d bytes free, where %d are enough, the second stands", free.Load(), enough), z.stands(1), want)
			}
			free.Store(enough - 1)
			ends("failed")
			free.Store(enough)
			ends("file 1")
			close(goes)
			z.settled()
			// Nothing is owed any more once the other is over.
			free.Store(uint64(second + spare))
			ends("file 2")
			z.settled()
		})
	}
}

// TestTheServiceMakesTwoAtATime, and the third when one of them is over.
func TestTheServiceMakesTwoAtATime(t *testing.T) { // PAY-AC33, E20
	t.Parallel()
	synctest.Test(t, func(t *testing.T) { // or a third could be begun a moment after it was looked for
		f := newFolder(t, 3)
		f.from(night)
		goes := make(chan struct{})
		let := sync.OnceFunc(func() { close(goes) })
		defer let()
		w := &numbered{then: func(context.Context, int64, string) error { <-goes; return nil }}
		z := f.zips(w, nil)
		for n := range 3 {
			z.asks(n)
		}
		begun := func(when string, want int64) {
			t.Helper()
			support.Passes(time.Second)
			if n := w.begun.Load(); n != want {
				t.Errorf("E20 %s %d files are begun, want %d", when, n, want)
			}
		}
		begun("of three that are asked for", 2)
		for n := range 3 {
			f.is(fmt.Sprintf("E20 organization %d reads", n), z.stands(n), "making")
		}
		goes <- struct{}{}
		begun("once one is over", 3)
		let()
		z.settled()
		f.hasTold("PAY-AC33", slices.Repeat([]string{"owner zz-ada@people.example " + itIsReady}, 3)...)
	})
}

// TestAFileOfWhatIsGoneIsNone: its row goes, as with its organization, while it waits for its
// turn or is being made. It is not begun or not kept, and nobody hears of it.
func TestAFileOfWhatIsGoneIsNone(t *testing.T) { // PAY-AC33, E20
	t.Parallel()
	f := newFolder(t, 3)
	came, goes := make(chan string, 3), make(chan struct{})
	w := &numbered{then: func(_ context.Context, _ int64, id string) error { came <- id; <-goes; return nil }}
	z := f.zips(w, nil)
	for n := range 3 {
		z.asks(n)
	}
	for range 2 {
		support.Within(t, support.Hangs, came, "two files to be begun")
	}
	for n := range 3 {
		f.must(z.base.DropExport(z.rowOf(n).ID))
	}
	close(goes)
	z.settled()
	if n := w.begun.Load(); n != 2 {
		t.Errorf("E20 %d files were begun, want the two that were there then", n)
	}
	f.is("E20 on the disk is left", f.inFolder(), "")
	f.hasTold("E20 of files that are gone")
	for n := range 3 {
		f.is(fmt.Sprintf("E20 organization %d reads", n), z.stands(n), "")
	}
}
