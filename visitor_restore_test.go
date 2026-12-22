package main

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/backup"
	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/store"
)

// What a visitor is told whose post meets a rush or a restore. T14-M1 to T14-M4 are
// what the lead decided for where T14 meets F3.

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
			t.Errorf("T14-M4 %s is answered %d, and %d are stored", p.name, a.status, n)
		}
	}
	if err := first.Rollback(); err != nil {
		t.Fatal(err)
	}
	for i, p := range all {
		if p, mark, a := send(len(all)+i, p); !saysStored(a) || keptIn(t, path, mark) != 1 {
			t.Errorf("T14-M4 %s, once it can be stored, is answered %d, and %d are stored", p.name, a.status, keptIn(t, path, mark))
		}
	}
}

// onTheWay are posts that begin while a restore is going on.
type onTheWay struct {
	t     *testing.T
	r     http.Handler
	s     *store.Store
	all   []post
	begun []begun
	n     int
	steps int
}

type begun struct {
	post
	step, mark string
	answers    chan answer
}

// at begins one post of each kind, by a browser and by a script in turns, and returns
// when all wait for their turn or are answered. Where neither can be seen, it goes on
// after a moment.
func (w *onTheWay) at(step string) {
	before := w.s.DB().Stats().InUse
	from := len(w.begun)
	w.steps++
	for i, p := range w.all {
		w.n++
		n := w.n
		p, mark := p.marked(n)
		p.json = (i+w.steps)%2 == 0
		b := begun{p, step, mark, make(chan answer, 1)}
		w.begun = append(w.begun, b)
		go func() { b.answers <- p.send(newVisitor(w.t, w.r), n) }()
	}
	for deadline := time.Now().Add(200 * time.Millisecond); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		seen := w.s.DB().Stats().InUse - before
		for _, b := range w.begun[from:] {
			seen += len(b.answers)
		}
		if seen >= len(w.all) {
			return
		}
	}
}

// agree fails unless each of them is in the data file at path or was told that it is
// busy, and never both or neither.
func (w *onTheWay) agree(path string) (stored, refused int) {
	w.t.Helper()
	for _, b := range w.begun {
		where := fmt.Sprintf("%s, begun when %s", b.name, b.step)
		a := within(w.t, b.answers, where)
		n, want := keptIn(w.t, path, b.mark), 0
		if saysStored(a) {
			want = 1
			stored++
		} else {
			refused++
			b.isToldBusy(w.t, "T14-M3 "+where, a)
		}
		if n != want {
			w.t.Errorf("T14-M4 %s: answered %d, and %d are in the data", where, a.status, n)
		}
	}
	return stored, refused
}

// restoredInSteps is the store as a restore uses it, which calls out when the restore
// has its turn, and before and after a file is opened.
type restoredInSteps struct {
	*store.Store
	at          func(step string)
	fail        func() error // instead of opening the restored file
	asks, opens int
}

func (s *restoredInSteps) DB() *sql.DB {
	if s.asks++; s.asks == 2 { // to close it: it asked for the turn with the first
		s.at("the restore has its turn")
	}
	return s.Store.DB()
}

func (s *restoredInSteps) Reopen(path string) error {
	s.opens++
	file := map[int]string{1: "the restored file", 2: "the file from before"}[s.opens]
	s.at(file + " has the data's name")
	if s.opens == 1 && s.fail != nil {
		return s.fail()
	}
	err := s.Store.Reopen(path)
	s.at(file + " is opened")
	return err
}

// However a restore ends, who posts while it is going on is stored, or told to come
// back in a moment. What the store says between any two files that move is held by
// TestAWriteBegunAtAnyStep in internal/backup.
func TestAVisitorAtAnyStepOfARestore(t *testing.T) { // T14-M3, T14-M4, GRD-AC41
	t.Parallel()
	const works, undone, neither = "it works", "it is undone", "it can't be undone"
	for end, want := range map[string]error{works: nil, undone: backup.ErrRolledBack, neither: backup.ErrUnavailable} {
		t.Run(end, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "own.db")
			r, s := routerWith(t, serverDeps{cfg: config.Config{DBPath: path}})
			w := &onTheWay{t: t, r: r, s: s, all: posts(t, s)}
			upload := path + ".upload"
			if err := os.WriteFile(upload, backupOf(t, s), 0o600); err != nil {
				t.Fatal(err)
			}
			steps := &restoredInSteps{Store: s, at: w.at}
			switch end {
			case undone:
				steps.fail = func() error { return errDatabase }
			case neither: // a folder with something in it can't be removed as a journal
				steps.fail = func() error {
					return errors.Join(errDatabase, os.MkdirAll(filepath.Join(path+"-journal", "full"), 0o700))
				}
			}
			if err := backup.Import(steps, upload, path); !errors.Is(err, want) {
				t.Fatalf("the restore ended with %v, want %v", err, want)
			}
			data := path
			if end == neither {
				data += ".rollback"
			}
			stored, refused := w.agree(data)
			t.Logf("%d stored, %d refused", stored, refused)
			if refused == 0 || end != neither && stored == 0 {
				t.Errorf("%d were stored and %d refused, so this looks in the wrong place", stored, refused)
			}
			if end == neither {
				return
			}
			w.begun = nil
			if w.at("the restore is over"); t.Failed() {
				return
			}
			if _, refused := w.agree(path); refused != 0 {
				t.Errorf("T14-M4 %d are refused after the restore", refused)
			}
		})
	}
}

// After a restore that could not be undone the owner has to start the service again. A
// visitor can't, and never heard of it.
func TestAVisitorWhileTheServiceHasToBeRestarted(t *testing.T) { // T14-M2
	t.Parallel()
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, "own.db")
	r, s := routerWith(t, serverDeps{cfg: config.Config{DBPath: path, MCPEnabled: true, RateBurst: 100_000, RatePerMinute: 100_000}})
	w := &onTheWay{t: t, r: r, s: s, all: posts(t, s)}
	content := backupOf(t, s)
	v := admin(t, r)

	// What asks nothing of the data is as always: the address of a form that somebody
	// opens, the page after a form, and what those pages are drawn with.
	type ask struct{ method, path string }
	var asked []ask
	for _, to := range []string{"/f/contact", "/f/gone", "/w/launch", "/w/gone"} {
		for _, method := range []string{"GET", "HEAD", "PUT", "PATCH", "DELETE", "OPTIONS"} {
			asked = append(asked, ask{method, to})
		}
	}
	asked = append(asked, ask{"GET", "/success"}, ask{"GET", "/success?position=3"})
	if err := fs.WalkDir(staticFS, "static", func(name string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			asked = append(asked, ask{"GET", "/" + name})
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	answers := func() map[ask]answer {
		out := map[ask]answer{}
		for _, q := range asked {
			out[q] = newVisitor(t, r).send(httptest.NewRequest(q.method, site+q.path, nil))
		}
		return out
	}
	always := answers()

	v.restoreThatCannotBeUndone(path, content, func() { w.at("the restored file can't be opened") })
	if stored, _ := w.agree(path + ".rollback"); stored != 0 {
		t.Errorf("T14-M4 %d were answered as stored while the data was closed", stored)
	}

	for q, a := range answers() {
		if b := always[q]; a.status != b.status || a.body != b.body || !maps.EqualFunc(a.header, b.header, slices.Equal) {
			t.Errorf("T14-M2 %s %s: %d %v %.200q, and it was %d %v %.200q", q.method, q.path, a.status, a.header, a.body, b.status, b.header, b.body)
		}
	}

	ours := regexp.MustCompile(`(?i)re-?start|\bservice\b|restor|formward|data ?base`)
	bodies := map[string]string{"filled in": filledIn(1), "with a field people don't see": filledIn(1) + "&_honeypot=x",
		"empty": "", "that can't be read": "message=%zz", "too long": "message=" + strings.Repeat("a", 70<<10)}
	for to, noun := range map[string]string{"/f/contact": "message", "/f/gone": "message", "/w/launch": "sign-up", "/w/gone": "sign-up"} {
		text := "Your " + noun + " was not sent. Go back to the form and try again later. If this happens again, tell the owner of the website."
		for what, body := range bodies {
			for _, accept := range []string{chrome, "none", asJSON, "application/json, text/plain, */*"} {
				where := fmt.Sprintf("T14-M2 a post %s to %s, Accept %.20s", what, to, accept)
				a := newVisitor(t, r).sends(to, accept, urlencoded, body)
				if strings.Contains(accept, asJSON) {
					ownJSON(t, where, a, http.StatusServiceUnavailable)
				} else {
					ownPage(t, where, a, http.StatusServiceUnavailable, `\bThis can't be taken right now\b`, regexp.QuoteMeta(text))
				}
				said := a.words // a page has names of icons in it too
				if said == "" {
					said = a.body
				}
				if found := ours.FindString(said); found != "" {
					t.Errorf("%s: a visitor is told of %q: %.300q", where, found, said)
				}
			}
		}
	}

	for _, q := range []ask{{"GET", "/"}, {"GET", "/admin"}, {"GET", "/admin/login"}, {"POST", "/admin/login"}, {"GET", "/admin/forms"},
		{"POST", "/admin/backups/import"}, {"POST", "/mcp"}, {"GET", "/mcp"}} {
		a := newVisitor(t, r).send(httptest.NewRequest(q.method, site+q.path, nil))
		if a.status != http.StatusServiceUnavailable || !strings.Contains(a.body, "Restart the service") {
			t.Errorf("F3 %s %s: %d, and it does not say to restart the service: %.300q", q.method, q.path, a.status, a.body)
		}
		framed(t, "F3 "+q.method+" "+q.path, a, false)
	}
}
