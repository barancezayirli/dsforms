package twenty_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/reach"
	"github.com/barancezayirli/formward/internal/twenty"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
)

// What a Twenty can cost us, or learn of us, by failing: no word about our network, a bound on
// the memory, and one on the time.

// ofOurs is what an error of net has and a run may not show: an address, a port, a name, or
// what was done to find it.
var ofOurs = regexp.MustCompile(`(?i)\d+\.\d+|:\d+|\[|lookup|dial|resolv|->|\.example|localhost|0x`)

// tellsNothingOfOurs holds an error to words of our own.
func (d *driver) tellsNothingOfOurs(what string, err error) {
	d.t.Helper()
	d.tellsNothing(err)
	d.ends(what, err, "away")
	if err == nil {
		return
	}
	for _, said := range []string{err.Error(), fmt.Sprintf("%v", err), fmt.Sprintf("%+v", err)} {
		if ofOurs.MatchString(said) {
			d.t.Errorf("ACT-AC49 %s: the error tells of our network: %q", what, said)
		}
	}
}

// breaks is a connection that ends with an error of its own, as one of the system's does.
type breaks struct {
	net.Conn
	with error
}

func (b breaks) Read([]byte) (int, error) { return 0, b.with }

// TestAnErrorTellsNothingOfOurNetwork: which resolver we ask, from which address we call, and
// what a name leads to stand in the errors of net, and a run shows its error to whoever typed
// the address.
func TestAnErrorTellsNothingOfOurNetwork(t *testing.T) { // ACT-AC49, ACT-AC18
	const resolver, source = "10.0.0.53:53", "10.1.2.3"
	from := net.TCPAddrFromAddrPort(netip.MustParseAddrPort(source + ":40000"))
	to := net.TCPAddrFromAddrPort(netip.MustParseAddrPort(twentytest.At))
	op := func(does string, why error) error {
		return &net.OpError{Op: does, Net: "tcp", Source: from, Addr: to, Err: why}
	}
	names := map[string]error{
		"no such name":            &net.DNSError{Err: "no such host", Name: "crm.example.com", Server: resolver, IsNotFound: true},
		"a resolver in trouble":   &net.DNSError{Err: "server misbehaving", Name: "crm.example.com", Server: resolver, IsTemporary: true},
		"a resolver that is away": &net.DNSError{Err: "read udp " + source + ":5353->" + resolver + ": i/o timeout", Name: "crm.example.com", Server: resolver, IsTimeout: true},
		"another error":           errors.New("lookup crm.example.com on " + resolver + ": no route"),
	}
	dials := map[string]error{
		"refused": op("dial", syscall.ECONNREFUSED), "no way there": op("dial", syscall.EHOSTUNREACH), "no network": op("dial", syscall.ENETUNREACH),
		"too late": op("dial", context.DeadlineExceeded), "another error": errors.New("dial tcp " + source + ":40000->" + twentytest.At),
	}
	reads := map[string]error{"reset": op("read", syscall.ECONNRESET), "too late": op("read", syscall.ETIMEDOUT)}

	all := map[string]func(*driver){}
	for what, why := range names {
		all["its name, "+what] = func(d *driver) {
			d.guard.Lookup = func(context.Context, string) ([]netip.Addr, error) { return nil, why }
		}
	}
	for what, why := range dials {
		all["a connection, "+what] = func(d *driver) {
			d.guard.Connect = func(*net.Dialer, context.Context, string, string) (net.Conn, error) { return nil, why }
		}
	}
	for what, why := range reads {
		all["an answer, "+what] = func(d *driver) {
			connect := d.guard.Connect
			d.guard.Connect = func(by *net.Dialer, ctx context.Context, network, address string) (net.Conn, error) {
				conn, err := connect(by, ctx, network, address)
				return breaks{conn, why}, err
			}
		}
	}
	each(t, all, func(t *testing.T, d *driver, fails func(*driver)) {
		fails(d)
		for what, err := range d.asks(d.Key) {
			d.tellsNothingOfOurs(what, err)
		}
	})
	t.Run("an install, a closed port", func(t *testing.T) {
		t.Parallel()
		d := drive(t, twentytest.Today)
		closed := httptest.NewServer(d.Handler())
		closed.Close()
		_, err := twenty.New(reach.Guard{Open: true}, closed.URL, d.Key, d.now).Save(d.ctx, grace("m1"))
		d.tellsNothingOfOurs("a save", err)
	})
}

// TestAnAnswerThatLiesCostsLittle: as many small records as an answer can have, where one page
// or one record was asked for. Read into maps they cost some fifty times their bytes. What a
// call asks of memory is counted in all, kept or not, so that it doesn't matter when it is
// freed: to read the bytes alone is some 40 MB.
// It is not parallel, since the count is one for the whole program.
func TestAnAnswerThatLiesCostsLittle(t *testing.T) { // ACT-AC18
	const size, most = 8<<20 - 1<<10, 100 << 20
	full := func(begin, one, end string) http.HandlerFunc {
		n := (size - len(begin) - len(end)) / (len(one) + 1)
		body := []byte(begin + strings.Repeat(one+",", n-1) + one + end)
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", text)
			_, _ = w.Write(body)
		}
	}
	const last = `],"pageInfo":{"hasNextPage":false}}`
	list := func(kind string) http.HandlerFunc {
		return full(`{"data":{"`+kind+`":[`, `{"a":1}`, `]},"totalCount":1`+last[1:])
	}
	save := func(d *driver) error { _, err := d.client().Save(d.ctx, grace("m1")); return err }
	check := func(d *driver) error { _, err := d.client().Check(d.ctx); return err }
	fields := func(d *driver) error { _, err := d.client().Fields(d.ctx); return err }
	field := `{"name":"a"}`
	for what, tt := range map[string]struct {
		path string // of the first request that is lied to
		lie  http.HandlerFunc
		asks func(*driver) error
	}{
		"people":               {"GET /rest/people", list(people), save},
		"companies":            {"GET /rest/companies", list(companies), save},
		"the look of a check":  {"GET /rest/people", list(people), check},
		"one person":           {"POST /rest/people", full(`{"data":{"createPerson":{"id":"11111111-1111-5111-8111-111111111111","more":[`, `{"a":1}`, `]}}}`), save},
		"objects":              {"POST /metadata", full(`{"data":{"objects":{"edges":[`, `{"node":{}}`, `]}}}`), fields},
		"the fields of person": {"POST /metadata", full(`{"data":{"objects":{"edges":[{"node":{"nameSingular":"person","fieldsList":[`, field, `]}}]}}}`), fields},
		"more than one page":   {"GET /rest/people", full(`{"data":{"people":[`, `{"id":"1"}`, `]},"pageInfo":{"hasNextPage":true,"endCursor":"a"}}`), check},
	} {
		d := drive(t, twentytest.Today)
		lied := false
		d.Before = func(r twentytest.Request) http.HandlerFunc {
			if lied || r.Method+" "+r.Path != tt.path {
				return nil
			}
			lied = true
			return tt.lie
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		err := tt.asks(d)
		runtime.ReadMemStats(&after)
		d.tellsNothing(err)
		if !lied {
			t.Errorf("ACT-AC18 %s: nobody asked, so this tests nothing", what)
		}
		if took := after.TotalAlloc - before.TotalAlloc; took > most {
			t.Errorf("ACT-AC18 %s: an answer of 8 MB took %d MB of memory, want %d at most", what, took>>20, most>>20)
		} else {
			t.Logf("%s: %d MB", what, took>>20)
		}
	}
}

// TestASaveHasTwoMinutesInAll, though each answer comes in time, and the next try goes on where it
// stopped: at the same pace the save is whole after a few.
func TestASaveHasTwoMinutesInAll(t *testing.T) { // ACT-AC18, design E6
	inTime(t, func(t *testing.T, d *driver) {
		const pace = 9 * time.Second
		p := grace("m1")
		p.More = nil
		want := map[string]string{"name.firstName": "Grace", "name.lastName": "Hopper", "phones.primaryPhoneNumber": ""}
		for i := range 8 {
			f := twenty.Field{Name: fmt.Sprint("own", i), Label: fmt.Sprint("Own ", i), Type: "TEXT"}
			d.AddField(twentytest.Field{Name: f.Name, Label: f.Label, Type: f.Type})
			p.More = append(p.More, more(f, f.Label, fmt.Sprint("text ", i)))
			want[f.Name] = fmt.Sprint("text ", i)
		}
		d.Refuse("+31699999999") // so that each goes by itself
		p.More = append(p.More, more(phones, "Phone", "+31 6 9999 9999"))
		for i := range 450 { // three pages
			d.Add(people, record{"emails": record{"primaryEmail": alike(i, 1)[0]}})
		}
		p.Email.Text = "g_a_e@example.com"

		d.Before = func(twentytest.Request) http.HandlerFunc { time.Sleep(pace); return nil } // on the clock of the bubble
		tries := 0
		for done := false; !done; {
			if tries++; tries > 5 {
				t.Fatal("ACT-AC18 after five tries of two minutes the save is not done: a try begins from the start")
			}
			begun := time.Now()
			_, err := d.save(p)
			took := time.Since(begun)
			if took > 2*time.Minute {
				t.Fatalf("ACT-AC18 a try takes %s, want two minutes at most", took)
			}
			if done = err == nil; !done {
				d.ends("two minutes", err, "away")
				if took < 2*time.Minute-10*time.Second {
					t.Errorf("ACT-AC18 a try is given up after %s, want two minutes", took)
				}
			}
			time.Sleep(10 * time.Second) // what was on its way arrives
		}
		if tries == 1 {
			t.Error("ACT-AC18 all was done in one try, so this tests nothing")
		}
		d.count("who looks alike, and who wrote", people, 451)
		is := d.Live(people)[450]
		want["companyId"] = d.the(companies).ID()
		d.texts("after a few tries", is, want)
		d.count("after a few tries", links, 1)
		d.keeps("Hello from m1", "Phone", "+31 6 9999 9999")
	})
}
