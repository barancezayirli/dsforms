package hosted_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/service"
)

// A list of emails takes long to send, and a place of the work behind is for what is soon done.
// So a sender sends only where its organization may stay: in a usual place, or in the one place
// that SendMail has (design E12). Wherever else it is opened its list stays for SendMail.

// stays has somebody use an organization until the function that is given is called.
func (r *running) stays(use func(context.Context, string, func(*orgs.Org) error) error, n int) (leave func()) {
	r.t.Helper()
	goes := make(chan struct{})
	leave = sync.OnceFunc(func() { close(goes) })
	go func() {
		if err := use(context.Background(), r.ids[n], func(*orgs.Org) error { <-goes; return nil }); err != nil {
			r.t.Errorf("whoever uses organization %d is told %v", n, err)
		}
	}()
	synctest.Wait()
	return leave
}

// toldNews is who was told the news of a list, in the order of the alphabet.
func (f *folder) toldNews() string {
	return strings.Join(slices.DeleteFunc(f.all(), func(line string) bool { return !strings.HasSuffix(line, " News") }), "\n")
}

func allNews(people int, lists ...int) string {
	var all []string
	for _, n := range lists {
		all = append(all, newsOf(n, people)...)
	}
	slices.Sort(all)
	return strings.Join(all, "\n")
}

// TestLongListsKeepNoPlaceFromTheWorkBehind: visitors have every usual place, and the mail server
// answers no email to a list. There are more lists than places behind, and the round, the look at
// changes and the notices open all of those organizations. Each of these gets its work done, one
// list alone keeps a place, and once the mail server answers all are sent, each email once.
func TestLongListsKeepNoPlaceFromTheWorkBehind(t *testing.T) { // ORG-AC30, ORG-AC20, ORG-AC27, E12
	t.Parallel()
	for _, by := range []string{round, look} {
		t.Run(by, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				const usual, behind, lists = 2, 3, 8
				f := newFolder(t, usual+lists)
				f.from(night)
				var due []int
				for n := usual; n < usual+lists; n++ {
					f.writes(n, 2)
					f.comes(n, 0, f.now().Add(-time.Hour), "m1") // waits, until there is room
					due = append(due, n)
				}
				f.due(night, due...)
				if by == look {
					f.by(func(m *service.Main) error { return m.RoundDone(f.now()) })
				}
				hangs := make(chan struct{})
				let := sync.OnceFunc(func() { close(hangs) })
				defer let()
				f.answers(func(line string) error {
					if strings.HasSuffix(line, " News") {
						<-hangs
					}
					return nil
				})
				r := f.starts(setup{open: usual, behind: behind, polls: day})
				for n := range usual {
					defer r.stays(r.orgs.Use, n)()
				}
				for _, n := range due { // a change for the look, and room for the round
					f.allows(n, 5)
				}
				r.Start()
				time.Sleep(5 * time.Minute)
				synctest.Wait()
				for _, n := range due {
					f.is(fmt.Sprintf("ORG-AC30 while no list is sent, organization %d has", n), f.where(n), "m1 in, p1 in, p2 in")
				}
				var want []string
				for _, n := range due {
					want = append(want, both(n, "m1")...)
				}
				f.hasTold("ORG-AC20 while no list is sent", want...)
				if open, _ := r.orgs.Count(); open != usual+1 {
					t.Errorf("E12 with everything done but the lists %d are open (%s), want the %d of the visitors and one that sends", open, r.opened(), usual)
				}
				let()
				time.Sleep(time.Hour)
				synctest.Wait()
				f.is("ORG-AC20 an hour after the mail server answers again the lists had", f.toldNews(), allNews(2, due...))
				f.is("ORG-AC30 and noted are", f.noted(), "")
				r.stops()
			})
		})
	}
}

// TestOneThatIsOpenForOtherWorkIsNoSecondPlaceForALongList: SendMail comes to an organization
// that the round is in, while its own place has a list that is being sent.
func TestOneThatIsOpenForOtherWorkIsNoSecondPlaceForALongList(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const usual = 4 // half of which may have emails to send
		f := newFolder(t, usual+2)
		f.from(night)
		f.writes(usual, 1)
		f.writes(usual+1, 1)
		f.due(night.Add(-time.Hour), usual)
		f.due(night, usual+1)
		hangs := make(chan struct{})
		let := sync.OnceFunc(func() { close(hangs) })
		defer let()
		f.answers(func(string) error { <-hangs; return nil })
		r := f.starts(setup{open: usual, behind: 3, polls: day})
		for n := range usual {
			defer r.stays(r.orgs.Use, n)()
		}
		leave := r.stays(r.orgs.UseBehind, usual+1)
		defer leave()
		go r.SendMail(context.Background())
		time.Sleep(time.Minute)
		leave()
		time.Sleep(time.Minute)
		synctest.Wait()
		if open, _ := r.orgs.Count(); open != usual+1 {
			t.Errorf("E12 once the other work is done %d are open (%s), want the %d of the visitors and one that sends", open, r.opened(), usual)
		}
		let()
		for range 3 {
			go r.SendMail(context.Background())
			time.Sleep(time.Minute)
		}
		synctest.Wait()
		f.is("ORG-AC20 in the end the lists had", f.toldNews(), allNews(1, usual, usual+1))
		r.stops()
	})
}

// TestAListIsSentWhereAVisitorStays: what a visitor opens sends at once, and so does what the
// work behind had opened, once it is a visitor's: nobody waits for the next opening.
func TestAListIsSentWhereAVisitorStays(t *testing.T) { // ORG-AC30, ORG-AC20, E12
	t.Parallel()
	const usual, list = 1, 1
	want := allNews(2, list)
	for what, does := range map[string]func(f *folder, r *running) (leaves []func()){
		"opened by a visitor": func(_ *folder, r *running) []func() {
			return []func(){r.stays(r.orgs.Use, list)}
		},
		"opened by the work behind": func(f *folder, r *running) []func() {
			work := r.stays(r.orgs.UseBehind, list)
			time.Sleep(time.Minute)
			synctest.Wait()
			f.is("E12 in a place of the work behind the list had", f.toldNews(), "")
			visitor := r.stays(r.orgs.Use, list)
			work()
			return []func(){visitor}
		},
		"written by a visitor in there": func(f *folder, r *running) []func() {
			f.sql(list, "DELETE FROM deliveries", "DELETE FROM broadcasts")
			work := r.stays(r.orgs.UseBehind, list)
			visitor := r.stays(func(ctx context.Context, id string, do func(*orgs.Org) error) error {
				return r.orgs.Use(ctx, id, func(o *orgs.Org) error {
					r.must(r.Queue(id, func() error {
						_, err := o.Store.BroadcastToWaitlist(news(list), nil)
						return err
					}))
					return do(o)
				})
			}, list)
			time.Sleep(time.Minute)
			work()
			return []func(){visitor}
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := newFolder(t, usual+1)
				f.from(night)
				f.writes(list, 2)
				f.due(night, list)
				r := f.starts(setup{open: usual, behind: 2, polls: day})
				defer r.stays(r.orgs.Use, 0)()
				leaves := does(f, r)
				time.Sleep(time.Second)
				synctest.Wait()
				f.is("ORG-AC20 while the visitor is there the list had", f.toldNews(), want)
				f.is("ORG-AC30 and noted are", f.noted(), "")
				for _, leave := range leaves {
					leave()
				}
				synctest.Wait()
				r.stops()
			})
		})
	}
}

// TestListsAndAllElseAtRandom: visitors come and go everywhere while the round, the looks and the
// senders are at work, and places are the work behind's, a visitor's and nobody's again. Each
// email goes out once. The seed is said.
func TestListsAndAllElseAtRandom(t *testing.T) { // ORG-AC30, ORG-AC20, E12
	t.Parallel()
	seed := rand.Uint64()
	t.Logf("the seed is %d", seed)
	synctest.Test(t, func(t *testing.T) {
		const open, behind, many, visitors = 2, 3, 12, 5
		f := newFolder(t, many)
		f.from(night)
		var all []int
		for n := range many {
			f.writes(n, 3)
			f.comes(n, 0, f.now().Add(-time.Hour), "m1")
			f.allows(n, 5)
			all = append(all, n)
		}
		f.due(night, all...)
		f.answers(func(string) error { time.Sleep(3 * time.Second); return nil })
		r := f.starts(setup{open: open, behind: behind, atOnce: 3, polls: day})
		r.Start()
		var come sync.WaitGroup
		for v := range visitors {
			picks := rand.New(rand.NewPCG(seed, uint64(v)))
			come.Go(func() {
				for range 60 {
					// One who is told to come again does.
					_ = r.orgs.Use(context.Background(), f.ids[picks.IntN(many)], func(*orgs.Org) error {
						time.Sleep(time.Duration(picks.IntN(4000)) * time.Millisecond)
						return nil
					})
					if now, _ := r.orgs.Count(); now > 2*open+behind {
						t.Errorf("E12 %d are open, want at most %d for visitors and %d behind", now, 2*open, behind)
					}
				}
			})
		}
		come.Wait()
		time.Sleep(time.Hour)
		synctest.Wait()
		f.is("ORG-AC20 in the end the lists had", f.toldNews(), allNews(3, all...))
		for n := range many {
			f.is(fmt.Sprintf("ORG-AC27 organization %d has", n), f.where(n), "m1 in, p1 in, p2 in, p3 in")
		}
		f.is("ORG-AC30 and noted are", f.noted(), "")
		r.stops()
	})
}

// TestASenderThatNeverLooksHoldsUpNoOther: SendMail holds an organization open for the look of its
// sender. Where none comes it goes on to the next after a while, gives the place back and leaves
// the note, so that a later look opens it again.
func TestASenderThatNeverLooksHoldsUpNoOther(t *testing.T) { // ORG-AC30, E12, E15
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const usual = 4 // half of which may have emails to send
		f, r := withSendersThatNeverLook(t, usual)
		for look := range 2 {
			done := make(chan struct{})
			go func() { r.SendMail(context.Background()); close(done) }()
			time.Sleep(time.Minute)
			synctest.Wait()
			select {
			case <-done:
			default:
				t.Fatal("ORG-AC30 after a minute it still waits for a sender that never looks")
			}
			if open, _ := r.orgs.Count(); open != usual {
				t.Errorf("E12 after look %d %d are open, want the %d of the visitors", look+1, open, usual)
			}
			f.is("ORG-AC30 opened were", strings.Join(strings.Fields(r.opened())[usual:], " "), fmt.Sprintf("4x%d 5x%[1]d", look+1))
		}
		f.is("ORG-AC30 noted are still", f.noted(), "4 5")
	})
}

// TestAStopWaitsForNoSenderThatNeverLooks.
func TestAStopWaitsForNoSenderThatNeverLooks(t *testing.T) { // ORG-AC30, E13
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f, r := withSendersThatNeverLook(t, 4)
		done := make(chan struct{})
		go func() { r.SendMail(context.Background()); close(done) }()
		time.Sleep(time.Second)
		synctest.Wait()
		select {
		case <-done:
			t.Fatal("it does not wait for the look, so this tests nothing")
		default:
		}
		began := time.Now()
		r.work.Stop()
		<-done
		if waited := time.Since(began); waited > 0 {
			t.Errorf("E13 a stop waited %v for the look of a sender, want nothing", waited)
		}
		f.is("ORG-AC30 noted are still", f.noted(), "4 5")
		f.is("E13 opened was", strings.Join(strings.Fields(r.opened())[4:], " "), "4x1")
	})
}

// withSendersThatNeverLook is a service whose usual places are the visitors', and two more
// organizations with a list to send, whose senders do nothing.
func withSendersThatNeverLook(t *testing.T, usual int) (*folder, *running) {
	f := newFolder(t, usual+2)
	f.from(night)
	for n := range 2 {
		f.writes(usual+n, 1)
		f.due(night.Add(time.Duration(n-2)*time.Hour), usual+n)
	}
	r := f.starts(setup{open: usual, behind: 2, still: true, polls: day})
	for n := range usual {
		t.Cleanup(r.stays(r.orgs.Use, n))
	}
	return f, r
}
