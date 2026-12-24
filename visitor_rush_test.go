package main

import (
	"database/sql"
	"net/http"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// What a visitor is told whose turn to be stored does not come in a rush.

// noun is what the page calls what was posted, and nothing for a program.
func (p post) noun() string {
	switch {
	case p.json:
		return ""
	case p.table == "waitlist_entries":
		return "sign-?up"
	}
	return "message"
}

// isToldBusy fails unless who sent p is told to come back in a moment.
func (p post) isToldBusy(t *testing.T, where string, a answer) {
	t.Helper()
	if a.status != http.StatusServiceUnavailable {
		t.Errorf("%s: %d, want 503", where, a.status)
	}
	if !p.json && !strings.Contains(a.words, "Busy right now") {
		t.Errorf("%s: the page does not say that it is busy: %.300q", where, a.words)
	}
	notStored(t, where, a, p.noun())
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

// openShared opens a data file that others write to, with more options than it needs for that.
func openShared(t *testing.T, path string, more ...string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", sqlfile.Address(path, strings.Join(append([]string{"mode=rw", "_pragma=busy_timeout(5000)"}, more...), "&")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// eachForJSONToo are the posts as a browser and as a script send them.
func eachForJSONToo(all []post) (out []post) {
	for _, p := range all {
		for _, p.json = range []bool{false, true} {
			out = append(out, p)
		}
	}
	return out
}

// Writers of one program wait in a queue. Who is not first in it when the time is up
// never came to ask SQLite, and is told the same.
func TestAVisitorWhoseTurnDoesNotComeIsToldSo(t *testing.T) { // T14-M1
	t.Parallel()
	path, _ := watchedFile(t, 20) // not the half minute it really waits
	r, s := routerWith(t, serverDeps{cfg: config.Config{DBPath: path}})
	all := eachForJSONToo(posts(t, s))
	first, err := s.DB().Begin() // and stays the first
	if err != nil {
		t.Fatal(err)
	}
	defer first.Rollback()
	send := func(i int, p post) (post, string, answer) {
		p, mark := p.marked(i)
		return p, mark, p.send(newVisitor(t, r), i)
	}
	for i, p := range all {
		p, mark, a := send(i, p)
		p.isToldBusy(t, "T14-M1 "+p.name, a)
		if n := keptIn(t, path, mark); n != 0 {
			t.Errorf("T14-M1 %s is answered %d, and %d are stored", p.name, a.status, n)
		}
	}
	if err := first.Rollback(); err != nil {
		t.Fatal(err)
	}
	for i, p := range all {
		if p, mark, a := send(len(all)+i, p); !saysStored(a) || keptIn(t, path, mark) != 1 {
			t.Errorf("T14-M1 %s, once it can be stored, is answered %d, and %d are stored", p.name, a.status, keptIn(t, path, mark))
		}
	}
}
