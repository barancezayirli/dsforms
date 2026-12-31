package backup

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/store"
)

// TestMain gives this package a folder for temporary files that goes with it:
// what these tests export is left there.
func TestMain(m *testing.M) {
	if path := os.Getenv(programFile); path != "" { // see program_test.go
		if err := beAProgram(path, os.Stdin); err != nil {
			panic(err)
		}
		os.Exit(0)
	}
	dir, err := os.MkdirTemp("", "backup-tests-")
	if err != nil {
		panic(err)
	}
	if err := os.Setenv("TMPDIR", dir); err != nil {
		panic(err)
	}
	if os.Getenv(madeFolder) == "" { // or it is that of the process that started this one
		if err := os.Setenv(madeFolder, dir); err != nil {
			panic(err)
		}
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func testStore(t *testing.T) (*store.Store, string) {
	t.Helper()
	dir := t.TempDir()
	path := dir + "/test.db"
	s, err := store.New(path)
	if err != nil {
		t.Fatalf("store.New error: %v", err)
	}
	return s, path
}

func TestExportCreatesValidFile(t *testing.T) {
	t.Parallel()
	s, _ := testStore(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "Test", EmailTo: "a@b.com"})
	path, err := Export(s.DB())
	if err != nil {
		t.Fatalf("Export error: %v", err)
	}
	defer os.Remove(path)
	// Open the exported file and verify it's a valid SQLite DB
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open exported file: %v", err)
	}
	defer db.Close()
	var count int
	err = db.QueryRow("SELECT COUNT(*) FROM forms").Scan(&count)
	if err != nil {
		t.Fatalf("query exported DB: %v", err)
	}
	if count != 1 {
		t.Errorf("forms count = %d, want 1", count)
	}
}

func TestExportContainsTables(t *testing.T) {
	t.Parallel()
	s, _ := testStore(t)
	path, err := Export(s.DB())
	if err != nil {
		t.Fatalf("Export error: %v", err)
	}
	defer os.Remove(path)
	db, _ := sql.Open("sqlite", path)
	defer db.Close()
	for _, table := range []string{"users", "forms", "submissions"} {
		var name string
		err := db.QueryRow("SELECT name FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&name)
		if err != nil {
			t.Errorf("table %q not found in export: %v", table, err)
		}
	}
}

func TestExportDoesNotAffectLiveDB(t *testing.T) {
	t.Parallel()
	s, _ := testStore(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "Test", EmailTo: "a@b.com"})
	path, err := Export(s.DB())
	if err != nil {
		t.Fatalf("Export error: %v", err)
	}
	defer os.Remove(path)
	// Live DB should still work
	forms, err := s.ListForms(access.AllForms())
	if err != nil {
		t.Fatalf("ListForms after export: %v", err)
	}
	if len(forms) != 1 {
		t.Errorf("forms = %d, want 1", len(forms))
	}
}

func TestValidateValidDB(t *testing.T) {
	t.Parallel()
	s, _ := testStore(t)
	path, _ := Export(s.DB())
	defer os.Remove(path)
	if err := Validate(path); err != nil {
		t.Errorf("Validate valid DB: %v", err)
	}
}

func TestValidateInvalidFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := dir + "/notadb.txt"
	os.WriteFile(path, []byte("this is not a database"), 0644)
	if err := Validate(path); err == nil {
		t.Fatal("expected error for invalid file")
	}
}

func TestValidateMissingTables(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := dir + "/empty.db"
	// Create a valid but empty SQLite DB (no required tables)
	db, _ := sql.Open("sqlite", path)
	db.Exec("CREATE TABLE dummy (id TEXT)")
	db.Close()
	err := Validate(path)
	if err == nil {
		t.Fatal("expected error for missing required tables")
	}
	// Named as missing, so the NOCASE lookup cannot pass by reporting every
	// failure the same way.
	if !strings.Contains(err.Error(), "missing required table") {
		t.Errorf("a missing table reported as %v, want it named as missing", err)
	}
}

// seedWithToken puts a form, a submission and an API token in a store, and
// returns the token's stored hash so a test can look for it in a snapshot.
func seedWithToken(t *testing.T, s *store.Store) string {
	t.Helper()
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact", EmailTo: "a@b.com"}); err != nil {
		t.Fatalf("CreateForm: %v", err)
	}
	if _, err := s.TakeSubmission(store.Submission{
		ID: "s1", FormID: "f1", RawData: `{"message":"keep me"}`, CreatedAt: time.Now().UTC(),
	}, store.NoLimit()); err != nil {
		t.Fatalf("TakeSubmission: %v", err)
	}
	u, err := s.GetUserByUsername("admin")
	if err != nil {
		t.Fatalf("GetUserByUsername: %v", err)
	}
	if _, _, err := s.CreateAPIToken(u.ID, "laptop", []string{"read"}, nil, 0); err != nil {
		t.Fatalf("CreateAPIToken: %v", err)
	}
	// One connected OAuth client, so every OAuth table holds a row: the client,
	// the spent code, the grant and its refresh token.
	c, err := s.CreateOAuthClient("Claude", []string{"https://claude.example/cb"}, []string{"authorization_code"})
	if err != nil {
		t.Fatalf("CreateOAuthClient: %v", err)
	}
	raw, err := s.CreateAuthCode(access.AuthCode{ClientID: c.ID, UserID: u.ID, RedirectURI: c.RedirectURIs[0], CodeChallenge: "x"})
	if err != nil {
		t.Fatalf("CreateAuthCode: %v", err)
	}
	if _, err := s.ExchangeAuthCode(raw, func(access.AuthCode) bool { return true }); err != nil {
		t.Fatalf("ExchangeAuthCode: %v", err)
	}

	var hash string
	if err := s.DB().QueryRow("SELECT token_hash FROM api_tokens WHERE grant_id = '' LIMIT 1").Scan(&hash); err != nil {
		t.Fatalf("reading the stored hash: %v", err)
	}
	if len(hash) != 64 {
		t.Fatalf("stored hash is %d chars, want a SHA-256 hex digest", len(hash))
	}
	return hash
}

// TestExportLeavesTheAPITokensBehind.
//
// A snapshot is a copy of the whole database, so it used to carry every token's
// hash — and, worse, restoring one resurrected tokens revoked since it was
// taken. Revocation is a security action and a restore silently undoing it is
// the wrong direction to fail in, especially as whoever was revoked may still
// be holding the string.
//
// The cost is stated in the docs: a restore no longer brings your live tokens
// back either, so they are re-minted after a recovery.
func TestExportLeavesTheAPITokensBehind(t *testing.T) {
	t.Parallel()
	s, _ := testStore(t)
	hash := seedWithToken(t, s)

	path, err := Export(s.DB())
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	defer os.Remove(path)

	// Not merely unlinked: gone from the bytes. A DELETE without a VACUUM
	// leaves the page intact and a grep still finds the digest — see
	// TestDeleteAloneLeavesTheBytesInTheFile.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read snapshot: %v", err)
	}
	if bytes.Contains(raw, []byte(hash)) {
		t.Error("the token's hash is still in the snapshot's bytes")
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open snapshot: %v", err)
	}
	defer db.Close()

	// The table is still there, empty. Dropping it would make the snapshot a
	// different shape from the schema, and a restore re-runs migrations anyway.
	var tokens int
	if err := db.QueryRow("SELECT COUNT(*) FROM api_tokens").Scan(&tokens); err != nil {
		t.Fatalf("counting api_tokens in the snapshot: %v", err)
	}
	if tokens != 0 {
		t.Errorf("snapshot holds %d api_tokens rows, want none", tokens)
	}

	// And nothing else went with them.
	for _, tc := range []struct {
		table string
		want  int
	}{{"forms", 1}, {"submissions", 1}, {"users", 1}} {
		var n int
		if err := db.QueryRow("SELECT COUNT(*) FROM " + tc.table).Scan(&n); err != nil {
			t.Fatalf("counting %s: %v", tc.table, err)
		}
		if n != tc.want {
			t.Errorf("%s has %d rows in the snapshot, want %d", tc.table, n, tc.want)
		}
	}
}

// TestExportDoesNotTouchTheLiveDatabase. Export is a read of the instance, and
// an operator taking a backup must not thereby revoke their own tokens.
func TestExportDoesNotTouchTheLiveDatabase(t *testing.T) {
	t.Parallel()
	s, _ := testStore(t)
	seedWithToken(t, s)

	path, err := Export(s.DB())
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	defer os.Remove(path)

	u, err := s.GetUserByUsername("admin")
	if err != nil {
		t.Fatalf("GetUserByUsername: %v", err)
	}
	tokens, err := s.ListAPITokens(u.ID)
	if err != nil {
		t.Fatalf("ListAPITokens: %v", err)
	}
	if len(tokens) != 1 {
		t.Errorf("the live instance has %d tokens after a backup, want 1", len(tokens))
	}
}

// TestASnapshotWithoutTokensStillValidates, because a restore refuses a file that
// does not look like a Formward database and a stripped one still has to.
func TestASnapshotWithoutTokensStillValidates(t *testing.T) {
	t.Parallel()
	s, _ := testStore(t)
	seedWithToken(t, s)

	path, err := Export(s.DB())
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	defer os.Remove(path)

	if err := Validate(path); err != nil {
		t.Errorf("a stripped snapshot no longer validates: %v", err)
	}
}

// TestExportLeavesTheSessionsBehind.
//
// Sessions were kept out of the first version of this on the reasoning that
// dropping them would sign every operator out of a restored instance. Both
// halves of that turned out to be wrong when tested: a restore signs out the
// operator performing it regardless (their session postdates the snapshot), and
// keeping them resurrects sessions that were deliberately destroyed — a logout,
// a password change, a deleted user's cascade. internal/handler/auth.go calls
// that last one a guarantee.
func TestExportLeavesTheSessionsBehind(t *testing.T) {
	t.Parallel()
	s, _ := testStore(t)
	seedWithToken(t, s)

	u, err := s.GetUserByUsername("admin")
	if err != nil {
		t.Fatalf("GetUserByUsername: %v", err)
	}
	if _, err := s.CreateSession(u, 24*time.Hour); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	var hash string
	if err := s.DB().QueryRow("SELECT token_hash FROM sessions LIMIT 1").Scan(&hash); err != nil {
		t.Fatalf("reading the stored session hash: %v", err)
	}

	path, err := Export(s.DB())
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	defer os.Remove(path)

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read snapshot: %v", err)
	}
	if bytes.Contains(raw, []byte(hash)) {
		t.Error("a session hash is still in the snapshot's bytes")
	}
}

// TestEveryCredentialTableIsEmptyInASnapshot ranges the list rather than naming
// tables, so a table added to it later is covered without anyone remembering
// this test — and one added to the schema but not to the list is the gap this
// cannot see, which is why the list is short and commented.
func TestEveryCredentialTableIsEmptyInASnapshot(t *testing.T) {
	t.Parallel()
	s, _ := testStore(t)
	seedWithToken(t, s)
	u, _ := s.GetUserByUsername("admin")
	if _, err := s.CreateSession(u, 24*time.Hour); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	// Every one has a row before the export, or the assertion below is vacuous.
	for _, table := range credentialTables {
		var n int
		if err := s.DB().QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
			t.Fatalf("counting %s in the live database: %v", table, err)
		}
		if n == 0 {
			t.Fatalf("%s is empty before the export, so this test proves nothing", table)
		}
	}

	path, err := Export(s.DB())
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	defer os.Remove(path)

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open snapshot: %v", err)
	}
	defer db.Close()
	for _, table := range credentialTables {
		var n int
		if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
			t.Fatalf("counting %s in the snapshot: %v", table, err)
		}
		if n != 0 {
			t.Errorf("snapshot holds %d %s rows, want none", n, table)
		}
	}
}

// inWords is what the operations page calls the tables that are not in a snapshot, by
// how their names begin.
var inWords = map[string]string{"api_tokens": "API tokens", "sessions": "sessions", "oauth_": "OAuth connections"}

// TestTheOperationsPageNamesAllThatIsNotInASnapshot: a reader decides by it how to keep
// one. It is named where it is said, and again where it is said what is still in it.
func TestTheOperationsPageNamesAllThatIsNotInASnapshot(t *testing.T) { // GRD-AC14, fix-end R6
	t.Parallel()
	content, err := os.ReadFile(filepath.Join("..", "..", "docs", "operations.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, begins := range []string{"not in a snapshot.**", "A snapshot is still sensitive.**"} {
		found := false
		for _, part := range strings.Split(string(content), "\n\n") {
			text := strings.Join(strings.Fields(part), " ")
			if !strings.Contains(text, begins) {
				continue
			}
			found = true
			for _, table := range credentialTables {
				named := false
				for start, words := range inWords {
					named = named || strings.HasPrefix(table, start) && strings.Contains(strings.ToLower(text), strings.ToLower(words))
				}
				if !named {
					t.Errorf("%s is taken out of a snapshot, and docs/operations.md does not say so in %.120q", table, text)
				}
			}
		}
		if !found {
			t.Errorf("docs/operations.md has no part with %q", begins)
		}
	}
	if regexp.MustCompile(`(?i)\b(?:those|these) two\b`).Match(content) {
		t.Error("docs/operations.md speaks of two tables that are taken out, and there are more")
	}
}

// dataTables are the tables a backup exists to keep. Together with
// credentialTables they must name every table in the schema.
var dataTables = []string{
	"users", "forms", "form_fields", "submissions", "spam_signals", "filter_rules",
	"waitlists", "waitlist_entries", "broadcasts", "deliveries", "submissions_fts",
	"tags",                                            // they go with their messages, and with them which step ran (TAG-AC3)
	"tally",                                           // it goes with the messages it counts
	"freebies", "freebie_files", "gifts", "gift_keys", // a key opens one freebie, and goes on working (ACT-AC39)
	"settings",      // the switch of the name before visitors is as in the copy (ACT-R19), and its usage data is off once it is put back (E18)
	"steps", "runs", // what waits in a copy is ended as it is restored (E44 of phase 4)
	"connections",    // whoever has a backup has the key, and the guide says so (phase 4, §6)
	"runs_taken_off", // goes with runs: whom the owner took off, or a later try would add them (T37)
	"waitlist_left",  // who left a waitlist, or a restore would have them written to again (E54)
}

// TestEverySchemaTableIsClassified closes the gap the test above admits to: a
// table added to the schema and to neither list fails here, so whoever adds a
// table has to decide whether a backup may carry it. Every credential table in
// this file so far was added after the list it belonged in.
func TestEverySchemaTableIsClassified(t *testing.T) {
	t.Parallel()
	s, _ := testStore(t)

	rows, err := s.DB().Query("SELECT name FROM sqlite_master WHERE type = 'table'")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var seen int
	present := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		// SQLite's own tables and the full-text index's shadow tables belong to
		// their owners, not to the schema.
		if strings.HasPrefix(name, "sqlite_") || (strings.HasPrefix(name, "submissions_fts_") && name != "submissions_fts") {
			continue
		}
		seen++
		present[name] = true
		if !slices.Contains(credentialTables, name) && !slices.Contains(dataTables, name) {
			t.Errorf("table %q is in neither credentialTables nor dataTables: decide whether a backup may carry it", name)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	// And the other way: a listed name that is not a table is a typo or a
	// rename, and would leave the real table unclassified behind it.
	for _, name := range append(slices.Clone(credentialTables), dataTables...) {
		if !present[name] {
			t.Errorf("%q is listed but is not a table in the schema", name)
		}
	}
	// A floor, so a query that silently matches nothing cannot pass.
	if seen < len(credentialTables)+3 {
		t.Fatalf("saw only %d tables; the scan is not seeing the schema", seen)
	}
}

// TestARestoreStripsCredentialsFromAnOldSnapshot.
//
// The export-side defence only ever runs on files this build wrote. A snapshot
// taken before it existed still carries credentials, and operations.md tells
// people they may drop in a raw copy of the database file — either would walk a
// revoked token or a logged-out session straight back into a live instance.
func TestARestoreStripsCredentialsFromAnOldSnapshot(t *testing.T) {
	t.Parallel()

	// A "snapshot" with credentials in it, exactly as an older build produced.
	old, oldPath := testStore(t)
	seedWithToken(t, old)
	u, err := old.GetUserByUsername("admin")
	if err != nil {
		t.Fatalf("GetUserByUsername: %v", err)
	}
	if _, err := old.CreateSession(u, 24*time.Hour); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if err := old.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	legacy := filepath.Join(t.TempDir(), "legacy-snapshot.db")
	in, err := os.ReadFile(oldPath)
	if err != nil {
		t.Fatalf("read the old database: %v", err)
	}
	if err := os.WriteFile(legacy, in, 0o600); err != nil {
		t.Fatalf("write the legacy snapshot: %v", err)
	}

	// It really does carry them, or the assertion below proves nothing.
	src, err := sql.Open("sqlite", legacy)
	if err != nil {
		t.Fatalf("open legacy snapshot: %v", err)
	}
	for _, table := range credentialTables {
		var n int
		if err := src.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
			t.Fatalf("counting %s: %v", table, err)
		}
		if n == 0 {
			t.Fatalf("the legacy snapshot has no %s rows, so this test proves nothing", table)
		}
	}
	if err := src.Close(); err != nil {
		t.Fatalf("close legacy snapshot: %v", err)
	}

	live, livePath := testStore(t)
	if err := Restore(live, legacy); err != nil {
		t.Fatalf("Restore: %v", err)
	}

	restored, err := store.New(livePath)
	if err != nil {
		t.Fatalf("reopen the restored database: %v", err)
	}
	defer restored.Close()
	for _, table := range credentialTables {
		var n int
		if err := restored.DB().QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
			t.Fatalf("counting %s after the restore: %v", table, err)
		}
		if n != 0 {
			t.Errorf("%d %s rows survived the restore of a legacy snapshot", n, table)
		}
	}

	// And the data the restore was for did come back.
	var forms int
	if err := restored.DB().QueryRow("SELECT COUNT(*) FROM forms").Scan(&forms); err != nil {
		t.Fatalf("counting forms: %v", err)
	}
	if forms != 1 {
		t.Errorf("forms = %d after the restore, want 1", forms)
	}
}

// TestARestoreAcceptsADatabaseFromBeforeTheseTablesExisted.
//
// Stripping on the way in is worth nothing if it refuses the files it was added
// for. A database from before the MCP work has no api_tokens table at all, and
// an unguarded DELETE against it fails the whole restore — closing the recovery
// path for every older backup, and for the raw copy of a database file that
// operations.md explicitly invites.
func TestARestoreAcceptsADatabaseFromBeforeTheseTablesExisted(t *testing.T) {
	t.Parallel()

	legacy := filepath.Join(t.TempDir(), "ancient.db")
	db, err := sql.Open("sqlite", legacy)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	// The pre-quarantine schema, as internal/store's own upgrade test writes it:
	// no api_tokens and no sessions, but enough that migrations can run.
	if _, err := db.Exec(`
		CREATE TABLE users (
			id TEXT PRIMARY KEY, username TEXT NOT NULL UNIQUE,
			password TEXT NOT NULL, is_default_password INTEGER NOT NULL DEFAULT 1,
			created_at DATETIME NOT NULL DEFAULT (datetime('now'))
		);
		CREATE TABLE forms (
			id TEXT PRIMARY KEY, name TEXT NOT NULL, email_to TEXT NOT NULL DEFAULT '',
			redirect TEXT NOT NULL DEFAULT '', created_at DATETIME NOT NULL DEFAULT (datetime('now'))
		);
		CREATE TABLE submissions (
			id TEXT PRIMARY KEY,
			form_id TEXT NOT NULL REFERENCES forms(id) ON DELETE CASCADE,
			data TEXT NOT NULL, ip TEXT NOT NULL DEFAULT '',
			read INTEGER NOT NULL DEFAULT 0,
			created_at DATETIME NOT NULL DEFAULT (datetime('now'))
		);
		INSERT INTO users (id, username, password) VALUES ('u1', 'admin', 'x');
		INSERT INTO forms (id, name) VALUES ('f1', 'Contact');
		INSERT INTO submissions (id, form_id, data) VALUES ('s1', 'f1', '{"message":"old"}');
	`); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	live, livePath := testStore(t)
	if err := Restore(live, legacy); err != nil {
		t.Fatalf("Restore refused a pre-MCP database: %v", err)
	}

	restored, err := store.New(livePath)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer restored.Close()
	var forms int
	if err := restored.DB().QueryRow("SELECT COUNT(*) FROM forms").Scan(&forms); err != nil {
		t.Fatalf("counting forms: %v", err)
	}
	if forms != 1 {
		t.Errorf("forms = %d, want the restored one", forms)
	}
}

// watchedVacuum is a database that hands the one statement Export runs on it to a
// test, which is how it sees where a snapshot is while it is being made.
type watchedVacuum struct{ into func(path string) error }

func (w watchedVacuum) Connect(context.Context) (driver.Conn, error) { return w, nil }

func (w watchedVacuum) Driver() driver.Driver { return nil }

func (w watchedVacuum) Prepare(query string) (driver.Stmt, error) {
	return nil, fmt.Errorf("not expected: %s", query)
}

func (w watchedVacuum) Begin() (driver.Tx, error) {
	return nil, errors.New("not expected: a transaction")
}

func (w watchedVacuum) Close() error { return nil }

func (w watchedVacuum) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if !strings.HasPrefix(query, "VACUUM INTO") || len(args) != 1 {
		return nil, fmt.Errorf("not expected: %s %v", query, args)
	}
	return driver.ResultNoRows, w.into(args[0].Value.(string))
}

// TestASnapshotIsMadeWhereNobodyElseCanRead: it holds every message, and the
// credentials until they are taken out, in a folder that every user of the
// computer can look into. So it is made in one that is its owner's alone, and
// when it fails nothing of it stays.
func TestASnapshotIsMadeWhereNobodyElseCanRead(t *testing.T) {
	live, _ := testStore(t)
	defer live.Close()
	real := func(path string) error {
		_, err := live.DB().Exec("VACUUM INTO ?", path)
		return err
	}

	for _, tc := range []struct {
		name  string
		into  func(path string) error
		fails bool
	}{
		{"it is made", real, false},
		{"it stops part way", func(path string) error {
			if err := os.WriteFile(path, []byte("SQLite format 3"), 0o644); err != nil {
				return err
			}
			return errors.New("database or disk is full")
		}, true},
		{"its credentials cannot be taken out", func(path string) error {
			return os.WriteFile(path, []byte(strings.Repeat("not a database ", 100)), 0o644)
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			temp := t.TempDir()
			t.Setenv("TMPDIR", temp)
			asked := false
			private := func(when, path string) {
				folder := filepath.Dir(path)
				info, err := os.Stat(folder)
				if err != nil {
					t.Fatal(err)
				}
				if filepath.Dir(folder) != temp || info.Mode().Perm() != 0o700 {
					t.Errorf("%s the snapshot is in %s with the rights %v, want a folder of its own in %s that only its owner can open",
						when, folder, info.Mode().Perm(), temp)
				}
			}
			db := sql.OpenDB(watchedVacuum{into: func(path string) error {
				asked = true
				private("while it is made", path)
				return tc.into(path)
			}})
			defer db.Close()

			path, err := Export(db)
			if !asked {
				t.Fatalf("nothing was exported: %v", err)
			}
			if tc.fails {
				if err == nil || path != "" {
					t.Errorf("it gave %q and %v, want an error and no path", path, err)
				}
				if left, err := os.ReadDir(temp); err != nil || len(left) != 0 {
					t.Errorf("this is left of it: %v, %v", left, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			private("when it is done", path)
			if err := Validate(path); err != nil {
				t.Errorf("the snapshot is not whole: %v", err)
			}
			if beside, err := os.ReadDir(filepath.Dir(path)); err != nil || len(beside) != 1 {
				t.Errorf("its folder holds %v, %v; want the snapshot alone", beside, err)
			}
		})
	}
}
