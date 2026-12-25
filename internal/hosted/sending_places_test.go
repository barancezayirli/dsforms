package hosted_test

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// TestWhatIsOpenedForItsListTakesOnePlaceOfTheWorkBehind: it stays busy until the list is sent,
// and the places of the work behind are for what is soon done, such as the round (design E12).
func TestWhatIsOpenedForItsListTakesOnePlaceOfTheWorkBehind(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const lists, places = 3, 6 // of which half may be sending at once, so all three
		f := newFolder(t, lists+places)
		f.from(night)
		for n := range lists {
			f.writes(n, 1)
			f.due(night, n)
		}
		hangs := make(chan struct{})
		let := sync.OnceFunc(func() { close(hangs) })
		defer let()
		f.answers(func(string) error { <-hangs; return nil })
		r := f.starts(setup{open: places, behind: 5, polls: day})
		goes := make(chan struct{})
		leave := sync.OnceFunc(func() { close(goes) })
		defer leave()
		for n := range places { // visitors have every usual place
			go func() {
				_ = r.orgs.Use(context.Background(), f.ids[lists+n], func(*orgs.Org) error { <-goes; return nil })
			}()
		}
		support.Passes(time.Second)
		go r.SendMail(context.Background())
		support.Passes(time.Second)
		if open, _ := r.orgs.Count(); open != places+1 {
			t.Errorf("E12 with visitors in all %d places %d are open (%s), want one more for the lists", places, open, r.opened())
		}
		let()
		support.Passes(time.Minute)
		var all []string
		for n := range lists {
			all = append(all, newsOf(n, 1)...)
		}
		f.hasTold("ORG-AC20 once the mail server takes them", all...)
		leave()
		r.stops()
	})
}
