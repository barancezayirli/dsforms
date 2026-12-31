package service_test

import (
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dirstate"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/store"
)

// raw does something with a file that nothing else has open.
func raw(t *testing.T, path string, statements ...string) {
	t.Helper()
	db, err := sql.Open("sqlite", sqlfile.Address(path, ""))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	for _, one := range statements {
		if _, err := db.Exec(one); err != nil {
			t.Fatalf("%s: %v", one, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

// numberOf is the application_id of a file nobody has open, where the format of the file
// has it: four bytes at 68 (https://www.sqlite.org/fileformat.html).
func numberOf(t *testing.T, path string) int32 {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(content) < 100 {
		t.Fatalf("%s is no database yet", path)
	}
	return int32(binary.BigEndian.Uint32(content[68:]))
}

func organizationsFile(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "orgs", "a1b2.db")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	s, err := store.OpenWork(path)
	if err == nil {
		err = errors.Join(s.CreateForm(store.Form{ID: "theirs", Name: "Theirs"}), s.Close())
	}
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestANewServiceBeginsWithNobodyAndNoPlan(t *testing.T) { // ORG-AC29, ORG-AC16
	t.Parallel()
	w := bare(t)
	if _, err := os.Stat(mainFile(w.dir)); err != nil {
		t.Errorf("ORG-AC29 the main database is not service.db: %v", err)
	}
	people, err := w.ListUsers()
	w.must(err)
	if len(people) != 0 {
		t.Errorf("ORG-AC29 a new service has the accounts %+v, and nobody made one", people)
	}
	plans, err := w.Plans()
	w.must(err)
	all, err := w.Organizations()
	w.must(err)
	if len(plans) != 0 || len(all) != 0 {
		t.Errorf("ORG-AC29 a new service has the plans %+v and the organizations %+v", plans, all)
	}
}

func TestWhatTheMainDatabaseHoldsIsThereAfterANewStart(t *testing.T) { // ORG-AC29
	t.Parallel()
	w := newWorld(t)
	ada := w.account("ada")
	id := w.organization("Boxworks", ada)
	w.must(w.Close())
	w.Main = w.opened()
	if got := w.people(id); got != "ada=owner" {
		t.Errorf("ORG-AC29 opened again, the organization has %q", got)
	}
	if first, err := w.FirstPlan(); err != nil || first.ID != small {
		t.Errorf("ORG-AC29 opened again, the first plan is %q, %v", first.ID, err)
	}
}

// TestTheMainDatabaseHasNoTableForMessages: its tables are those of the design (§2). A new
// one is judged here first: nothing in it may be a word, a sender or an address of a visitor.
// leavers holds the address of who was a member, until the forms no longer write to it.
func TestTheMainDatabaseHasNoTableForMessages(t *testing.T) { // ORG-AC29
	t.Parallel()
	w := bare(t)
	rows, err := w.DB().Query("SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite!_%' ESCAPE '!' ORDER BY name")
	w.must(err)
	defer rows.Close()
	var got []string
	for rows.Next() {
		var name string
		w.must(rows.Scan(&name))
		got = append(got, name)
	}
	w.must(rows.Err())
	want := append([]string{"email_links", "terms_accepted", "organizations", "members", "invites",
		"addresses", "plans", "exceptions", "usage", "rounds", "to_look_at", "mail_due", "steps_due", "leavers", "former_emails", "limit_emails", "notice_addresses",
		"extras", "subscription_extras", "stopped_extras", "emails_used", "exports", "checkouts", "changes", "watched_purchases", "missing_payments", "payment_emails",
		// What Stripe told, by its ids, and what whoever runs the service has typed wrongly there.
		"stripe_news", "stripe_mistakes", "subscriptions", "deleted_organizations", "second_subscriptions", "stripe_warnings", "paid_checks", "paid_night",
		// What the agent of whoever runs the service asked to delete, and who is still to be told that it went.
		"deletions_asked", "deletion_letters",
		"service_log", "daily",
		// What is counted of use: a number that says nothing of anybody, and which first steps are over.
		"counted_accounts", "counted_organizations",
		// The apps and tokens of the agents that run the service, apart from everybody's.
		"owner_tokens", "owner_clients", "owner_auth_codes", "owner_grants", "owner_refresh_tokens", "owner_looks",
		// What many are told by email, and whom of them it has still to reach.
		"announcements", "announced_to", "announced_before"}, access.Tables...)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("ORG-AC29 the main database has the tables %q, want %q", got, want)
	}
}

// TestAMissingMainDatabaseBesideOrganizationsIsNoNewService: an empty one in its place would
// lose who belongs where, and every customer at once.
func TestAMissingMainDatabaseBesideOrganizationsIsNoNewService(t *testing.T) { // ORG-AC29, E15
	t.Parallel()
	for what, fill := range map[string]func(t *testing.T, dir string){
		"it is not there": func(*testing.T, string) {},
		"an empty file is there": func(t *testing.T, dir string) {
			if err := os.WriteFile(mainFile(dir), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		},
		// Without its tables it was never one: a start was stopped, or somebody made it.
		"a database without a table is there": func(t *testing.T, dir string) {
			raw(t, mainFile(dir), "CREATE TABLE a (n)", "DROP TABLE a")
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			organizationsFile(t, dir)
			fill(t, dir)
			before := dirstate.Of(t, dir)
			m, err := service.Open(dir)
			if err == nil {
				m.Close()
				t.Fatal("E15 the service starts with an empty main database beside an organization's")
			}
			if !strings.Contains(err.Error(), mainFile(dir)) {
				t.Errorf("E15 it says %q, and does not name %s", err, mainFile(dir))
			}
			if after := dirstate.Of(t, dir); after != before {
				t.Errorf("E15 the folder changed.\nbefore:\n%s\nafter:\n%s", before, after)
			}
		})
	}
	t.Run("whether there are any can't be seen", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		if err := os.Symlink("orgs", filepath.Join(dir, "orgs")); err != nil { // it leads to itself
			t.Fatal(err)
		}
		m, err := service.Open(dir)
		if err == nil {
			m.Close()
			t.Error("E15 it starts, and could not look for organizations")
		}
		if _, err := os.Lstat(mainFile(dir)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("E15 a main database was made: %v", err)
		}
	})
	t.Run("the folder for them is there and empty", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "orgs"), 0o755); err != nil {
			t.Fatal(err)
		}
		m, err := service.Open(dir)
		if err != nil {
			t.Fatalf("a new service does not start: %v", err)
		}
		m.Close()
	})
	t.Run("the main database is there", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		id := w.organization("Boxworks", w.account("ada"))
		organizationsFile(t, w.dir)
		w.must(w.Close())
		w.Main = w.opened()
		if got := w.people(id); got != "ada=owner" {
			t.Errorf("E15 the organization has %q", got)
		}
	})
}

func TestAFolderThatIsNotThereIsNoNewService(t *testing.T) { // ORG-AC29
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "typo")
	m, err := service.Open(dir)
	if err == nil {
		m.Close()
		t.Error("ORG-AC29 a service was made in a folder that isn't there")
	} else if !strings.Contains(err.Error(), dir) {
		t.Errorf("ORG-AC29 it says %q, and does not name the folder", err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("ORG-AC29 the folder was made: %v", err)
	}
}

// TestAServiceWhoseFirstStartWasStoppedIsFinished: nothing was in it yet.
func TestAServiceWhoseFirstStartWasStoppedIsFinished(t *testing.T) { // ORG-AC29
	t.Parallel()
	of := bare(t)
	of.must(of.Close())
	number := numberOf(t, mainFile(of.dir))
	for what, fill := range map[string]func(t *testing.T, path string){
		"an empty file": func(t *testing.T, path string) {
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"its number alone": func(t *testing.T, path string) { raw(t, path, fmt.Sprint("PRAGMA application_id = ", number)) },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := &world{t: t, dir: t.TempDir(), now: noon}
			fill(t, mainFile(w.dir))
			w.Main = w.opened()
			w.plan(small, settings(1, 1, 1, 1, 1, true))
			w.organization("Boxworks", w.account("ada"))
		})
	}
}

// TestNoKindOfFileIsTakenForAnother: the main database, an organization's and an install's
// refuse each other, and so does a file of another program. Nothing is written into it.
func TestNoKindOfFileIsTakenForAnother(t *testing.T) { // ORG-AC29
	t.Parallel()
	refused := func(t *testing.T, what, path string, open func() (interface{ Close() error }, error)) {
		t.Helper()
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if s, err := open(); err == nil {
			s.Close()
			t.Errorf("ORG-AC29 %s is opened", what)
		}
		if after, err := os.ReadFile(path); err != nil || !slices.Equal(after, before) {
			t.Errorf("ORG-AC29 %s is not as it was: %v", what, err)
		}
	}
	made := func(t *testing.T, open func(string) (*store.Store, error)) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "made.db")
		s, err := open(path)
		if err == nil {
			err = s.Close()
		}
		if err != nil {
			t.Fatal(err)
		}
		return path
	}
	for what, from := range map[string]func(t *testing.T) string{
		"an install's file":      func(t *testing.T) string { return made(t, store.New) },
		"an organization's file": func(t *testing.T) string { return made(t, store.OpenWork) },
		"another program's": func(t *testing.T) string {
			p := filepath.Join(t.TempDir(), "f")
			raw(t, p, "PRAGMA application_id = 252006674")
			return p
		},
		"a file that is no database": func(t *testing.T) string {
			p := filepath.Join(t.TempDir(), "f")
			if err := os.WriteFile(p, []byte(strings.Repeat("a letter to nobody ", 100)), 0o600); err != nil {
				t.Fatal(err)
			}
			return p
		},
	} {
		t.Run(what+" as the main one", func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			if err := os.Rename(from(t), mainFile(dir)); err != nil {
				t.Fatal(err)
			}
			refused(t, what, mainFile(dir), func() (interface{ Close() error }, error) { return service.Open(dir) })
		})
	}
	for name, open := range map[string]func(string) (*store.Store, error){"New": store.New, "Open": store.Open, "OpenWork": store.OpenWork} {
		t.Run("the main one by store."+name, func(t *testing.T) {
			t.Parallel()
			w := bare(t)
			w.must(w.Close())
			refused(t, "the main database", mainFile(w.dir), func() (interface{ Close() error }, error) { return open(mainFile(w.dir)) })
		})
	}
}

// TestTheServerAndACommandCanOpenItForTheFirstTime at once.
func TestTheServerAndACommandCanOpenItForTheFirstTime(t *testing.T) { // ORG-AC29, ORG-AC16
	t.Parallel()
	for range 20 {
		dir := t.TempDir()
		begin, ended := make(chan struct{}), make(chan error)
		for range 3 {
			go func() {
				<-begin
				m, err := service.Open(dir)
				if err == nil {
					_, err = m.Plans()
					err = errors.Join(err, m.Close())
				}
				ended <- err
			}()
		}
		close(begin)
		for range 3 {
			if err := <-ended; err != nil {
				t.Errorf("ORG-AC29 one of three that open it at once: %v", err)
			}
		}
	}
}

// TestACommandBesideTheServerLeavesItsRulesAsTheyAre: every command opens the main database that
// the server has open. Where all is of this version, that changes nothing of its tables and
// rules: a request that meets such a change twice in a row is refused by SQLite.
func TestACommandBesideTheServerLeavesItsRulesAsTheyAre(t *testing.T) { // ORG-AC19, E3
	t.Parallel()
	w := newWorld(t)
	changes := func() (n int) {
		w.must(w.DB().QueryRow("PRAGMA schema_version").Scan(&n))
		return n
	}
	before := changes()
	w.must(w.opened().Close())
	if n := changes() - before; n != 0 {
		t.Errorf("E3 one more that opens it changes its tables and rules %d times, want never", n)
	}
}

// TestAStartChangesOnlyTheRuleThatIsAnother: a rule or an index that is missing is made, one
// with another text is made anew, one that this version doesn't know goes, and each time all
// the others stay as they are.
func TestAStartChangesOnlyTheRuleThatIsAnother(t *testing.T) { // ORG-AC13, ORG-AC19, M3, E3
	t.Parallel()
	w := newWorld(t)
	changes := func() (n int) {
		w.must(w.DB().QueryRow("PRAGMA schema_version").Scan(&n))
		return n
	}
	want := definitions(t, w.DB())
	after := func(what string, most int, statements ...string) {
		t.Helper()
		w.have(statements...)
		if definitions(t, w.DB()) == want {
			t.Fatalf("%s: nothing is another, so this tests nothing", what)
		}
		before := changes()
		w.must(w.opened().Close())
		if got := definitions(t, w.DB()); got != want {
			t.Errorf("M3 with %s, after a start there are\n%s\nwant\n%s", what, got, want)
		}
		if n := changes() - before; n != most {
			t.Errorf("E3 with %s a start changes the tables and rules %d times, want %d", what, n, most)
		}
	}
	all := ofThisVersion(t, w.DB())
	if len(all) < 20 {
		t.Errorf("only %d rules are looked at", len(all))
	}
	for i := 0; i < len(all); i += 2 { // one of two is missing, and the other one has another text
		one, other := all[i], all[(i+1)%len(all)]
		// Another word is enough, also one that means nothing.
		after(one.name+" missing and "+other.name+" with another text", 3, "DROP "+one.kind+" "+one.name,
			"DROP "+other.kind+" "+other.name, strings.Replace(other.makes, " ON ", " /* earlier */ ON ", 1))
	}
	after("one that is unknown", 1, `CREATE TRIGGER "of ""another"" version" BEFORE INSERT ON organizations BEGIN SELECT RAISE(ABORT, 'earlier'); END`)
}

// TestARuleIsKnownInWhateverLettersItsNameIs: SQLite takes a name in capitals for the same one.
// A start puts right each that is written so, whatever it says, and one that this version
// doesn't know goes.
func TestARuleIsKnownInWhateverLettersItsNameIs(t *testing.T) { // ORG-AC13, ORG-AC19, M3
	t.Parallel()
	from := newWorld(t)
	want := definitions(t, from.DB())
	cases := map[string][]string{"an unknown one": {"CREATE TRIGGER Of_Another_Version BEFORE INSERT ON organizations BEGIN SELECT RAISE(ABORT, 'earlier'); END"}}
	kinds := map[string]bool{}
	for _, one := range ofThisVersion(t, from.DB()) {
		if kinds[one.kind] {
			continue
		}
		kinds[one.kind] = true
		drop, capitals := "DROP "+one.kind+" "+one.name, strings.Replace(one.makes, one.name, strings.ToUpper(one.name), 1)
		cases["the "+one.kind+" that says the same"] = []string{drop, capitals}
		cases["the "+one.kind+" that says another thing"] = []string{drop, strings.Replace(capitals, " ON ", " /* earlier */ ON ", 1)}
	}
	for what, statements := range cases {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.have(statements...)
			m, err := service.Open(w.dir)
			if err != nil {
				t.Fatalf("M3 a start: %v", err)
			}
			defer m.Close()
			if got := definitions(t, m.DB()); got != want {
				t.Errorf("M3 after a start there are\n%s\nwant\n%s", got, want)
			}
		})
	}
}

// definitions is what the database keeps its rules by, and its indexes, as text.
func definitions(t testing.TB, db *sql.DB) string {
	t.Helper()
	rows, err := db.Query("SELECT type || ' ' || name || ': ' || sql FROM sqlite_master WHERE type IN ('trigger', 'index') AND sql IS NOT NULL ORDER BY type, name")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var all []string
	for rows.Next() {
		var one string
		if err := rows.Scan(&one); err != nil {
			t.Fatal(err)
		}
		all = append(all, one)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(all, "\n")
}

// rule is a trigger, or an index that keeps a rule.
type rule struct{ kind, name, makes string }

func ofThisVersion(t testing.TB, db *sql.DB) (all []rule) {
	t.Helper()
	rows, err := db.Query("SELECT type, name, sql FROM sqlite_master WHERE type = 'trigger' OR type = 'index' AND sql LIKE 'CREATE UNIQUE%'")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	kinds := map[string]int{}
	for rows.Next() {
		var one rule
		if err := rows.Scan(&one.kind, &one.name, &one.makes); err != nil {
			t.Fatal(err)
		}
		kinds[one.kind]++
		all = append(all, one)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if kinds["trigger"] == 0 || kinds["index"] == 0 {
		t.Fatalf("there are %v, so this tests nothing", kinds)
	}
	return all
}

// asAnEarlierVersion is what makes the rules of a database those of an earlier version, which
// had each by the same name and kept nothing with it, and one that is no more.
func asAnEarlierVersion(t testing.TB, db *sql.DB) (statements []string) {
	t.Helper()
	statements = []string{"DROP TRIGGER IF EXISTS earlier_rule", "CREATE TRIGGER earlier_rule BEFORE INSERT ON organizations BEGIN SELECT RAISE(ABORT, 'earlier'); END"}
	for _, one := range ofThisVersion(t, db) {
		statements = append(statements, "DROP "+one.kind+" IF EXISTS "+one.name)
		if one.kind == "trigger" {
			statements = append(statements, "CREATE TRIGGER "+one.name+" AFTER INSERT ON plans WHEN 0 BEGIN SELECT 'earlier'; END")
		} else {
			statements = append(statements, strings.Replace(one.makes, "CREATE UNIQUE", "CREATE", 1))
		}
	}
	return statements
}

// have does these to the database, all or none.
func (w *world) have(statements ...string) {
	w.t.Helper()
	tx, err := w.DB().Begin()
	w.must(err)
	defer tx.Rollback() //nolint:errcheck // no-op once Commit succeeds
	for _, one := range statements {
		if _, err := tx.Exec(one); err != nil {
			w.t.Fatalf("%s: %v", one, err)
		}
	}
	w.must(tx.Commit())
}

// TestACorrectedRuleReachesADatabaseThatIsThere: what an earlier version made is put right by
// a start, also when several programs start at once, and what is kept in the tables stays.
func TestACorrectedRuleReachesADatabaseThatIsThere(t *testing.T) { // ORG-AC13, ORG-AC29, M3
	t.Parallel()
	for _, atOnce := range []int{1, 3} {
		t.Run(fmt.Sprint(atOnce, " at once"), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			ada, omar := w.account("ada"), w.account("omar")
			id := w.organization("Boxworks", ada)
			w.joins(id, ada, omar, service.Admin)
			want := definitions(t, w.DB())
			w.have(asAnEarlierVersion(t, w.DB())...)
			w.must(w.Close())

			begin, ended := make(chan struct{}), make(chan error, atOnce)
			for range atOnce {
				go func() {
					<-begin
					m, err := service.Open(w.dir)
					if err == nil {
						if err = m.RemoveMember(id, ada.ID, ada.ID); errors.Is(err, service.ErrLastOwner) {
							err = nil
						} else {
							err = fmt.Errorf("after a start the last owner is removed: %v", err)
						}
						err = errors.Join(err, m.Close())
					}
					ended <- err
				}()
			}
			close(begin)
			for range atOnce {
				if err := <-ended; err != nil {
					t.Errorf("M3 %v", err)
				}
			}
			w.Main = w.opened()
			if got := definitions(t, w.DB()); got != want {
				t.Errorf("M3 after a start there are\n%s\nwant\n%s", got, want)
			}
			same(t, "M3 the people", w.people(id), "ada=owner omar=admin")
			_, err := w.CreateAccount("ADA@x.example", passphrase, "2027-01")
			is(t, "M3 a second account for one email", err, service.ErrEmailTaken)
			_, err = w.CreateOrganization("Another", omar.ID)
			is(t, "M3 a rule that is no more", err, nil)
		})
	}
}

// TestAStartThatCanNotPutTheRulesRightLeavesThemAll: here the data breaks one that is to come,
// two accounts with one email. That is an error, and the file has the rules it had, all of them.
func TestAStartThatCanNotPutTheRulesRightLeavesThemAll(t *testing.T) { // ORG-AC13, E15, M3
	t.Parallel()
	w := newWorld(t)
	id := w.organization("Boxworks", w.account("ada"))
	w.have(append(asAnEarlierVersion(t, w.DB()), "INSERT INTO users (id, username, password, is_default_password) VALUES ('again', 'ADA@x.example', 'x', 0)")...)
	before := definitions(t, w.DB())
	if m, err := service.Open(w.dir); err == nil {
		m.Close()
		t.Error("E15 the service starts with two accounts for one email")
	}
	if after := definitions(t, w.DB()); after != before {
		t.Errorf("M3 after a start that failed there are\n%s\nwant\n%s", after, before)
	}
	same(t, "M3 the people", w.people(id), "ada=owner")
}

// TestOnlyItsOwnerReadsTheMainDatabase: the file that is made, and what stands beside it, are
// for the account of the computer that runs the service, whatever that makes other files as.
// One that is there keeps the rights somebody gave it.
func TestOnlyItsOwnerReadsTheMainDatabase(t *testing.T) { // ORG-AC29, L1
	t.Parallel()
	if !ownprocess.Is(t) { // the mask is one for the whole process
		return
	}
	rights := func(dir string) map[string]os.FileMode {
		t.Helper()
		files, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]os.FileMode{}
		for _, f := range files {
			info, err := f.Info()
			if err != nil {
				t.Fatal(err)
			}
			out[f.Name()] = info.Mode().Perm()
		}
		return out
	}
	all := func(mode os.FileMode) map[string]os.FileMode {
		return map[string]os.FileMode{"service.db": mode, "service.db-wal": mode, "service.db-shm": mode}
	}
	for _, mask := range []int{0, 0o022, 0o027, 0o077} {
		before := syscall.Umask(mask)
		t.Cleanup(func() { syscall.Umask(before) })
		w := bare(t)
		w.account("ada")
		same(t, fmt.Sprintf("L1 with the mask %03o a new one has", mask), rights(w.dir), all(0o600))
	}
	syscall.Umask(0o022)
	for _, mode := range []os.FileMode{0o640, 0o644} {
		empty := &world{t: t, dir: t.TempDir(), now: noon}
		empty.must(errors.Join(os.WriteFile(mainFile(empty.dir), nil, mode), os.Chmod(mainFile(empty.dir), mode)))
		empty.Main = empty.opened()
		empty.account("ada")
		same(t, fmt.Sprintf("L1 an empty one that was there with %03o has", mode), rights(empty.dir), all(mode))

		full := bare(t)
		full.must(errors.Join(full.Close(), os.Chmod(mainFile(full.dir), mode)))
		full.Main = full.opened()
		full.account("ada")
		same(t, fmt.Sprintf("L1 one that was there with %03o has", mode), rights(full.dir), all(mode))
	}
}
