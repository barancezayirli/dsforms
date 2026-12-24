package main

import (
	"database/sql"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/store"
)

// What visitors and the owner are told while a backup is restored on the Backups page of
// the running server. What a restore itself promises is in internal/backup.

// keptAll are the marks of all posts that are in the data file at path.
func keptAll(t *testing.T, path string) map[string]bool {
	t.Helper()
	now := openShared(t, path)
	defer now.Close()
	rows, err := now.Query("SELECT data FROM submissions UNION ALL SELECT email FROM waitlist_entries")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	kept, mark := map[string]bool{}, regexp.MustCompile(`visitor[0-9]+`)
	for rows.Next() {
		var row string
		if err := rows.Scan(&row); err != nil {
			t.Fatal(err)
		}
		if found := mark.FindString(row); found != "" {
			if kept[found] {
				t.Errorf("F6 %s is stored twice", found)
			}
			kept[found] = true
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return kept
}

// aStranger posts one thing after another, and notes what each was told.
type aStranger struct {
	post
	first         int // the number of the first post
	told, refused []string
	since         string // the first that was begun after the last restore
	busy          []answer
}

func (s *aStranger) next(t *testing.T, r http.Handler) (mark string) {
	n := s.first + len(s.told) + len(s.refused)
	p, mark := s.marked(n)
	if a := p.send(newVisitor(t, r), n); saysStored(a) {
		s.told = append(s.told, mark)
	} else {
		s.refused, s.busy = append(s.refused, mark), append(s.busy, a)
	}
	return mark
}

// TestAVisitorWhileBackupsAreRestored is F3 and F6: one restore after the other, and one
// that is refused among them. Whoever posts meanwhile is stored or is told to come back
// in a moment. A restore replaces what came before its turn, so of what each visitor was
// told is stored, the end is there without a gap, with all that was posted after the last
// restore. Everybody else finds the service as always, and nobody reads that it has to be
// started again.
func TestAVisitorWhileBackupsAreRestored(t *testing.T) { // T14-M3, T14-M4, GRD-AC41
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	path := filepath.Join(t.TempDir(), "own.db")
	r, s := routerWith(t, serverDeps{cfg: config.Config{DBPath: path, RateBurst: 100_000, RatePerMinute: 100_000}})
	all := posts(t, s)
	content := backupOf(t, s)
	// As a server that has been running: whoever comes first has a connection opened, and on a
	// busy disk that alone can take longer than a health check waits, restore or none.
	readAtOnce(t, s, 16)
	restart := regexp.MustCompile(`(?i)re-?start|started again`)

	var strangers []*aStranger
	var ready, ended sync.WaitGroup
	over := make(chan struct{})
	for i, p := range all {
		p.json = i%2 == 0
		w := &aStranger{post: p, first: (i + 1) * 100_000}
		strangers = append(strangers, w)
		ready.Add(1)
		ended.Go(func() {
			w.next(t, r)
			ready.Done()
			for {
				select {
				case <-over:
					w.since = w.next(t, r)
					return
				case <-time.After(20 * time.Millisecond): // or the owner would have no turn
					w.next(t, r)
				}
			}
		})
	}
	ended.Go(func() {
		for {
			for _, to := range []string{"/healthz", "/admin/login", "/success"} {
				if a := newVisitor(t, r).get(to); a.status != http.StatusOK || restart.MatchString(a.words) {
					t.Errorf("F6 %s while a backup is restored: %d %.300q", to, a.status, a.words)
				}
			}
			select {
			case <-over:
				return
			default:
			}
		}
	})
	ready.Wait()
	for i, upload := range [][]byte{content, []byte("not a database"), content} {
		v, good := admin(t, r), i != 1
		session := v.cookie("formward_session")
		to := "/admin/backups"
		if good {
			to = "/admin/login"
		}
		if a := v.restore(upload); a.status != http.StatusFound || a.to != to {
			t.Errorf("F6 restore %d is answered %d, to %q, want %q", i, a.status, a.to, to)
		}
		v.hold("formward_session", session) // the answer took it away
		page := v.get("/admin/backups")
		if good != (page.status == http.StatusFound) { // a restore signs everybody out
			t.Errorf("F6 after restore %d, of a good backup: %v, the page is answered %d: %.600s", i, good, page.status, page.words)
		}
		if i == 1 && !strings.Contains(page.words, "That file was rejected. Your database is unchanged.") || restart.MatchString(page.words) {
			t.Errorf("F6 after the refused one the page says %.600s", page.words)
		}
	}
	close(over)
	ended.Wait()

	kept := keptAll(t, path)
	for _, w := range strangers {
		who := w.name
		if w.json {
			who += ", by a script"
		}
		for _, a := range w.busy {
			w.isToldBusy(t, "T14-M3 "+who+" while a backup is restored", a)
			if restart.MatchString(a.words + a.body) {
				t.Errorf("F6 %s is told of a restart: %.300q", who, a.words)
			}
		}
		if !slices.Contains(w.told, w.since) {
			t.Errorf("T14-M4 %s, posted after the restores, is refused", who)
			continue
		}
		first := slices.IndexFunc(w.told, func(mark string) bool { return kept[mark] || mark == w.since })
		if lost := slices.DeleteFunc(slices.Clone(w.told[first:]), func(mark string) bool { return kept[mark] }); len(lost) > 0 {
			t.Errorf("T14-M4 %s was answered %d times as stored, and is nowhere", who, len(lost))
		}
		if both := slices.DeleteFunc(slices.Clone(w.refused), func(mark string) bool { return !kept[mark] }); len(both) > 0 {
			t.Errorf("T14-M4 %s was refused %d times, and is stored", who, len(both))
		}
	}
}

// TestARestoreThatHasNoTurn is F3 and F6: somebody else writes for as long as a restore
// waits. It says so, not that the backup is bad, and has changed nothing; who posted
// meanwhile was told that it is busy, and is stored when the other is through.
func TestARestoreThatHasNoTurn(t *testing.T) {
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	path, _ := watchedFile(t, 20) // not the half minute it really waits
	r, s := routerWith(t, serverDeps{cfg: config.Config{DBPath: path}})
	all := posts(t, s)
	content := backupOf(t, s)
	if err := s.CreateForm(store.Form{ID: "since", Name: "Since the backup"}); err != nil {
		t.Fatal(err)
	}
	v := admin(t, r)
	letGo := dbfail.HoldTurn(t, path)
	if a := v.restore(content); a.status != http.StatusFound || a.to != "/admin/backups" {
		t.Errorf("F6 the restore is answered %d, to %q", a.status, a.to)
	}
	const says = "The restore could not be started, and not because of the file you uploaded. Your database is unchanged."
	if page := v.get("/admin/backups"); page.status != http.StatusOK || !strings.Contains(page.words, says) {
		t.Errorf("F6 the page is answered %d and does not say %q: %.600s", page.status, says, page.words)
	}
	for i, p := range all {
		p, mark := p.marked(i)
		p.isToldBusy(t, "T14-M3 "+p.name, p.send(newVisitor(t, r), i))
		if n := keptIn(t, path, mark); n != 0 {
			t.Errorf("T14-M4 %s was refused, and %d are stored", p.name, n)
		}
	}
	letGo()
	for i, p := range all {
		p, mark := p.marked(len(all) + i)
		if a := p.send(newVisitor(t, r), len(all)+i); !saysStored(a) || keptIn(t, path, mark) != 1 {
			t.Errorf("T14-M4 %s afterwards is answered %d, and %d are stored", p.name, a.status, keptIn(t, path, mark))
		}
	}
	if _, err := s.GetForm("since"); err != nil {
		t.Errorf("F6 a restore that had no turn changed the data: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !slices.Contains([]string{"own.db", "own.db-wal", "own.db-shm"}, e.Name()) {
			t.Errorf("F6 a restore that had no turn left %s", e.Name())
		}
	}
}

// readAtOnce has so many read at the same moment, each with a connection of its own, which
// the server then keeps for the next, up to 16.
func readAtOnce(t *testing.T, s *store.Store, readers int) {
	t.Helper()
	var all []*sql.Conn
	for range readers {
		conn, err := s.DB().Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, conn)
	}
	for _, conn := range all {
		if err := errors.Join(conn.QueryRowContext(t.Context(), "SELECT count(*) FROM forms").Scan(new(int)), conn.Close()); err != nil {
			t.Error(err)
		}
	}
}

// TestWhoReadsDuringARestoreNeedsNoNewConnection is F6. SQLite looks at the log as it
// opens a connection, and on a slow disk that waits for seconds behind the copy. So
// after a rush the server keeps 16 connections, whatever a restore does, and no more:
// each has memory of its own.
func TestWhoReadsDuringARestoreNeedsNoNewConnection(t *testing.T) {
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	path, q := watchedFile(t, 0)
	r, s := routerWith(t, serverDeps{cfg: config.Config{DBPath: path}})
	v, content := admin(t, r), backupOf(t, s)
	letGo := dbfail.HoldTurn(t, path) // the restore waits for its turn, and is not over before we are

	read := func(readers int) { t.Helper(); readAtOnce(t, s, readers) }
	opened := q.Asked
	read(16)
	rush := opened()
	none := func(when string) {
		t.Helper()
		if now := opened(); now != rush {
			t.Errorf("F6 %s %d connections were opened, want none", when, now-rush)
		}
	}
	read(16)
	none("for 16 readers after a rush")

	ended := make(chan answer, 1)
	go func() { ended <- v.restore(content) }()
	for deadline := time.Now().Add(20 * time.Second); s.DB().Stats().InUse != 1; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("F6 after 20 seconds the restore does not wait for its turn: %+v", s.DB().Stats())
		}
	}
	read(15) // the 16th is the restore's
	none("for 15 readers during a restore")
	letGo()
	if a := <-ended; a.to != "/admin/login" {
		t.Fatalf("F6 the restore is answered %d, to %q", a.status, a.to)
	}
	read(16)
	none("for 16 readers after a restore")

	read(40)
	if kept := s.DB().Stats().Idle; kept != 16 {
		t.Errorf("F6 after a rush of 40 the server keeps %d connections, want 16", kept)
	}
}
