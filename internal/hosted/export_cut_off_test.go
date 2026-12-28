package hosted_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// A file whose making was cut off, by a stop, a kill or a database that says nothing: it is made
// anew, or it is said that it failed, and nobody reads for ever that it is being made (T28,
// reviews 2 and 8).

// TestAStopLeavesAFileToTheNextStart: one that is being made, and one that waits for its turn. No
// part of either is left, a stop counts as no try, however many there are, and each is told of once.
func TestAStopLeavesAFileToTheNextStart(t *testing.T) { // PAY-AC33, review 8
	t.Parallel()
	f := newFolder(t, 3)
	came := make(chan struct{}, 3)
	w := &numbered{then: func(ctx context.Context, _ int64, _ string) error {
		came <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	}}
	z := f.zips(w, nil)
	for n := range 3 {
		z.asks(n)
	}
	for stop := range 3 { // one more than a file may be cut off by itself
		if stop > 0 {
			z = f.zips(w, nil)
			z.zips.Recover()
		}
		for range 2 {
			support.Within(t, support.Hangs, came, "two files to be begun")
		}
		z.stops()
		f.is(fmt.Sprintf("PAY-AC33 after stop %d on the disk is left", stop+1), f.inFolder(), "")
		f.is(fmt.Sprintf("E20 after stop %d the files are", stop+1), f.list(-1, "SELECT state || ' ' || begun FROM exports"), "making 0, making 0, making 0")
		if t.Failed() {
			t.FailNow() // no later start begins them, and this would wait for it
		}
	}
	f.hasTold("PAY-AC33 of files that are not there")
	w = new(numbered)
	z = f.zips(w, nil)
	z.zips.Recover()
	z.settled()
	f.is("PAY-AC33 in the end there are", f.inFolder(), "file 1.zip, file 2.zip, file 3.zip")
	ready := "owner zz-ada@people.example " + itIsReady
	f.hasTold("PAY-AC33", ready, ready, ready)
}

// TestAStopThatCanNotTakeBackTheTry leaves the file to the next start all the same.
func TestAStopThatCanNotTakeBackTheTry(t *testing.T) { // PAY-AC33, review 8
	t.Parallel()
	f := newFolder(t, 1)
	came := make(chan struct{})
	z := f.zips(&numbered{then: func(ctx context.Context, _ int64, _ string) error {
		came <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	}}, nil)
	z.asks(0)
	support.Within(t, support.Hangs, came, "the file to be begun")
	f.sql(-1, "CREATE TRIGGER zz_full BEFORE UPDATE ON exports BEGIN SELECT RAISE(ABORT, 'no room on the disk'); END")
	z.stops()
	f.sql(-1, "DROP TRIGGER zz_full")
	f.is("PAY-AC33 after the stop there is", f.list(-1, "SELECT state || ' ' || begun FROM exports"), "making 1")
	z = f.zips(new(numbered), nil)
	z.zips.Recover()
	z.settled()
	f.is("PAY-AC33 after the next start it stands", z.stands(0), "file 1")
}

// TestAFileInNobodysHandIsTakenUpTwice: by a start, by whoever looks and by whoever asks for one,
// where its making broke off once at most. After the second time it has failed. What was written
// of it is gone.
func TestAFileInNobodysHandIsTakenUpTwice(t *testing.T) { // PAY-AC33, E20, reviews 2 and 8
	t.Parallel()
	for how, does := range map[string]func(z *zipping){
		"a start":        func(z *zipping) { z.zips.Recover() },
		"somebody looks": func(z *zipping) { z.stands(0) },
		"somebody asks":  func(z *zipping) { z.asks(0) },
	} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			for begun, want := range []string{"file 1", "file 1", "failed"} {
				f := newFolder(t, 1)
				z := f.zips(new(numbered), nil)
				x, _, err := z.base.AskExport(f.ids[0], z.ada)
				f.must(err)
				for range begun {
					f.must(z.base.ExportBegun(x.ID))
				}
				f.must(os.MkdirAll(filepath.Join(f.dir, "exports"), 0o700))
				f.must(os.WriteFile(filepath.Join(f.dir, "exports", x.ID+".part"), []byte("half"), 0o600))
				does(z)
				z.settled()
				f.is(fmt.Sprintf("PAY-AC33 begun %d times before, it stands", begun), z.stands(0), want)
				z.zips.Sweep(f.now())
				left := ""
				if want != "failed" {
					left = want + ".zip"
				}
				f.is(fmt.Sprintf("PAY-AC33 begun %d times before, on the disk there is", begun), f.inFolder(), left)
			}
		})
	}
}

// TestWhateverTheMainDatabaseRefusesAFileComesToAnEnd: each question that somebody's asking for a
// file has of it is refused in turn, alone and with all after it. Then nobody reads for ever that
// it is being made, a file that can be had is whole, the disk has that one alone, one email at most
// says that it is there, and the next one that is asked for is made.
func TestWhateverTheMainDatabaseRefusesAFileComesToAnEnd(t *testing.T) { // PAY-AC33, E15, E20, reviews 2 and 7
	t.Parallel()
	const parts = 2 // side by side, for the time that it takes
	for part := range parts {
		t.Run(fmt.Sprintf("part %d of %d", part+1, parts), func(t *testing.T) {
			t.Parallel()
			comesToAnEnd(t, part, parts)
		})
	}
}

// nextFileAfter is how long it takes until one more file may be asked for.
const nextFileAfter = 5 * time.Hour

func comesToAnEnd(t *testing.T, part, parts int) {
	t.Helper()
	f := newFolder(t, 1)
	w := new(numbered)
	z := f.zips(w, nil)
	z.makes(0)
	had := z.stands(0)
	q := dbfail.Watch(t, z.base.DB())
	q.WithWhatIsLeft()
	told := len(f.all())
	var said error
	asked := q.EachOf(t, part, parts, func() {
		f.later(f.now().Add(2*nextFileAfter + time.Minute)) // two are asked for each time (P1)
		said = z.zips.Ask(f.ids[0], z.ada)
		z.settled()
	}, func(refused string) {
		q.Unwatched(func() {
			is := z.stands(0)
			z.settled()
			made, new := fmt.Sprint("file ", w.begun.Load()), len(f.all())-told
			switch {
			case is == "failed, "+had && new == 0: // and the one from before is there
			case is == had && said != nil && new == 0:
			case is == made && said == nil && new <= 1:
				had = made
			default:
				t.Errorf("PAY-AC33 %s it stands %q where there was %q, whoever asked is told %v, and %d emails went out", refused, is, had, said, new)
			}
			f.is("PAY-AC33 "+refused+" on the disk there is", f.inFolder(), had+".zip")

			before := len(f.all())
			z.makes(0)
			had = fmt.Sprint("file ", w.begun.Load())
			f.is("PAY-AC33 after it was made "+refused+" the next one stands", z.stands(0), had)
			f.is("PAY-AC33 after it was made "+refused+" on the disk there is", f.inFolder(), had+".zip")
			told = len(f.all())
			if told != before+1 {
				t.Errorf("PAY-AC33 after it was made %s the next one has %d emails, want 1", refused, told-before)
			}
		})
	})
	if asked < 8 { // a note that it is asked for, begun, ready, and its email, at least
		t.Errorf("a file takes %d questions, so this looks past most of them", asked)
	}
}

// TestAStartThatCanNotReadWhichFilesThereAreRemovesNone, nor does such a night. Whoever
// looks later has the one made that was being made.
func TestAStartThatCanNotReadWhichFilesThereAreRemovesNone(t *testing.T) { // PAY-AC33, E15, review 2
	t.Parallel()
	f := newFolder(t, 2)
	z := f.zips(new(numbered), nil)
	z.makes(0)
	_, _, err := z.base.AskExport(f.ids[1], z.ada)
	f.must(err)
	const rows = "SELECT id || state || begun || mail FROM exports ORDER BY id"
	before, q := f.list(-1, rows), dbfail.Watch(t, z.base.DB())
	for what, does := range map[string]func(){"a start": z.zips.Recover, "a night": func() { z.zips.Sweep(f.now().AddDate(1, 0, 0)) }} {
		q.During(func(int) bool { return true }, func() { does(); z.settled() })
		f.is("E15 after "+what+" on the disk there is", f.inFolder(), "file 1.zip")
		f.is("E15 after "+what+" the rows are", f.list(-1, rows), before)
	}
	z.stands(1) // which takes it up
	z.settled()
	f.is("PAY-AC33 once it can be read the other one stands", z.stands(1), "file 2")
}
