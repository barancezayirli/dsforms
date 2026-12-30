package hosted

import (
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
)

// What a suspension owes when something goes wrong: a failed read, and a program stopped in the middle
// of pausing.

// TestARestoreChargesAgainWithoutALineOfTheStop: stopped between the pause at Stripe and its line, the
// log has a suspension and a restore and nothing else, and still owes that Stripe goes on.
func TestARestoreChargesAgainWithoutALineOfTheStop(t *testing.T) { // LCH-R14, design E8c
	t.Parallel()
	all := readDeeds([]service.LogLine{
		{Did: service.DidSuspend, About: "one", End: service.EndDone},
		{Did: service.DidRestore, About: "one", End: service.EndDone},
	})
	if got := all["one"].owes; got != service.DidCharge {
		t.Errorf("it owes %q, want %q", got, service.DidCharge)
	}
}

// TestDaysThatCantBeReadDecideNothing: a late payment isn't counted as older than it may be.
func TestDaysThatCantBeReadDecideNothing(t *testing.T) { // LCH-R14, design E8
	t.Parallel()
	main, err := service.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = main.Close() })
	b := &Background{o: BackgroundOptions{Main: main, Now: time.Now}}
	if _, err := main.DB().Exec("DROP TABLE service_log"); err != nil {
		t.Fatal(err)
	}
	if ends, err := b.endsUnpaid("one", time.Now().AddDate(0, 0, -20), false); err == nil {
		t.Errorf("the two weeks are over at %v, want an error", ends)
	}
}
