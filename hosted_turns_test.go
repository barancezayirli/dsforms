package main

import (
	"context"
	"database/sql"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// soonAnswered is the answer to something that must not wait for a writer.
func soonAnswered(t *testing.T, what string, ask func() answer) answer {
	t.Helper()
	got := make(chan answer, 1)
	go func() { got <- ask() }()
	return support.Within(t, answersSoon, got, what)
}

// settled waits until what was begun in the background is done.
func (h *hosted) settled() {
	h.t.Helper()
	ctx, done := context.WithTimeout(context.Background(), support.Hangs)
	defer done()
	if left := h.work.Wait(ctx); len(left) > 0 {
		h.t.Fatalf("after %v these are under way: %v", support.Hangs, left)
	}
}

// databaseNoted waits until the main database keeps that an organization's own is there: that is
// written once, beside the first page of it.
func (h *hosted) databaseNoted(id string) {
	h.t.Helper()
	if err := support.Until("the note that the database of "+id+" is there", func() (bool, string, error) {
		one, err := h.main.Organization(id)
		return !one.DatabaseToMake, "not noted", err
	}); err != nil {
		h.t.Fatal(err)
	}
}

// sendsNoMore ends the sender of an organization that is open: every few seconds it reads in the
// main database whether an email is noted, and whoever counts what a page asks there counts that.
func (h *hosted) sendsNoMore(id string) {
	h.t.Helper()
	ctx, done := context.WithTimeout(context.Background(), support.Hangs)
	defer done()
	if err := h.orgs.Use(ctx, id, func(o *orgs.Org) error { o.Work.Stop(); return nil }); err != nil {
		h.t.Fatal(err)
	}
	h.settled()
}

// usedLast waits until the main database keeps an organization as the one somebody used last.
// That is written a moment after a page of it is answered, and an old link asks for it. Whoever
// has used none yet is led to one of theirs all the same, so that LastUsed names one is no sign.
func (h *hosted) usedLast(who access.User, id string) {
	h.t.Helper()
	if err := support.Until("the organization used last to be "+id, func() (ok bool, last string, err error) {
		err = h.main.DB().QueryRow("SELECT coalesce((SELECT organization_id FROM members WHERE user_id = ? AND used > 0 ORDER BY used DESC LIMIT 1), 'none')", who.ID).Scan(&last)
		return last == id, last, err
	}); err != nil {
		h.t.Fatal(err)
	}
}

// TestPagesAreShownWhileManyWaitToWrite: an organization has two connections, and ten
// visitors write to it while another program has the turn.
func TestPagesAreShownWhileManyWaitToWrite(t *testing.T) { // ORG-AC30, E3, F3
	t.Parallel()
	h := theService(t, nil)
	ben := h.as(h.ben, h.box)
	must(t, ben.get(ben.root+"/admin/forms"), http.StatusOK)
	h.settled()
	letGo := dbfail.HoldTurn(t, h.file(h.box))

	const many = 10
	type sent struct {
		n int
		answer
	}
	posts := make(chan sent, many)
	place := func(n int) (path, table string) {
		if n%2 == 0 {
			return "/f/zz-box-f", "submissions"
		}
		return "/w/zz-box-w", "waitlist_entries"
	}
	for n := range many {
		go func() {
			path, _ := place(n)
			form := fmt.Sprintf("email=zz-turn-%d%%40example.org&message=zz-turn-%d-", n, n)
			posts <- sent{n, newVisitor(t, h).sendsFrom(fmt.Sprintf("203.0.113.%d", n+1), path, chrome, urlencoded, strings.NewReader(form))}
		}()
	}
	h.in(h.box, func(s *store.Store) {
		if err := support.Until("a visitor to wait for the turn", func() (bool, string, error) {
			n := s.DB().Stats().InUse
			return n > 0, fmt.Sprint(n, " connections in use"), nil
		}); err != nil {
			t.Fatal(err)
		}
	})
	pages := []string{"/admin", "/admin/forms", "/admin/forms/zz-box-f", "/admin/quarantine", "/admin/waitlists"}
	for n := range 40 {
		page := pages[n%len(pages)]
		if a := soonAnswered(t, page+", while ten wait to write", func() answer { return ben.get(ben.root + page) }); a.status != http.StatusOK {
			t.Errorf("ORG-AC30 %s, while ten wait to write, answers %d", page, a.status)
		}
	}
	select {
	case one := <-posts:
		t.Errorf("visitor %d was answered with %d, so nothing was held up and this tests nothing", one.n, one.status)
		posts <- one
	default:
	}
	letGo()
	for range many {
		one := support.Within(t, answersSoon, posts, "a visitor, when the turn is free")
		path, table := place(one.n)
		mark := fmt.Sprintf("zz-turn-%d-", one.n)
		if n := h.has(h.box, table, mark); one.status != http.StatusFound || n != 1 {
			t.Errorf("F3 who waited to write to %s is answered %d, and stored %d times; want 302 and once", path, one.status, n)
		}
	}
}

// TestWhoeverWaitsToWriteLeavesAConnectionToReaders, in each kind of database there is, for
// a statement, a transaction and a restore.
func TestWhoeverWaitsToWriteLeavesAConnectionToReaders(t *testing.T) { // ORG-AC30, F3
	t.Parallel()
	const many = 10
	// Each opens a database at path, and gives a write that is done many times.
	kinds := map[string]func(t *testing.T, path string) (*sql.DB, func(n int) error){
		"an install": func(t *testing.T, path string) (*sql.DB, func(n int) error) {
			s := installAt(t, path)
			t.Cleanup(func() { s.Close() })
			u, err := s.GetUserByUsername("admin")
			if err != nil {
				t.Fatal(err)
			}
			return s.DB(), func(n int) error {
				if n%2 == 0 {
					return s.CreateForm(store.Form{ID: fmt.Sprint("new-", n), Name: "New"})
				}
				_, err := s.CreateSession(u, time.Hour)
				return err
			}
		},
		"an install that is restored": func(t *testing.T, path string) (*sql.DB, func(n int) error) {
			backup := filepath.Join(t.TempDir(), "backup.db")
			if err := installAt(t, backup).Close(); err != nil {
				t.Fatal(err)
			}
			s := installAt(t, path)
			t.Cleanup(func() { s.Close() })
			return s.DB(), func(n int) error {
				if n < 3 {
					return s.CopyFrom(backup)
				}
				return s.CreateForm(store.Form{ID: fmt.Sprint("new-", n), Name: "New"})
			}
		},
		"an organization": func(t *testing.T, path string) (*sql.DB, func(n int) error) {
			s, err := store.OpenWork(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { s.Close() })
			aForm(t, s, "f1", "Contact")
			return s.DB(), func(n int) error {
				if n%2 == 0 {
					return s.CreateForm(store.Form{ID: fmt.Sprint("new-", n), Name: "New"})
				}
				_, err := s.TakeHeldSubmission(store.Submission{ID: fmt.Sprint("new-", n), FormID: "f1", RawData: `{}`}, 8, 6, nil, store.NoLimit())
				return err
			}
		},
		"the main database": func(t *testing.T, path string) (*sql.DB, func(n int) error) {
			m, err := service.Open(filepath.Dir(path))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { m.Close() })
			ada, err := m.CreateAccount("ada@people.example", theirPassphrase, "2027-01")
			if err != nil {
				t.Fatal(err)
			}
			return m.DB(), func(n int) error {
				switch n % 3 {
				case 0:
					_, err := m.CreateSession(ada, time.Hour)
					return err
				case 1: // in a transaction
					_, err := m.CreateAccount(fmt.Sprintf("new-%d@people.example", n), theirPassphrase, "2027-01")
					return err
				}
				_, err := m.CreateLink(service.Link{UserID: ada.ID, For: service.ResetPassword, Email: ada.Username, Until: time.Now().Add(time.Hour)})
				return err
			}
		},
	}
	for what, open := range kinds {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "service.db")
			db, write := open(t, path)
			db.SetMaxOpenConns(2)
			letGo := dbfail.HoldTurn(t, path)
			written := make(chan error, many)
			for n := range many {
				go func() { written <- write(n) }()
			}
			if err := support.Until("a write to wait for the turn", func() (bool, string, error) {
				n := db.Stats().InUse
				return n > 0, fmt.Sprint(n, " connections in use"), nil
			}); err != nil {
				t.Fatal(err)
			}
			for range 100 {
				read := make(chan error, 1)
				go func() { read <- db.QueryRow("SELECT count(*) FROM sqlite_master").Scan(new(int)) }()
				if err := support.Within(t, answersSoon, read, "whoever reads, while ten wait to write"); err != nil {
					t.Fatalf("ORG-AC30 while ten wait to write whoever reads is told %v", err)
				}
				time.Sleep(time.Millisecond) // the others get to their write meanwhile
			}
			letGo()
			for range many {
				if err := support.Within(t, answersSoon, written, "a write, when the turn is free"); err != nil {
					t.Errorf("F3 a write that waited was refused: %v", err)
				}
			}
		})
	}
}

// aroundTheQueue are the writes in the files of a package that go to its pool as it is, and
// so take a connection before their turn: a call on a field db that is one, or on DB().
func aroundTheQueue(files map[string]*ast.File) (at []token.Pos) {
	bare := false
	for _, f := range files {
		for _, st := range astcheck.Structs(f) {
			for _, field := range st.Fields.List {
				named := slices.ContainsFunc(field.Names, func(n *ast.Ident) bool { return n.Name == "db" })
				bare = bare || named && types.ExprString(field.Type) == "*sql.DB"
			}
		}
	}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			to, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || !slices.Contains([]string{"Exec", "ExecContext", "Begin", "BeginTx", "Conn"}, to.Sel.Name) {
				return true
			}
			switch on := to.X.(type) {
			case *ast.SelectorExpr:
				if bare && on.Sel.Name == "db" {
					at = append(at, call.Pos())
				}
			case *ast.CallExpr:
				if from, ok := on.Fun.(*ast.SelectorExpr); ok && from.Sel.Name == "DB" {
					at = append(at, call.Pos())
				}
			}
			return true
		})
	}
	return at
}

// TestNoWriteGoesAroundTheQueue: a new one that did would take a connection to wait on, and
// no test of the others would see it.
func TestNoWriteGoesAroundTheQueue(t *testing.T) { // ORG-AC30, F3
	t.Parallel()
	const bare, queued = "type S struct{ db *sql.DB }\n", "type S struct{ db *dbconn.DB }\n"
	for src, want := range map[string]int{
		bare + "func (s *S) a() { s.db.Exec(`x`) }":                            1,
		bare + "func (s *S) a() { tx, err := s.db.BeginTx(ctx, nil) }":         1,
		bare + "func (s *S) a() { c, err := s.db.Conn(ctx) }":                  1,
		bare + "func (s *S) a() { s.b().DB().Begin() }":                        1,
		queued + "func (s *S) a() { s.b().DB().Exec(`x`) }":                    1,
		bare + "func (s *S) a() { s.conn().Exec(`x`); s.db.QueryRow(`x`) }":    0,
		queued + "func (s *S) a() { s.db.Exec(`x`); tx, err := s.db.Begin() }": 0,
		bare + "func a(db *sql.DB, tx *sql.Tx) { db.Exec(`x`); tx.Exec(`x`) }": 0, // as it is opened
	} {
		if got := aroundTheQueue(map[string]*ast.File{"a.go": astcheck.File(t, "package a\n"+src)}); len(got) != want {
			t.Errorf("this sees %d writes that go around the queue, want %d, in\n%s", len(got), want, src)
		}
	}
	astcheck.Declared(t, ".", storePkg+".DB", ownModule+"internal/service.DB", ownModule+"internal/access.db")
	for _, folder := range astcheck.Folders(t, ".") {
		if filepath.ToSlash(folder) == "internal/dbfail" {
			continue // for tests alone
		}
		fset, files := astcheck.Package(t, folder)
		for _, pos := range aroundTheQueue(files) {
			t.Errorf("F3 %s takes a connection before it has its turn to write", fset.Position(pos))
		}
	}
}

// TestNoPageWaitsForTheWriterOfTheMainDatabase: which organization somebody used last is
// noted when its turn comes, and the newest is kept.
func TestNoPageWaitsForTheWriterOfTheMainDatabase(t *testing.T) { // ORG-R2, E15, E16
	t.Parallel()
	for what, uses := range map[string][]string{"there and back": {"acme", "box"}, "there": {"box", "acme"}, "and there again": {"acme", "box", "acme"}} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			h := theService(t, nil)
			ids := map[string]string{"acme": h.acme, "box": h.box}
			mia, ada := h.as(h.mia, h.box), h.as(h.ada, h.acme)
			must(t, mia.get(rootOf(h.box)+"/admin/forms"), http.StatusOK)
			h.usedLast(h.mia, h.box)
			letGo := dbfail.HoldTurn(t, filepath.Join(h.dir, "service.db"))
			for _, name := range uses {
				page := rootOf(ids[name]) + "/admin/forms"
				a := soonAnswered(t, "a page, while another program writes to the main database", func() answer { return mia.get(page) })
				if a.status != http.StatusOK || !strings.Contains(a.words, "zz-"+name) {
					t.Errorf("E16 while another program writes %s answers %d", page, a.status)
				}
			}
			if a := soonAnswered(t, "somebody else's page", func() answer { return ada.get(ada.root + "/admin/forms") }); a.status != http.StatusOK {
				t.Errorf("E16 somebody else's page answers %d", a.status)
			}
			letGo()
			h.settled() // as a stop does
			last := uses[len(uses)-1]
			if got, err := h.main.LastUsed(h.mia.ID); err != nil || got != ids[last] {
				t.Errorf("ORG-R2 the organization used last is %q, %v; want %s", got, err, last)
			}
			if a := mia.get("/admin/forms"); a.to != rootOf(ids[last])+"/admin/forms" {
				t.Errorf("ORG-R2 an old link leads to %q, want to %s", a.to, last)
			}
		})
	}
}
