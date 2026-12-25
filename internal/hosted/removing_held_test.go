package hosted_test

import (
	"context"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// TestOneThatIsHeldHoldsUpNoOtherDeletion: somebody who is still in an organization, reading
// slowly, keeps its files, and the others that are being deleted are finished all the same.
func TestOneThatIsHeldHoldsUpNoOtherDeletion(t *testing.T) { // PAY-AC37, F7
	t.Parallel()
	f := newFolder(t, 2)
	r := f.starts(setup{})
	for n, id := range f.ids {
		if err := r.base.DeleteOrganization(id, called(n), f.ada); err != nil {
			t.Fatal(err)
		}
	}
	all, err := r.base.BeingDeleted()
	if err != nil || len(all) != 2 {
		t.Fatalf("there are %v, %v", all, err)
	}
	in, leaves, left := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		left <- r.orgs.UseBehind(context.Background(), all[0].ID, func(*orgs.Org) error {
			close(in)
			<-leaves
			return nil
		})
	}()
	support.Within(t, support.Hangs, in, "the one who is in the first")
	// One pass alone, a night's: the start makes two, and the second would hide a wait.
	night := make(chan struct{})
	go func() {
		defer close(night)
		r.Round(context.Background())
	}()
	deadline := time.Now().Add(support.Hangs)
	for {
		now, err := r.base.BeingDeleted()
		if err != nil {
			t.Fatal(err)
		}
		if len(now) == 1 && now[0].ID == all[0].ID {
			break
		}
		if time.Now().After(deadline) {
			t.Errorf("PAY-AC37 behind the one that is held there are still %v", now)
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	close(leaves)
	if err := support.Within(t, support.Hangs, left, "their leaving"); err != nil {
		t.Fatal(err)
	}
	support.Within(t, support.Hangs, night, "the end of the night")
	r.settled()
	if now, err := r.base.BeingDeleted(); err != nil || len(now) != 0 {
		t.Errorf("PAY-AC37 once they have left there is still %v, %v", now, err)
	}
}
