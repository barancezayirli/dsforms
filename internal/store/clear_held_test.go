package store

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	sqlite "modernc.org/sqlite"
)

// clearFixture seeds two forms with held spam of two ages, an accepted
// submission, and a signal, so each ClearHeld bound has something on both
// sides of it.
func clearFixture(t *testing.T) *Store {
	t.Helper()
	s := mustNew(t)
	seedForm(t, s, "f1")
	seedForm(t, s, "f2")
	now := time.Now().UTC().Truncate(time.Second)
	old := now.Add(-40 * 24 * time.Hour)
	sig := []SpamSignal{{Check: "markup", Field: "message", Match: "[url=", Weight: 6}}
	for _, h := range []struct {
		id, form string
		at       time.Time
	}{
		{"f1-new", "f1", now}, {"f1-old", "f1", old}, {"f2-new", "f2", now}, {"f2-old", "f2", old},
	} {
		if err := s.CreateHeldSubmission(heldFixture(h.id, h.form, 8, h.at), 8, 6, sig); err != nil {
			t.Fatal(err)
		}
	}
	// An accepted submission in the same form: the inbox is never in reach.
	if err := s.CreateSubmission(Submission{ID: "inbox", FormID: "f1", RawData: `{"m":"hi"}`, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	return s
}

func remaining(t *testing.T, s *Store) map[string]bool {
	t.Helper()
	rows, err := s.conn().Query("SELECT id FROM submissions")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		out[id] = true
	}
	return out
}

func TestClearHeld(t *testing.T) {
	t.Parallel()

	cutoff := time.Now().UTC().Add(-30 * 24 * time.Hour)
	cases := []struct {
		name    string
		filter  HeldFilter
		deleted []string
	}{
		{"every form", HeldFilter{Forms: access.AllForms()}, []string{"f1-new", "f1-old", "f2-new", "f2-old"}},
		// A form-bound token clears its own forms and nothing else.
		{"one form", HeldFilter{Forms: access.OnlyForms([]string{"f1"})}, []string{"f1-new", "f1-old"}},
		{"older than a cutoff", HeldFilter{Forms: access.AllForms(), HeldBefore: cutoff}, []string{"f1-old", "f2-old"}},
		{"one form and older", HeldFilter{Forms: access.OnlyForms([]string{"f2"}), HeldBefore: cutoff}, []string{"f2-old"}},
		// A scope naming no forms reaches nothing — never everything.
		{"no forms", HeldFilter{Forms: access.OnlyForms(nil)}, nil},
		{"zero scope", HeldFilter{}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := clearFixture(t)

			// The count guard must not be what makes this pass: a filter that
			// reached more than it should would be refused, and a refusal looks
			// the same as "nothing to delete". So the filter's reach is counted
			// first, on its own, and the clear must then succeed outright.
			reach, err := s.CountHeld(tc.filter)
			if err != nil {
				t.Fatalf("CountHeld: %v", err)
			}
			if reach != len(tc.deleted) {
				t.Fatalf("the filter reaches %d held submissions, want %d", reach, len(tc.deleted))
			}
			n, err := s.ClearHeld(tc.filter, len(tc.deleted))
			if err != nil {
				t.Fatalf("ClearHeld: %v", err)
			}
			if n != len(tc.deleted) {
				t.Errorf("deleted %d, want %d", n, len(tc.deleted))
			}
			left := remaining(t, s)
			for _, id := range tc.deleted {
				if left[id] {
					t.Errorf("%s survived", id)
				}
			}
			if !left["inbox"] {
				t.Fatal("an accepted submission was deleted")
			}
			if want := 5 - len(tc.deleted); len(left) != want {
				t.Errorf("%d rows left, want %d: %v", len(left), want, left)
			}
		})
	}
}

// The guard. The count and the delete run in one transaction, so spam that
// arrived after the client looked cannot be deleted unseen: a count that does
// not match deletes nothing and says what the real count is.
func TestClearHeldRefusesAMismatchedCount(t *testing.T) {
	t.Parallel()
	s := clearFixture(t)

	for _, expected := range []int{3, 5, 0} {
		n, err := s.ClearHeld(HeldFilter{Forms: access.AllForms()}, expected)
		var mm *CountMismatchError
		if !errors.As(err, &mm) {
			t.Fatalf("expected %d: err = %v, want CountMismatchError", expected, err)
		}
		if mm.Actual != 4 || n != 0 {
			t.Errorf("expected %d: actual = %d, deleted = %d; want 4 and 0", expected, mm.Actual, n)
		}
	}
	if len(remaining(t, s)) != 5 {
		t.Error("a refused clear deleted something")
	}
}

func TestClearHeldTakesTheSignalsWithIt(t *testing.T) {
	t.Parallel()
	s := clearFixture(t)
	if _, err := s.ClearHeld(HeldFilter{Forms: access.AllForms()}, 4); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.conn().QueryRow("SELECT COUNT(*) FROM spam_signals").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("%d signals outlived their submissions", n)
	}
}

// The listing and the count take the same filter the clear does, so what a
// client lists and counts is exactly what a clear with that filter deletes.
func TestHeldSubmissionsWhereAndCountHeldMatchTheClear(t *testing.T) {
	t.Parallel()
	cutoff := time.Now().UTC().Add(-30 * 24 * time.Hour)
	for _, f := range []HeldFilter{
		{Forms: access.AllForms()},
		{Forms: access.OnlyForms([]string{"f1"})},
		{Forms: access.AllForms(), HeldBefore: cutoff},
		{Forms: access.OnlyForms([]string{"f2"}), HeldBefore: cutoff},
		{},
	} {
		s := clearFixture(t)
		listed, err := s.HeldSubmissionsWhere(f, 100, 0)
		if err != nil {
			t.Fatal(err)
		}
		count, err := s.CountHeld(f)
		if err != nil {
			t.Fatal(err)
		}
		if count != len(listed) {
			t.Errorf("filter %+v: CountHeld = %d but %d were listed", f, count, len(listed))
		}
		deleted, err := s.ClearHeld(f, count)
		if err != nil {
			t.Fatalf("filter %+v: ClearHeld: %v", f, err)
		}
		if deleted != count {
			t.Errorf("filter %+v: counted %d, deleted %d", f, count, deleted)
		}
		left := remaining(t, s)
		for _, sub := range listed {
			if left[sub.ID] {
				t.Errorf("filter %+v: %s was listed but not deleted", f, sub.ID)
			}
		}
	}
}

func TestCountMismatchErrorNamesBothNumbers(t *testing.T) {
	t.Parallel()
	msg := (&CountMismatchError{Expected: 3, Actual: 7}).Error()
	if !strings.Contains(msg, "7") || !strings.Contains(msg, "3") || !strings.Contains(msg, "nothing was deleted") {
		t.Errorf("message = %q", msg)
	}
}

// ClearHeld's count and delete are one atomic step with respect to every other
// writer. Shown on a real file database, under sustained pressure: writers keep
// holding new spam while clearers keep counting and clearing.
//
// A single race does not show this. Released once, the first goroutine runs
// both of its statements on the warm connection before the others have opened
// theirs, and the calls never overlap: an earlier version of this test passed
// forty times in a row against a ClearHeld with no transaction at all. So the
// overlap is manufactured by volume, and by holding each writer back whenever it
// gets a burst of rows ahead of the clearers. Three things are held to account:
//   - a clear that succeeds deleted exactly the number it was told to expect
//   - a clear that is refused deleted nothing
//   - at the end, every row written was deleted by a clear that counted it
//
// Without the transaction a writer lands between the count and the delete, and
// the delete takes rows nobody counted.
//
// SQLITE_BUSY is not one of the failures. It means the write lock was not free
// within busy_timeout, which this much contention can produce on a slow
// machine: CI, under the race detector, starved a clearer for the full five
// seconds. A call refused that way never began, so it counted and deleted
// nothing; it is tried again. Treating it as a failure made this a test of
// lock fairness on whatever ran it.
func TestClearHeldIsAtomicUnderConcurrentWrites(t *testing.T) {
	t.Parallel()
	s := fileStore(t)
	seedForm(t, s, "f1")
	now := time.Now().UTC()
	all := HeldFilter{Forms: access.AllForms()}

	// Writers left to themselves either starve the clearers of the write lock or,
	// on a computer busy with other work, are through all their rows before a
	// clearer has had a turn, and then nothing overlapped. So a writer gets at
	// most a burst ahead: it goes on once a clearer has looked since the burst
	// began. That is also the moment a writer has to hit, between a clearer's
	// look and its clear. A burst is long enough for the queue to hold some rows:
	// with bursts of 5, a clear with no transaction got past this test on a
	// single core.
	//
	// perWriter is the least each writer writes. It goes on past that only while
	// no writer has got between a clearer's look and its clear. The deadline is
	// there so that a look that never comes fails the test, and says so, instead
	// of hanging it.
	const writers, perWriter, burst, clearers = 2, 100, 20, 2
	const limit = 2 * time.Minute
	deadline := time.Now().Add(limit)

	var written, looks, deleted, succeeded, refused, overtaken, busied atomic.Int64
	// Everyone starts together, so the writers cannot finish before a clearer
	// has had its first look.
	start := make(chan struct{})
	var writing sync.WaitGroup
	for w := 0; w < writers; w++ {
		writing.Add(1)
		go func(w int) {
			defer writing.Done()
			<-start
			before := looks.Load()
			// A failure ends the writing too: the clearers may be gone, and
			// then nobody is left to wait for.
			for i := 0; !t.Failed() && (i < perWriter || overtaken.Load() == 0); {
				if time.Now().After(deadline) {
					t.Errorf("waited %s for a writer to get between a look and a clear: %d rows written, "+
						"%d clears succeeded, %d refused, %d calls waited out the lock",
						limit, written.Load(), succeeded.Load(), refused.Load(), busied.Load())
					return
				}
				if i > 0 && i%burst == 0 {
					if looks.Load() == before {
						runtime.Gosched()
						continue
					}
					before = looks.Load()
				}
				err := s.CreateHeldSubmission(heldFixture(fmt.Sprintf("w%d-%d", w, i), "f1", 8, now), 8, 6, nil)
				if isBusy(err) {
					// Not written: the same row is tried again.
					busied.Add(1)
					continue
				}
				if err != nil {
					t.Errorf("CreateHeldSubmission: %v", err)
					return
				}
				written.Add(1)
				i++
			}
		}(w)
	}
	writersDone := make(chan struct{})
	go func() {
		writing.Wait()
		close(writersDone)
	}()

	var clearing sync.WaitGroup
	for c := 0; c < clearers; c++ {
		clearing.Add(1)
		go func(c int) {
			defer clearing.Done()
			<-start
			for {
				// Sampled before the count, not after. Read the other way
				// round, a clearer can count zero, have the last writer commit
				// and finish behind it, and then leave a row nobody clears.
				// Zero counted after the writers are known to be done is final.
				done := false
				select {
				case <-writersDone:
					done = true
				default:
				}
				want, err := s.CountHeld(all)
				if err != nil {
					t.Errorf("CountHeld: %v", err)
					return
				}
				looks.Add(1)
				if want == 0 {
					// An empty queue is not an attempt: nothing to clear yet,
					// or nothing left.
					if done {
						return
					}
					runtime.Gosched()
					continue
				}
				// One clearer lets the writers go first and one does not, so that
				// on a single core too some clears are overtaken and some not.
				if c == 0 {
					runtime.Gosched()
				}
				n, err := s.ClearHeld(all, want)
				var mismatch *CountMismatchError
				switch {
				case err == nil:
					if n != want {
						t.Errorf("a clear expecting %d deleted %d", want, n)
					}
					deleted.Add(int64(n))
					succeeded.Add(1)
				case errors.As(err, &mismatch):
					if n != 0 {
						t.Errorf("a refused clear reported %d deleted", n)
					}
					// Only a writer adds rows, so more than the clearer saw
					// means one got in between. Fewer is the other clearer.
					if mismatch.Actual > want {
						overtaken.Add(1)
					}
					refused.Add(1)
				case isBusy(err):
					// The clear never began; nothing was counted or deleted.
					if n != 0 {
						t.Errorf("a clear that could not get the lock reported %d deleted", n)
					}
					busied.Add(1)
				default:
					// Notably "counted N but deleted M": the count and the
					// delete were not one step.
					t.Errorf("ClearHeld: %v", err)
					return
				}
			}
		}(c)
	}
	close(start)
	clearing.Wait()
	// A clearer that hit an error returns early. Wait for the writers as well,
	// so none of them is still running, or reporting, when the test ends and
	// the store under them is closed.
	writing.Wait()

	left, err := s.CountHeld(all)
	if err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Errorf("%d still held after the clearers finished", left)
	}
	if written.Load() != deleted.Load() {
		t.Errorf("wrote %d and deleted %d: a clear deleted rows it did not count, or missed some",
			written.Load(), deleted.Load())
	}
	if least := int64(writers * perWriter); written.Load() < least {
		t.Errorf("wrote %d rows, want at least %d", written.Load(), least)
	}
	if succeeded.Load() == 0 {
		t.Fatal("no clear succeeded, so no delete was ever checked")
	}
	// A clear refused because there were more rows than the clearer saw is the
	// evidence that writers and clearers really overlapped: a writer got between
	// its look and its clear. Without one, this run could not have caught a clear
	// that is not atomic. The writers only stop once there is one, on a single
	// core too.
	if overtaken.Load() == 0 {
		t.Fatalf("%d clears succeeded, %d were refused, and none because of a writer: writers and clearers "+
			"never overlapped, so this run proved nothing", succeeded.Load(), refused.Load())
	}
	t.Logf("%d rows written, %d clears succeeded, %d refused (%d for a writer in between), "+
		"%d calls waited out the lock and were retried",
		written.Load(), succeeded.Load(), refused.Load(), overtaken.Load(), busied.Load())
}

// isBusy reports SQLITE_BUSY: the write lock was not free within busy_timeout.
// By the driver's error type and code rather than its text, through whatever
// wrapping the store added.
func isBusy(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code()&0xff == 5 // SQLITE_BUSY
}
