package hosted_test

import (
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// TestDeletedAccountsTakeOnePlaceTogether: however many accounts are deleted at once, taking their
// addresses off the forms opens one organization at a time, so that the round and the notices
// find a place. A stop ends those that wait for their turn, which the night does.
func TestDeletedAccountsTakeOnePlaceTogether(t *testing.T) { // PAY-AC39, ORG-AC30, E12
	t.Parallel()
	const accounts, other = 3, 4
	for what, stops := range map[string]bool{"all are done": false, "a stop meanwhile": true} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := newFolder(t, other+1)
				f.from(night)
				goes := make(chan struct{})
				let := sync.OnceFunc(func() { close(goes) })
				defer let()
				var mu sync.Mutex
				var began []string
				r := f.starts(setup{open: 1, behind: accounts, still: true, opens: func(id string) {
					for _, one := range f.ids[1 : 1+accounts] {
						if one == id {
							mu.Lock()
							began = append(began, id)
							mu.Unlock()
							<-goes
						}
					}
				}})
				opening := func(when string, want int) {
					t.Helper()
					support.Passes(time.Second)
					mu.Lock()
					defer mu.Unlock()
					if len(began) != want {
						t.Errorf("E12 %s %d organizations were opened for deleted accounts, want %d", when, len(began), want)
					}
				}
				defer r.stays(r.orgs.Use, 0)() // a visitor has the usual place
				for _, id := range f.ids[1 : 1+accounts] {
					r.Left([]string{id})
				}
				opening("while the first is under way", 1)
				leaves := r.stays(r.orgs.UseBehind, other)
				r.mu.Lock()
				in := r.ready[f.ids[other]]
				r.mu.Unlock()
				if in != 1 {
					t.Errorf("E12 while accounts are seen to the other work opened its organization %d times, want once", in)
				}
				leaves()
				if stops {
					r.work.Stop()
					let()
					opening("after a stop", 1)
				} else {
					let()
					opening("in the end", accounts)
				}
			})
		})
	}
}
