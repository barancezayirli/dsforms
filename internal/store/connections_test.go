package store

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Twenty as it is kept: one connection with its key, and what is tried again once it holds
// (T36 of phase 4; after-a-submit.md R9 and R10, AC15 and AC19, design §2, E7, E15 and E62). The
// driver is box, in waiting_test.go and runs_test.go.

const twentyTo = "twenty "

func aConnection(n int, since time.Time) Connection {
	return Connection{Kind: StepTwenty, Address: fmt.Sprintf("https://crm%d.example", n), Key: fmt.Sprintf("zz-key-%d", n), Since: since.Truncate(time.Second)}
}

// connected is the connection as it stands, in words: its address, its key, and "lost" with why.
func (b *box) connected() string {
	b.t.Helper()
	c, there, err := b.Connection(StepTwenty)
	b.must(err)
	if !there {
		if c != (Connection{}) {
			b.t.Errorf("ACT-AC15 there is no connection, and it is told as %+v", c)
		}
		return "none"
	}
	is := c.Address + " " + c.Key
	if !c.LostAt.IsZero() {
		is += " lost " + c.LostWhy
	}
	return is
}

// TestOneConnectionIsKept: the later one, address and key together, and one that holds.
func TestOneConnectionIsKept(t *testing.T) { // ACT-AC15, ACT-R10, design §2
	t.Parallel()
	b, path := inFile(t)
	b.want("ACT-AC15 before anybody connects", b.connected(), "none")
	first := aConnection(1, b.now)
	first.KeyUntil = b.now.Add(90 * 24 * time.Hour).Truncate(time.Second)
	b.must(b.Connect(first))
	got, there, err := b.Connection(StepTwenty)
	b.must(err)
	if !there || !got.Since.Equal(first.Since) || !got.KeyUntil.Equal(first.KeyUntil) || !got.LostAt.IsZero() {
		t.Errorf("ACT-AC15 the connection is %+v (%v), want %+v", got, there, first)
	}
	if lost, err := b.LoseConnection(StepTwenty, first.Key, "zz-why", b.now); err != nil || !lost {
		t.Fatalf("ACT-AC19 the connection is not lost: %v, %v", lost, err)
	}
	b.want("ACT-AC19 the key ended", b.connected(), "https://crm1.example zz-key-1 lost zz-why")
	b.must(b.Connect(aConnection(2, b.later())))
	b.want("ACT-AC19 connected again", b.connected(), "https://crm2.example zz-key-2")
	if got, _, err := b.Connection(StepTwenty); err != nil || !got.KeyUntil.IsZero() || !got.Since.Equal(b.now.Truncate(time.Second)) {
		t.Errorf("ACT-AC15 of the one before it still has %+v, %v", got, err)
	}

	// Each half would hold by itself, and the two of them together nowhere.
	colleague, err := OpenWork(path)
	b.must(err)
	defer colleague.Close()
	var both sync.WaitGroup
	for n := range 40 {
		both.Go(func() {
			if err := []*Store{b.Store, colleague}[n%2].Connect(aConnection(100+n, b.now)); err != nil {
				t.Error(err)
			}
		})
	}
	both.Wait()
	address, key, _ := strings.Cut(b.connected(), " ")
	if strings.TrimSuffix(strings.TrimPrefix(address, "https://crm"), ".example") != strings.TrimPrefix(key, "zz-key-") {
		t.Errorf("ACT-AC15 of two who connect at the same moment one's address stands beside the other's key: %s with %s", address, key)
	}
	b.want("ACT-AC15 connections", b.count("SELECT count(*) FROM connections"), 1)

	b.must(b.Disconnect(StepTwenty))
	b.want("ACT-R10 disconnected", b.connected(), "none")
	b.want("ACT-R10 rows with a key", b.count("SELECT count(*) FROM connections"), 0)
	b.must(b.Disconnect(StepTwenty)) // a second press
}

// count is one number of the data file.
func (b *box) count(query string, args ...any) (n int) {
	b.t.Helper()
	b.must(b.DB().QueryRow(query, args...).Scan(&n))
	return n
}

// TestAConnectionIsLostByItsOwnKeyAlone: a refusal of the key before it is late.
func TestAConnectionIsLostByItsOwnKeyAlone(t *testing.T) { // ACT-AC19, E62
	t.Parallel()
	b := inMemoryBox(t)
	loses := func(key string, want bool) {
		t.Helper()
		if lost, err := b.LoseConnection(StepTwenty, key, "zz-why", b.now); err != nil || lost != want {
			t.Errorf("ACT-AC19 a no to %q takes the connection %q: %v, %v; want %v", key, b.connected(), lost, err, want)
		}
	}
	loses("zz-key-1", false) // disconnected
	b.want("ACT-AC19 a no after it was disconnected", b.connected(), "none")
	b.must(b.Connect(aConnection(2, b.now)))
	loses("zz-key-1", false)
	loses("", false)
	b.want("ACT-AC19 a late no to the old key", b.connected(), "https://crm2.example zz-key-2")
	loses("zz-key-2", true)
	since := b.now
	b.later()
	_, err := b.LoseConnection(StepTwenty, "zz-key-2", "zz-other", b.now)
	b.must(err)
	if c, _, err := b.Connection(StepTwenty); err != nil || !c.LostAt.Equal(since.Truncate(time.Second)) {
		t.Errorf("ACT-AC19 it is lost since %v, %v, want since the first no, %v", c.LostAt, err, since)
	}
	b.must(b.ConnectionHolds(StepTwenty, "zz-key-1"))
	if b.connected() == "https://crm2.example zz-key-2" {
		t.Error("ACT-AC19 a late yes to the old key brings the new one back")
	}
	b.must(b.ConnectionHolds(StepTwenty, "zz-key-2"))
	b.want("ACT-AC19 a yes to its key", b.connected(), "https://crm2.example zz-key-2")
}

// missedInTwenty has messages with a run of Twenty and one of a webhook, each of which failed in another
// way, and one for each thing that is not to be tried.
func missedInTwenty(b *box) (tried, left []string) {
	b.t.Helper()
	b.has("f1", twentyTo, hookTo)
	b.has("f2", twentyTo)
	b.must(b.CreateForm(Form{ID: "f3", Name: "Off"}))
	b.must(b.CreateForm(Form{ID: "f4", Name: "Removed"}))
	off, gone := b.has("f3", twentyTo), b.has("f4", twentyTo)
	comes := func(id, form string) {
		_, err := b.TakeSubmission(b.typed(id, form), NoLimit())
		b.must(err)
	}
	fails := func(id string, why Why) {
		run := b.claims(id, StepTwenty)
		b.must(b.RunFailed(run.ID, why, "zz-said", b.now, time.Time{}))
	}
	for i, why := range []Why{WhyTries, WhyRefused, WhyCopy, WhyOld, "lost"} { // whatever the reason
		id := fmt.Sprint("t", i)
		comes(id, "f1")
		fails(id, why)
		b.must(b.RunFailed(b.claims(id, StepWebhook).ID, WhyRefused, "zz-other", b.now, time.Time{}))
		tried = append(tried, id)
	}
	comes("t-other", "f2")
	fails("t-other", WhyTries)
	tried = append(tried, "t-other")

	comes("n-done", "f1")
	b.must(b.RunDone(b.claims("n-done", StepTwenty).ID, "Saved", b.now))
	comes("n-waits", "f1")
	b.must(b.RunFailed(b.claims("n-waits", StepTwenty).ID, "", "zz-later", b.now, b.now.Add(time.Hour)))
	comes("n-out", "f1")
	b.must(b.RunLeftOut(b.claims("n-out", StepTwenty).ID, WhyPlan, "Not in the plan", b.now))
	comes("n-spam", "f1")
	fails("n-spam", WhyTries)
	_, err := b.HoldByHand("n-spam", "ada", NoLimit())
	b.must(err)
	for id, form := range map[string]string{"n-off": "f3", "n-gone": "f4"} {
		comes(id, form)
		fails(id, WhyTries)
	}
	b.must(b.SwitchOffStep(off[0]))
	b.must(b.RemoveStep(gone[0]))
	return tried, []string{"n-done", "n-waits", "n-out", "n-spam", "n-off", "n-gone"}
}

// TestAllThatWasMissedIsTriedOnce: of every form, whatever it failed for, and nothing else.
func TestAllThatWasMissedIsTriedOnce(t *testing.T) { // ACT-AC19, ACT-R10, E7, E59
	t.Parallel()
	b := inMemoryBox(t)
	tried, left := missedInTwenty(b)
	was := map[string]string{}
	for _, id := range left {
		was[id] = b.ran(id)
	}
	n, err := b.TryMissed(StepTwenty)
	b.must(err)
	b.want("ACT-AC19 how many it says", n, len(tried))
	b.want("ACT-AC19 what is due", b.dueInTwenty(), strings.Join(slices.Sorted(slices.Values(tried)), ", "))
	for _, id := range left {
		b.want("ACT-AC19 "+id+", which is not to be tried", b.ran(id), was[id])
	}
	for _, id := range tried {
		if id != "t-other" {
			b.want("ACT-R7 the webhook of "+id, strings.Contains(b.ran(id), "webhook failed refused 1"), true)
		}
	}
	n, err = b.TryMissed(StepTwenty)
	b.must(err)
	b.want("ACT-AC19 a second press", n, 0)

	// One try, not a new series.
	run := b.claims("t0", StepTwenty)
	if run.Tries < RunTries {
		t.Errorf("E59 after the button it has the try %d of %d left, want one try", run.Tries, RunTries)
	}
}

// dueInTwenty is the messages whose person is to be saved now.
func (b *box) dueInTwenty() string {
	b.t.Helper()
	var out []string
	for _, one := range strings.Split(b.due(), ", ") {
		if id, is := strings.CutSuffix(one, " twenty"); is {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

// TestTheButtonForAllBesideTheButtonsOfEach: however many press at once, each run is taken once.
func TestTheButtonForAllBesideTheButtonsOfEach(t *testing.T) { // ACT-AC19, E7
	t.Parallel()
	b, path := inFile(t)
	tried, _ := missedInTwenty(b)
	colleague, err := OpenWork(path)
	b.must(err)
	defer colleague.Close()
	var all sync.WaitGroup
	var mu sync.Mutex
	taken := 0
	took := func(n int, err error) {
		mu.Lock()
		defer mu.Unlock()
		if taken += n; err != nil {
			t.Error(err)
		}
	}
	runs := map[string]string{}
	for _, id := range tried {
		runs[id] = b.runOf(id, StepTwenty).ID
	}
	for _, s := range []*Store{b.Store, colleague} {
		all.Go(func() { took(s.TryMissed(StepTwenty)) })
		for _, id := range tried {
			all.Go(func() {
				mine, err := s.AgainRun(runs[id], b.now)
				took(map[bool]int{true: 1}[mine], err)
			})
		}
	}
	all.Wait()
	b.want("ACT-AC19 presses that took a run", taken, len(tried))
}

// TestTheButtonForAllIsOneWrite, however many were missed: nobody else's write waits behind many.
func TestTheButtonForAllIsOneWrite(t *testing.T) { // ACT-AC19, E7
	t.Parallel()
	b := inMemoryBox(t)
	missedInTwenty(b)
	if _, err := b.DB().Exec("CREATE TRIGGER zz_no BEFORE UPDATE ON runs WHEN NEW.state = 'waits' AND OLD.state = 'failed' AND OLD.submission_id = 't-other' BEGIN SELECT RAISE(ABORT, 'zz-disk'); END"); err != nil {
		t.Fatal(err)
	}
	if n, err := b.TryMissed(StepTwenty); err == nil || n != 0 {
		t.Errorf("ACT-AC19 one of them can't be written, and it says %d, %v; want an error", n, err)
	}
	b.want("ACT-AC19 those that are tried all the same", b.dueInTwenty(), "")
}

// TestAFormSavesInTwentyOnce: a second step of the kind is refused, also while the first is off.
func TestAFormSavesInTwentyOnce(t *testing.T) { // ACT-AC2, D10, E66
	t.Parallel()
	b := newBox(t, t.TempDir()+"/data.db")
	b.has("f2", twentyTo) // another form's is its own
	var both sync.WaitGroup
	said := make([]error, 6)
	for i := range said {
		both.Go(func() { _, said[i] = b.AddStep(Step{FormID: "f1", Kind: StepTwenty, On: i%2 == 0}) })
	}
	both.Wait()
	b.want("ACT-AC2 steps to Twenty added by six at once", len(slices.DeleteFunc(slices.Clone(said), func(err error) bool { return err != nil })), 1)
	for _, err := range said {
		if err != nil && !errors.Is(err, ErrStepTwice) {
			t.Errorf("E66 a second one is answered %v, want ErrStepTwice", err)
		}
	}
	b.want("ACT-AC2 the steps", strings.Count(b.listed("f1"), "twenty"), 1)
}
