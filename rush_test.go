package main

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/backup"
	"github.com/barancezayirli/formward/internal/cli"
	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/store"
)

// F3: in a rush of visitors every message is stored. SQLite lets one connection
// write at a time, and one that has waited too long for its turn gives up, which
// the visitor sees as an error. So a writer waits for up to 30 seconds.

// TestEveryConnectionWaitsHalfAMinuteForItsTurn is F3: the server's, those of
// every command beside it, and those of a restore. It is not parallel: a command
// reads its settings from the environment.
func TestEveryConnectionWaitsHalfAMinuteForItsTurn(t *testing.T) {
	path, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(path, "own.db")
	q := &queries{}
	watched.Store(path, q)
	t.Cleanup(func() { watched.Delete(path) })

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
	opens("a rush of visitors", func() {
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
	})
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

	copied, err := backup.Export(s.DB())
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Discard(copied)
	content, err := os.ReadFile(copied)
	if err != nil {
		t.Fatal(err)
	}
	opens("a restore", func() {
		kind, body := uploadOf(t, content)
		req := httptest.NewRequest("POST", site+"/admin/backups/import", body)
		req.Header.Set("Content-Type", kind)
		must(t, v.send(req), http.StatusFound)
		if s.DB().Ping() != nil || v.get("/admin/backups").status == http.StatusOK {
			t.Fatal("nothing was restored: the session is still good") // a backup has no sessions in it
		}
	})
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
	if _, err := s.AddFilterRule("block", "email", "blocked@example.com", ""); err != nil {
		t.Fatal(err)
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
	for table, want := range map[string]int{"submissions": 4, "waitlist_entries": 1} {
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
	truly := func(t *testing.T, where string, a answer, rows int) {
		t.Helper()
		if saysStored(a) != (rows == 1) || rows > 1 {
			t.Errorf("F3 %s: answered %d, and %d were stored", where, a.status, rows)
		}
		if !saysStored(a) && a.status != http.StatusInternalServerError {
			t.Errorf("F3 %s: answered %d, want 500", where, a.status)
		}
	}
	const kinds = 5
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
				truly(t, p.name+" to "+where, a, now-before)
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
			truly(t, p.name, a, stored(t, s, p.table)-before)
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
			truly(t, p.name, a, stored(t, s, p.table)-before)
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
	posts(t, s)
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
}
