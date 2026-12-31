package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/mcpserver"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The driver of the tests with many organizations (T15 of phase 2, hosted_crowds_test.go): a
// folder of them, the built program on it, visitors who come many at once, and what became of
// everything that somebody was thanked for.

// size is how many there are of everything.
type size struct {
	as     *build
	many   int // organizations
	open   int // databases, and at most for visitors
	most   int
	atOnce int // visitors
	each   int // how often each of them asks

	// What the process may have with open databases and with most of them: files, and MB of
	// memory, where 0 is that nothing is said of it.
	usually, atMost load
}

// What the process may have, by design E12: with 500 open, and with the 1,000 that visitors can
// have open at most, where it is what was measured in T15 and a quarter more. Memory is in MB. Each
// connection keeps the description of its tables, and an organization has more of them than in T15.
const (
	filesUsually, memoryUsually = 3500, 600
	filesAtMost, memoryAtMost   = 6000, 800
)

var (
	// usual is the program as it is released, with its own limits.
	usual = size{as: anyFolder, many: 3000, open: 500, most: 1000, atOnce: 200, each: 50,
		usually: load{files: filesUsually, memory: memoryUsually}, atMost: load{files: filesAtMost, memory: memoryAtMost}}
	// little is for the gate of every task.
	little = size{as: &build{name: "little", set: map[string]string{"open": "5", "most": "10", "placeWithin": "1s", "stopWithin": "1m"}}, many: 30, open: 5, most: 10, atOnce: 4, each: 15,
		usually: load{files: 5*7 + besides}, atMost: load{files: 10*7 + besides}} // the same 7 for each as above
)

// besides is how many files the program has with no organization open, and for its few visitors
// and emails.
const besides = 40

// What an organization has when it is made. An "over" one has used up its month and one more
// message waits; one that is "owed" has room, and a message that waited is not let in yet.
const (
	acceptedEach, heldEach, joinedEach = 5, 3, 2
	lastMonthEach                      = 1 // accepted in the month before, whose count only a round copies
	plain, over, owed                  = "plain", "over", "owed"
	due                                = "due"   // plain, but nobody was told of its messages yet
	small                              = "small" // the plan of those over their limit
	lateWords                          = "It waited until the night"
)

// crowded is one organization of many. Its mark is in the id of everything it holds, in the
// names of its forms, and in the address they write to.
type crowded struct {
	id, mark, kind string
	owner          string // the email
	session, token string
	given          atomic.Int32 // how many of its held messages somebody pressed "Not spam" at
}

// crowd is the program with a folder of many organizations.
type crowd struct {
	*program
	size
	all  []*crowded
	site string
	came atomic.Int64  // visitors, each from an address of their own
	door chan struct{} // whoever is not in yet; see comes

	mu      sync.Mutex
	sent    map[string]*crowded // the words of each message and the email of each sign-up
	thanked map[string]bool     // of those
	refused map[string]bool
	back    map[string]bool // the ids of held messages that were given back
	waits   []time.Duration // of whoever was answered
	full    int             // answers that say to come again
	trouble []string        // what no answer may be
	told    map[string]bool // of what was thanked in a rush, each that an email is sent about
}

// theMark is that of the databases every other one is a copy of. No other is as long.
const theMark = "zz99999"

var aMark = regexp.MustCompile(`zz\d{5}`)

// crowdOf puts so many organizations into the folder of a program. kind says of what kind the
// nth is.
func (z size) crowdOf(t *testing.T, kind func(n int) string) *crowd {
	t.Helper()
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	c := &crowd{program: newProgram(t, z.as.path(t)), size: z, door: make(chan struct{}, atTheDoor), sent: map[string]*crowded{}, thanked: map[string]bool{}, told: map[string]bool{},
		refused: map[string]bool{}, back: map[string]bool{}}
	c.last = append(c.hosting(), "MCP_ENABLED=true", "MCP_ALLOW_INSECURE=true")
	files := map[string][]byte{}
	for _, one := range []string{plain, over, owed, due} {
		files[one] = aDatabaseToCopy(t, one)
	}
	hasRoomFor(t, c.dir, 4*z.many*len(files[plain]))

	main, err := service.Open(c.data())
	ok(err)
	for id, messages := range map[string]int{"first": 1_000_000, small: acceptedEach + joinedEach} {
		_, err := main.SetPlan(id, service.PlanChange{Name: &id, First: id == "first", Change: allOn(1_000_000, messages)})
		ok(err)
	}
	// The first is made as the program makes one. Every other one has its rows, but for what is
	// its own.
	first := &crowded{mark: fmt.Sprintf("zz%05d", 0), kind: kind(0)}
	first.owner = first.mark + "@people.example"
	ada, err := main.CreateAccount(first.owner, theirPassphrase, termsNow)
	ok(err)
	made, err := main.CreateOrganization("Number "+first.mark, ada.ID)
	ok(err)
	first.id = made.ID
	for name, of := range map[string]service.AddressOf{"-f1": service.AForm, "-f2": service.AForm, "-w": service.AWaitlist} {
		ok(main.AddAddress(first.id, of, first.mark+name))
	}
	var scopes []string
	for _, s := range mcpserver.AllScopes {
		scopes = append(scopes, string(s))
	}
	first.session, err = main.CreateSession(ada, 24*time.Hour)
	ok(err)
	first.token, _, err = main.For(first.id).CreateAPIToken(ada.ID, "Assistant", scopes, nil, 0)
	ok(err)
	// They are there for long, and nobody changed anything of them lately.
	_, err = main.DB().Exec("UPDATE organizations SET to_make = 0; DELETE FROM to_look_at")
	ok(err)
	c.all = append(c.all, first)
	for n := 1; n < z.many; n++ {
		it := &crowded{mark: fmt.Sprintf("zz%05d", n), kind: kind(n)}
		it.owner, it.id = it.mark+"@people.example", fmt.Sprintf("%s%012d", first.id[:len(first.id)-12], n)
		it.session, it.token = first.session+it.mark, first.token+it.mark
		c.all = append(c.all, it)
	}
	ok(copyRows(main.DB(), c.all[1:]))
	for _, it := range c.all {
		ok(support.HadBefore(main.DB(), it.id, it.mark+"@tells.example"))
	}
	if first.kind == over {
		ok(main.PutOnPlan(first.id, small))
	}
	_, err = main.DB().Exec("DELETE FROM to_look_at")
	ok(errors.Join(err, main.RoundDone(time.Now()), main.Close()))
	ok(os.Mkdir(c.data("orgs"), 0o700))
	for _, it := range c.all {
		ok(os.WriteFile(c.data("orgs", it.id+".db"), bytes.ReplaceAll(files[it.kind], []byte(theMark), []byte(it.mark)), 0o600))
	}
	return c
}

// hashed is what the main database keeps of a session or a token.
func hashed(secret string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(secret))) }

// copyRows gives each of these the rows that the first organization, the only one there is, has
// in the main database, but for what is its own.
func copyRows(db *sql.DB, all []*crowded) error {
	var own []map[string]string
	for _, it := range all {
		on := "first"
		if it.kind == over {
			on = small
		}
		own = append(own, map[string]string{"id": it.id, "name": "Number " + it.mark, "plan": on, "owner": "owner-" + it.mark, "email": it.owner,
			"f1": it.mark + "-f1", "f2": it.mark + "-f2", "w": it.mark + "-w", "token": "token-" + it.mark, "session_hash": hashed(it.session), "token_hash": hashed(it.token)})
	}
	list, err := json.Marshal(own)
	if err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op once Commit succeeds
	for _, one := range []struct {
		table, of string            // which row, where the first has more than one
		is        map[string]string // the columns that are not as in that row
	}{
		{"terms_accepted", "", map[string]string{"user_id": "owner"}},
		{"users", "", map[string]string{"id": "owner", "username": "email"}},
		{"organizations", "", map[string]string{"id": "id", "name": "name", "plan": "plan", "made_by": "owner"}},
		{"members", "", map[string]string{"organization_id": "id", "user_id": "owner"}},
		{"addresses", "%-f1", map[string]string{"id": "f1", "organization_id": "id"}},
		{"addresses", "%-f2", map[string]string{"id": "f2", "organization_id": "id"}},
		{"addresses", "%-w", map[string]string{"id": "w", "organization_id": "id"}},
		{"sessions", "", map[string]string{"token_hash": "session_hash", "user_id": "owner"}},
		{"api_tokens", "", map[string]string{"id": "token", "token_hash": "token_hash", "user_id": "owner", "organization_id": "id"}},
	} {
		var into, from []string
		if err := support.Each(tx, "SELECT name FROM pragma_table_info('"+one.table+"')", func(row []string) error {
			into = append(into, row[0])
			if is := one.is[row[0]]; is != "" {
				row[0] = "own.value->>'" + is + "'"
			}
			from = append(from, row[0])
			return nil
		}); err != nil {
			return err
		}
		which := "1"
		if one.of != "" {
			which = "id LIKE '" + one.of + "'"
		}
		query := fmt.Sprintf("INSERT INTO %s (%s) SELECT %s FROM (SELECT * FROM %s WHERE %s LIMIT 1) CROSS JOIN json_each(?) AS own",
			one.table, strings.Join(into, ", "), strings.Join(from, ", "), one.table, which)
		if _, err := tx.Exec(query, string(list)); err != nil {
			return fmt.Errorf("%s: %w", query, err)
		}
	}
	return tx.Commit()
}

// monthBefore is a moment of the month before this one.
func monthBefore() time.Time {
	now := time.Now().UTC()
	return now.AddDate(0, 0, -now.Day())
}

// aDatabaseToCopy is the file of an organization of that kind.
func aDatabaseToCopy(t *testing.T, kind string) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "one.db")
	room, none := store.Allow(time.Now(), 1000, 1000, 14), store.Allow(time.Now(), 0, 0, 14)
	message := func(form, id, words string) store.Submission {
		return written(t, theMark+form, theMark+id, time.Hour, map[string]string{"message": words})
	}
	if err := orgs.Build(path, func(s *store.Store) error {
		made := []error{s.CreateForm(store.Form{ID: theMark + "-f1", Name: "Contact " + theMark, EmailTo: theMark + "@tells.example"}),
			s.CreateForm(store.Form{ID: theMark + "-f2", Name: "Quotes " + theMark}), s.CreateWaitlist(store.Waitlist{ID: theMark + "-w", Name: "Launch " + theMark})}
		note := func(_ any, err error) { made = append(made, err) }
		for n := range acceptedEach {
			note(s.TakeSubmission(message("-f1", fmt.Sprint("-", n), "About the boxes"), room))
		}
		for n := range lastMonthEach {
			note(s.TakeSubmission(message("-f1", fmt.Sprint("-b", n), "About the lids"), store.Allow(monthBefore(), 1000, 1000, 14)))
		}
		for n := range heldEach {
			note(s.TakeHeldSubmission(message("-f2", fmt.Sprint("-h", n), "An offer"), 8, 6, markup, room))
		}
		for n := range joinedEach {
			note(s.TakeEntry(store.WaitlistEntry{ID: fmt.Sprint(theMark, "-e", n), WaitlistID: theMark + "-w", Email: fmt.Sprintf("p%d@example.com", n), RawData: "{}"}, room))
		}
		if kind == over || kind == owed {
			note(s.TakeSubmission(message("-f1", "-late", lateWords), none))
		}
		if kind != due { // they are there for long
			note(s.DB().Exec("UPDATE runs SET state = 'done'"))
		}
		return errors.Join(made...)
	}); err != nil {
		t.Fatal(err)
	}
	all, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// hasRoomFor fails the test before anything is written where the disk has no room for it.
func hasRoomFor(t *testing.T, dir string, need int) {
	t.Helper()
	var disk syscall.Statfs_t
	if err := syscall.Statfs(dir, &disk); err != nil {
		t.Fatal(err)
	}
	if free := uint64(disk.Bavail) * uint64(disk.Bsize); free < uint64(need)+2<<30 {
		t.Fatalf("the disk has %d MB free: this test takes up to %d MB and leaves 2 GB", free>>20, need>>20)
	}
}

// starts has the program serve.
func (c *crowd) starts(t *testing.T) {
	t.Helper()
	c.site = c.start(t)
}

// main reads or changes the main database beside the program, or while it doesn't run.
func (c *crowd) main(t *testing.T, do func(db *sql.DB) error) {
	t.Helper()
	db, err := support.Open(c.data("service.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(do(db), db.Close()); err != nil {
		t.Fatal(err)
	}
}

// isTold is an answer to a visitor: what of it matters here.
type isTold struct {
	status int
	again  string // Retry-After
	body   string
	err    error
}

// hangs is how long nobody waits, whatever else this computer does. A visitor has a place
// or is refused after 5 seconds, and is then written within the 30 that a write waits.
const hangs = time.Minute

// atTheDoor is how many connections are begun that the program has not taken yet. The system
// keeps no more than kern.ipc.somaxconn of those for it, which is 128 on a Mac, and resets each
// further one, whatever the program does: tried with a listener that takes none for a while.
const atTheDoor = 100

// comes is a connection that the program has taken: it has answered on it once.
func (c *crowd) comes(ctx context.Context) (net.Conn, error) {
	select {
	case c.door <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-c.door }()
	conn, err := (&net.Dialer{Timeout: hangs}).DialContext(ctx, "tcp", strings.TrimPrefix(c.site, "http://"))
	if err != nil {
		return nil, err
	}
	said := func() error {
		if err := conn.SetDeadline(time.Now().Add(hangs)); err != nil {
			return err
		}
		if _, err := io.WriteString(conn, "GET /healthz HTTP/1.1\r\nHost: forms.example\r\n\r\n"); err != nil {
			return err
		}
		resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
		if err != nil {
			return err
		}
		if _, err := io.Copy(io.Discard, resp.Body); err != nil {
			return err
		}
		return errors.Join(resp.Body.Close(), conn.SetDeadline(time.Time{}))
	}
	if err := said(); err != nil {
		return nil, errors.Join(err, conn.Close())
	}
	return conn, nil
}

// rush has visitors come, atOnce of them at any moment, for as long as goes says so of
// their nth request, or until the program is gone. Whom they visit and what for is picked by
// the seed. The function that is given waits for all of them.
func (c *crowd) rush(t *testing.T, seed uint64, goes func(n int) bool) (wait func()) {
	t.Helper()
	t.Logf("the seed is %d", seed)
	client := &http.Client{Timeout: hangs, Transport: &http.Transport{MaxIdleConnsPerHost: c.atOnce,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return c.comes(ctx) }},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var all sync.WaitGroup
	for v := range c.atOnce {
		all.Go(func() {
			picks := rand.New(rand.NewPCG(seed, uint64(v)))
			for n := 0; goes(n); n++ {
				if gone := c.visits(client, picks, c.all[picks.IntN(len(c.all))], fmt.Sprintf("%d-%d-%d", seed, v, n)); gone {
					return
				}
			}
		})
	}
	return func() { all.Wait(); client.CloseIdleConnections() }
}

// visits is one request of one kind to one organization, named by words that no other has.
func (c *crowd) visits(client *http.Client, picks *rand.Rand, to *crowded, words string) (gone bool) {
	kind, person := picks.IntN(10), picks.IntN(2) == 0 // or a script of a website
	held := 0
	if kind == 9 {
		if held = int(to.given.Add(1)) - 1; held >= heldEach {
			kind = picks.IntN(9) // nothing is left in its quarantine
		}
	}
	good := http.StatusOK
	var a isTold
	began := time.Now()
	switch {
	case kind < 6:
		path, fields := fmt.Sprintf("/f/%s-f%d", to.mark, 1+picks.IntN(2)), url.Values{"message": {"said " + words}}
		words = "said " + words
		if kind >= 4 {
			words = strings.TrimPrefix(words, "said ") + "@visitors.example"
			path, fields = "/w/"+to.mark+"-w", url.Values{"email": {words}}
		}
		header := map[string]string{"Accept": "application/json"}
		if person {
			header, good = map[string]string{"Accept": "text/html"}, http.StatusFound
		}
		c.notes(func() { c.sent[words] = to })
		a = c.asks(client, "POST", path, fields, header)
		c.notes(func() {
			c.thanked[words], c.refused[words] = a.status == good, a.status == http.StatusServiceUnavailable
			if a.status == good && strings.HasSuffix(path, "-f1") {
				c.told[words] = true
			}
		})
		if a.status == http.StatusServiceUnavailable && person && !regexp.MustCompile(tryAgain).MatchString(a.body) {
			c.wrong("%s is told 503 and not to try again: %.200q", path, a.body)
		}
	case kind < 8:
		page := []string{"/admin/forms", "/admin/forms/" + to.mark + "-f1", "/admin/waitlists"}[picks.IntN(3)]
		a = c.asks(client, "GET", rootOf(to.id)+page, nil, map[string]string{"Cookie": auth.CookieName + "=" + to.session})
		c.holdsOnly(to, page, a.status == good, a.body)
	case kind == 8:
		status, said, err := support.Ask(func(r *http.Request) (*http.Response, error) {
			r.Header.Set("X-Forwarded-For", c.address())
			resp, err := client.Do(r)
			if err == nil {
				a.again = resp.Header.Get("Retry-After")
			}
			return resp, err
		}, c.site, to.token, "list_forms", nil)
		a.status, a.err = status, err
		c.holdsOnly(to, "list_forms", a.status == good, fmt.Sprint(said))
	default:
		id := fmt.Sprint(to.mark, "-h", held)
		good = http.StatusSeeOther
		a = c.asks(client, "POST", rootOf(to.id)+"/admin/quarantine/"+id+"/restore", url.Values{}, map[string]string{"Cookie": auth.CookieName + "=" + to.session})
		c.notes(func() { c.back[id] = a.status == good })
	}
	took := time.Since(began)
	switch late := (interface{ Timeout() bool })(nil); {
	case a.status == good:
		c.notes(func() { c.waits = append(c.waits, took) })
	case a.status == http.StatusServiceUnavailable:
		if n, err := strconv.Atoi(a.again); err != nil || n < 1 || n > 600 {
			c.wrong("%s, a request of kind %d, is told 503 with Retry-After %q, want a number of seconds", to.mark, kind, a.again)
		}
		c.notes(func() { c.full++; c.waits = append(c.waits, took) })
	case errors.As(a.err, &late) && late.Timeout():
		c.wrong("%s, a request of kind %d, waited for %v and had no answer", to.mark, kind, took)
	case a.status == 0:
		return true
	default:
		c.wrong("%s, a request of kind %d, is answered %d %.200q, %v", to.mark, kind, a.status, a.body, a.err)
	}
	return false
}

// holdsOnly notes when what somebody of an organization is shown has not its own data in it, or
// has another's.
func (c *crowd) holdsOnly(to *crowded, where string, shown bool, body string) {
	marks := aMark.FindAllString(body, -1)
	if shown && len(marks) == 0 {
		c.wrong("%s has nothing of %s: %.200q", where, to.mark, body)
	}
	for _, mark := range marks {
		if mark != to.mark {
			c.wrong("%s shows %s something of %s", where, to.mark, mark)
			return
		}
	}
}

func (c *crowd) notes(do func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	do()
}

func (c *crowd) wrong(format string, args ...any) {
	c.notes(func() { c.trouble = append(c.trouble, fmt.Sprintf(format, args...)) })
}

func (c *crowd) address() string { return fmt.Sprintf("2001:db8:1::%x", c.came.Add(1)) }

// asks sends one request to the program, as somebody who never came before.
func (c *crowd) asks(client *http.Client, method, path string, fields url.Values, header map[string]string) isTold {
	req, err := http.NewRequest(method, c.site+path, strings.NewReader(fields.Encode()))
	if err != nil {
		return isTold{err: err}
	}
	if fields != nil {
		req.Header.Set("Content-Type", urlencoded)
	}
	req.Header.Set("X-Forwarded-For", c.address())
	for name, value := range header {
		req.Header.Set(name, value)
	}
	resp, err := client.Do(req)
	if err != nil {
		return isTold{err: err}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return isTold{err: err} // half an answer thanks nobody
	}
	return isTold{resp.StatusCode, resp.Header.Get("Retry-After"), string(body), nil}
}

// stored is how many posts somebody was thanked for so far.
func (c *crowd) stored() (n int) {
	c.notes(func() {
		for _, is := range c.thanked {
			if is {
				n++
			}
		}
	})
	return n
}

// saysNoTrouble fails for each answer that nobody may get, and gives how many were told to come
// again and how long the others waited, the shortest first.
func (c *crowd) saysNoTrouble(t *testing.T, what string) (full int, waits []time.Duration) {
	t.Helper()
	c.notes(func() {
		few(t, "ORG-AC30 "+what, c.trouble)
		full, waits = c.full, slices.Sorted(slices.Values(c.waits))
		c.full, c.waits, c.trouble = 0, nil, nil
	})
	if len(waits) == 0 {
		t.Fatalf("%s: nobody was answered", what)
	}
	var tenths []string
	for part := 10; part < 100; part += 10 {
		tenths = append(tenths, longestOf(waits, part).Round(time.Millisecond).String())
	}
	t.Logf("%s: %d answers, %d of them to come again; a wait of %v in the mean, 95 of 100 within %v, the longest wait %v; each tenth of them within %s",
		what, len(waits), full, mean(waits), longestOf(waits, 95), waits[len(waits)-1], strings.Join(tenths, ", "))
	return full, waits
}

// longestOf is within what time so many of 100 were answered, of waits with the shortest first.
func longestOf(waits []time.Duration, part int) time.Duration { return waits[len(waits)*part/100] }

func mean(waits []time.Duration) time.Duration {
	var all time.Duration
	for _, one := range waits {
		all += one
	}
	return all / time.Duration(len(waits))
}

// few fails with the first of many lines, and says how many there are.
func few(t *testing.T, what string, lines []string) {
	t.Helper()
	for n, line := range lines {
		if n == 5 {
			t.Errorf("%s: and %d more", what, len(lines)-n)
			return
		}
		t.Errorf("%s: %s", what, line)
	}
}

// load is what the process has now: its open files, how many of the organizations' databases
// are among them, and its memory in MB.
type load struct{ files, open, memory int }

func (u load) String() string {
	return fmt.Sprintf("%d files, %d databases, %d MB", u.files, u.open, u.memory)
}

// isWithin fails when the program had more than it may.
func (u load) isWithin(t *testing.T, may load, when string) {
	t.Helper()
	t.Logf("%s: %v", when, u)
	if u.files > may.files {
		t.Errorf("E12 %s the program had %d files open, want at most %d", when, u.files, may.files)
	}
	if may.memory > 0 && u.memory > may.memory {
		t.Errorf("E12 %s the program had %d MB of memory, want at most %d", when, u.memory, may.memory)
	}
}

func (c *crowd) uses() (u load, err error) {
	names, err := filesOf(c.pid)
	if err != nil {
		return u, err
	}
	of := map[string]bool{}
	for _, name := range names {
		if filepath.Base(filepath.Dir(name)) == "orgs" {
			of[strings.TrimSuffix(strings.TrimSuffix(filepath.Base(name), "-wal"), "-shm")] = true
		}
	}
	said, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(c.pid)).Output()
	if err != nil {
		return u, fmt.Errorf("its memory: %w", err)
	}
	kilobytes, err := strconv.Atoi(strings.TrimSpace(string(said)))
	return load{len(names), len(of), kilobytes >> 10}, err
}

// filesOf is the name of each open file of a process, a connection too.
func filesOf(pid int) (names []string, err error) {
	if runtime.GOOS == "linux" {
		dir := fmt.Sprintf("/proc/%d/fd", pid)
		all, err := os.ReadDir(dir)
		for _, one := range all {
			name, _ := os.Readlink(filepath.Join(dir, one.Name())) // one that was closed meanwhile has none
			names = append(names, name)
		}
		return names, err
	}
	// Each file is two lines: "f12" and "n/its/name". What is no number is no open file.
	said, err := exec.Command("lsof", "-nP", "-w", "-p", strconv.Itoa(pid), "-Ffn").Output()
	if err != nil {
		return nil, fmt.Errorf("its open files: %w", err)
	}
	number := false
	for line := range strings.Lines(string(said)) {
		switch line = strings.TrimSpace(line); {
		case strings.HasPrefix(line, "f"):
			_, err := strconv.Atoi(line[1:])
			number = err == nil
			if number {
				names = append(names, "")
			}
		case strings.HasPrefix(line, "n") && number:
			names[len(names)-1] = line[1:]
		}
	}
	return names, nil
}

// watched looks at what the process uses again and again until the function that is given is
// called, which gives the most of each that it saw.
func (c *crowd) watched(t *testing.T) (most func() load) {
	t.Helper()
	enough, seen := make(chan struct{}), make(chan load, 1)
	go func() {
		var most load
		again := time.NewTicker(100 * time.Millisecond)
		defer again.Stop()
		for {
			if u, err := c.uses(); err == nil { // an error is that it has ended
				most = load{max(most.files, u.files), max(most.open, u.open), max(most.memory, u.memory)}
			}
			select {
			case <-enough:
				seen <- most
				return
			case <-again.C:
			}
		}
	}()
	return sync.OnceValue(func() load {
		close(enough)
		most := <-seen
		if most.files == 0 {
			t.Error("the files of the program were never seen")
		}
		return most
	})
}

// comesDown waits until no more databases are open than may be.
func (c *crowd) comesDown(t *testing.T, when string) {
	t.Helper()
	c.within(t, fmt.Sprintf("no more than %d databases to be open %s", c.open, when), func() (bool, int, string) {
		u, err := c.uses()
		return err == nil && u.open <= c.open, 0, fmt.Sprint(u, " ", err)
	})
}

// owesARound has the next start begin the round of a night, with last month still to be copied.
func (c *crowd) owesARound(t *testing.T) {
	t.Helper()
	c.main(t, func(db *sql.DB) error {
		_, err := db.Exec("DELETE FROM rounds; DELETE FROM usage WHERE month = ?", plan.Month(monthBefore()))
		return err
	})
}

// within waits until it holds, for as long as it goes on: how long thousands take is this
// computer's matter, and what hangs is what does not get a hundred further within support.Hangs.
// at is how far it is, and 0 of what has no parts.
func (c *crowd) within(t *testing.T, what string, holds func() (ok bool, at int, last string)) {
	t.Helper()
	for next, end := 100, time.Now().Add(support.Hangs); ; {
		_, runs := c.ended(0)
		ok, at, last := holds()
		if at >= next {
			next, end = at+100, time.Now().Add(support.Hangs)
		}
		if ok {
			return
		}
		if runs == nil || time.Now().After(end) {
			t.Fatalf("waited for %s, and for %v it came no hundred further; last: %s. The program said:\n%.3000s", what, support.Hangs, last, c.logged())
		}
		<-time.After(100 * time.Millisecond)
	}
}

// roundIsDone waits for the end of a round that owesARound asked for.
func (c *crowd) roundIsDone(t *testing.T) {
	t.Helper()
	db := openRead(t, c.data("service.db"))
	defer db.Close()
	c.within(t, "the round to reach every organization", func() (bool, int, string) {
		// A visitor has this month's count copied, and only the round the one before.
		reached, err := strconv.Atoi(value(t, db, "SELECT count(*) FROM usage WHERE month = '"+plan.Month(monthBefore())+"'"))
		if err != nil {
			t.Fatal(err)
		}
		n := value(t, db, "SELECT count(*) FROM rounds")
		return n == "1", reached, fmt.Sprintf("%s rounds, and %d organizations reached", n, reached)
	})
}

// itsData is what one database holds.
type itsData struct {
	in, held, wait int // messages, and sign-ups among the first and the last
	accepted, spam int // as its months count them
	words          []string
	still          []string // of the ones that were held at first, those that are
}

// holdsIt reads one database that nobody has open.
func (c *crowd) holdsIt(it *crowded) (h itsData, err error) {
	db, err := sql.Open("sqlite", "file:"+c.data("orgs", it.id+".db")+"?immutable=1")
	if err != nil {
		return h, err
	}
	defer db.Close()
	err = support.Each(db, "SELECT id, is_held, data FROM submissions", func(row []string) error {
		switch row[1] {
		case "0":
			h.in++
		case "1":
			h.held++
			h.still = append(h.still, row[0])
		default:
			h.wait++
		}
		if m := messageText.FindStringSubmatch(row[2]); m != nil && strings.HasPrefix(m[1], "said ") {
			h.words = append(h.words, m[1])
		}
		return nil
	})
	return h, errors.Join(err,
		support.Each(db, "SELECT email, waits_until FROM waitlist_entries", func(row []string) error {
			if row[1] == "" {
				h.in++
			} else {
				h.wait++
			}
			if strings.HasSuffix(row[0], "@visitors.example") && row[0][0] >= '0' && row[0][0] <= '9' {
				h.words = append(h.words, row[0])
			}
			return nil
		}),
		db.QueryRow("SELECT coalesce(sum(accepted), 0), coalesce(sum(held), 0) FROM tally").Scan(&h.accepted, &h.spam))
}

// keptItsWord fails unless everything that somebody was thanked for is there once, in the
// database of whom it was sent to, and counted once; what was refused is not there; and, after
// a round, the main database has the same counts. The program has ended, with every database
// closed.
func (c *crowd) keptItsWord(t *testing.T, afterARound bool) {
	t.Helper()
	c.closedAll(t)
	few(t, "after the end", c.notKept(t, afterARound))
}

// notKept is each promise that was not, a line for each.
func (c *crowd) notKept(t *testing.T, afterARound bool) []string {
	t.Helper()
	copied := map[string]string{}
	db := openRead(t, c.data("service.db"))
	if err := support.Each(db, "SELECT organization_id, sum(accepted), sum(held) FROM usage GROUP BY 1", func(row []string) error {
		copied[row[0]] = row[1] + " and " + row[2]
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	db.Close()

	var bad []string
	wrong := func(format string, args ...any) {
		c.notes(func() { bad = append(bad, fmt.Sprintf(format, args...)) })
	}
	seen := map[string]int{}
	next, readers := make(chan *crowded), sync.WaitGroup{}
	for range 4 {
		readers.Go(func() {
			for it := range next {
				h, err := c.holdsIt(it)
				if err != nil {
					wrong("%s can't be read: %v", it.mark, err)
					continue
				}
				c.notes(func() {
					for _, words := range h.words {
						seen[words]++
						if to := c.sent[words]; to != it {
							bad = append(bad, fmt.Sprintf("ORG-AC19 %q is in %s, and was not sent there", words, it.mark))
						}
					}
					for n := range heldEach {
						if id := fmt.Sprint(it.mark, "-h", n); c.back[id] && slices.Contains(h.still, id) {
							bad = append(bad, fmt.Sprintf("ORG-AC30 %s was given back, and is held", id))
						}
					}
				})
				// One that is given back when the month is full waits. Nothing is deleted here.
				want := acceptedEach + lastMonthEach + heldEach + joinedEach + len(h.words)
				if it.kind == over || it.kind == owed {
					want++ // the one that waited until the night
				}
				if has := h.in + h.held + h.wait; has != want {
					wrong("ORG-AC30 %s has %d messages and sign-ups, want %d", it.mark, has, want)
				}
				if h.accepted != h.in || h.spam != heldEach {
					wrong("ORG-AC30 %s counts %d accepted and %d held, and it took %d and %d", it.mark, h.accepted, h.spam, h.in, heldEach)
				}
				if own := fmt.Sprint(h.accepted, " and ", h.spam); afterARound && copied[it.id] != own {
					wrong("ORG-AC30 after a round the main database counts %q for %s, which counts %s", copied[it.id], it.mark, own)
				}
			}
		})
	}
	for _, it := range c.all {
		next <- it
	}
	close(next)
	readers.Wait()
	for words, to := range c.sent {
		switch n := seen[words]; {
		case n > 1:
			wrong("ORG-AC30 %q, sent to %s, is stored %d times", words, to.mark, n)
		case n == 0 && c.thanked[words]:
			wrong("ORG-AC30 %q, sent to %s, was thanked for, and is not there", words, to.mark)
		case n == 1 && c.refused[words]:
			wrong("ORG-AC30 %q, sent to %s, was refused, and is stored", words, to.mark)
		}
	}
	slices.Sort(bad)
	if c.stored() == 0 {
		t.Error("nobody was thanked for anything, so this shows nothing")
	}
	return bad
}

// mailing has the program send its emails to a box.
func (c *crowd) mailing(box *postbox.Box) { c.last = append(c.last, mailingBy(box)...) }
