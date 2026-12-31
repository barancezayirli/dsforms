// Package support is what make.go, which fills the databases beside it, and the
// upgrade tests both need: the form of what is written down, and the one helper
// that moves dates.
//
// It stands below testdata, so it is not part of the app or of `go build ./...`.
package support

import (
	"bytes"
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
	"reflect"
	"regexp"
	"runtime"
	"runtime/pprof"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/barancezayirli/formward/internal/plan"
)

// MadeUp is made-up.json: what a person or a program of the old install knows and
// no database holds. All of it is test data.
type MadeUp struct {
	Note     string              `json:"note,omitempty"`
	Password map[string]string   `json:"passwords"`      // by user name
	Token    map[string]string   `json:"tokens"`         // by the token's name
	App      map[string]App      `json:"apps,omitempty"` // by the app's name
	ID       map[string]string   `json:"ids"`            // forms, waitlists and messages the tests name
	Mail     map[string][]string `json:"mail,omitempty"` // who got the waitlist email that was cut off, and who did not

	Image *MadeUp `json:"v1.1.0,omitempty"` // the same for v1.1.0.db
}

// App is a program that signed in through OAuth.
type App struct {
	ClientID string `json:"client_id"`
	Access   string `json:"access_token"`
	Refresh  string `json:"refresh_token"`
	Used     string `json:"used_refresh_token,omitempty"` // renewed with before the upgrade
}

// Record is what the old version itself answered on a copy of its database, after
// it was started once more on it.
type Record struct {
	MadeAt     time.Time                    `json:"made_at"` // the dates in it, and in the database, are as of this moment
	Version    string                       `json:"version"`
	Told       []Told                       `json:"told"`
	Settings   map[string]map[string]string `json:"settings"`   // an edit page, and the values in its fields
	Exports    map[string]string            `json:"exports"`    // the address of a CSV file, and the file
	Commands   map[string]string            `json:"commands"`   // a command, and what it printed
	Deliveries [][]string                   `json:"deliveries"` // email, status, attempts and error of each, once the mail had gone out
	Posts      []Post                       `json:"posts"`      // sent after everything above
}

// Told is one question an agent asks, and the answer.
type Told struct {
	Tool   string         `json:"tool"`
	Args   map[string]any `json:"args"`
	Answer map[string]any `json:"answer"`
}

// Post is what a visitor's browser or program sends, and what came of it.
type Post struct {
	What        string `json:"what"`
	To          string `json:"to"`
	IP          string `json:"ip"`
	Accept      string `json:"accept,omitempty"`
	ContentType string `json:"content_type"`
	Body        string `json:"body"`

	Status   int      `json:"status"`
	Location string   `json:"location,omitempty"`
	Type     string   `json:"type,omitempty"`
	Answer   string   `json:"answer,omitempty"`
	Stored   []Stored `json:"stored"`
}

// Request is the post as it is sent.
func (p Post) Request(site string) (*http.Request, error) {
	req, err := http.NewRequest("POST", site+p.To, strings.NewReader(p.Body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", p.ContentType)
	req.Header.Set("X-Forwarded-For", p.IP)
	if p.Accept != "" {
		req.Header.Set("Accept", p.Accept)
	}
	return req, nil
}

// Stored is what a post left in the database, without its id and date.
type Stored struct {
	In        string            `json:"in"` // the form or the waitlist
	Email     string            `json:"email,omitempty"`
	Fields    map[string]string `json:"fields"`
	IP        string            `json:"ip"`
	Held      bool              `json:"held"`
	Score     int               `json:"score"`
	Threshold int               `json:"threshold"`
	Why       []string          `json:"why,omitempty"` // rule, field, text and weight of each reason
}

// Everything returns every message and signup of a database, by id.
func Everything(db *sql.DB) (map[string]Stored, error) {
	out := map[string]Stored{}
	why := map[string][]string{}
	if err := Each(db, "SELECT submission_id, rule || '|' || field || '|' || match_text || '|' || weight FROM spam_signals ORDER BY id", func(row []string) error {
		why[row[0]] = append(why[row[0]], row[1])
		return nil
	}); err != nil {
		return nil, err
	}
	err := Each(db, `SELECT id, form_id, '', data, ip, is_held, spam_score, held_threshold FROM submissions
		UNION ALL SELECT id, waitlist_id, email, data, ip, 0, 0, 0 FROM waitlist_entries`, func(row []string) error {
		s := Stored{In: row[1], Email: row[2], IP: row[4], Held: row[5] == "1", Why: why[row[0]]}
		if _, err := fmt.Sscan(row[6]+" "+row[7], &s.Score, &s.Threshold); err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(row[3]), &s.Fields); err != nil {
			return err
		}
		out[row[0]] = s
		return nil
	})
	return out, err
}

// Each runs a query and hands over each row as text. The driver writes a date its
// own way; "column || ”" is the text the file has.
func Each(db interface {
	Query(string, ...any) (*sql.Rows, error)
}, query string, do func(row []string) error) error {
	rows, err := db.Query(query)
	if err != nil {
		return fmt.Errorf("%s: %w", query, err)
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return err
	}
	for rows.Next() {
		row := make([]string, len(columns))
		to := make([]any, len(columns))
		for i := range row {
			to[i] = &row[i]
		}
		if err := rows.Scan(to...); err != nil {
			return fmt.Errorf("%s: %w", query, err)
		}
		if err := do(row); err != nil {
			return err
		}
	}
	return rows.Err()
}

// Open opens a database file as it is, with none of the app's changes.
func Open(path string) (*sql.DB, error) {
	return sql.Open("sqlite", "file:"+(&url.URL{Path: path}).EscapedPath()+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
}

// DateColumns lists every column of a database that holds a date, as table and
// column, from the database itself.
func DateColumns(db *sql.DB) ([][2]string, error) {
	var out [][2]string
	err := Each(db, `SELECT t.name, c.name FROM sqlite_master t, pragma_table_info(t.name) c
		WHERE t.type = 'table' AND c.type = 'DATETIME' ORDER BY 1, 2`, func(row []string) error {
		out = append(out, [2]string{row[0], row[1]})
		return nil
	})
	return out, err
}

// MoveDates makes every date in a database later by the same time, so that a
// message held for 29 days on the day it was made is held for 29 days today. Each
// date keeps the way it is written: the oldest sessions have one of their own.
func MoveDates(db *sql.DB, by time.Duration) error {
	columns, err := DateColumns(db)
	if err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, c := range columns {
		dates := map[string]string{} // by row
		if err := Each(tx, fmt.Sprintf("SELECT rowid, %s || '' FROM %s", c[1], c[0]), func(row []string) error {
			dates[row[0]] = row[1]
			return nil
		}); err != nil {
			return err
		}
		for row, date := range dates {
			if date == "" {
				continue
			}
			if _, err := tx.Exec(fmt.Sprintf("UPDATE %s SET %s = ? WHERE rowid = ?", c[0], c[1]), MoveText(date, by), row); err != nil {
				return fmt.Errorf("moving %s.%s: %w", c[0], c[1], err)
			}
		}
	}
	return tx.Commit()
}

var dateInText = regexp.MustCompile(`\d{4}-\d\d-\d\d[T ]\d\d:\d\d:\d\d`)

// MoveText does the same to the dates in something the old version wrote.
func MoveText(text string, by time.Duration) string {
	return dateInText.ReplaceAllStringFunc(text, func(date string) string {
		layout := "2006-01-02" + date[10:11] + "15:04:05"
		at, err := time.Parse(layout, date)
		if err != nil {
			return date
		}
		return at.Add(by.Truncate(time.Second)).Format(layout)
	})
}

// Load reads a JSON file that stands beside the databases.
func Load(path string, into any) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(content, into); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// Settings reads an .env file as Compose does: one setting a line, without the
// comments.
func Settings(path string) ([]string, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, line := range strings.Split(string(content), "\n") {
		line, _, _ = strings.Cut(line, " #") // a comment behind a value
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			out = append(out, line)
		}
	}
	return out, nil
}

// Through is the proxy in front of an install: a request to any address goes to
// the program that listens on addr.
type Through string

// RoundTrip sends the request on.
func (addr Through) RoundTrip(req *http.Request) (*http.Response, error) {
	sent := req.Clone(req.Context())
	sent.URL.Scheme, sent.URL.Host = "http", string(addr)
	sent.Host = "" // the program's own address, as a proxy sends it when it is told nothing else
	resp, err := http.DefaultTransport.RoundTrip(sent)
	if err != nil {
		return nil, err
	}
	resp.Request = req
	return resp, nil
}

// Ask has an agent call one tool of the MCP endpoint, and returns the HTTP status
// and, when that is 200, the answer. An answer that says the tool failed has the
// one key "refused".
func Ask(do func(*http.Request) (*http.Response, error), site, token, tool string, args map[string]any) (int, map[string]any, error) {
	if args == nil {
		args = map[string]any{}
	}
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
	if err != nil {
		return 0, nil, err
	}
	req, err := http.NewRequest("POST", site+"/mcp", strings.NewReader(string(body)))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2025-06-18")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	said, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK {
		return resp.StatusCode, nil, err
	}
	text := string(said)
	if i := strings.Index(text, "data: "); strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") && i >= 0 {
		text, _, _ = strings.Cut(text[i+len("data: "):], "\n")
	}
	var answer struct {
		Error  any `json:"error"`
		Result struct {
			IsError bool             `json:"isError"`
			Content []map[string]any `json:"content"`
			Data    map[string]any   `json:"structuredContent"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(text), &answer); err != nil {
		return 0, nil, fmt.Errorf("%s answered %.300q: %w", tool, said, err)
	}
	switch {
	case answer.Error != nil:
		return resp.StatusCode, map[string]any{"refused": fmt.Sprint(answer.Error)}, nil
	case answer.Result.IsError:
		return resp.StatusCode, map[string]any{"refused": fmt.Sprint(answer.Result.Content)}, nil
	case answer.Result.Data == nil:
		return 0, nil, fmt.Errorf("%s answered nothing that can be read: %.300q", tool, said)
	}
	return resp.StatusCode, answer.Result.Data, nil
}

// The ports of FreeAddr are below those that a system hands out by itself, to a
// listener on port 0 as to an outgoing connection: Linux from 32768 on, macOS from
// 49152 on.
const firstPort, portsOfTests = 20000, 12000

// nextPort is where FreeAddr goes on, a random place to begin with.
var nextPort = struct {
	sync.Mutex
	at int
}{at: rand.IntN(portsOfTests)}

// FreeAddr is a place on this computer for a program to listen on. It was free a
// moment ago, and one process does not give it again until it has given all the
// others. Another process can still take it before the program does: see
// AgainIfTaken and UntilServes.
func FreeAddr() (string, error) {
	nextPort.Lock()
	defer nextPort.Unlock()
	var last error
	for range portsOfTests {
		addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(firstPort+nextPort.at))
		nextPort.at = (nextPort.at + 1) % portsOfTests
		l, err := net.Listen("tcp", addr)
		if err != nil {
			last = err
			continue
		}
		return addr, l.Close()
	}
	return "", fmt.Errorf("no port from %d to %d is free, the last tried: %w", firstPort, firstPort+portsOfTests-1, last)
}

// UntilServes waits until the program at site, a "http://host:port", answers
// /healthz as ours does, with 200 and "ok", or ended says that it has ended.
// Whatever else listens there can answer 200 as well.
func UntilServes(site string, ended func() bool) error {
	client := &http.Client{Timeout: 5 * time.Second}
	return Until(site+"/healthz to answer ok or the program to end", func() (bool, string, error) {
		if ended() {
			return true, "", nil
		}
		resp, err := client.Get(site + "/healthz")
		if err != nil {
			return false, err.Error(), nil
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(io.LimitReader(resp.Body, 100))
		if err != nil {
			return false, err.Error(), nil
		}
		return resp.StatusCode == http.StatusOK && string(body) == "ok", fmt.Sprintf("%s %q", resp.Status, body), nil
	})
}

// AgainIfTaken starts a program at a FreeAddr, with start, and once more when
// another process took the port before the program could: five times at most. start
// returns what the program said if it ended instead of serving, or else nothing.
// AgainIfTaken returns the same, of the last time.
func AgainIfTaken(start func() (said string)) (said string) {
	for range 5 {
		if said = start(); !strings.Contains(said, "address already in use") {
			break
		}
	}
	return said
}

// Hangs is how long work may take before a test says that it hangs: far longer than any takes,
// whatever else the computer does, and well below what the tests of a package may take.
const Hangs = 3 * time.Minute

// Until asks at once and then again and again until it holds, for a minute at most, and
// fails with what it waited for and what it saw last.
func Until(what string, holds func() (ok bool, last string, err error)) error {
	return until(time.Minute, what, holds)
}

func until(limit time.Duration, what string, holds func() (ok bool, last string, err error)) error {
	deadline := time.After(limit)
	for pause := time.Millisecond; ; pause = min(2*pause, 20*time.Millisecond) {
		ok, last, err := holds()
		if err != nil {
			return fmt.Errorf("waiting for %s: %w", what, err)
		}
		if ok {
			return nil
		}
		select {
		case <-deadline:
			return fmt.Errorf("waited %s for %s, last: %s", limit, what, last)
		case <-time.After(pause):
		}
	}
}

// Comes waits for what has to come within the program, and fails the test when it does not.
// saw is the last that was seen of it. It gives up before a write does that waits for its
// turn, which is after 30 seconds: what a test holds up is still held up then.
func Comes(t interface {
	Helper()
	Fatalf(format string, args ...any)
}, what string, is func() (saw any, ok bool)) {
	t.Helper()
	comes(t, 20*time.Second, what, is)
}

// ComesUnheld is Comes where the test holds up no write, so that nothing gives up by a clock: it waits as long as Hangs.
func ComesUnheld(t interface {
	Helper()
	Fatalf(format string, args ...any)
}, what string, is func() (saw any, ok bool)) {
	t.Helper()
	comes(t, Hangs, what, is)
}

func comes(t interface {
	Helper()
	Fatalf(format string, args ...any)
}, limit time.Duration, what string, is func() (saw any, ok bool)) {
	t.Helper()
	if err := until(limit, what, func() (bool, string, error) {
		saw, ok := is()
		return ok, fmt.Sprint(saw), nil
	}); err != nil {
		t.Fatalf("%v", err)
	}
}

// StandsIn says whether something that was begun with this label (pprof.Do) is in all of these
// functions now, each by the end of its name, such as ".turnIn". Nothing else of the program tells that
// it waits there.
func StandsIn(label string, functions ...string) bool {
	var all bytes.Buffer
	_ = pprof.Lookup("goroutine").WriteTo(&all, 1)
	for one := range strings.SplitSeq(all.String(), "\n\n") {
		in := strings.Contains(one, fmt.Sprintf("%q", label))
		for _, function := range functions {
			in = in && strings.Contains(one, function+"+")
		}
		if in {
			return true
		}
	}
	return false
}

// CalledBy says whether whoever asks was called by a function with this in its name, however many
// others are between the two.
func CalledBy(function string) bool {
	var at [40]uintptr
	for frames := runtime.CallersFrames(at[:runtime.Callers(2, at[:])]); ; {
		frame, more := frames.Next()
		if strings.Contains(frame.Function, function) {
			return true
		}
		if !more {
			return false
		}
	}
}

// SurelyLost is the second look at an address that the test knows to lead nowhere.
func SurelyLost() (bool, error) { return true, nil }

// Within is the next thing that comes out of from, for a test that would hang
// without a limit. It fails the test with what it waited for.
func Within[T any](t interface {
	Helper()
	Fatalf(format string, args ...any)
}, limit time.Duration, from <-chan T, what string) (got T) {
	t.Helper()
	select {
	case got = <-from:
	case <-time.After(limit):
		t.Fatalf("waited %s for %s, and it did not come", limit, what)
	}
	return got
}

// HadBefore makes these addresses ones that an owner of an organization of the hosted service had
// before: its forms write to them without a yes there (T17 of phase 2), and nothing else of the
// organization is different for it. db is the main database. The address of a member stays
// theirs alone.
func HadBefore(db *sql.DB, organization string, addresses ...string) error {
	for _, address := range addresses {
		if strings.Contains(address, "<") {
			continue // with a name around it: the tests write a member's so
		}
		address = strings.ReplaceAll(address, `"`, "") // which are no part of it
		if _, err := db.Exec("INSERT OR IGNORE INTO former_emails (organization_id, user_id, email) "+
			"SELECT organization_id, user_id, ?1 FROM members WHERE organization_id = ?2 AND role = 'owner' AND ?1 <> '' "+
			"AND NOT EXISTS (SELECT 1 FROM members m JOIN users u ON u.id = m.user_id WHERE m.organization_id = ?2 AND u.username = ?1 COLLATE NOCASE) LIMIT 1", address, organization); err != nil {
			return fmt.Errorf("an owner had %s before: %w", address, err)
		}
	}
	return nil
}

// Tally is what the main database of the hosted service has copied of an organization's
// month, and nothing for one without a copy. Only tests read it there.
func Tally(db *sql.DB, organization, month string) (accepted, held int, err error) {
	err = db.QueryRow("SELECT accepted, held FROM usage WHERE organization_id = ? AND month = ?", organization, month).Scan(&accepted, &held)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, nil
	}
	return accepted, held, err
}

// SwitchedOn is c with every setting on that is on or off and that c leaves open: a plan of a
// test has everything but what the test is about.
func SwitchedOn(c plan.Change) plan.Change {
	all := reflect.ValueOf(&c).Elem()
	for i := range all.NumField() {
		if one, on := all.Field(i), true; one.Type() == reflect.TypeFor[*bool]() && one.IsNil() {
			one.Set(reflect.ValueOf(&on))
		}
	}
	return c
}

// Switch is c with one feature on or off. It is found by its name, own_name in OwnName, so that a
// test which asks plan.AllFeatures needs no line for one that is added later.
func Switch(c plan.Change, f plan.Feature, on bool) plan.Change {
	name := strings.ReplaceAll(string(f), "_", "")
	reflect.ValueOf(&c).Elem().FieldByNameFunc(func(field string) bool { return strings.EqualFold(field, name) }).Set(reflect.ValueOf(&on))
	return c
}

// Features are those that has says yes to, in one line: "agents own_name".
func Features(has func(plan.Feature) bool) string {
	var all []string
	for _, f := range plan.AllFeatures {
		if has(f) {
			all = append(all, string(f))
		}
	}
	return strings.Join(all, " ")
}

// Plenty is a number of emails a month that no test uses up which is not about it.
const Plenty = 1_000_000

// HasExtra gives an organization of the hosted service something that is paid beside its plan, as
// it stands in the main database once it is paid for (PAY-R17). until is when it ends, for one
// that was stopped, and the zero time for one that goes on. An extra that is there gets these
// numbers.
func HasExtra(db *sql.DB, organization, extra string, adds plan.Extra, until time.Time) error {
	if _, err := db.Exec("INSERT INTO extras (id, name, forms, users, messages, emails) VALUES (?1, ?1, ?2, ?3, ?4, ?5) "+
		"ON CONFLICT (id) DO UPDATE SET forms = excluded.forms, users = excluded.users, messages = excluded.messages, emails = excluded.emails",
		extra, adds.Forms, adds.Users, adds.Messages, adds.Emails); err != nil {
		return fmt.Errorf("the extra %s: %w", extra, err)
	}
	var ends any
	if !until.IsZero() {
		ends = until.UTC().Format(time.DateTime)
	}
	if _, err := db.Exec("INSERT INTO subscription_extras (organization_id, extra, until) VALUES (?, ?, ?) "+
		"ON CONFLICT (organization_id, extra) DO UPDATE SET until = excluded.until", organization, extra, ends); err != nil {
		return fmt.Errorf("organization %s has the extra %s: %w", organization, extra, err)
	}
	return nil
}
