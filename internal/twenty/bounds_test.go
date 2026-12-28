package twenty_test

import (
	"context"
	"encoding/json"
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
// A name that stands there again and again is no way around the bound, and no answer of Twenty's.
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
	const again = "again and again: "
	list := func(kind string) http.HandlerFunc {
		return full(`{"data":{"`+kind+`":[`, `{"a":1}`, `]},"totalCount":1`+last[1:])
	}
	save := func(d *driver) error { _, err := d.client().Save(d.ctx, grace("m1")); return err }
	check := func(d *driver) error { _, err := d.client().Check(d.ctx); return err }
	fields := func(d *driver) error { _, err := d.client().Fields(d.ctx); return err }
	field := `{"name":"a"}`
	many := func(one string, n int) string { return "[" + strings.Repeat(one+",", n-1) + one + "]" }
	page := `"people":` + many(`{"id":"1"}`, 200)
	const inUse, node = `{"name":"a","isActive":true}`, `{"node":{"nameSingular":"person","fieldsList":[]}}`
	list200, edges := many(inUse, 200), `"edges":`+many(node, 200)
	for what, tt := range map[string]struct {
		path string // of the first request that is lied to
		lie  http.HandlerFunc
		asks func(*driver) error
	}{
		again + "people":       {"GET /rest/people", full(`{"data":{`, page, `},"pageInfo":{"hasNextPage":false}}`), save},
		again + "data":         {"GET /rest/people", full(`{`, `"data":{`+page+`}`, last[1:]), save},
		again + "an id":        {"GET /rest/people", full(`{"data":{"people":[{`, `"id":"1"`, `}`+last[:1]+`}`+last[1:]), save},
		again + "a name":       {"GET /rest/people", full(`{"data":{"people":[{"id":"1",`, `"name":{"firstName":"a"}`, `}`+last[:1]+`}`+last[1:]), save},
		again + "a part":       {"GET /rest/people", full(`{"data":{"people":[{"id":"1","name":{`, `"firstName":"a"`, `}}`+last[:1]+`}`+last[1:]), save},
		again + "a look":       {"GET /rest/people", full(`{"data":{`, `"people":[{"id":"1"}]`, `}`+last[1:]), check},
		again + "a page":       {"GET /rest/people", full(`{"data":{"people":[]}`+`,`, `"pageInfo":{"endCursor":"a"}`, `}`), save},
		again + "objects":      {"POST /metadata", full(`{"data":{`, `"objects":{`+edges+`}`, `}}`), fields},
		again + "edges":        {"POST /metadata", full(`{"data":{"objects":{`, edges, `}}}`), fields},
		again + "node":         {"POST /metadata", full(`{"data":{"objects":{"edges":[{`, node[1:len(node)-1], `}]}}}`), fields},
		again + "fieldsList":   {"POST /metadata", full(`{"data":{"objects":{"edges":[{"node":{"nameSingular":"person",`, `"fieldsList":`+list200, `}}]}}}`), fields},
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
		if what != "one person" { // who is there, with more beside them than we asked
			d.ends(what, err, "away")
		}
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

// TestNoMoreIsTakenThanWasAskedFor: whoever gives more than that is not Twenty.
func TestNoMoreIsTakenThanWasAskedFor(t *testing.T) { // ACT-AC18, design E61
	save := func(d *driver) error { _, err := d.client().Save(d.ctx, grace("m1")); return err }
	check := func(d *driver) error { _, err := d.client().Check(d.ctx); return err }
	fields := func(d *driver) error { _, err := d.client().Fields(d.ctx); return err }
	list := func(n int) string {
		return `{"data":{"people":[` + strings.Repeat(`{"id":"1"},`, n-1) + `{"id":"1"}]},"pageInfo":{"hasNextPage":false}}`
	}
	objects := func(n int) string {
		return `{"data":{"objects":{"edges":[` + strings.Repeat(`{"node":{"nameSingular":"zz","fieldsList":[]}},`, n-1) + `{"node":{"nameSingular":"person","fieldsList":[]}}]}}}`
	}
	type row struct {
		request, answer string
		asks            func(*driver) error
		want            string
	}
	each(t, map[string]row{
		"200 people of 200":  {"GET /rest/people", list(200), save, "saved"},
		"201 people of 200":  {"GET /rest/people", list(201), save, "away"},
		"one person of one":  {"GET /rest/people", list(1), check, "saved"},
		"two people of one":  {"GET /rest/people", list(2), check, "away"},
		"200 objects of 200": {"POST /metadata", objects(200), fields, "saved"},
		"201 objects of 200": {"POST /metadata", objects(201), fields, "away"},
	}, func(t *testing.T, d *driver, row row) {
		done := false
		d.Before = func(r twentytest.Request) http.HandlerFunc {
			if done || r.Method+" "+r.Path != row.request {
				return nil
			}
			done = true
			return twentytest.Page(200, text, row.answer)
		}
		err := row.asks(d)
		d.tellsNothing(err)
		d.ends("what it was given", err, row.want)
	})
}

// twice is an answer in which the first member of a name stands twice, with the same value.
func twice(t *testing.T, answer, name string) string {
	t.Helper()
	key := `"` + name + `":`
	at := strings.Index(answer, key)
	if at < 0 {
		t.Fatalf("there is no %s in %s", name, answer)
	}
	var value json.RawMessage
	if err := json.NewDecoder(strings.NewReader(answer[at+len(key):])).Decode(&value); err != nil {
		t.Fatal(err)
	}
	return answer[:at] + key + string(value) + "," + answer[at:]
}

// TestAnAnswerThatSaysANameTwiceIsNotTwentys, for each name that we read: whoever takes the last
// one, or the first, or both together, believes something else than the next reader. Each answer
// is a good one when it says the name once.
func TestAnAnswerThatSaysANameTwiceIsNotTwentys(t *testing.T) { // ACT-AC18, design E61
	person := func(d *driver) string {
		return `{"id":"` + d.the(people).ID() + `","name":{"firstName":"Grace","lastName":"Hopper"},"emails":{"primaryEmail":"grace@example.com"},` +
			`"jobTitle":"Admiral","phones":{"primaryPhoneNumber":"612345678"},"companyId":null}`
	}
	there := func(d *driver) {
		d.Add(people, record{"name": record{"firstName": "Grace", "lastName": "Hopper"}, "emails": record{"primaryEmail": "grace@example.com"}, "jobTitle": "Admiral", "phones": record{"primaryPhoneNumber": "+31 6 1234 5678"}})
	}
	save := func(d *driver) error {
		p := grace("m1")
		p.More = append(p.More, more(phones, "Phone", "+31 6 1234 5678"))
		_, err := d.client().Save(d.ctx, p)
		return err
	}
	type call struct {
		ready   func(*driver)
		request string // the first of these is answered
		says    func(*driver) string
		asks    func(*driver) error
		names   []string
	}
	ofPerson := []string{"id", "name", "firstName", "lastName", "emails", "primaryEmail", "jobTitle", "phones", "primaryPhoneNumber", "companyId"}
	all := map[string]struct {
		call
		name string
	}{}
	for what, c := range map[string]call{
		"a look": {there, "GET /rest/people", func(d *driver) string {
			return `{"data":{"people":[` + person(d) + `]},"pageInfo":{"endCursor":"a","hasNextPage":false}}`
		}, save, append([]string{"data", "people", "pageInfo", "endCursor", "hasNextPage"}, ofPerson...)},
		"one that is made": {func(*driver) {}, "POST /rest/people", func(d *driver) string { return `{"data":{"createPerson":` + person(d) + `}}` }, save, append([]string{"data", "createPerson"}, ofPerson...)},
		"the fields": {func(*driver) {}, "POST /metadata", func(*driver) string {
			return `{"data":{"objects":{"edges":[{"node":{"nameSingular":"person","fieldsList":[{"name":"jobTitle","label":"Job Title","type":"TEXT","isActive":true,"isSystem":false}]}}]}}}`
		}, func(d *driver) error { _, err := d.client().Fields(d.ctx); return err },
			[]string{"data", "objects", "edges", "node", "nameSingular", "fieldsList", "name", "label", "type", "isActive", "isSystem"}},
		"its version": {func(*driver) {}, "GET /client-config", func(*driver) string { return `{"appVersion":"v2.75.3"}` },
			func(d *driver) error { _, err := d.client().Check(d.ctx); return err }, []string{"appVersion"}},
	} {
		for _, name := range append([]string{""}, c.names...) {
			all[what+", "+name] = struct {
				call
				name string
			}{c, name}
		}
	}
	each(t, all, func(t *testing.T, d *driver, row struct {
		call
		name string
	}) {
		row.ready(d)
		done := false
		d.After = func(r twentytest.Request) http.HandlerFunc {
			if done || r.Method+" "+r.Path != row.request {
				return nil
			}
			done = true
			answer, want := row.says(d), 200
			if row.name != "" {
				answer = twice(t, answer, row.name)
			}
			if r.Path == "/rest/people" && r.Writes() {
				want = 201
			}
			return twentytest.Page(want, text, answer)
		}
		err := row.asks(d)
		d.tellsNothing(err)
		if row.name == "" {
			d.ends("said once", err, "saved")
			return
		}
		d.ends(row.name+" said twice", err, "away")
	})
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
