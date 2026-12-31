package weekly_test

import (
	"cmp"
	"context"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownnet"
	"github.com/barancezayirli/formward/internal/reach"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/internal/weekly"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The one driver of the tests of internal/weekly: an install with real data, on a network of its own in which the hosted
// service is one address.

const (
	theService = "http://service.example" + weekly.Path
	itsPlace   = "93.184.215.14:80"
	hour, day  = time.Hour, 24 * time.Hour
	week       = 7 * day
)

// came is one request that the service got.
type came struct {
	at           time.Time
	method, path string
	host, body   string
	header       http.Header
}

type install struct {
	t      *testing.T
	s      *store.Store
	net    *ownnet.Net
	work   *underway.Work
	sender *weekly.Sender
	ahead  atomic.Int64 // by how much the clock of the install is wrong
	looked atomic.Int64 // how often a name was looked up

	mu   sync.Mutex
	all  []came
	says http.HandlerFunc
}

// newInstall is one with the data at path, which doesn't run yet. "" is a file of its own.
func newInstall(t *testing.T, path string) *install {
	t.Helper()
	s, err := store.New(cmp.Or(path, dbfail.NewFile(t)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	in := &install{t: t, s: s, net: ownnet.New(t)}
	in.net.Name("service.example", "93.184.215.14")
	in.net.Serve(itsPlace, in.hears)
	return in
}

func (in *install) hears(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	in.mu.Lock()
	in.all = append(in.all, came{time.Now(), r.Method, r.RequestURI, r.Host, string(body), r.Header.Clone()})
	says := in.says
	in.mu.Unlock()
	if says == nil {
		says = answers(http.StatusNoContent)
	}
	says(w, r)
}

func answers(status int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }
}

// serviceSays has the service answer so from now on, nil as it does to what it takes.
func (in *install) serviceSays(how http.HandlerFunc) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.says = how
}

// got is every request until now.
func (in *install) got() []came {
	in.mu.Lock()
	defer in.mu.Unlock()
	return slices.Clone(in.all)
}

func (in *install) now() time.Time { return time.Now().Add(time.Duration(in.ahead.Load())) }

func (in *install) options() weekly.Options {
	return weekly.Options{Address: theService, Version: "4.0.0", Also: []weekly.Feature{weekly.Email}, Data: in.s, Work: in.work, Now: in.now,
		Guard: reach.Guard{
			Here: func() ([]net.Addr, error) { return nil, nil },
			Lookup: func(ctx context.Context, name string) ([]netip.Addr, error) {
				in.looked.Add(1)
				return in.net.Lookup(ctx, name)
			},
			Connect: in.net.Connect}}
}

// ready makes a sender that looks only when it is asked to.
func (in *install) ready() *install {
	in.work = new(underway.Work)
	in.sender = weekly.New(in.options())
	return in
}

// starts is a start of the program, and ends its stop.
func (in *install) starts() {
	in.ready()
	in.sender.Start()
}

func (in *install) ends() {
	in.t.Helper()
	in.work.Stop()
	ctx, done := context.WithTimeout(context.Background(), support.Hangs)
	defer done()
	if left := in.work.Wait(ctx); len(left) > 0 {
		in.t.Errorf("E18 after %v there is %v under way", support.Hangs, left)
	}
}

func (in *install) must(err error) {
	in.t.Helper()
	if err != nil {
		in.t.Fatal(err)
	}
}

// turns is the press of the owner.
func (in *install) turns(on bool) { in.t.Helper(); in.must(in.s.SendUsageData(on)) }

func (in *install) state() weekly.State {
	in.t.Helper()
	is, err := in.s.UsageData()
	in.must(err)
	return is
}

// hasSent fails unless so many requests came until now.
func (in *install) hasSent(when string, want int) {
	in.t.Helper()
	if all := in.got(); len(all) != want {
		in.t.Errorf("E18 %s there were %d requests, want %d; the last ones are %+v", when, len(all), want, all[max(0, len(all)-2):])
	}
}

// living runs a test with an install that runs, on a clock that goes on by itself when nothing else does.
func living(t *testing.T, test func(in *install)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		in := newInstall(t, "")
		in.starts()
		test(in)
		in.ends()
	})
}
