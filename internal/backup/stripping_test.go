package backup

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

// TestDeleteAloneLeavesTheBytesInTheFile is the assumption Export's credential
// stripping rests on, written down because getting it wrong would look like the
// job was done.
//
// SQLite frees a deleted row's page rather than rewriting it, so the bytes stay
// in the file and a grep finds them. Anything that removes credentials from a
// snapshot has to VACUUM afterwards, or it has unlinked the rows and shipped
// the secrets.
func TestDeleteAloneLeavesTheBytesInTheFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "leftovers.db")

	const secret = "b7e2f1a09c4d5e6f8a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f6071"
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE secrets (v TEXT); INSERT INTO secrets (v) VALUES (?)`, secret); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM secrets`); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !bytes.Contains(raw, []byte(secret)) {
		t.Skip("this SQLite build already reclaims the page on delete; the VACUUM in " +
			"Export is then belt and braces rather than load-bearing")
	}

	// And that VACUUM is what actually removes them.
	db, err = sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if _, err := db.Exec(`VACUUM`); err != nil {
		t.Fatalf("vacuum: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatalf("read after vacuum: %v", err)
	}
	if bytes.Contains(raw, []byte(secret)) {
		t.Error("VACUUM did not remove the deleted row's bytes, so stripping a " +
			"snapshot this way does not work at all")
	}
}

// walFile writes a database in WAL mode holding one recognisable secret, as a
// raw copy of a live instance would be.
func walFile(t *testing.T, table string) (path, secret string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "raw-copy.db")
	secret = "a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f90"

	db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := db.Exec(`
		CREATE TABLE users (id TEXT PRIMARY KEY, username TEXT NOT NULL UNIQUE);
		CREATE TABLE forms (id TEXT PRIMARY KEY, name TEXT NOT NULL);
		CREATE TABLE submissions (id TEXT PRIMARY KEY, form_id TEXT NOT NULL, data TEXT NOT NULL, read INTEGER NOT NULL DEFAULT 0);
		CREATE TABLE ` + table + ` (id TEXT PRIMARY KEY, token_hash TEXT NOT NULL);
		INSERT INTO users (id, username) VALUES ('u1', 'admin');
		INSERT INTO forms (id, name) VALUES ('f1', 'Contact');
	`); err != nil {
		t.Fatalf("schema: %v", err)
	}
	if _, err := db.Exec("INSERT INTO "+table+" (id, token_hash) VALUES ('t1', ?)", secret); err != nil {
		t.Fatalf("seed: %v", err)
	}
	var mode string
	if err := db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil {
		t.Fatalf("journal_mode: %v", err)
	}
	if mode != "wal" {
		t.Fatalf("fixture is in %q mode, not wal, so it does not exercise the path it is for", mode)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	return path, secret
}

// TestStrippingLeavesNoWriteAheadLogBehind. A raw copy of a data file is in WAL mode,
// and SQLite says nothing when the log can't be written into the file. A snapshot is
// handed over as that one file, so everything has to be in it.
func TestStrippingLeavesNoWriteAheadLogBehind(t *testing.T) {
	t.Parallel()
	path, secret := walFile(t, "api_tokens")

	if err := stripCredentials(path); err != nil {
		t.Fatalf("stripCredentials: %v", err)
	}

	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(path + suffix); !os.IsNotExist(err) {
			t.Errorf("%s survived the strip", filepath.Base(path+suffix))
		}
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if bytes.Contains(raw, []byte(secret)) {
		t.Error("the hash is still in the main database file")
	}
}

// TestStrippingMatchesTableNamesTheWaySQLiteDoes. The presence check and the
// DELETE it guards have to agree: sqlite_master compares with BINARY collation
// while DELETE resolves table names case-insensitively, so a schema declaring
// API_Tokens was skipped as absent and the restore reported success with the
// credentials intact.
func TestStrippingMatchesTableNamesTheWaySQLiteDoes(t *testing.T) {
	t.Parallel()
	path, secret := walFile(t, "API_Tokens")

	if err := stripCredentials(path); err != nil {
		t.Fatalf("stripCredentials: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if bytes.Contains(raw, []byte(secret)) {
		t.Error("a table spelled API_Tokens was treated as absent and left intact")
	}
}

// TestValidateMatchesTableNamesTheWaySQLiteDoes is the same defect as
// TestStrippingMatchesTableNamesTheWaySQLiteDoes, one function over: the
// required-table check compared with BINARY collation while every query that
// then uses those tables resolves their names case-insensitively. A database
// declaring Users/Forms/Submissions works perfectly and was refused as missing
// them — closing the raw-database-copy recovery path operations.md advertises.
func TestValidateMatchesTableNamesTheWaySQLiteDoes(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "mixed-case.db")

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`
		CREATE TABLE Users (id TEXT PRIMARY KEY, username TEXT NOT NULL UNIQUE);
		CREATE TABLE Forms (id TEXT PRIMARY KEY, name TEXT NOT NULL);
		CREATE TABLE Submissions (id TEXT PRIMARY KEY, form_id TEXT NOT NULL, data TEXT NOT NULL);
		INSERT INTO Users (id, username) VALUES ('u1', 'admin');
	`); err != nil {
		t.Fatalf("seed: %v", err)
	}
	// The tables really are usable under the lowercase names the store uses.
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM users").Scan(&n); err != nil {
		t.Fatalf("the fixture is not actually case-insensitive here: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	if err := Validate(path); err != nil {
		t.Errorf("Validate refused a usable database over table-name casing: %v", err)
	}
}

// A schema that could not be read is not a schema that is missing a table. The
// two used to be the same error, which told an admin to re-export a good file.
func TestValidateTellsAnUnreadableSchemaFromAMissingTable(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "closed.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := db.Exec("CREATE TABLE users (id TEXT PRIMARY KEY)"); err != nil {
		t.Fatalf("seed: %v", err)
	}
	// Closed, so the query fails for a reason that has nothing to do with what
	// the schema declares — the table it asks about is right there.
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// What the failure actually is, asked of the same handle the same way, so
	// the expectation is derived rather than written down: database/sql's
	// wording here is unexported and not this package's to depend on.
	want := db.QueryRow("SELECT 1").Scan(new(int))
	if want == nil {
		t.Fatal("the closed handle still answers; the fixture proves nothing")
	}

	err = requireTables(db, "users")
	if err == nil {
		t.Fatal("requireTables accepted a database it could not query")
	}
	if strings.Contains(err.Error(), "missing required table") {
		t.Errorf("an unreadable schema reported as a missing table: %v", err)
	}
	// Carried, not replaced by an error of this package's own choosing —
	// otherwise the admin is told nothing they can act on.
	if !errors.Is(err, want) {
		t.Errorf("underlying error dropped: %v, want it to carry %v", err, want)
	}
	if !strings.Contains(err.Error(), want.Error()) {
		t.Errorf("error does not say what went wrong: %v", err)
	}
	// And says where it went wrong. A bare return err carries the cause and
	// passes both checks above, leaving an admin a database/sql message with
	// nothing naming the backup, the check, or the table it was reading.
	if !strings.Contains(err.Error(), `"users"`) {
		t.Errorf("error does not name what it was looking for: %v", err)
	}
}
