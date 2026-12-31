package weekly_test

import (
	"cmp"
	"context"
	"encoding/binary"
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
	// The next try comes within a day, by looks that are an hour apart, and is not the next hour's either.
	soonest = 22 * hour
)

// aStart is what the clock of an install says as its test begins: long after this release, also where it is set back.
var aStart = time.Date(2028, time.June, 5, 9, 0, 0, 0, time.UTC)

// came is one request that the service got.
type came struct {
	at           time.Time
	by           time.Time // the clock of the install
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
	shift  time.Duration // from the clock of the test to that of the install
	ahead  atomic.Int64  // by how much that one is wrong
	looked atomic.Int64  // how often a name was looked up

	// What happens while a report is counted, and while the name of the service is looked up, just before the connection begins.
	counting, looking func()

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
	in := &install{t: t, s: s, net: ownnet.New(t), shift: aStart.Sub(time.Now())}
	in.net.Name("service.example", "93.184.215.14")
	in.net.Serve(itsPlace, in.hears)
	return in
}

func (in *install) hears(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	in.mu.Lock()
	in.all = append(in.all, came{time.Now(), in.now(), r.Method, r.RequestURI, r.Host, string(body), r.Header.Clone()})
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

func (in *install) now() time.Time { return time.Now().Add(in.shift + time.Duration(in.ahead.Load())) }

// clockSays sets the clock of the install.
func (in *install) clockSays(at time.Time) {
	in.ahead.Store(0)
	in.ahead.Store(int64(at.Sub(in.now())))
}

// counted is the data of an install, with what happens while a report is counted.
type counted struct {
	weekly.Data
	in *install
}

func (c counted) InUse() (weekly.Report, error) {
	r, err := c.Data.InUse()
	if c.in.counting != nil {
		c.in.counting()
	}
	return r, err
}

func (in *install) options() weekly.Options {
	return weekly.Options{Address: theService, Version: "4.0.0", Also: []weekly.Feature{weekly.Email}, Data: counted{in.s, in}, Work: in.work, Now: in.now,
		Guard: reach.Guard{
			Here: func() ([]net.Addr, error) { return nil, nil },
			Lookup: func(ctx context.Context, name string) ([]netip.Addr, error) {
				in.looked.Add(1)
				if in.looking != nil {
					in.looking()
				}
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

// comes waits until the first one is there and is read. It is due with the next look.
func (in *install) comes() {
	in.t.Helper()
	for range 2 * 60 * 60 {
		if len(in.got()) > 0 {
			return
		}
		support.Passes(time.Second)
	}
	in.t.Fatal("E18 in two hours after it was turned on none came")
}

// hasSent fails unless so many requests came until now.
func (in *install) hasSent(when string, want int) {
	in.t.Helper()
	if all := in.got(); len(all) != want {
		in.t.Errorf("E18 %s there were %d requests, want %d; the last ones are %+v", when, len(all), want, all[max(0, len(all)-2):])
	}
}

// namesLeadHere has the resolver of this process answer each name with this computer, once did is over. It counts the questions.
func namesLeadHere(t *testing.T, did func()) *atomic.Int64 {
	t.Helper()
	var asked atomic.Int64
	answer := func(c net.Conn) {
		defer c.Close()
		var long [2]byte // as over TCP: how long the question is, and then it
		if _, err := io.ReadFull(c, long[:]); err != nil {
			return
		}
		q := make([]byte, binary.BigEndian.Uint16(long[:]))
		if _, err := io.ReadFull(c, q); err != nil {
			return
		}
		asked.Add(1)
		did()
		end := 12 // behind the head stands the name, in pieces that each begin with their length
		for q[end] != 0 {
			end += int(q[end]) + 1
		}
		end += 5
		is := append([]byte{q[0], q[1], 0x81, 0x80, 0, 1, 0, 0, 0, 0, 0, 0}, q[12:end]...)
		if q[end-3] == 1 { // an address of the old style
			is[7] = 1
			is = append(is, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 0, 0, 4, 127, 0, 0, 1)
		}
		_, _ = c.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(is))), is...))
	}
	before := net.DefaultResolver
	t.Cleanup(func() { net.DefaultResolver = before })
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		ours, theirs := net.Pipe()
		go answer(theirs)
		return ours, nil
	}}
	return &asked
}

// living runs a test with an install that runs, on a clock that goes on by itself when nothing else does.
func living(t *testing.T, test func(in *install)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		in := newInstall(t, "")
		in.starts()
		defer func() { in.ends() }() // also where the test gave up
		test(in)
	})
}
