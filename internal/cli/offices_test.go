package cli

import (
	"bytes"
	"database/sql"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The driver of the tests of a copy of the whole service, and of putting one organization back
// from it (T13 of phase 2). What is expected comes from planning/specs/organizations.md (R19,
// AC29, AC31) and the epic's T13. Every word that somebody typed has "zz" in it.

var (
	// then is when the copy is made, later when the organization is put back.
	then  = time.Date(2027, time.March, 15, 3, 30, 0, 0, time.UTC)
	later = time.Date(2027, time.March, 20, 10, 0, 7, 0, time.UTC)
)

// offices is the service with three organizations, and a folder for its copies. Boxworks is
// the one that is put back.
type offices struct {
	*hosted
	backups        string
	box, acme, pub string // the ids
	ada, mia, eve  access.User
}

// madeOffices is the folder that every test gets a copy of.
var madeOffices struct {
	dir string
	offices
}

// newOffices is the service at the moment a copy is made. The main database is open, as in a
// service that runs; no organization is.
func newOffices(t *testing.T) *offices {
	t.Helper()
	if madeOffices.dir == "" {
		dir, err := os.MkdirTemp(os.Getenv(forThisRun), "offices-")
		if err != nil {
			t.Fatal(err)
		}
		o := &offices{hosted: hostedIn(t, dir)}
		o.fills()
		o.must(o.Close())
		madeOffices.dir, madeOffices.offices = dir, *o
	}
	return madeOffices.in(t, madeOffices.dir, filepath.Join(t.TempDir(), "copies"), then)
}

// in is the same service in a folder of the test's own, which begins as a copy of from, with
// that folder for its copies and at that moment.
func (o offices) in(t *testing.T, from, backups string, moment time.Time) *offices {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(from)); err != nil {
		t.Fatal(err)
	}
	o.hosted, o.backups = hostedIn(t, dir), backups
	t.Setenv("BACKUP_LOCAL_DIR", o.backups)
	t.Setenv("KEEP_BACKUPS_DAYS", "30")
	t.Setenv("TMPDIR", t.TempDir())
	o.Main.Now = func() time.Time { return now() }
	o.at(moment)
	return &o
}

// fills makes what the folder holds.
func (o *offices) fills() {
	o.t.Helper()
	works(o.t, "plan", "set", "small", "name=Small", "forms=999", "users=9", "messages=70", "held-days=9", "emails=999", "agents=yes", "twenty=yes", "freebie=yes", "own-name=yes")
	person := func(name string) access.User {
		u, err := o.CreateAccount(name+"@people.example", passphrase, "2027-01")
		o.must(err)
		return u
	}
	o.ada, o.mia, o.eve = person("ada"), person("mia"), person("eve")
	organization := func(name string, owner access.User) string {
		one, err := o.CreateOrganization(name, owner.ID)
		o.must(err)
		o.must(o.opens(one.ID).Close())
		return one.ID
	}
	o.box, o.acme, o.pub = organization("Boxworks zz", o.ada), organization("Acme zz-inc", o.mia), organization("The zz-pub", o.eve)
	// No page takes such a name. Whoever reads what a command says is not to be fooled by one.
	o.does(o.main(), "UPDATE organizations SET name = name || char(27) || '[31m' WHERE name = 'Boxworks zz'",
		"UPDATE organizations SET to_make = 0") // as the service notes it
	for _, id := range []string{o.acme, o.pub} {
		form := "f-" + id
		o.adds(id, service.AForm, form)
		o.puts(o.file(id), "forms", record{"id": form, "name": "zz-theirs", "email_to": "eve@people.example"})
		o.puts(o.file(id), "submissions", record{"id": "m-" + id, "form_id": form, "data": `{"message":"zz-theirs"}`})
	}
	o.fillsTheBox()
}

// at sets the clock of the commands and of the main database.
func (o *offices) at(moment time.Time) {
	o.t.Helper()
	real := now
	o.t.Cleanup(func() { now = real })
	now = func() time.Time { return moment }
}

// file is the database of an organization.
func (h *hosted) file(id string) string { return filepath.Join(h.dir, "orgs", id+".db") }

// opens is the database of an organization, opened beside the commands and made when it is not
// there.
func (h *hosted) opens(id string) *store.Store {
	h.t.Helper()
	h.must(os.MkdirAll(filepath.Join(h.dir, "orgs"), 0o700))
	s, err := store.OpenWork(h.file(id))
	h.must(err)
	h.t.Cleanup(func() { _ = s.Close() })
	return s
}

// adds notes an address, as is done before a form is made.
func (h *hosted) adds(organization string, of service.AddressOf, ids ...string) {
	h.t.Helper()
	for _, id := range ids {
		h.must(h.AddAddress(organization, of, id))
	}
}

// record is one of a table, by its columns.
type record map[string]string

// puts writes rows as they are, whatever the program would make of them.
func (h *hosted) puts(path, table string, rows ...record) {
	h.t.Helper()
	db, err := support.Open(path)
	h.must(err)
	defer db.Close()
	for _, r := range rows {
		columns := slices.Sorted(maps.Keys(r))
		values := make([]any, len(columns))
		for i, c := range columns {
			values[i] = r[c]
			if table == "freebie_files" && c == "bytes" { // the one column that is no text
				values[i] = []byte(r[c])
			}
		}
		if _, err := db.Exec(fmt.Sprintf("INSERT INTO %s (%s) VALUES (?%s)", table, strings.Join(columns, ", "), strings.Repeat(", ?", len(columns)-1)), values...); err != nil {
			h.t.Fatalf("%s: %v", table, err)
		}
	}
	// A form written by its columns is one of before there were steps: it is given them, as
	// every form of a file that is opened.
	if table == "forms" {
		s, err := store.OpenWork(path)
		h.must(err)
		h.must(s.Close())
	}
}

// does runs statements on a file as it is.
func (h *hosted) does(path string, statements ...string) {
	h.t.Helper()
	db, err := support.Open(path)
	h.must(err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, one := range statements {
		if _, err := db.Exec(one); err != nil {
			h.t.Fatalf("%s: %v", one, err)
		}
	}
}

// says is the first column of what a question gives, parted by blanks.
func (h *hosted) says(path, question string, args ...any) string {
	h.t.Helper()
	db, err := support.Open(path)
	h.must(err)
	defer db.Close()
	rows, err := db.Query(question, args...)
	h.must(err)
	defer rows.Close()
	var all []string
	for rows.Next() {
		var one sql.NullString
		h.must(rows.Scan(&one))
		all = append(all, one.String)
	}
	h.must(rows.Err())
	return strings.Join(all, " ")
}

// tables are those a file has, without what SQLite keeps for itself and for the search.
const tables = `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite!_%' ESCAPE '!'
	AND name NOT LIKE 'submissions!_fts%' ESCAPE '!' ORDER BY name`

// kept is every row of a file, by its table.
type kept map[string][]record

func (h *hosted) kept(path string) kept {
	h.t.Helper()
	db, err := support.Open(path)
	h.must(err)
	defer db.Close()
	return rowsOf(h.t, db)
}

func rowsOf(t *testing.T, db *sql.DB) kept {
	t.Helper()
	// In one read, so that it is of one moment.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("BEGIN"); err != nil {
		t.Fatal(err)
	}
	defer db.Exec("COMMIT")
	var names []string
	if err := support.Each(db, tables, func(r []string) error { names = append(names, r[0]); return nil }); err != nil {
		t.Fatal(err)
	}
	all := kept{}
	for _, table := range names {
		rows, err := db.Query("SELECT * FROM " + table)
		if err != nil {
			t.Fatal(err)
		}
		columns, err := rows.Columns()
		if err != nil {
			t.Fatal(err)
		}
		all[table] = []record{}
		for rows.Next() {
			values, into := make([]any, len(columns)), make([]any, len(columns))
			for i := range values {
				into[i] = &values[i]
			}
			if err := rows.Scan(into...); err != nil {
				t.Fatalf("%s: %v", table, err)
			}
			r := record{}
			for i, c := range columns {
				if at, ok := values[i].(time.Time); ok {
					values[i] = at.UTC().Format(time.DateTime)
				}
				r[c] = fmt.Sprint(values[i])
			}
			all[table] = append(all[table], r)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		slices.SortFunc(all[table], func(a, b record) int { return strings.Compare(fmt.Sprint(a), fmt.Sprint(b)) })
	}
	return all
}

// where is one row of a table by its id, or fails.
func (k kept) where(t *testing.T, table, id string) record {
	t.Helper()
	for _, r := range k[table] {
		if r["id"] == id {
			return r
		}
	}
	t.Fatalf("%s has no %s", table, id)
	return nil
}

func (k kept) ids(table string) string {
	var all []string
	for _, r := range k[table] {
		all = append(all, r["id"])
	}
	slices.Sort(all)
	return strings.Join(all, " ")
}

// differs says which rows of some tables are not in both, "" when all are the same.
func differs(was, is kept, tables ...string) string {
	if len(tables) == 0 {
		tables = slices.Collect(maps.Keys(was))
		for table := range is {
			if _, ok := was[table]; !ok {
				tables = append(tables, table)
			}
		}
	}
	slices.Sort(tables)
	var out strings.Builder
	for _, table := range tables {
		count := map[string]int{}
		for _, r := range was[table] {
			count[fmt.Sprint(r)]--
		}
		for _, r := range is[table] {
			count[fmt.Sprint(r)]++
		}
		for _, r := range slices.Sorted(maps.Keys(count)) {
			if n := count[r]; n < 0 {
				fmt.Fprintf(&out, "- %s %s\n", table, r)
			} else if n > 0 {
				fmt.Fprintf(&out, "+ %s %s\n", table, r)
			}
		}
	}
	return out.String()
}

// everything is every row the service has, by the name of the file.
func (o *offices) everything() map[string]kept {
	o.t.Helper()
	files, err := filepath.Glob(filepath.Join(o.dir, "orgs", "*"))
	o.must(err)
	all := map[string]kept{"service.db": o.kept(o.main())}
	for _, path := range files {
		if strings.HasSuffix(path, "-shm") || strings.HasSuffix(path, "-wal") {
			continue // of one that is open
		}
		all[filepath.Base(path)] = o.kept(path)
	}
	return all
}

// changedSince is what is not as it was, "" when all is.
func (o *offices) changedSince(was map[string]kept) string {
	o.t.Helper()
	is := o.everything()
	var out strings.Builder
	for _, name := range slices.Sorted(maps.Keys(is)) {
		if diff := differs(was[name], is[name]); diff != "" {
			fmt.Fprintf(&out, "%s:\n%s", name, diff)
		}
	}
	for name := range was {
		if _, ok := is[name]; !ok {
			fmt.Fprintf(&out, "%s is gone\n", name)
		}
	}
	return out.String()
}

// copies runs the command that copies the service, and gives the folder it made.
func (o *offices) copies() string {
	o.t.Helper()
	said := works(o.t, "backup", "create")
	made := regexp.MustCompile(`(?m)^Backup created: (\S+)$`).FindStringSubmatch(said)
	if made == nil {
		o.t.Fatalf("ORG-AC31 it says %q, and not where the backup is", said)
	}
	return made[1]
}

// inside is the database in a copy whose name is given, wherever in it that is.
func inside(t *testing.T, folder, name string) string {
	t.Helper()
	var found []string
	if err := filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Name() == name {
			found = append(found, path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 {
		t.Fatalf("ORG-AC31 %s has %d files %s, want one", folder, len(found), name)
	}
	return found[0]
}

// holdsWords fails when a text has a word that somebody typed, an email, or the address of a
// form or a waitlist. An organization's name may stand in quotes in what a command says.
func holdsWords(t *testing.T, what, text string) {
	t.Helper()
	for _, quoted := range []string{`"Boxworks zz\x1b[31m"`, `"Acme zz-inc"`, `"The zz-pub"`} {
		text = strings.ReplaceAll(text, quoted, "")
	}
	if found := regexp.MustCompile(`zz|\x1b|@\w|\bf-\w+|\bw-\w+`).FindString(text); found != "" {
		t.Errorf("ORG-AC28 %s has %q in it:\n%s", what, found, text)
	}
}

// logged is what the log says while do runs.
func logged(t *testing.T, do func()) string {
	t.Helper()
	var said bytes.Buffer
	was := log.Writer()
	log.SetOutput(&said)
	defer log.SetOutput(was)
	do()
	return said.String()
}
