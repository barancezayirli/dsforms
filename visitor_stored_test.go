package main

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
)

// notStored fails unless an answer says that something could not be stored now: 500,
// or 503 with when to come back.
func notStored(t *testing.T, where string, a answer, noun string) {
	t.Helper()
	status := http.StatusInternalServerError
	if a.status == http.StatusServiceUnavailable {
		status = a.status
		if after, err := strconv.Atoi(a.header.Get("Retry-After")); err != nil || after < 1 || after > 600 {
			t.Errorf("%s: 503 with Retry-After %q, want a number of seconds", where, a.header.Get("Retry-After"))
		}
	}
	if noun == "" {
		if said := ownJSON(t, where, a, status); regexp.MustCompile(`(?i)not found|zz-|sql|` + why.String()[4:]).MatchString(strings.Replace(said, "internal error", "", 1)) {
			t.Errorf("%s: a program is told why, or that it is gone: %q", where, said)
		}
		return
	}
	ownPage(t, where, a, status, notSent(noun), tryAgain, wayBack)
	if regexp.MustCompile(isGone).MatchString(a.words) {
		t.Errorf("%s: the page says that it is gone: %q", where, a.words)
	}
}

// TestWhatCannotBeStoredIsSaidNotToBeSent refuses each query of a post in turn, and
// checks the answer against what is stored: said to be sent when it is there, and not
// sent when it is not.
func TestWhatCannotBeStoredIsSaidNotToBeSent(t *testing.T) { // GRD-AC41, T14-1
	t.Parallel()
	r, s, places := public(t, nil)
	must(t, admin(t, r).post("/admin/rules", url.Values{"kind": {"block"}, "type": {"email"}, "value": {"blocked@example.com"}}), http.StatusSeeOther)
	q := watchQueries(t, s)
	rows := func() (n int) {
		t.Helper()
		if err := s.DB().QueryRow("SELECT (SELECT count(*) FROM submissions) + (SELECT count(*) FROM waitlist_entries)").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	sent := 0
	for _, what := range []struct {
		name string
		to   place
		body func() string
	}{
		{"a message", places[0], func() string { return "message=hello" }},
		{"a held message", places[0], func() string { return "email=blocked@example.com&message=hello" }},
		{"a sign-up", places[1], func() string { return filledIn(sent) }},
	} {
		for _, accept := range []string{chrome, asJSON} {
			had := rows()
			q.eachRefused(newVisitor(t, r), func() answer {
				sent++
				return newVisitor(t, r).sends(what.to.path, accept, urlencoded, what.body())
			}, func(where string, a answer) {
				where = "GRD-AC41 " + what.name + ": " + where
				stored := rows() - had
				had += stored
				if a.status == http.StatusOK || a.status == http.StatusFound {
					if stored != 1 {
						t.Errorf("%s: answered as sent (%d), and %d are stored", where, a.status, stored)
					}
					return
				}
				if stored != 0 {
					t.Errorf("%s: answered as not sent (%d), and it is stored", where, a.status)
				}
				if accept == asJSON {
					notStored(t, where, a, "")
				} else {
					notStored(t, where, a, what.to.noun)
				}
			})
		}
	}
	for _, accept := range []string{chrome, asJSON} { // T14-7: no place is told that is not known
		q.eachRefused(newVisitor(t, r), func() answer {
			return newVisitor(t, r).sends("/w/w1", accept, urlencoded, filledIn(0)+"&_honeypot=x")
		}, func(where string, a answer) {
			if (a.status == http.StatusOK || a.status == http.StatusFound) && !strings.Contains(a.to+a.body, "position") {
				t.Errorf("T14-7 %s: %d, to %q, %q, without a place", where, a.status, a.to, a.body)
			}
		})
	}
}

// A write that had no turn within its limit is worth another try, so it answers 503.
func TestABusyDatabaseSaysWhenToComeBack(t *testing.T) { // T14-1
	t.Parallel()
	r, s, places := public(t, nil)
	before := everything(t, s)
	// One connection that does not wait at all for its turn, and another that has it.
	s.DB().SetMaxOpenConns(1)
	if _, err := s.DB().Exec("PRAGMA busy_timeout = 0"); err != nil {
		t.Fatal(err)
	}
	other := another(t, s)
	if _, err := other.ExecContext(t.Context(), "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	for _, p := range places {
		for _, body := range []string{"email=ada@example.org&message=hello", `email=ada@example.org&message=<a href="http://example.org/offer">look</a>`} {
			for _, accept := range []string{chrome, asJSON} {
				noun := p.noun
				if accept == asJSON {
					noun = ""
				}
				where := fmt.Sprintf("T14-1 to %s while the database is busy, Accept %.20s", p.what, accept)
				a := newVisitor(t, r).sends(p.path, accept, urlencoded, body)
				if a.status != http.StatusServiceUnavailable {
					t.Errorf("%s: %d, want 503", where, a.status)
				}
				notStored(t, where, a, noun)
			}
		}
	}
	if _, err := other.ExecContext(t.Context(), "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	if after := everything(t, s); after != before {
		t.Errorf("T14-1 something was stored:\n%s\nbefore: %s", after, before)
	}
	for _, p := range places {
		must(t, newVisitor(t, r).sends(p.path, chrome, urlencoded, "email=ada@example.org&message=hello"), http.StatusFound) // now
	}
}

// another is a connection of somebody else to the data of s, open already.
func another(t *testing.T, s *store.Store) *sql.Conn {
	t.Helper()
	return anotherTo(t, s.DB())
}

// anotherTo is one to the file of whichever database this is.
func anotherTo(t *testing.T, to *sql.DB) *sql.Conn {
	t.Helper()
	var seq int
	var name, path string
	if err := to.QueryRow("PRAGMA database_list").Scan(&seq, &name, &path); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	conn, err := db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

// The owner deletes it between any two queries of a post.
func TestAFormDeletedWhileAPostIsUnderWay(t *testing.T) { // GRD-AC41, T14-1
	t.Parallel()
	r, s, places := public(t, nil)
	owner := another(t, s)
	q := watchQueries(t, s)
	do := func(query string) {
		t.Helper()
		if _, err := owner.ExecContext(t.Context(), query); err != nil {
			t.Fatal(err)
		}
	}
	rows := func(table string) (n int) {
		t.Helper()
		if err := owner.QueryRowContext(t.Context(), "SELECT count(*) FROM "+table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for i, p := range places {
		of, in := []string{"forms", "waitlists"}[i], []string{"submissions", "waitlist_entries"}[i]
		const most = 50
		late := 0
		for n := 1; ; n++ {
			if n > most {
				t.Fatalf("more than %d queries", most)
			}
			had := rows(in)
			do("CREATE TEMP TABLE kept AS SELECT * FROM main." + of)
			var a answer
			asked := q.During(func(at int) bool {
				if at == n {
					do("DELETE FROM main." + of)
				}
				return false
			}, func() { a = newVisitor(t, r).sends(p.path, chrome, urlencoded, filledIn(n)) })
			stored := rows(in) - had
			where := fmt.Sprintf("GRD-AC41 %s deleted before query %d of %d", p.what, n, asked)
			switch {
			case a.status == http.StatusFound:
				if stored != 1 {
					t.Errorf("%s: answered as sent, and %d are stored", where, stored)
				}
			case stored != 0:
				t.Errorf("%s: answered %d, and it is stored", where, a.status)
			case a.status == http.StatusNotFound:
				ownPage(t, where, a, http.StatusNotFound, notSent(p.noun), isGone)
			default:
				t.Errorf("%s: answered %d, want sent or gone", where, a.status)
			}
			if n == 1 && a.status != http.StatusNotFound {
				t.Errorf("%s: %d, want 404", where, a.status)
			}
			if n > 1 && a.status == http.StatusNotFound {
				late++
			}
			if asked >= n {
				do("INSERT INTO main." + of + " SELECT * FROM kept")
			}
			do("DROP TABLE temp.kept")
			if asked < n {
				break
			}
		}
		if late == 0 {
			t.Errorf("GRD-AC41 %s: it was never deleted after it was looked up, so this tests nothing", p.what)
		}
	}
}

// noted stands for the chat service: it hands on what it is sent.
type noted chan store.Submission

// TestASignUpThatIsNotKeptAtTheEndIsNotTaken: everything of it went well but the last
// step, which is where a full disk is noticed.
func TestASignUpThatIsNotKeptAtTheEndIsNotTaken(t *testing.T) { // T14-1, GRD-AC41
	t.Parallel()
	box := postbox.Open(t)
	r, s := testRouterWith(t, func(d *serverDeps) {
		d.sendMailer = &mail.Mailer{Host: box.Host, Port: box.Port, From: "hello@boxworks.example", BaseURL: site}
	})
	if err := s.CreateWaitlist(store.Waitlist{ID: "w1", Name: "Launch", ConfirmSubject: "Joined", ConfirmBody: "Hi"}); err != nil {
		t.Fatal(err)
	}
	s.DB().SetMaxIdleConns(0) // so that nothing of a failed one is left on a connection
	do := func(query string) {
		t.Helper()
		if _, err := s.DB().Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	before := everything(t, s)
	// What it leaves is only looked at as it is committed, and is refused there.
	do(`CREATE TABLE zz_owed (form_id TEXT REFERENCES forms(id) DEFERRABLE INITIALLY DEFERRED)`)
	do(`CREATE TRIGGER zz_at_the_end AFTER INSERT ON waitlist_entries BEGIN INSERT INTO zz_owed VALUES ('nobody'); END`)
	for i, accept := range []string{chrome, asJSON, chrome} {
		noun := map[string]string{chrome: "sign-?up"}[accept]
		where := fmt.Sprintf("T14-1 not kept at the end, Accept %.20s", accept)
		a := newVisitor(t, r).sends("/w/w1", accept, urlencoded, fmt.Sprintf("email=not%d@example.org", i))
		if a.status != http.StatusInternalServerError {
			t.Errorf("%s: %d, to %q, want 500", where, a.status, a.to)
		}
		notStored(t, where, a, noun)
	}
	do(`DROP TRIGGER zz_at_the_end`)
	do(`DROP TABLE zz_owed`)
	if after := everything(t, s); after != before {
		t.Errorf("T14-1 it is there:\n%s\nbefore: %s", after, before)
	}
	a := must(t, newVisitor(t, r).sends("/w/w1", asJSON, urlencoded, "email=not0@example.org"), http.StatusOK)
	if want := `{"already_joined":false,"position":1,"success":true}`; strings.TrimSpace(a.body) != want {
		t.Errorf("T14-1 the next try is told %q, want %s", a.body, want)
	}
	for _, m := range box.Wait(t, 1) { // the last one asked for
		if e := m.Open(t); e.To.Address != "not0@example.org" {
			t.Errorf("T14-1 an email went to %s, whose sign-up was not kept", e.To.Address)
		}
	}
	if got := box.Got(); len(got) != 1 {
		t.Errorf("T14-1 %d emails were sent, want 1", len(got))
	}
}
