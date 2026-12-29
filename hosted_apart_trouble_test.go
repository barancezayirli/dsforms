package main

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// While something is wrong with the database of one organization, the other is as ever, and a
// stranger learns nothing of it.

// troubles are what can be wrong with Boxworks. Each begins it, and gives what ends it. waits
// says that whoever asks for Boxworks waits until then, instead of being told, and writes that it
// writes to the main database all the time, so that nothing can be put back there.
var troubles = map[string]struct {
	waits, writes bool
	third         int // which of the routes that change something are asked for with it: together all
	begin         func(t *testing.T, w *twins) (end func())
}{
	"it is missing":     {false, false, 0, func(t *testing.T, w *twins) func() { return spoiled(t, w, "it is missing") }},
	"it is no database": {false, false, 1, func(t *testing.T, w *twins) func() { return spoiled(t, w, "it is no database") }},
	"it is being closed": {true, false, 2, func(t *testing.T, w *twins) func() {
		closesBoxworks(t, w) // or it is the one whose work twoApart ended, which has no stop to come
		began, letGo := make(chan struct{}), make(chan struct{})
		if err := w.orgs.Use(context.Background(), w.box, func(o *orgs.Org) error {
			o.Work.AtStop("email", func() { close(began); <-letGo })
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		closed := make(chan struct{})
		now := w.clock.Load()
		go func() {
			defer close(closed)
			for !isOver(began) && !t.Failed() {
				asksToClose(w) // which waits for the end of it, once it has begun
			}
		}()
		support.Within(t, support.Hangs, began, "the closing")
		w.clock.Store(now)
		w.held = map[string]int{"": 1, "email": 1} // the closing, and what it waits for
		return func() {
			w.held = nil
			close(letGo)
			support.Within(t, support.Hangs, closed, "the end of the closing")
		}
	}},
	"it is being put back": {false, true, 0, func(t *testing.T, w *twins) func() {
		p, backups := w.hosted.beside()
		w.in(w.box, func(s *store.Store) { // a copy with the tables of dbfail.Keep is of no version
			for _, table := range strings.Fields(value(t, s.DB(), "SELECT group_concat(name, ' ') FROM sqlite_master WHERE name LIKE 'zz!_kept!_%' ESCAPE '!'")) {
				if _, err := s.DB().Exec("DROP TABLE " + table); err != nil {
					t.Fatal(err)
				}
			}
		})
		given := w.copies(p, backups)
		ended, done := make(chan struct{}), make(chan error, 1)
		go func() { // again and again: one alone may be over before anybody asks
			for {
				said, err := p.run(nil, "org", "restore", w.box, given).CombinedOutput()
				if err != nil {
					done <- fmt.Errorf("%w\n%s", err, said)
					return
				}
				select {
				case <-ended:
					done <- nil
					return
				default:
				}
			}
		}()
		return func() {
			close(ended)
			if err := support.Within(t, support.Hangs, done, "the end of the restore"); err != nil {
				t.Errorf("the restore: %v", err)
			}
		}
	}},
}

// closesBoxworks has it closed, as one that nobody used for long, and leaves Acme open. One
// that has work under way, or was just used by a round, isn't closed: it is asked for again.
func closesBoxworks(t *testing.T, w *twins) {
	t.Helper()
	now := w.clock.Load()
	defer w.clock.Store(now) // however often it was asked for, no page shows another age
	if err := support.Until("only the first to be open", func() (bool, string, error) {
		asksToClose(w)
		open, _ := w.orgs.Count()
		return open == 1, fmt.Sprint(open, " open"), nil
	}); err != nil {
		t.Fatal(err)
	}
}

func asksToClose(w *twins) {
	w.later(11 * time.Minute)
	w.in(w.acme, func(*store.Store) {})
	w.orgs.CloseIdle()
}

func isOver(done <-chan struct{}) bool {
	select {
	case <-done:
		return true
	default:
		return false
	}
}

// spoiled does to the file of Boxworks what spoils says, and gives what puts it back.
func spoiled(t *testing.T, w *twins, how string) (mended func()) {
	t.Helper()
	w.settled()
	closesBoxworks(t, w)
	path := w.file(w.box)
	whole, err := os.ReadFile(path)
	if err == nil {
		err = spoils[how](path)
	}
	if err != nil {
		t.Fatal(err)
	}
	return func() {
		for _, beside := range []string{"", "-wal", "-shm"} {
			if err := os.RemoveAll(path + beside); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(path, whole, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// goesOn is what a page says otherwise a while later, beside how long ago something was (withoutAges): how often one computer
// has sent something, and the part of the day.
var goesOn = regexp.MustCompile(`<span class="muted nowrap">\d+</span>|Good (morning|afternoon|evening)`)

// leaves says of a route whether it ends what somebody has with an organization: pressed again by
// whoever has nothing with it any more, it leads to their own (hosted_leaving_test.go).
func leaves(name string) bool {
	return name == "POST /admin/organization/leave" || name == "POST /admin/organization/delete"
}

// TestOneNoticesNothingOfTheTroubleOfAnother: every page, form, visitor and agent of the first
// is answered to the byte as before, whatever is wrong with the other one.
func TestOneNoticesNothingOfTheTroubleOfAnother(t *testing.T) { // ORG-AC9, ORG-AC19, E1, E3
	t.Parallel()
	const parts = 2 // side by side, each with a folder of its own
	for what, trouble := range troubles {
		for part := range parts {
			t.Run(fmt.Sprintf("%s, part %d of %d", what, part+1, parts), func(t *testing.T) {
				t.Parallel()
				var ben *visitor
				w := twoApart(t, false, func(w *twins) { ben = w.as(w.ben, w.box) })
				var names []string
				changing, asked := 0, 0
				for _, name := range w.everyRoute() {
					_, path, _ := strings.Cut(name, " ")
					if !strings.HasPrefix(path, "/admin") || path == "/admin/login" || path == "/admin/logout" || onlyWithStripe(path) {
						continue
					}
					if !strings.HasPrefix(name, "GET ") {
						// The email of an invite or of a form's link fails here, which a later page says.
						if changing++; trouble.writes || changing%3 != trouble.third || strings.HasPrefix(path, "/admin/members/invite") || strings.HasSuffix(path, "/send-link") {
							continue
						}
					}
					if asked++; asked%parts == part {
						names = append(names, name)
					}
				}
				// each asks for every route once, below the address of an organization, or for a third of
				// them.
				each := func(root string, third int, do func(name string, a answer)) {
					for n, name := range names {
						if third >= 0 && n%3 != third {
							continue
						}
						method, _, _ := strings.Cut(name, " ")
						do(name, soonAnswered(t, name, func() answer {
							return w.sends(method, w.fill(callsOfRoute(name)[0], name, everywhere("own")), root, "")
						}))
					}
				}
				begun := false
				back := func() {
					w.settled()
					w.ofOwn.Back()
					if !begun || !trouble.writes {
						w.mainBack()
					}
				}
				ada := func() map[string]outcome {
					all := map[string]outcome{}
					each(rootOf(w.acme), -1, func(name string, a answer) {
						a.body = goesOn.ReplaceAllString(withoutAges(a.body), "")
						all[name] = outcome{answer: withOpenCookies(a)}
						back()
					})
					for n, tool := range slices.Sorted(maps.Keys(callsOfTools)) {
						calls := callsOfTools[tool]
						if n%parts != part {
							continue
						}
						if trouble.writes && !strings.HasPrefix(tool, "list_") && !strings.HasPrefix(tool, "get_") {
							continue
						}
						all[tool] = outcome{answer: w.usesATool(w.token, tool, w.fill(calls[0], tool, everywhere("own")).args)}
						back()
					}
					for path, fields := range map[string]string{"/f/zz-acme-f": "message=zz-a+question", "/w/zz-acme-w": "email=zz-new@example.org"} {
						for _, accept := range []string{chrome, asJSON} {
							all[path+accept] = outcome{answer: withOpenCookies(writes(t, w, 1, path, accept, fields))}
							back()
						}
					}
					return all
				}
				stranger := func(root string) map[string]outcome {
					all := map[string]outcome{}
					each(root, trouble.third, func(name string, a answer) {
						all[name] = outcome{answer: a}
					})
					return all
				}
				w.ofOther = nil                                                                      // it can't be read all the time
				thanked(t, "a message", writes(t, w, 1, "/f/zz-acme-f", chrome, "message=zz-first")) // so that Home knows the visitor
				back()
				before := ada()
				end := sync.OnceFunc(trouble.begin(t, w))
				defer end() // or nothing can be closed after a failure
				begun = true
				answers := make(chan answer, 1)
				if trouble.waits { // from here on, through all that the first is asked
					go func() { answers <- ben.get(ben.root + "/admin/forms/zz-box-f") }()
				}
				for name, is := range ada() {
					if differs := w.differ(is, before[name], nil); differs != "" {
						t.Errorf("ORG-AC19 for the first %s is otherwise than before: %s", name, differs)
					}
				}
				nobodys := stranger(rootOf(neverWas))
				for name, is := range stranger(rootOf(w.box)) {
					if differs := w.differ(is, nobodys[name], []string{w.box, neverWas}); differs != "" || is.status != http.StatusNotFound && !leaves(name) {
						t.Errorf("ORG-AC9 a stranger is told %d for %s, and otherwise than where nothing ever was: %s", is.status, name, differs)
					}
				}

				// Whoever is in it is told, or waits for the end of it.
				if trouble.waits {
					select {
					case a := <-answers:
						t.Errorf("E3 whoever is in it is answered %d %.200q before it is closed, so nothing was wrong with it", a.status, a.words)
					default:
					}
				} else if !trouble.writes { // put back, it can be read all the time
					for _, path := range []string{"/admin", "/admin/forms/zz-box-f", "/admin/quarantine", "/admin/rules", "/admin/waitlists/zz-box-w"} {
						broke(t, path+" of whoever is in it", ben.get(ben.root+path))
					}
				}
				end()
				if trouble.waits {
					must(t, support.Within(t, support.Hangs, answers, "the page that waited for the closing"), http.StatusOK)
				}
				must(t, ben.get(ben.root+"/admin/forms/zz-box-f"), http.StatusOK)
				if len(names) < 20/parts {
					t.Errorf("only %d routes were asked for", len(names))
				}
			})
		}
	}
}
