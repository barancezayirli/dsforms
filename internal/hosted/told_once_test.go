package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
)

// A notice goes out once, each way, whoever sends it and whoever comes meanwhile: a page, the
// look at what was changed, the round, or another program (ORG-AC20, ORG-R13). A send takes
// minutes here, and the clock is synctest's. The driver is in background_test.go.

// marks holds one by hand, as "Spam" on its page does.
func (r *running) marks(n int, id string) {
	r.t.Helper()
	r.must(r.orgs.Use(context.Background(), r.ids[n], func(o *orgs.Org) error {
		_, err := o.Store.HoldByHand(id, "zz-ada", hosted.NewLimits(r.base, o.ID, o.Store, o.Work, r.now).Allowance())
		return err
	}))
}

// noLimitsAt is what an install has, by the folder's clock.
type noLimitsAt struct {
	handler.NoLimits
	now func() time.Time
}

func (n noLimitsAt) Now() time.Time { return n.now() }

// givesBack presses "Not spam" for these, and returns once it is answered. On an install there
// are no limits, and nothing is ever sent again by itself.
func (r *running) givesBack(n int, install bool, ids ...string) {
	r.t.Helper()
	r.must(r.orgs.Use(context.Background(), r.ids[n], func(o *orgs.Org) error {
		h := &handler.QuarantineHandler{Store: o.Store, Notifier: emails{r.outside}, Webhook: chats{r.outside}, Work: o.Work,
			Limits: hosted.NewLimits(r.base, o.ID, o.Store, o.Work, r.now)}
		h.Hosted = !install
		if install {
			h.Limits = noLimitsAt{now: r.now}
		}
		req := httptest.NewRequest("POST", "/admin/quarantine/picked", strings.NewReader(url.Values{"do": {"restore"}, "ids": ids}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.Picked(w, req)
		if w.Code != 303 {
			return fmt.Errorf("given back it is answered %d: %s", w.Code, w.Body)
		}
		return nil
	}))
}

// Who sends a notice, and who comes while one is under way.
const (
	byHand  = "a person"
	later   = "a person who thinks it over" // and gives it back when the send is long over
	install = "a person at an install"
	look    = "the look"
	round   = "the round"
)

func TestToldOnceByAPerson(t *testing.T) { // ORG-AC20, ORG-R13, E4
	t.Parallel()
	toldOnce(t, byHand, byHand, later, look, round)
}

func TestToldOnceByTheLook(t *testing.T) { // ORG-AC20, ORG-R13, E4
	t.Parallel()
	toldOnce(t, look, byHand, later, look, round)
}

func TestToldOnceByTheRound(t *testing.T) { // ORG-AC20, ORG-R13, E4
	t.Parallel()
	toldOnce(t, round, byHand, later, look, round)
}

func TestToldOnceAtAnInstall(t *testing.T) { // ORG-AC20, ORG-AC29, GRD-AC23
	t.Parallel()
	toldOnce(t, install, install, later)
}

// toldOnce has one way of a notice under way for four minutes, sent by sends. After one and two
// minutes each of comes would send it: a person marks it as spam and gives it back. It arrives
// in the end, or it fails and goes out later.
func toldOnce(t *testing.T, sends string, all ...string) {
	for _, comes := range all {
		t.Run(comes+" comes", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := newFolder(t, 1)
				f.from(night.Add(6 * time.Hour))
				f.by(func(m *service.Main) error { return m.RoundDone(f.now()) })
				r := f.starts(setup{polls: day})
				var mu sync.Mutex
				slow, fails := "", false // the notice that takes its time, once
				f.answers(func(line string) error {
					mu.Lock()
					mine, broken := slow != "" && strings.HasPrefix(line, slow), fails
					if mine {
						slow = ""
					}
					mu.Unlock()
					if !mine {
						return nil
					}
					time.Sleep(4 * time.Minute)
					if broken {
						return errors.New("no answer")
					}
					return nil
				})
				var more atomic.Int64 // what the plan has, one more at each look
				more.Store(theirMessages)
				does := func(who, id string, first bool) {
					switch who {
					case later:
						r.marks(0, id)
						time.Sleep(10 * time.Minute)
						r.givesBack(0, sends == install, id)
					case byHand, install:
						if !first {
							r.marks(0, id)
						}
						r.givesBack(0, who == install, id)
					case look:
						f.allows(0, int(more.Add(1)))
						r.LookAtChanges(context.Background())
					case round:
						r.Round(context.Background())
					}
				}
				var want []string
				hands := sends == byHand || sends == install
				for i, one := range []struct {
					way   string
					fails bool
				}{{"email 0@", false}, {"email 0@", true}, {"chat", false}, {"chat", true}, {"email s", false}, {"email s", true}} {
					id := fmt.Sprint("m1", i)
					switch {
					case one.way == "email s" && (hands || comes == byHand || comes == later):
						continue // of a sign-up nothing is done by hand
					case one.way == "email s":
						id = fmt.Sprint("s1", i)
						f.comes(0, 0, f.now(), id)
						want = append(want, welcomed(id)...)
					case hands:
						f.holds(0, f.now(), store.Allow(f.now(), 99, 99, theirDays), id)
						want = append(want, both(0, id)...)
					default:
						f.comes(0, 0, f.now(), id)
						want = append(want, both(0, id)...)
					}
					mu.Lock()
					slow, fails = one.way, one.fails
					mu.Unlock()
					var ended sync.WaitGroup
					ended.Go(func() { does(sends, id, true) })
					for n := range 2 {
						time.Sleep(time.Minute)
						if comes != later || n == 0 {
							ended.Go(func() { does(comes, id, false) })
						}
					}
					ended.Wait()
					time.Sleep(20 * time.Minute)
					mu.Lock()
					if slow != "" {
						t.Fatalf("nothing of %s went by %q, so this tests nothing: %v", id, one.way, f.asTold())
					}
					mu.Unlock()
					if one.fails { // and whoever sends it again: a person, or the night
						if sends == install {
							does(install, id, false)
						}
						time.Sleep(day)
						r.Round(context.Background())
						time.Sleep(time.Hour)
					}
					f.hasTold(fmt.Sprintf("ORG-AC20 after %s, by %s, fails %v,", id, strings.Trim(one.way, "@"), one.fails), want...)
				}
				r.stops()
			})
		})
	}
}

// TestManyThatTakeLongerThanAnyClaim: many are given back at once, or let in at once, and are
// sent one after another for most of an hour. Every few minutes somebody else would send what
// is still owed, in this program and in another.
func TestManyThatTakeLongerThanAnyClaim(t *testing.T) { // ORG-AC20, ORG-R13
	t.Parallel()
	const many = 12
	for name, begins := range map[string]func(r *running, ids []string){
		"given back by a person": func(r *running, ids []string) { r.givesBack(0, false, ids...) },
		"let in by the look":     func(r *running, _ []string) { r.LookAtChanges(context.Background()) },
		"let in by the round":    func(r *running, _ []string) { r.Round(context.Background()) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := newFolder(t, 1)
				f.from(night.Add(6 * time.Hour))
				var ids, want []string
				for i := range many {
					ids = append(ids, fmt.Sprintf("m%02d", i))
				}
				want = append(want, both(0, ids...)...)
				if name == "given back by a person" {
					f.holds(0, f.now(), store.Allow(f.now(), many, many, theirDays), ids...)
				} else {
					f.comes(0, 0, f.now(), append(slices.Clone(ids), "s1", "s2", "s3", "s4", "s5")...)
					want = append(want, welcomed("s1", "s2", "s3", "s4", "s5")...)
				}
				f.allows(0, 3*many)
				f.answers(func(string) error { time.Sleep(3 * time.Minute); return nil })
				programs := []*running{f.starts(setup{polls: day}), f.starts(setup{polls: day})}
				var ended sync.WaitGroup
				ended.Go(func() { begins(programs[0], ids) })
				for i := range 10 {
					time.Sleep(7 * time.Minute)
					other := programs[i%2]
					ended.Go(func() { other.Round(context.Background()) })
				}
				ended.Wait()
				time.Sleep(3 * time.Hour)
				f.hasTold("ORG-AC20 hours later", want...)
				for _, r := range programs {
					r.stops()
				}
			})
		})
	}
}
