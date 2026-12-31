package main

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/store"
)

// A database that can't be read (design E3 and E15): an organization's is the trouble of
// that one alone, and the main one lets nobody in.

// spoils are the ways in which the database of an organization can't be opened.
var spoils = map[string]func(path string) error{
	"it is missing":         os.Remove,
	"it is no database":     func(path string) error { return os.WriteFile(path, []byte(strings.Repeat("no database ", 500)), 0o600) },
	"an empty one is there": func(path string) error { return os.Truncate(path, 0) },
	"it is an install's": func(path string) error {
		s, err := store.New(path + "-made")
		if err != nil {
			return err
		}
		return errors.Join(s.Close(), os.Rename(path+"-made", path))
	},
}

// broke fails unless a page says that something went wrong, and no more.
func broke(t *testing.T, where string, a answer) {
	t.Helper()
	if a.status < 500 || a.to != "" || strings.Contains(a.body, "zz-") || strings.Contains(a.body, "orgs/") || strings.Contains(a.body, "sqlite") {
		t.Errorf("E3 %s: %d, to %q, %.300q; want that something went wrong, and no more", where, a.status, a.to, a.body)
	}
	if a.elements != nil && !strings.Contains(a.words, "Something went wrong") {
		t.Errorf("E3 %s: the page says %.300q", where, a.words)
	}
}

func TestAnOrganizationThatCanNotBeOpened(t *testing.T) { // ORG-AC19, E3
	t.Parallel()
	for what, spoil := range spoils {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			if !ownprocess.Is(t) { // it reads the log
				return
			}
			h := theService(t, nil)
			path := h.file(h.box)
			// It was opened before: what was never there is made for its owner, and this was.
			before := h.as(h.ben, h.box)
			must(t, before.get(before.root+"/admin"), http.StatusOK)
			h.settled()
			h.closesAll()
			whole, err := os.ReadFile(path)
			if err == nil {
				err = spoil(path)
			}
			if err != nil {
				t.Fatal(err)
			}
			ben, ada, mia := h.as(h.ben, h.box), h.as(h.ada, h.acme), h.as(h.mia, "")
			mia.root = rootOf(h.box)

			said := ownprocess.Logged(func() {
				for _, time := range []string{"first", "second"} {
					for path, noun := range map[string]string{"/f/zz-box-f": "message", "/w/zz-box-w": "sign-?up"} {
						where := "ORG-AC19 " + path + ", the " + time + " time"
						fields := "email=zz-eve%40example.org&message=zz-lost"
						ownPage(t, where, newVisitor(t, h).sends(path, chrome, urlencoded, fields), http.StatusServiceUnavailable, notSent(noun))
						ownJSON(t, where, newVisitor(t, h).sends(path, asJSON, urlencoded, fields), http.StatusServiceUnavailable)
					}
					for _, page := range []string{"/admin", "/admin/forms", "/admin/forms/zz-box-f?q=zz-word", "/admin/quarantine"} {
						for way, request := range waysToAsk {
							if way == "by a program" {
								continue // of a kind that no page takes
							}
							broke(t, page+" of its owner, "+way, ben.send(request(ben.root+page)))
						}
						if is := sameAnswer(ada.get(ben.root+page), ada.get(rootOf(neverWas)+page)); is != "" {
							t.Errorf("ORG-AC9 a stranger sees that it is there: %s", is)
						}
					}
					// Everything else goes on.
					must(t, ada.get(ada.root+"/admin/forms/zz-acme-f"), http.StatusOK)
					must(t, mia.get(rootOf(h.acme)+"/admin/forms"), http.StatusOK)
					must(t, newVisitor(t, h).post("/f/zz-acme-f", url.Values{"message": {"zz-stored " + time}}), http.StatusFound)
					if a := newVisitor(t, h).get("/healthz"); a.status != http.StatusOK || a.body != "ok" {
						t.Errorf("E3 the health check says %d %q", a.status, a.body)
					}
				}
			})
			if n := h.has(h.acme, "submissions", "zz-stored"); n != 2 {
				t.Errorf("ORG-AC19 the other organization has %d of 2 messages", n)
			}
			if !strings.Contains(said, h.box) {
				t.Errorf("E3 the log does not name the organization: %q", said)
			}
			for _, secret := range []string{"zz-", "example.org", "/f/", "/w/"} {
				if strings.Contains(said, secret) {
					t.Errorf("E3 the log has %q of a visitor in it: %q", secret, said)
				}
			}

			// Put back, it is there again without a new start.
			for _, beside := range []string{"", "-wal", "-shm"} {
				if err := os.RemoveAll(path + beside); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(path, whole, 0o600); err != nil {
				t.Fatal(err)
			}
			if a := must(t, ben.get(ben.root+"/admin/forms/zz-box-f"), http.StatusOK); !strings.Contains(a.words, "Jane zz-box") {
				t.Errorf("E3 put back, its form shows %.300q", a.words)
			}
			must(t, newVisitor(t, h).post("/f/zz-box-f", url.Values{"message": {"hello"}}), http.StatusFound)
			if n := h.has(h.box, "submissions", "zz-lost"); n != 0 {
				t.Errorf("ORG-AC19 %d messages that were refused are stored", n)
			}
		})
	}
}

// inTrouble is one thing that is asked while the main database can't give everything.
type inTrouble struct {
	least int // how many queries of it that takes
	do    func() answer
	// well says whether the answer is the usual one. Any other has to be an error.
	well func(a answer) bool
}

// asksInTrouble are those of the door. A stranger is told "not found", or that something went wrong.
func asksInTrouble(t *testing.T, h *hosted) map[string]inTrouble {
	ben, ada, mia := h.as(h.ben, h.box), h.as(h.ada, h.acme), h.as(h.mia, "")
	const page = "/admin/forms/zz-box-f"
	must(t, ben.get(ben.root+page), http.StatusOK)
	must(t, mia.get(ben.root+page), http.StatusOK)
	h.usedLast(h.ben, h.box) // or an old link leads elsewhere
	h.usedLast(h.mia, h.box)
	login := must(t, newVisitor(t, h).get(ben.root+"/admin/login"), http.StatusOK)
	return map[string]inTrouble{
		"a member": {3, func() answer { return ben.get(ben.root + page) },
			func(a answer) bool { return a.status == http.StatusOK && strings.Contains(a.words, "Jane zz-box") }},
		"a member, for a piece": {3, func() answer { return opened(ben, ben.root+page+"/submissions/zz-box-1") },
			func(a answer) bool { return a.status == http.StatusOK && strings.Contains(a.words, "Jane zz-box") }},
		"a stranger": {2, func() answer { return ada.get(ben.root + page) },
			func(a answer) bool { return a.status == http.StatusNotFound }},
		"a stranger who sends": {2, func() answer { return ada.post(ben.root+page+"/delete", nil) },
			func(a answer) bool { return a.status == http.StatusNotFound }},
		"an old link": {2, func() answer { return mia.get(page) },
			func(a answer) bool { return a.status == http.StatusFound && a.to == ben.root+page }},
		// The website is for whoever is not signed in, and that is not known then (LCH-R1, E1 of phase 6).
		"somebody signed in, at the address of the website": {1, func() answer { return mia.get("/") },
			func(a answer) bool { return a.status == http.StatusFound && !strings.Contains(a.to, "/login") }},
		"somebody who signs in": {2, func() answer {
			v := newVisitor(t, h)
			v.root = ben.root
			return v.signIn(login, h.ben.Username, theirPassphrase)
		}, func(a answer) bool { return a.status == http.StatusFound && !strings.Contains(a.to, "/login") }},
		"the health check": {1, func() answer { return newVisitor(t, h).get("/healthz") },
			func(a answer) bool { return a.status == http.StatusOK && a.body == "ok" }},
	}
}

// TestNobodyGetsInByARuleThatCouldNotBeRead: whichever query of the main database fails,
// nobody gets in, is told they are no member, or that their password is wrong.
func TestNobodyGetsInByARuleThatCouldNotBeRead(t *testing.T) { // ORG-AC19, E15
	t.Parallel()
	for _, who := range slices.Sorted(maps.Keys(asksInTrouble(t, theService(t, nil)))) {
		t.Run(who, func(t *testing.T) {
			t.Parallel()
			h := theService(t, nil)
			ask := asksInTrouble(t, h)[who]
			var a answer
			// What an answer leaves to be written belongs to it, and not to the next one.
			do := func() { a = ask.do(); h.settled() }
			q := dbfail.Watch(t, h.main.DB())
			if n := q.Each(t, do, func(refused string) {
				if a.status < 500 && !ask.well(a) {
					t.Errorf("E15 %s, %s gets %d to %q: %.200q", refused, who, a.status, a.to, a.words)
				}
				if strings.Contains(a.body, dbfail.Word) {
					t.Errorf("E15 %s, %s is told why: %.200q", refused, who, a.body)
				}
			}); n < ask.least {
				t.Errorf("%s takes %d queries of the main database, want %d or more: this tests little of it", who, n, ask.least)
			}
			if !ask.well(a) {
				t.Errorf("E15 when it can be read again %s gets %d to %q", who, a.status, a.to)
			}
			q.During(func(int) bool { return true }, do)
			if a.status < 500 {
				t.Errorf("E15 with nothing of it %s gets %d to %q", who, a.status, a.to)
			}
			if who == "the health check" && a.status != http.StatusServiceUnavailable {
				t.Errorf("E15 with nothing of it the health check says %d", a.status)
			}
		})
	}
}

// TestNobodyIsThankedWhileTheMainDatabaseCanNotBeRead: where a message belongs is not known
// then, and a visitor who is thanked never sends it again.
func TestNobodyIsThankedWhileTheMainDatabaseCanNotBeRead(t *testing.T) { // ORG-AC19, E15
	t.Parallel()
	const parts = 2
	for table, to := range map[string]place{
		"submissions":      {"a form", "/f/zz-box-f", "message"},
		"waitlist_entries": {"a waitlist", "/w/zz-box-w", "sign-?up"},
	} {
		for part := range parts {
			t.Run(fmt.Sprintf("%s, part %d of %d", to.what, part+1, parts), func(t *testing.T) {
				t.Parallel()
				thanksNobodyInTrouble(t, to, table, func(q *dbfail.Queries, do func(), check func(string)) { q.EachOf(t, part, parts, do, check) })
			})
		}
	}
}

// thanksNobodyInTrouble has one place sent to with one query after another refused, on a service
// of its own, and compares who is thanked with what its table holds.
func thanksNobodyInTrouble(t *testing.T, to place, table string, each func(q *dbfail.Queries, do func(), check func(refused string))) {
	t.Helper()
	h := theService(t, nil)
	var got []answer
	sent, before, refusals := 0, 0, 0
	do := func() {
		got = nil
		for _, accept := range []string{chrome, asJSON} {
			sent++
			got = append(got, newVisitor(t, h).sends(to.path, accept, urlencoded, fmt.Sprintf("message=zz-trouble&email=zz-trouble%d@example.org", sent)))
		}
		h.settled() // what an answer leaves to be done belongs to it, and not to the next one
	}
	check := func(when string) {
		where, thanked := "ORG-AC19 "+when+", "+to.path, 0
		for i, a := range got {
			switch {
			case a.status == http.StatusOK || a.status == http.StatusFound:
				thanked++
			case i == 0:
				ownPage(t, where, a, http.StatusServiceUnavailable, notSent(to.noun))
			default:
				ownJSON(t, where, a, http.StatusServiceUnavailable)
			}
		}
		refusals += len(got) - thanked
		now := h.has(h.box, table, "zz-trouble")
		if now-before != thanked {
			t.Errorf("%s: %d are thanked, and %d stored", where, thanked, now-before)
		}
		before = now
	}
	q := dbfail.Watch(t, h.main.DB())
	q.WithWhatIsLeft() // whoever comes first waits until the organization's database is opened
	each(q, do, check)
	before = h.has(h.box, table, "zz-trouble") - len(got)
	check("with all well")
	if refusals == 0 {
		t.Error("nobody was refused, so this tests nothing")
	}
	q.During(func(int) bool { return true }, do)
	check("with nothing of it")
	for _, a := range got {
		if a.status != http.StatusServiceUnavailable {
			t.Errorf("E15 with nothing of the main database %s answers %d", a.path, a.status)
		}
	}
}

// TestAnOlderOrganizationIsBroughtUpToDate when somebody asks for it, and one that can't be
// is named and stops nobody.
func TestAnOlderOrganizationIsBroughtUpToDate(t *testing.T) { // ORG-AC30, E14
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	h := theService(t, nil)
	change := func(id string, statements ...string) {
		db := openShared(t, h.file(id))
		for _, one := range statements {
			if _, err := db.Exec(one); err != nil {
				t.Fatalf("%s: %v", one, err)
			}
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	change(h.acme, "ALTER TABLE forms DROP COLUMN webhook_format", "DROP TABLE filter_rules")
	change(h.box, "DROP TABLE filter_rules", "CREATE VIEW filter_rules AS SELECT 1 AS n")
	said := ownprocess.Logged(func() {
		for _, tc := range []struct {
			who access.User
			id  string
			ok  bool
		}{{h.ben, h.box, false}, {h.ada, h.acme, true}} {
			v := h.as(tc.who, tc.id)
			for _, page := range []string{"/admin/rules", "/admin/forms/" + h.markOf(tc.id) + "-f/edit"} {
				if a := v.get(v.root + page); tc.ok && a.status != http.StatusOK {
					t.Errorf("E14 brought up to date, %s answers %d", page, a.status)
				} else if !tc.ok {
					broke(t, page, a)
				}
			}
		}
	})
	if !strings.Contains(said, h.box) || strings.Contains(said, h.acme) {
		t.Errorf("E14 the log says %q, want the id of the one that failed", said)
	}
}

// TestNoOrganizationHoldsUpAnother: the database of one is written to by somebody else, who
// takes long.
func TestNoOrganizationHoldsUpAnother(t *testing.T) { // ORG-AC19, E3
	t.Parallel()
	h := theService(t, nil)
	letGo := dbfail.HoldTurn(t, h.file(h.box))
	waits := make(chan int, 1)
	go func() { waits <- newVisitor(t, h).post("/f/zz-box-f", url.Values{"message": {"zz-waits"}}).status }()
	ada := h.as(h.ada, h.acme)
	must(t, ada.get(ada.root+"/admin/forms"), http.StatusOK)
	must(t, newVisitor(t, h).post("/f/zz-acme-f", url.Values{"message": {"zz-goes-on"}}), http.StatusFound)
	select {
	case status := <-waits:
		t.Errorf("the message to the other was answered with %d, so nothing was held up and this tests nothing", status)
	default:
	}
	letGo()
	if status := <-waits; status != http.StatusFound {
		t.Errorf("E3 the visitor who waited gets %d", status)
	}
	if n := h.has(h.box, "submissions", "zz-waits"); n != 1 {
		t.Errorf("ORG-AC19 of the one who waited %d are stored", n)
	}
}
