package store

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/ownprocess"
)

// The two kinds of database (decision record 0004): an install's, with its people in
// it, and an organization's, which holds the same work and nothing about people.

// aboutPeople are the tables that an organization's database never has.
var aboutPeople = []string{
	"users", "sessions", "api_tokens",
	"oauth_clients", "oauth_auth_codes", "oauth_grants", "oauth_refresh_tokens",
}

// workSchema is the schema of an install without what stands on those tables.
func workSchema(t *testing.T) map[string]string {
	t.Helper()
	all := toldSchema(t, "schema-new.txt")
	left := maps.Clone(all)
	for _, table := range aboutPeople {
		if _, there := all["table "+table+" ON "+table]; !there {
			t.Fatalf("an install has no table %s, so this tests nothing", table)
		}
		maps.DeleteFunc(left, func(name, _ string) bool { return strings.HasSuffix(name, " ON "+table) })
	}
	return left
}

// openWork is OpenWork for a file that opens.
func openWork(t *testing.T, path string) *Store {
	t.Helper()
	s, err := OpenWork(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestAnOrganizationsDatabaseHoldsNobody(t *testing.T) { // ORG-AC29
	t.Parallel()
	for _, name := range []string{"plain.db", "what?mode=memory"} { // GRD-R5
		dir := t.TempDir()
		path := filepath.Join(dir, name)
		for _, opened := range []string{"first", "second"} {
			s := openWork(t, path)
			for _, one := range schemaDiffers(schemaOf(t, path), workSchema(t)) {
				t.Errorf("ORG-AC29 opened for the %s time, %s", opened, one)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
		}
		only(t, dir, name)
	}
}

// TestOnlyAnInstallHasAFirstAdmin: a new install gets one and is warned until the
// password is another. An organization's people are elsewhere, so there is nothing to
// make and nothing to warn of.
func TestOnlyAnInstallHasAFirstAdmin(t *testing.T) { // ORG-AC29
	t.Parallel()
	if !ownprocess.Is(t) { // the log is one for the whole process
		return
	}
	const warning = "Default admin credentials are active (admin/admin)"
	said := ownprocess.LogOf(t)
	dir := t.TempDir()
	start := func(what string, open func(string) (*Store, error), name string) *Store {
		t.Helper()
		said.Reset()
		s, err := open(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("ORG-AC29 %s: %v", what, err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}

	install := start("a new install", New, "install.db")
	if !strings.Contains(said.String(), warning) {
		t.Errorf("ORG-AC29 a new install says %q, want the warning of its first password", said)
	}
	people, err := install.ListUsers()
	if err != nil || len(people) != 1 || people[0].Username != "admin" || !people[0].IsDefaultPassword {
		t.Fatalf("ORG-AC29 a new install has the people %+v, %v; want admin alone, with the default password", people, err)
	}
	if _, err := install.CheckPassword("admin", "admin"); err != nil {
		t.Errorf("ORG-AC29 the first admin can't sign in: %v", err)
	}
	start("the install again", Open, "install.db")
	if !strings.Contains(said.String(), warning) {
		t.Errorf("ORG-AC29 with the default password still there, the second start says %q, want the warning", said)
	}
	if err := install.UpdatePassword(people[0].ID, "a long password"); err != nil {
		t.Fatal(err)
	}
	start("the install once more", Open, "install.db")
	if said.String() != "" {
		t.Errorf("ORG-AC29 with a password of its own the install says %q, want nothing", said)
	}

	for _, opened := range []string{"a new one of an organization", "the same again"} {
		start(opened, OpenWork, "work.db")
		if said.String() != "" {
			t.Errorf("ORG-AC29 %s says %q, want nothing: it has nobody, so no password to warn of", opened, said)
		}
	}
}

// TestAnOrganizationsDatabaseDoesTheWorkOfAnInstall, and an older one is brought up to
// date as it is opened.
func TestAnOrganizationsDatabaseDoesTheWorkOfAnInstall(t *testing.T) { // ORG-AC29
	t.Parallel()
	path := filepath.Join(t.TempDir(), "work.db")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	s := openWork(t, path)
	must(s.CreateForm(Form{ID: "f1", Name: "Contact", WebhookURL: "https://chat.example/a"}))
	must(second(s.TakeSubmission(Submission{ID: "s1", FormID: "f1", RawData: `{"message":"a price list"}`}, NoLimit())))
	must(second(s.TakeHeldSubmission(Submission{ID: "h1", FormID: "f1", RawData: `{"message":"buy"}`}, 9, 6, []SpamSignal{{Check: "markup", Field: "message", Match: "[url=", Weight: 9}}, NoLimit())))
	must(s.CreateWaitlist(Waitlist{ID: "w1", Name: "Launch"}))
	_, err := s.TakeEntry(WaitlistEntry{ID: "e1", WaitlistID: "w1", Email: "amir@example.com", RawData: `{}`}, NoLimit())
	must(err)
	_, err = s.BroadcastToWaitlist(Broadcast{ID: "b1", WaitlistID: "w1", Subject: "News"}, nil)
	must(err)
	if _, err := s.TakeSubmission(Submission{ID: "s2", FormID: "nowhere", RawData: `{}`}, NoLimit()); err == nil {
		t.Error("ORG-AC29 a message of a form that isn't there was stored")
	}
	must(s.Close())

	older, _, err := dbconn.OpenFile(path)
	must(err)
	_, err = older.Exec("ALTER TABLE forms DROP COLUMN webhook_format; DROP TABLE filter_rules")
	must(errors.Join(err, older.Close()))

	s = openWork(t, path)
	if f, err := s.GetForm("f1"); err != nil || f.Name != "Contact" || f.WebhookURL != "https://chat.example/a" || f.SentAs() != "generic" {
		t.Errorf("ORG-AC29 opened again the form is %+v, %v", f, err)
	}
	if rules, err := s.ListFilterRules(); err != nil || len(rules) != 0 {
		t.Errorf("ORG-AC29 opened again the rules are %+v, %v; want none", rules, err)
	}
	if found, err := s.SearchSubmissions("price", access.AllForms(), 9); err != nil || len(found) != 1 || found[0].ID != "s1" {
		t.Errorf("ORG-AC29 a search finds %+v, %v; want the message", found, err)
	}
	if held, err := s.HeldSubmissions(access.AllForms(), 9, 0); err != nil || len(held) != 1 || held[0].ID != "h1" {
		t.Errorf("ORG-AC29 held are %+v, %v; want the one", held, err)
	}
	if waiting, err := s.NextPendingDeliveries(9); err != nil || len(waiting) != 1 || waiting[0].Email != "amir@example.com" {
		t.Errorf("ORG-AC29 the emails to send are %+v, %v; want the one", waiting, err)
	}
	if n, err := s.PurgeHeldOlderThan(time.Now().Add(time.Hour)); err != nil || n != 1 {
		t.Errorf("ORG-AC29 the round of the night deletes %d held ones, %v; want 1", n, err)
	}
}

// TestAnOrganizationsDatabaseIsNoInstall: brought up to date it has the tables of people
// and nobody in them, so as a backup it is refused like any file nobody can sign in to.
func TestAnOrganizationsDatabaseIsNoInstall(t *testing.T) { // ORG-AC29
	t.Parallel()
	path := filepath.Join(t.TempDir(), "work.db")
	if err := openWork(t, path).Close(); err != nil {
		t.Fatal(err)
	}
	install := mustNew(t)
	if err := install.Usable(path); err == nil {
		t.Error("ORG-AC29 as it is, an install takes it")
	}
	if err := install.BringUpToDate(path); err != nil {
		t.Fatal(err)
	}
	if err := install.Usable(path); err == nil || !strings.Contains(err.Error(), "anybody in users") {
		t.Errorf("ORG-AC29 brought up to date it is refused with %v, want that nobody is in it", err)
	}
}

func TestAnOrganizationsDatabaseThatCanNotBeOpenedIsAnError(t *testing.T) { // ORG-AC29
	t.Parallel()
	dir := t.TempDir()
	none := filepath.Join(dir, "none.db")
	if err := os.WriteFile(none, []byte(strings.Repeat("no database ", 1000)), 0o600); err != nil {
		t.Fatal(err)
	}
	for what, path := range map[string]string{"its folder is gone": filepath.Join(dir, "gone", "x.db"), "it is a folder": dir, "it is another kind of file": none} {
		if s, err := OpenWork(path); err == nil {
			s.Close()
			t.Errorf("ORG-AC29 %s, and it was opened", what)
		}
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) != 1 {
		t.Errorf("ORG-AC29 the folder holds %v, %v; want the file alone", left, err)
	}
}

// TestTwoCanOpenADatabaseForTheFirstTime: the server and a command beside it, or two
// requests for one organization. Each round is one chance to meet, so there are many;
// where nothing is wrong, every round passes however the two meet.
func TestTwoCanOpenADatabaseForTheFirstTime(t *testing.T) { // ORG-AC29
	t.Parallel()
	const rounds, atOnce = 40, 3
	_, id := aWorkFile(t) // the number of an organization's
	for name, tc := range map[string]struct {
		open   func(string) (*Store, error)
		before func(t *testing.T, path string)
		people []string
	}{
		"a new install": {New, func(*testing.T, string) {}, []string{"admin"}},
		"an install with nobody in it": {Open, func(t *testing.T, path string) {
			dataFile(t, path, "mine")
			db, _, err := dbconn.OpenFile(path)
			if err == nil {
				_, err = db.Exec("DELETE FROM users")
				err = errors.Join(err, db.Close())
			}
			if err != nil {
				t.Fatal(err)
			}
		}, []string{"admin"}},
		"an organization":                {OpenWork, func(*testing.T, string) {}, nil},
		"an organization left half made": {OpenWork, func(t *testing.T, path string) { raw(t, path, setID(id)) }, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			refused := map[string]int{}
			for range rounds {
				path := filepath.Join(t.TempDir(), "data.db")
				tc.before(t, path)
				type opened struct {
					s   *Store
					err error
				}
				begin, all := make(chan struct{}), make(chan opened, atOnce)
				for range atOnce {
					go func() {
						<-begin
						s, err := tc.open(path)
						all <- opened{s, err}
					}()
				}
				close(begin)
				var stores []*Store
				for range atOnce {
					if one := <-all; one.err != nil {
						refused[one.err.Error()]++
					} else {
						stores = append(stores, one.s)
					}
				}
				for i, s := range stores {
					if err := s.CreateForm(Form{ID: string(rune('a' + i)), Name: "F"}); err != nil {
						t.Errorf("ORG-AC29 one of them can't write: %v", err)
					}
				}
				for _, s := range stores {
					forms := slices.DeleteFunc(formsIn(t, s), func(id string) bool { return id == "mine" })
					if len(forms) != len(stores) {
						t.Errorf("ORG-AC29 one of %d sees the forms %q, want one of each: they have the same database", len(stores), forms)
					}
					if tc.people != nil {
						people, err := s.ListUsers()
						if err != nil || len(people) != len(tc.people) || people[0].Username != tc.people[0] {
							t.Errorf("ORG-AC29 the people are %+v, %v; want %q", people, err, tc.people)
						}
					}
				}
				for _, s := range stores {
					s.Close()
				}
				if got := idOf(t, path); tc.people == nil && (got != id || got == 0) || tc.people != nil && got != 0 {
					t.Errorf("ORG-AC29 it has the number %d; an organization's has %d, which is not 0, and an install's none", got, id)
				}
			}
			for why, times := range refused {
				t.Errorf("ORG-AC29 %d of %d were refused: %s", times, rounds*atOnce, why)
			}
		})
	}
}

// TestWhoReadsANewDataFile: an organization's is for its owner alone, with what stands beside
// it, whatever the computer makes other files as. An install's is as it always was, and one
// that is there keeps the rights somebody gave it.
func TestWhoReadsANewDataFile(t *testing.T) { // ORG-AC29, L1
	t.Parallel()
	if !ownprocess.Is(t) { // the mask is one for the whole process
		return
	}
	for _, mask := range []os.FileMode{0, 0o022, 0o077} {
		before := syscall.Umask(int(mask))
		t.Cleanup(func() { syscall.Umask(before) })
		for what, tc := range map[string]struct {
			open   func(string) (*Store, error)
			before os.FileMode // of an empty file that is there, 0 for none
			want   os.FileMode
		}{
			"a new one of an organization":  {OpenWork, 0, 0o600},
			"one that is there with 0640":   {OpenWork, 0o640, 0o640},
			"a new one of an install":       {New, 0, 0o644 &^ mask},
			"an install's, there with 0640": {New, 0o640, 0o640},
		} {
			path := filepath.Join(t.TempDir(), "data.db")
			if tc.before != 0 {
				if err := errors.Join(os.WriteFile(path, nil, tc.before), os.Chmod(path, tc.before)); err != nil {
					t.Fatal(err)
				}
			}
			s, err := tc.open(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.CreateForm(Form{ID: "f", Name: "Contact"}); err != nil {
				t.Fatal(err)
			}
			for _, beside := range []string{"", "-wal", "-shm"} {
				if info, err := os.Stat(path + beside); err != nil || info.Mode().Perm() != tc.want {
					t.Errorf("L1 with the mask %03o %s, data.db%s: %v, %v; want %v", mask, what, beside, info.Mode().Perm(), err, tc.want)
				}
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
}
