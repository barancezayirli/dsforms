package main

import (
	"database/sql"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
)

// A form or a waitlist that is deleted just while somebody writes to it (T76 of phase 6, LCH-R18): between the look at it
// and the save of what they sent. They are answered as at an address that never was, and it is no failure of ours.

// aFailure is what a line of the log says of a save that failed.
var aFailure = regexp.MustCompile(`(?i)fail|constraint|error|went wrong`)

// theirWord is in all that is sent to one that goes.
const theirWord = "zz-late"

// vanishes is a place whose forms and waitlists go while somebody writes: an install, or an organization of the service.
type vanishes struct {
	*testing.T
	r      http.Handler
	beside *sql.DB  // its data, as another program has it
	q      *queries // what is asked of it
	said   *ownprocess.Said
	adds   func(id string, waitlist bool)
	// settles waits for what goes on beside the answers.
	settles func()
	// counted is what else is counted there of what comes in.
	counted func() string
	n       int
}

// hits is how often its rules were counted, and what its month has.
func (g *vanishes) hits() string {
	g.Helper()
	return value(g.T, g.beside, "SELECT (SELECT coalesce(sum(hits), 0) FROM filter_rules) || ' ' || (SELECT coalesce(sum(accepted), 0) || ' ' || coalesce(sum(held), 0) FROM tally)")
}

// aSending is one thing that is sent to one that goes, and how.
type aSending struct {
	what     string
	waitlist bool
	body     string
}

// asWhom are the ways in which it is sent, each with what it says that it takes and is.
var asWhom = map[string]struct {
	accept, kind string
	says         map[string]string
}{
	"with a browser":               {chrome, urlencoded, nil},
	"by a script of a website":     {"*/*", urlencoded, map[string]string{"Sec-Fetch-Mode": "cors", "Sec-Fetch-Site": "cross-site"}},
	"by a script that takes JSON":  {asJSON, urlencoded, nil},
	"in JSON":                      {"*/*", "application/json", nil},
	"by the script of a ready one": {asJSON, urlencoded, map[string]string{"Formward-Form": "1"}},
}

// sent is the answer to one more visitor, from a computer of their own.
func (g *vanishes) sent(path, by, body string) answer {
	g.Helper()
	g.n++
	as := asWhom[by]
	if as.kind == "application/json" {
		var fields []string
		for _, one := range strings.Split(body, "&") {
			name, words, _ := strings.Cut(one, "=")
			fields = append(fields, fmt.Sprintf("%q: %q", name, strings.ReplaceAll(words, "+", " ")))
		}
		body = "{" + strings.Join(fields, ", ") + "}"
	}
	req := httptest.NewRequest(http.MethodPost, site+path, strings.NewReader(body))
	for name, words := range map[string]string{"Accept": as.accept, "Content-Type": as.kind, "Origin": "https://shop.example", "X-Forwarded-For": fmt.Sprintf("2001:db8:7::%x", g.n)} {
		req.Header.Set(name, words)
	}
	for name, words := range as.says {
		req.Header.Set(name, words)
	}
	return newVisitor(g.T, g.r).send(req)
}

// goesWhile sends one thing again and again, and each time what it is sent to is deleted right before another query of the
// program: before it was looked up, before it was stored, and after.
func (g *vanishes) goesWhile(one aSending, by string) {
	g.Helper()
	at, table, of := "/f/", "forms", "submissions WHERE form_id"
	if one.waitlist {
		at, table, of = "/w/", "waitlists", "waitlist_entries WHERE waitlist_id"
	}
	never := asIfAt(g.sent(at+"zz-never", by, one.body), "zz-never")
	if never.status != http.StatusNotFound {
		g.Fatalf("one that never was is answered %d", never.status)
	}
	gone := 0
	for n := 1; ; n++ {
		if n > 30 {
			g.Fatal("more than 30 queries")
		}
		id := fmt.Sprintf("zz-goes-%d-%d", g.n, n)
		g.adds(id, one.waitlist)
		g.settles()
		counted, elsewhere, had := g.hits(), g.counted(), "none"
		where := fmt.Sprintf("LCH-R18 %s, %s, deleted before query %d", one.what, by, n)
		g.said.Reset()
		var a answer
		asked := g.q.During(func(at int) bool {
			if at == n {
				had = value(g.T, g.beside, "SELECT count(*) FROM "+of+" = ?", id)
				if _, err := g.beside.Exec("DELETE FROM "+table+" WHERE id = ?", id); err != nil {
					g.Errorf("%s: %v", where, err)
				}
			}
			return false
		}, func() { a = g.sent(at+id, by, one.body) })
		if had == "none" {
			if gone < 2 { // before it was looked up, and before it was stored
				g.Fatalf("LCH-R18 %s, %s: of %d queries %d came before the save, so this does not reach it", one.what, by, asked, gone)
			}
			if a.status >= 400 {
				g.Errorf("%s: nothing was deleted, and it is answered %d", where, a.status)
			}
			g.settles()
			if _, err := g.beside.Exec("DELETE FROM "+table+" WHERE id = ?", id); err != nil {
				g.Fatal(err)
			}
			return
		}
		g.settles()
		if had != "0" { // stored, and then deleted with it
			if a.status >= 400 {
				g.Errorf("%s, which was after the save: it is answered %d: %.200q", where, a.status, a.words)
			}
			continue
		}
		gone++
		if is := sameAnswer(asIfAt(a, id), never); is != "" {
			g.Errorf("%s, and one that never was: %s", where, is)
		}
		if line := aFailure.FindString(g.said.String()); line != "" {
			g.Errorf("%s: the log says %q of a failure:\n%s", where, line, g.said)
		}
		if left := dbfail.Holding(g.T, g.beside, theirWord); len(left) != 0 {
			g.Errorf("%s: this is kept of it: %q", where, left)
		}
		if now, there := g.hits(), g.counted(); now != counted || there != elsewhere {
			g.Errorf("%s: it was counted: %q and %q, before %q and %q", where, now, there, counted, elsewhere)
		}
	}
}

// each goes through all that is sent, in each of these ways.
func (g *vanishes) each(ways []string, all ...aSending) {
	g.Helper()
	for _, one := range all {
		for _, by := range ways {
			g.goesWhile(one, by)
		}
	}
}

// asAnother opens the data file of one of these as another program does, whose deletes take with them what belongs to it.
func asAnother(t *testing.T, path string) *sql.DB {
	t.Helper()
	db := openShared(t, path, "_pragma=foreign_keys(1)")
	db.SetMaxOpenConns(1)
	value(t, db, "SELECT count(*) FROM forms") // it is open before the queries are watched
	return db
}

const (
	itsMessage = "message=" + theirWord + "+words&email=ada@example.org"
	itsSpam    = "message=casino+zz-gone+" + theirWord + "&email=bob@example.org"
	itsSignUp  = "email=" + theirWord + "@example.org&name=Jo"
)

// withRules has a rule let a message in, and another hold one: each counts what it did.
func withRules(t *testing.T, s *store.Store) {
	t.Helper()
	for _, one := range []struct{ kind, by, word string }{{screen.KindAllow, screen.TypeEmail, "ada@example.org"}, {screen.KindBlock, screen.TypeKeyword, "casino zz-gone"}} {
		if _, err := s.AddFilterRule(one.kind, one.by, one.word, ""); err != nil {
			t.Fatal(err)
		}
	}
}

// TestAFormThatGoesWhileSomebodyWritesIsGone, on an install, and so is a waitlist.
func TestAFormThatGoesWhileSomebodyWritesIsGone(t *testing.T) { // LCH-R18, GRD-AC41, GRD-AC42
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	r, s, _ := public(t, nil)
	withRules(t, s)
	g := &vanishes{T: t, r: r, beside: asAnother(t, value(t, s.DB(), "SELECT file FROM pragma_database_list WHERE name = 'main'")), said: ownprocess.LogOf(t),
		settles: func() {}, counted: func() string { return "" }}
	g.q = watchQueries(t, s)
	g.adds = func(id string, waitlist bool) {
		var err error
		if waitlist {
			err = s.CreateWaitlist(store.Waitlist{ID: id, Name: "Launch"})
		} else {
			err = s.CreateForm(store.Form{ID: id, Name: "Contact"})
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	g.each(slices.Sorted(maps.Keys(asWhom)), aSending{"a message", false, itsMessage}, aSending{"a message that a rule holds", false, itsSpam}, aSending{"a sign-up", true, itsSignUp})
}

// TestAFormOfTheServiceThatGoesWhileSomebodyWritesIsGone, with room in its month and without.
func TestAFormOfTheServiceThatGoesWhileSomebodyWritesIsGone(t *testing.T) { // LCH-R18, ORG-AC29, E4
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	said := ownprocess.LogOf(t)
	for _, month := range []struct {
		is  string
		has int
	}{{"with room in its month", 100_000}, {"whose month is full", 0}} {
		h := theService(t, func(d *hostedDeps) { staysOpen(d); d.cfg.RateBurst, d.cfg.RatePerMinute = 100_000, 100_000 })
		h.allows(plan.Change{Messages: number(month.has), Forms: number(100_000), Users: number(100)})
		g := &vanishes{T: t, r: h, said: said, beside: asAnother(t, h.file(h.acme)), settles: h.settled}
		h.in(h.acme, func(s *store.Store) {
			withRules(t, s)
			g.q = watchQueries(t, s)
		})
		g.adds = func(id string, waitlist bool) {
			if waitlist {
				h.addsWaitlist(h.acme, store.Waitlist{ID: id, Name: "Launch"})
			} else {
				h.addsForm(h.acme, store.Form{ID: id, Name: "Contact"})
			}
		}
		g.counted = func() string {
			return value(t, h.main.DB(), "SELECT coalesce(sum(accepted), 0) || ' ' || coalesce(sum(held), 0) FROM usage WHERE organization_id = ?", h.acme)
		}
		g.each([]string{"with a browser", "by a script that takes JSON"}, aSending{"a message to one " + month.is, false, itsMessage}, aSending{"a held message to one " + month.is, false, itsSpam}, aSending{"a sign-up to one " + month.is, true, itsSignUp})
	}
}

// TestASaveThatFailsWhereTheFormIsThereIsAFailure still: the visitor is told that something went wrong, and the log says so.
func TestASaveThatFailsWhereTheFormIsThereIsAFailure(t *testing.T) { // LCH-R18
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	r, s, _ := public(t, nil)
	withRules(t, s)
	g := &vanishes{T: t, r: r, said: ownprocess.LogOf(t)}
	for _, one := range []struct{ path, body, table string }{{"/f/f1", itsMessage, "submissions"}, {"/f/f1", itsSpam, "submissions"}, {"/w/w1", itsSignUp, "waitlist_entries"}} {
		again := refuses(t, s.DB(), "INSERT ON "+one.table)
		for by := range asWhom {
			g.said.Reset()
			a := g.sent(one.path, by, one.body)
			if a.status != http.StatusInternalServerError || a.to != "" || strings.Contains(a.body, "zz-") || regexp.MustCompile(isGone).MatchString(a.words) {
				t.Errorf("LCH-R18 the save of %s fails, %s: it is answered %d, to %q: %.200q", one.body, by, a.status, a.to, a.words)
			}
			if !strings.Contains(g.said.String(), "zz-refused") {
				t.Errorf("LCH-R18 the save of %s fails, %s, and the log says %q", one.body, by, g.said)
			}
		}
		again()
	}
	if left := dbfail.Holding(t, s.DB(), theirWord); len(left) != 0 {
		t.Errorf("LCH-R18 nothing could be saved, and this is kept: %q", left)
	}
}
