package main

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/backup"
	"github.com/barancezayirli/formward/internal/cli"
	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// F3: in a rush of visitors every message is stored. SQLite lets one connection
// write at a time, and one that has waited too long for its turn gives up, which
// the visitor sees as an error. So a writer waits for up to 30 seconds.

// watchedFile is where a data file is going to be. Each connection to it is noted
// and, if wait is not 0, waits that many milliseconds for its turn.
func watchedFile(t *testing.T, wait int) (path string, q *queries) {
	t.Helper()
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path, q = filepath.Join(folder, "own.db"), &queries{wait: wait}
	watched.Store(path, q)
	t.Cleanup(func() { watched.Delete(path) })
	return path, q
}

// TestEveryConnectionWaitsHalfAMinuteForItsTurn is F3: the server's, those of
// every command beside it, and those after a restore. It is not parallel: a command
// reads its settings from the environment.
func TestEveryConnectionWaitsHalfAMinuteForItsTurn(t *testing.T) {
	path, q := watchedFile(t, 0)

	// opens does one thing, and looks at each connection it opened to the data file.
	opens := func(what string, do func()) {
		t.Helper()
		q.mu.Lock()
		q.waits = nil
		q.mu.Unlock()
		do()
		q.mu.Lock()
		defer q.mu.Unlock()
		if len(q.waits) == 0 {
			t.Errorf("F3 %s opened no connection, so this tested nothing", what)
		}
		for _, wait := range q.waits {
			if wait != 30_000 {
				t.Errorf("F3 %s: the connections wait %v milliseconds for their turn, want 30000 each", what, q.waits)
				return
			}
		}
	}

	var s *store.Store
	var v *visitor
	opens("the first start", func() {
		r, made := routerWith(t, serverDeps{cfg: config.Config{DBPath: path}})
		s, v = made, admin(t, r)
	})
	rush := func() {
		t.Helper()
		var all []*sql.Conn
		for range 5 {
			conn, err := s.DB().Conn(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			all = append(all, conn)
		}
		for _, conn := range all {
			conn.Close()
		}
	}
	opens("a rush of visitors", rush)
	opens("a start on a data file that is there", func() {
		again, err := store.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		again.Close()
	})

	t.Setenv("DB_PATH", path)
	t.Setenv("BACKUP_LOCAL_DIR", t.TempDir())
	command := func(args ...string) string {
		t.Helper()
		var out, errOut bytes.Buffer
		opens("formward "+strings.Join(args[:2], " "), func() {
			if code := cli.Run(args, &out, &errOut); code != 0 {
				t.Fatalf("%q ended with %d: %s", args, code, errOut.String())
			}
		})
		return out.String()
	}
	command("user", "list")
	command("user", "add", "ada", "a long passphrase")
	command("user", "set-password", "ada", "another long passphrase")
	command("token", "create", "ada", "laptop", "read")
	command("token", "list", "ada")
	person, err := s.GetUserByUsername("ada")
	if err != nil {
		t.Fatal(err)
	}
	tokens, err := s.ListAPITokens(person.ID)
	if err != nil || len(tokens) != 1 {
		t.Fatalf("ada has %d tokens, %v", len(tokens), err)
	}
	command("token", "revoke", "ada", tokens[0].ID)
	command("user", "delete", "ada")
	command("backup", "create")

	must(t, v.restore(backupOf(t, s)), http.StatusFound)
	if v.get("/admin/backups").status == http.StatusOK {
		t.Fatal("nothing was restored: the session is still good") // a backup has no sessions in it
	}
	opens("a rush after a restore", rush)
}

// backupOf is a backup of the data as it is now.
func backupOf(t *testing.T, s *store.Store) []byte {
	t.Helper()
	path, err := backup.Export(s.DB())
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Discard(path)
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return content
}

// restore uploads a backup on the Backups page.
func (v *visitor) restore(content []byte) answer {
	kind, body := uploadOf(v.t, content)
	req := httptest.NewRequest("POST", site+"/admin/backups/import", body)
	req.Header.Set("Content-Type", kind)
	return v.send(req)
}

// aWriter takes the one turn there is to write to the data file at path, on a pool
// of its own, and keeps it until it is told to let go.
func aWriter(t *testing.T, path string) (letGo func()) {
	t.Helper()
	other, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := other.DB().Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(context.Background(), "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	done := false
	letGo = func() {
		if done {
			return
		}
		done = true
		if _, err := conn.ExecContext(context.Background(), "ROLLBACK"); err != nil {
			t.Error(err)
		}
		conn.Close()
		other.Close()
	}
	t.Cleanup(letGo)
	return letGo
}

// post is one thing a visitor sends, and where it is kept.
type post struct {
	name, path string
	form       url.Values
	json       bool
	table      string
	to, body   string // the usual answer: where a browser is sent, or what a script gets
}

// posts are the kinds of post a stranger can send. Each comes from an address of
// its own, or the third would be held for that.
func posts(t *testing.T, s *store.Store) []post {
	t.Helper()
	if err := s.CreateForm(store.Form{ID: "contact", Name: "Contact"}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateWaitlist(store.Waitlist{ID: "launch", Name: "Launch"}); err != nil {
		t.Fatal(err)
	}
	for kind, email := range map[string]string{"block": "blocked@example.com", "allow": "friend@example.com"} {
		if _, err := s.AddFilterRule(kind, "email", email, ""); err != nil {
			t.Fatal(err)
		}
	}
	const messages, people = "submissions", "waitlist_entries"
	return []post{
		{name: "a message", path: "/f/contact", table: messages, to: "/success",
			form: url.Values{"name": {"Jane Doe"}, "email": {"jane@example.com"}, "message": {"Please call me about the order"}}},
		{name: "a message by a script", path: "/f/contact", table: messages, json: true, body: `{"success":true}`,
			form: url.Values{"name": {"John Roe"}, "email": {"john@example.com"}, "message": {"When do you open"}}},
		{name: "a message that is held", path: "/f/contact", table: messages, to: "/success",
			form: url.Values{"message": {"[url=http://example.com/a]buy[/url] [url=http://example.com/b]now[/url]"}}},
		{name: "a message a rule holds", path: "/f/contact", table: messages, to: "/success",
			form: url.Values{"email": {"blocked@example.com"}, "message": {"Hello"}}},
		{name: "a message a rule lets through", path: "/f/contact", table: messages, to: "/success",
			form: url.Values{"email": {"friend@example.com"}, "message": {"[url=http://example.com/a]look[/url] [url=http://example.com/b]here[/url]"}}},
		{name: "a name for a waitlist", path: "/w/launch", table: people, json: true, body: `{"already_joined":false,"position":1,"success":true}`,
			form: url.Values{"email": {"first@example.com"}}},
	}
}

func (p post) send(v *visitor, from int) answer {
	req := httptest.NewRequest("POST", site+p.path, strings.NewReader(p.form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Forwarded-For", fmt.Sprintf("2001:db8::%x", from))
	if p.json {
		req.Header.Set("Accept", "application/json")
	}
	return v.send(req)
}

// marked is the nth post, which can be found again by its mark.
func (p post) marked(n int) (post, string) {
	mark := fmt.Sprintf("visitor%d", n)
	p.form = maps.Clone(p.form)
	if p.table == "waitlist_entries" {
		p.form.Set("email", mark+"@example.com")
	} else {
		p.form.Set("ref", mark)
	}
	return p, mark
}

// keptIn is how often a marked post is in the data file at path.
func keptIn(t *testing.T, path, mark string) (n int) {
	t.Helper()
	now := openShared(t, path)
	defer now.Close()
	if err := now.QueryRow(`SELECT (SELECT count(*) FROM submissions WHERE data LIKE '%"' || ?1 || '"%') + `+
		`(SELECT count(*) FROM waitlist_entries WHERE email = ?1 || '@example.com')`, mark).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// saysStored: the visitor is told that it arrived.
func saysStored(a answer) bool { return a.status < 400 }

func stored(t *testing.T, s *store.Store, table string) (n int) {
	t.Helper()
	if err := s.DB().QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestSlow_APostWaitsForAWriterThatTakesLong is F3: it is stored once, and answered
// as on any other day. Before, it was answered with an error after 5 seconds.
func TestSlow_APostWaitsForAWriterThatTakesLong(t *testing.T) {
	t.Parallel()
	const long = 6 * time.Second // more than the 5 it was, and far from the 30 it is
	path := t.TempDir() + "/own.db"
	r, s := routerWith(t, serverDeps{cfg: config.Config{DBPath: path}})
	all := posts(t, s)
	letGo := aWriter(t, path)

	type answered struct {
		post
		answer
	}
	answers := make(chan answered, len(all))
	for i, p := range all {
		go func() { answers <- answered{p, p.send(newVisitor(t, r), i+1)} }()
	}
	held := time.NewTimer(long)
	defer held.Stop()
	check := func(a answered) {
		if a.post.json {
			if a.status != http.StatusOK || strings.TrimSpace(a.answer.body) != a.post.body {
				t.Errorf("F3 %s was answered %d %.200q, want 200 %q", a.name, a.status, a.answer.body, a.post.body)
			}
		} else if a.status != http.StatusFound || a.answer.to != a.post.to {
			t.Errorf("F3 %s was answered %d, to %q, want 302, to %q", a.name, a.status, a.answer.to, a.post.to)
		}
	}
	left := len(all)
	for waiting := true; waiting && left > 0; {
		select {
		case a := <-answers:
			left--
			t.Errorf("F3 %s was answered %d while another writer still had its turn", a.name, a.status)
		case <-held.C:
			waiting = false
		}
	}
	letGo()
	deadline := time.After(time.Minute)
	for ; left > 0; left-- {
		select {
		case a := <-answers:
			check(a)
		case <-deadline:
			t.Fatalf("F3 a minute after the writer let go, %d of %d posts have no answer", left, len(all))
		}
	}
	for table, want := range map[string]int{"submissions": 5, "waitlist_entries": 1} {
		if got := stored(t, s, table); got != want {
			t.Errorf("F3 %s has %d rows, want %d: each post once", table, got, want)
		}
	}
}

// TestAPostThatCannotBeStoredIsNeverAnsweredAsStored is F3: whichever part of the
// work fails, a visitor who is told that it arrived has it in the data file.
func TestAPostThatCannotBeStoredIsNeverAnsweredAsStored(t *testing.T) {
	t.Parallel()
	start := func(t *testing.T) (http.Handler, *store.Store, []post, string) {
		path := t.TempDir() + "/own.db"
		r, s := routerWith(t, serverDeps{cfg: config.Config{DBPath: path, RateBurst: 10_000, RatePerMinute: 10_000}})
		return r, s, posts(t, s), path
	}
	// truly fails when an answer and the data file do not agree.
	truly := func(t *testing.T, where string, a answer, rows, refused int) {
		t.Helper()
		if saysStored(a) != (rows == 1) || rows > 1 {
			t.Errorf("F3 %s: answered %d, and %d were stored", where, a.status, rows)
		}
		if !saysStored(a) && a.status != refused {
			t.Errorf("F3 %s: answered %d, want %d", where, a.status, refused)
		}
	}
	const kinds = 6
	for i := range kinds {
		t.Run(fmt.Sprint("a query fails, post ", i+1), func(t *testing.T) {
			t.Parallel()
			r, s, all, _ := start(t)
			p, q := all[i], watchQueries(t, s)
			before, from := stored(t, s, p.table), 0
			ask := func() answer {
				from++
				if p.table == "waitlist_entries" { // a second time it would be there already
					p.form = url.Values{"email": {fmt.Sprintf("person%d@example.com", from)}}
				}
				return p.send(newVisitor(t, r), from)
			}
			q.eachRefused(newVisitor(t, r), ask, func(where string, a answer) {
				now := stored(t, s, p.table)
				if p.table == "waitlist_entries" && !saysStored(a) && now == before+1 {
					before = now // it is stored, and its place in the line could not be read
				}
				truly(t, p.name+" to "+where, a, now-before, http.StatusInternalServerError)
				before = now
			})
		})
	}
	t.Run("the turn to write never comes", func(t *testing.T) {
		t.Parallel()
		r, s, all, path := start(t)
		letGo := aWriter(t, path)
		// Not the half minute it really waits: it ends the same way.
		q := watchQueries(t, s)
		q.mu.Lock()
		q.wait = 20
		q.mu.Unlock()
		for i, p := range all {
			before := stored(t, s, p.table)
			a := p.send(newVisitor(t, r), i+1)
			truly(t, p.name, a, stored(t, s, p.table)-before, http.StatusServiceUnavailable)
			if saysStored(a) {
				t.Errorf("F3 %s was answered %d, and nobody could write", p.name, a.status)
			}
		}
		letGo()
		for _, table := range []string{"submissions", "waitlist_entries"} { // and none turns up later
			if got := stored(t, s, table); got != 0 {
				t.Errorf("F3 %s has %d rows, of posts that were refused", table, got)
			}
		}
	})
	t.Run("only a part can be stored", func(t *testing.T) {
		t.Parallel()
		r, s, all, _ := start(t)
		// A held message is stored with the reasons it is held for.
		if _, err := s.DB().Exec("ALTER TABLE spam_signals RENAME TO gone"); err != nil {
			t.Fatal(err)
		}
		for i, p := range all[2:4] {
			before := stored(t, s, p.table)
			a := p.send(newVisitor(t, r), i+1)
			truly(t, p.name, a, stored(t, s, p.table)-before, http.StatusInternalServerError)
			if saysStored(a) {
				t.Errorf("F3 %s was answered %d, and why it is held could not be stored", p.name, a.status)
			}
		}
	})
}

// TestWhatOnlyReadsDoesNotWaitForAWriter is F3: a writer may wait for half a
// minute, but the health check, the pages, a start beside a running server and the
// commands that only read answer while another writes. It is not parallel: a
// command reads its settings from the environment.
func TestWhatOnlyReadsDoesNotWaitForAWriter(t *testing.T) {
	path := t.TempDir() + "/own.db"
	r, s := routerWith(t, serverDeps{cfg: config.Config{DBPath: path}})
	all := posts(t, s)
	if err := s.CreateSubmission(store.Submission{ID: "read", FormID: "contact", RawData: `{"message":"kept"}`}); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkRead("read"); err != nil {
		t.Fatal(err)
	}
	v := admin(t, r)
	session := v.cookie("formward_session")
	t.Setenv("DB_PATH", path)
	t.Setenv("BACKUP_LOCAL_DIR", t.TempDir())
	letGo := aWriter(t, path)
	// Two posts wait too: what reads does not stand in the queue behind them.
	before, waiters := s.DB().Stats().InUse, make(chan answer, 2)
	for i, p := range all[:2] {
		go func() { waiters <- p.send(newVisitor(t, r), i+1) }()
	}
	if err := support.Until("two posts to wait for their turn", func() (bool, string, error) {
		n := s.DB().Stats().InUse - before
		return n >= 2, fmt.Sprint(n, " wait"), nil
	}); err != nil {
		t.Fatal(err)
	}

	things := map[string]func() error{
		"a start beside a running server": func() error {
			again, err := store.Open(path)
			if err != nil {
				return err
			}
			return again.Close()
		},
	}
	for _, page := range []string{"/healthz", "/admin/login", "/admin", "/admin/forms", "/admin/forms/contact",
		"/admin/forms/contact/edit", "/admin/forms/contact/export", "/admin/forms/contact/submissions/read",
		"/admin/quarantine", "/admin/search?q=kept", "/admin/rules", "/admin/waitlists", "/admin/waitlists/launch",
		"/admin/users", "/admin/tokens", "/admin/backups", "/admin/backups/export"} {
		things[page] = func() error {
			mine := newVisitor(t, r)
			mine.hold("formward_session", session)
			if a := mine.get(page); a.status != http.StatusOK {
				return fmt.Errorf("answered %d", a.status)
			}
			return nil
		}
	}
	for _, args := range [][]string{{"user", "list"}, {"token", "list", "admin"}, {"backup", "create"}} {
		things["formward "+strings.Join(args, " ")] = func() error {
			var out, errOut bytes.Buffer
			if code := cli.Run(args, &out, &errOut); code != 0 {
				return fmt.Errorf("ended with %d: %s", code, errOut.String())
			}
			return nil
		}
	}

	type result struct {
		what string
		err  error
	}
	results := make(chan result, len(things))
	waiting := make([]string, 0, len(things))
	for what, do := range things {
		waiting = append(waiting, what)
		go func() { results <- result{what, do()} }()
	}
	// Less than what a writer waits, so whatever wants a turn is still waiting then.
	deadline := time.After(20 * time.Second)
	for len(waiting) > 0 {
		select {
		case got := <-results:
			waiting = slices.DeleteFunc(waiting, func(what string) bool { return what == got.what })
			if got.err != nil {
				t.Errorf("F3 %s, while another writes: %v", got.what, got.err)
			}
		case <-deadline:
			slices.Sort(waiting)
			letGo()
			t.Fatalf("F3 after 20 seconds these still wait for another writer: %q", waiting)
		}
	}
	letGo()
	for range 2 {
		if a := within(t, waiters, "a post after the writer let go"); !saysStored(a) {
			t.Errorf("F3 a post that waited was answered %d", a.status)
		}
	}
}

// TestARuleCountsTheMessagesItDecided is F3: the count of a rule and the message are
// written in one turn. In two, the second can fail alone, and then a rule counted a
// message that is not there or a message is there that no rule counted; and a visitor
// waits twice. So whichever query fails, the two numbers are the same.
func TestARuleCountsTheMessagesItDecided(t *testing.T) {
	t.Parallel()
	for i, kind := range map[int]string{3: "block", 4: "allow"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			r, s := routerWith(t, serverDeps{cfg: config.Config{DBPath: t.TempDir() + "/own.db"}})
			p := posts(t, s)[i]
			q, from := watchQueries(t, s), 0
			same := func(where string) (n int) {
				t.Helper()
				counted, decided := decidedBy(t, s, kind)
				if counted != decided {
					t.Errorf("F3 %s to %s: the rule counted %d messages, and decided %d that are stored", p.name, where, counted, decided)
				}
				return decided
			}
			ask := func() answer { from++; return p.send(newVisitor(t, r), from) }
			q.eachRefused(newVisitor(t, r), ask, func(where string, _ answer) { same(where) })
			if same("the end") == 0 {
				t.Error("the rule decided nothing, so this tested nothing")
			}
		})
	}
}

// decidedBy is how many messages the rule of a kind says it matched, and how many
// are stored as it wants them: posts sends it only messages that without it would
// be stored the other way.
func decidedBy(t *testing.T, s *store.Store, kind string) (counted, decided int) {
	t.Helper()
	rules, err := s.ListFilterRules()
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range rules {
		if rule.Kind == kind {
			counted += rule.Hits
		}
	}
	if err := s.DB().QueryRow("SELECT count(*) FROM submissions WHERE is_held = ?", kind == "block").Scan(&decided); err != nil {
		t.Fatal(err)
	}
	return counted, decided
}

// TestARuleThatIsGoneDoesNotLoseTheMessage is F3: the rule is removed after the
// message was looked at and before it is stored.
func TestARuleThatIsGoneDoesNotLoseTheMessage(t *testing.T) {
	t.Parallel()
	for i, kind := range map[int]string{3: "block", 4: "allow"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			path := t.TempDir() + "/own.db"
			r, s := routerWith(t, serverDeps{cfg: config.Config{DBPath: path}})
			p := posts(t, s)[i]
			other, err := store.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer other.Close()
			q := watchQueries(t, s)
			turn, err := other.DB().Begin()
			if err != nil {
				t.Fatal(err)
			}
			defer turn.Rollback() //nolint:errcheck // after Commit it does nothing
			if _, err := turn.Exec("DELETE FROM filter_rules"); err != nil {
				t.Fatal(err)
			}
			answers := make(chan answer, 1)
			go func() { answers <- p.send(newVisitor(t, r), 1) }()
			// The form, the rules, and then the message, which waits for its turn.
			if err := support.Until("the post to have read the rules", func() (bool, string, error) {
				q.mu.Lock()
				defer q.mu.Unlock()
				return q.n >= 3, fmt.Sprint(q.n, " queries"), nil
			}); err != nil {
				t.Fatal(err)
			}
			if err := turn.Commit(); err != nil {
				t.Fatal(err)
			}
			if a := within(t, answers, "the post"); a.status != http.StatusFound {
				t.Errorf("F3 %s was answered %d when its rule was gone, want 302", p.name, a.status)
			}
			if _, decided := decidedBy(t, s, kind); decided != 1 {
				t.Errorf("F3 %s: %d are stored as the rule wanted, want 1", p.name, decided)
			}
		})
	}
}

// within is what comes in 20 seconds, which is less than a writer waits.
func within[T any](t *testing.T, from <-chan T, what string) (got T) {
	t.Helper()
	select {
	case got = <-from:
	case <-time.After(20 * time.Second):
		t.Fatalf("F3 %s has no answer after 20 seconds", what)
	}
	return got
}

// TestAnAgentDoesNotWaitForAWriter is F3: when its token was last used is recorded
// later, by one write that waits for each token, however often it asks.
func TestAnAgentDoesNotWaitForAWriter(t *testing.T) {
	t.Parallel()
	path, _ := watchedFile(t, 60_000) // so that whoever waits is still waiting when the test looks
	r, s := routerWith(t, serverDeps{cfg: config.Config{DBPath: path, MCPEnabled: true, MCPTokenTTLDays: 90}})
	person, err := s.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	var tokens []string
	var ids []string
	for _, name := range []string{"laptop", "script"} {
		token, made, err := s.CreateAPIToken(person.ID, name, []string{"read"}, nil, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		tokens, ids = append(tokens, token), append(ids, made.ID)
	}
	other, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Close() })
	turn, err := other.DB().Begin()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { turn.Rollback() }) //nolint:errcheck // after Commit it does nothing

	asked := 0
	ask := func(token string) int {
		t.Helper()
		asked++
		from := fmt.Sprintf("2001:db8::%x", asked) // too many from one address are refused
		statuses := make(chan int, 1)
		go func() {
			status, _, err := support.Ask(func(req *http.Request) (*http.Response, error) {
				req.Header.Set("X-Forwarded-For", from)
				return through(r)(req)
			}, site, token, "list_forms", nil)
			if err != nil {
				t.Error(err)
			}
			statuses <- status
		}()
		return within(t, statuses, "an agent's request, while another writes,")
	}
	before := s.DB().Stats().InUse
	for range 25 {
		for _, token := range tokens {
			if status := ask(token); status != http.StatusOK {
				t.Fatalf("F3 an agent's request was answered %d", status)
			}
		}
	}
	if waiting := s.DB().Stats().InUse - before; waiting > len(tokens) {
		t.Errorf("F3 after %d requests with %d tokens %d writes wait for their turn, want one for each token at most", asked, len(tokens), waiting)
	}

	// The first token is withdrawn while its last use still waits to be recorded.
	if _, err := turn.Exec("DELETE FROM api_tokens WHERE id = ?", ids[0]); err != nil {
		t.Fatal(err)
	}
	if err := turn.Commit(); err != nil {
		t.Fatal(err)
	}
	if status := ask(tokens[0]); status != http.StatusUnauthorized {
		t.Errorf("F3 a token that was just withdrawn was answered %d, want 401", status)
	}
	if err := support.Until("the last use of the other token to be recorded", func() (bool, string, error) {
		left, err := s.ListAPITokens(person.ID)
		if err != nil || len(left) != 1 {
			return false, "", fmt.Errorf("%d tokens are left, %w", len(left), err)
		}
		return !left[0].LastUsedAt.IsZero(), "never used", nil
	}); err != nil {
		t.Errorf("F3 %v", err)
	}
}

// TestSlow_AnAgentsLastUseIsWhenItAsked is F3: not when the write that records it had its
// turn. Of the uses that wait together the last one counts.
func TestSlow_AnAgentsLastUseIsWhenItAsked(t *testing.T) {
	t.Parallel()
	path := t.TempDir() + "/own.db"
	r, s := routerWith(t, serverDeps{cfg: config.Config{DBPath: path, MCPEnabled: true, MCPTokenTTLDays: 90}})
	person, err := s.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := s.CreateAPIToken(person.ID, "laptop", []string{"read"}, nil, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	letGo := aWriter(t, path)
	second := func() time.Time { return time.Now().UTC().Truncate(time.Second) } // as exact as it is stored
	var before, after time.Time
	for range 2 {
		before = second()
		statuses := make(chan int, 1)
		go func() {
			status, _, err := support.Ask(through(r), site, token, "list_forms", nil)
			if err != nil {
				t.Error(err)
			}
			statuses <- status
		}()
		if status := within(t, statuses, "an agent's request, while another writes,"); status != http.StatusOK {
			t.Fatalf("an agent's request was answered %d", status)
		}
		after = second()
		time.Sleep(time.Until(after.Add(time.Second))) // so that each has a second of its own
	}
	letGo()
	var got time.Time
	if err := support.Until("the last use to be recorded", func() (bool, string, error) {
		tokens, err := s.ListAPITokens(person.ID)
		if err != nil || len(tokens) != 1 {
			return false, "", fmt.Errorf("%d tokens, %w", len(tokens), err)
		}
		got = tokens[0].LastUsedAt
		return !got.Before(before), got.String(), nil
	}); err != nil {
		t.Fatalf("F3 the agent asked last at %s: %v", before, err)
	}
	if got.After(after) {
		t.Errorf("F3 the last use is %s, and the agent asked no later than %s", got, after)
	}
}

// openShared opens a data file that others write to. Not openRead, which takes one
// without a log for a file that nobody writes to, and then reads nonsense.
func openShared(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", sqlfile.Address(path, "mode=rw&_pragma=busy_timeout(5000)"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// aReader looks at the data file at path as it is now, and goes on until it is told
// to let go, as a backup of a big file does.
func aReader(t *testing.T, path string) (letGo func()) {
	t.Helper()
	db := openShared(t, path)
	conn, err := db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var forms int
	if _, err := conn.ExecContext(context.Background(), "BEGIN"); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRowContext(context.Background(), "SELECT count(*) FROM forms").Scan(&forms); err != nil {
		t.Fatal(err)
	}
	letGo = sync.OnceFunc(func() { conn.Close(); db.Close() })
	t.Cleanup(letGo)
	return letGo
}

// restoring begins a restore, and returns when it keeps every writer waiting or is
// through.
func restoring(t *testing.T, v *visitor, path string, content []byte) <-chan answer {
	t.Helper()
	probe, err := sql.Open("sqlite", sqlfile.Address(path, "mode=rw&_txlock=immediate"))
	if err != nil {
		t.Fatal(err)
	}
	defer probe.Close()
	ended, answers := make(chan struct{}), make(chan answer, 1)
	go func() {
		answers <- v.restore(content)
		close(ended)
	}()
	if err := support.Until("the restore to have its turn", func() (bool, string, error) {
		select {
		case <-ended:
			return true, "", nil
		default:
		}
		turn, err := probe.Begin()
		if err != nil {
			return true, "", nil
		}
		return false, "anyone can write", turn.Rollback()
	}); err != nil {
		t.Fatal(err)
	}
	return answers
}

// TestSlow_ARestoreGivesUpBeforeTheVisitorsDo is F3: one that cannot have its turn
// tries for 5 seconds. Then it says so and has changed nothing, and who waited
// behind it is stored.
func TestSlow_ARestoreGivesUpBeforeTheVisitorsDo(t *testing.T) {
	t.Parallel()
	for what, inTheWay := range map[string]func(*testing.T, string) func(){"a long read": aReader, "a long write": aWriter} {
		t.Run(what, func(t *testing.T) { // one after the other, as there is one restore at a time
			folder := t.TempDir()
			path := filepath.Join(folder, "own.db")
			r, s := routerWith(t, serverDeps{cfg: config.Config{DBPath: path}})
			all := posts(t, s)
			content := backupOf(t, s)
			v := admin(t, r)
			letGo := func() {}
			if what == "a long read" {
				letGo = inTheWay(t, path)
			}
			// It is not in the backup, and the reader does not see it.
			if err := s.CreateForm(store.Form{ID: "since", Name: "Since the backup"}); err != nil {
				t.Fatal(err)
			}
			if what == "a long write" {
				letGo = inTheWay(t, path)
			}

			restored := restoring(t, v, path, content)
			answers := make(chan answer, 1)
			go func() { answers <- all[0].send(newVisitor(t, r), 1) }()
			if a := within(t, restored, "the restore, with "+what+" in the way,"); a.status != http.StatusFound || a.to != "/admin/backups" {
				t.Errorf("F3 the restore was answered %d, to %q", a.status, a.to)
			}
			if page := v.get("/admin/backups"); page.status != http.StatusOK || !strings.Contains(page.words, "could not be started") || !strings.Contains(page.words, "Your database is unchanged") {
				t.Errorf("F3 after %s the page of backups, answered %d, does not say that the restore could not be started and that nothing changed: %.600s", what, page.status, page.words)
			}
			if what == "a long write" {
				letGo() // nobody can write before that
			}
			if a := within(t, answers, "the post that waited behind the restore"); a.status != http.StatusFound || a.to != "/success" {
				t.Errorf("F3 the post that waited behind the restore was answered %d, to %q", a.status, a.to)
			}
			letGo()

			now, err := store.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer now.Close()
			if got := stored(t, now, "submissions"); got != 1 {
				t.Errorf("F3 %d messages are in the data file, want the one that waited", got)
			}
			if _, err := now.GetForm("since"); err != nil {
				t.Errorf("F3 a restore that gave up changed the data: %v", err)
			}
			entries, err := os.ReadDir(folder)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				if !slices.Contains([]string{"own.db", "own.db-wal", "own.db-shm"}, e.Name()) {
					t.Errorf("F3 a restore that gave up left %s", e.Name())
				}
			}
		})
	}
}

// TestAPostDuringARestoreIsKeptOrRefused is F3: the visitor who is told that it
// arrived finds it in the restored data. The restore is held up until the posts are
// there, and is then let go on.
func TestAPostDuringARestoreIsKeptOrRefused(t *testing.T) {
	t.Parallel()
	path := t.TempDir() + "/own.db"
	r, s := routerWith(t, serverDeps{cfg: config.Config{DBPath: path}})
	all := posts(t, s)
	content := backupOf(t, s)
	from := 0
	marked := func(p post) (post, string) {
		from++
		return p.marked(from)
	}
	kept := func(mark string) int {
		t.Helper()
		return keptIn(t, path, mark)
	}
	type sent struct {
		post
		mark string
		answer
	}
	const rounds, each = 5, 5
	restored := 0
	for range rounds {
		v := admin(t, r)
		letGo := aReader(t, path)
		if err := s.CreateForm(store.Form{ID: fmt.Sprint("since", from), Name: "Since the backup"}); err != nil {
			t.Fatal(err)
		}
		done := restoring(t, v, path, content)
		answers := make(chan sent, each*len(all))
		for range each {
			for _, p := range all {
				p, mark := marked(p)
				at := from
				go func() { answers <- sent{p, mark, p.send(newVisitor(t, r), at)} }()
			}
		}
		// They have their connections and wait. A server that lets none begin now is
		// right too, so this goes on after a second.
		for deadline := time.Now().Add(time.Second); s.DB().Stats().InUse < cap(answers) && time.Now().Before(deadline); {
			time.Sleep(time.Millisecond)
		}
		letGo()
		within(t, done, "the restore")
		for range cap(answers) {
			a := within(t, answers, "a post during a restore")
			switch n := kept(a.mark); {
			case saysStored(a.answer) && n != 1:
				t.Errorf("F3 %s during a restore was answered %d, and %d are in the data", a.name, a.status, n)
			case !saysStored(a.answer) && n != 0:
				t.Errorf("F3 %s during a restore was answered %d, and %d are in the data", a.name, a.status, n)
			case !saysStored(a.answer):
				a.isToldBusy(t, "T14-M3 "+a.name+" during a restore", a.answer)
			}
		}
		if v.get("/admin/backups").status == http.StatusOK {
			continue // it gave up: on a busy computer 5 seconds can pass
		}
		restored++
		for _, p := range all {
			p, mark := marked(p)
			if a := p.send(newVisitor(t, r), from); !saysStored(a) || kept(mark) != 1 {
				t.Errorf("F3 %s after the restore was answered %d, and %d are in the data", p.name, a.status, kept(mark))
			}
		}
		if t.Failed() || restored == 2 {
			break
		}
	}
	if restored == 0 {
		t.Fatalf("none of %d restores worked, so this tested nothing", rounds)
	}
}
