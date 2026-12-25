package backup

import (
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/store"
)

// TestABackupOfEveryKindIsRestored is F6. Whoever had the data open before goes on in
// the new one, whatever the two files are like, and the restore after it works too.
func TestABackupOfEveryKindIsRestored(t *testing.T) {
	t.Parallel()
	exported := func(t *testing.T, path string) {
		s, err := store.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		snapshot, err := Export(s.DB())
		if err := errors.Join(err, s.Close(), os.Rename(snapshot, path)); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name           string
		before, upload made
		then           func(t *testing.T, uploaded string)
	}{
		{name: "a copy of a data file"},
		{name: "one from the Backups page", then: exported},
		{name: "a copy of a data file in use, without its log", then: func(t *testing.T, path string) {
			s, err := store.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if err := (made{word: restored, messages: 60}).fill(s, 40); err != nil {
				t.Fatal(err)
			}
			content, err := os.ReadFile(path) // the last messages are in its log alone
			if err != nil {
				t.Fatal(err)
			}
			if err := errors.Join(s.Close(), os.WriteFile(path, content, 0o600)); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "small pages", upload: made{setup: "PRAGMA page_size = 1024"}},
		{name: "large pages", upload: made{setup: "PRAGMA page_size = 65536"}},
		{name: "into small pages", before: made{setup: "PRAGMA page_size = 1024"}, then: exported},
		{name: "a file that shrinks by itself", upload: made{setup: "PRAGMA auto_vacuum = FULL"}},
		{name: "into a file that shrinks by itself", before: made{setup: "PRAGMA auto_vacuum = FULL"}},
		{name: "pages with room left free", upload: made{reserved: 12}},
		{name: "into pages with room left free", before: made{reserved: 32}},
		{name: "no search index", then: func(t *testing.T, path string) {
			change(t, path, "DROP TRIGGER submissions_fts_ai", "DROP TRIGGER submissions_fts_ad", "DROP TRIGGER submissions_fts_au", "DROP TABLE submissions_fts")
		}},
		{name: "views that can be written to", then: func(t *testing.T, path string) {
			change(t, path, "CREATE VIEW first AS SELECT id FROM forms", `CREATE VIEW "a ""second""" AS SELECT id FROM first`,
				`CREATE TRIGGER into_second INSTEAD OF INSERT ON "a ""second""" BEGIN DELETE FROM forms; END`,
				"CREATE TRIGGER into_first INSTEAD OF INSERT ON first BEGIN DELETE FROM forms; END")
		}},
		{name: "more columns and tables than ours, and rules of a stranger", then: func(t *testing.T, path string) {
			change(t, path, "CREATE TABLE theirs (a CHECK (a > 0))", "ALTER TABLE users ADD COLUMN theirs",
				"ALTER TABLE forms ADD COLUMN theirs TEXT NOT NULL DEFAULT 'x' CHECK (theirs <> '')",
				"ALTER TABLE submissions ADD COLUMN theirs INTEGER NOT NULL DEFAULT 1 CHECK (length(id) < 1000)")
		}},
		{name: "names in capitals", then: func(t *testing.T, path string) { // all the same to SQLite
			change(t, path, "ALTER TABLE users RENAME TO x", "ALTER TABLE x RENAME TO USERS",
				"ALTER TABLE forms RENAME COLUMN name TO x", "ALTER TABLE forms RENAME COLUMN x TO NAME")
		}},
	} {
		tc.before.word, tc.before.messages = old, 60
		tc.upload.word, tc.upload.messages = restored, 40
		tc.before.once(t) // so that none of the processes has to make them
		tc.upload.once(t)
		t.Run("F6 "+tc.name, func(t *testing.T) {
			t.Parallel()
			if !ownprocess.Is(t) {
				return
			}
			live, path, uploaded := data(t, tc.before, tc.upload)
			beside := startProgram(t, path)
			if err := errors.Join(writeForm(live, "gone1"), beside.does("write gone2")); err != nil {
				t.Fatal(err)
			}
			snapshot, err := Export(live.DB())
			if err != nil {
				t.Fatal(err)
			}
			if tc.then != nil {
				tc.then(t, uploaded)
			}
			if err := Restore(live, uploaded); err != nil {
				t.Fatalf("F6 it is refused: %v", err)
			}
			if err := errors.Join(writeForm(live, "kept1"), beside.does("write kept2")); err != nil {
				t.Errorf("F6 after it: %v", err)
			}
			if since := tc.upload.holds(t, "after it", live); len(since) != 2 || !since["kept1"] || !since["kept2"] {
				t.Errorf("F6 beside the restored data there is %v, want what was written after it", since)
			}
			if err := Restore(live, snapshot); err != nil {
				t.Fatalf("F6 the next restore: %v", err)
			}
			if since := tc.before.holds(t, "after the next restore", live); len(since) != 2 || !since["gone1"] || !since["gone2"] {
				t.Errorf("F6 after the next restore there is %v, want what was there when it was made", since)
			}
			beside.end()
			tc.before.serves(t, live, path, filepath.Base(uploaded))
		})
	}
}

// TestTheDataOfAnOlderVersionIsRestored is F6 and GRD-AC14, for the data files and the
// backups that 1.1.0 and 1.3.0 made: all that was in them, found by the search, with
// nobody signed in.
func TestTheDataOfAnOlderVersionIsRestored(t *testing.T) {
	t.Parallel()
	// The columns that 1.1.0 has too.
	all := map[string]string{"users": "id, username", "forms": "id, name, email_to, created_at", "submissions": "id, form_id, data, ip, created_at"}
	rows := func(t *testing.T, path string) map[string][]string {
		t.Helper()
		db, err := sql.Open("sqlite", sqlfile.Address(path, "mode=rw"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		got := map[string][]string{}
		for table, columns := range all {
			found, err := db.Query("SELECT concat_ws('|', " + columns + ") FROM " + table + " ORDER BY id")
			if err != nil {
				t.Fatal(err)
			}
			for found.Next() {
				var row string
				if err := found.Scan(&row); err != nil {
					t.Fatal(err)
				}
				got[table] = append(got[table], row)
			}
			if err := found.Err(); err != nil || len(got[table]) == 0 {
				t.Fatalf("%s has %d rows, %v", table, len(got[table]), err)
			}
		}
		return got
	}
	for _, tc := range []struct{ file, word string }{
		{"v1.1.0.db", "Person"}, {"v1.3.0.db", "Written"}, {"v1.3.0-backup-page.db", "Written"}, {"v1.3.0-backup-command.db", "Written"},
	} {
		t.Run("F6 "+tc.file, func(t *testing.T) {
			t.Parallel()
			live, path, uploaded := data(t, made{word: old, messages: 5}, made{word: restored, messages: 5})
			content, err := os.ReadFile(filepath.Join("..", "..", "testdata", "upgrade", tc.file))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(uploaded, content, 0o600); err != nil {
				t.Fatal(err)
			}
			was := rows(t, uploaded)
			if err := Restore(live, uploaded); err != nil {
				t.Fatalf("F6 it is refused: %v", err)
			}
			now := rows(t, path)
			for table := range all {
				if !slices.Equal(now[table], was[table]) {
					t.Errorf("F6 %s has %d rows, and the upload has %d, or they are not the same", table, len(now[table]), len(was[table]))
				}
			}
			for _, table := range credentialTables {
				var left int
				if err := live.DB().QueryRow("SELECT count(*) FROM " + table).Scan(&left); err != nil || left != 0 {
					t.Errorf("F6 %s has %d rows after it, %v", table, left, err)
				}
			}
			if found, err := live.SearchSubmissions(tc.word, access.AllForms(), 9); err != nil || len(found) == 0 {
				t.Errorf("F6 the search for %q finds %d, %v", tc.word, len(found), err)
			}
			if err := writeForm(live, "after"); err != nil {
				t.Errorf("F6 after it: %v", err)
			}
		})
	}
}

// change runs statements on a closed database.
func change(t *testing.T, path string, statements ...string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range statements {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

// TestAnUploadThatDoesThingsByItself is F6: somebody else's triggers and views in an
// upload. It is refused and nothing has changed, or the data is restored and they do
// nothing: nobody is signed in, and what is told to be stored is stored, as sent.
func TestAnUploadThatDoesThingsByItself(t *testing.T) {
	t.Parallel()
	const person = "(SELECT id FROM users LIMIT 1)"
	session := "INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ('theirs', " + person + ", '2099-01-01')"
	for name, does := range map[string][]string{
		"signs somebody in as the sessions go": {session, "CREATE TRIGGER theirs AFTER DELETE ON sessions BEGIN " + session + "; END"},
		"signs somebody in later":              {"CREATE TRIGGER theirs AFTER INSERT ON forms BEGIN " + session + "; END"},
		"has a view for the sessions":          {"DROP TABLE sessions", "CREATE VIEW sessions AS SELECT 'theirs' AS token_hash, id AS user_id, '2026-01-01' AS created_at, '2099-01-01' AS expires_at FROM users"},
		"keeps its sessions":                   {session, "CREATE TRIGGER theirs BEFORE DELETE ON sessions BEGIN SELECT RAISE(ABORT, 'no'); END"},
		"throws new messages away":             {"CREATE TRIGGER theirs AFTER INSERT ON submissions BEGIN DELETE FROM submissions WHERE id = new.id; END"},
		"writes as it is brought up to date":   {"DROP TABLE submissions_fts", "CREATE TRIGGER theirs AFTER UPDATE ON submissions BEGIN DELETE FROM forms; END"},
	} {
		t.Run("F6 it "+name, func(t *testing.T) {
			t.Parallel()
			before, upload := made{word: old, messages: 5}, made{word: restored, messages: 5}
			live, path, uploaded := data(t, before, upload)
			change(t, uploaded, does...)
			now := upload
			if err := Restore(live, uploaded); err != nil {
				if now = before; !errors.Is(err, ErrRejected) || errors.Is(err, ErrNotAttempted) {
					t.Errorf("F6 it is refused with %v, want the upload to be the reason", err)
				}
			}
			if err := writeForm(live, "z"); err != nil {
				t.Errorf("F6 a write after it: %v", err)
			}
			if since := now.holds(t, "after it", live); !since["z"] {
				t.Error("F6 a write after it is not there")
			}
			var signedIn int
			if err := live.DB().QueryRow("SELECT count(*) FROM sessions").Scan(&signedIn); err != nil || signedIn != 0 {
				t.Errorf("F6 after it %d are signed in, %v", signedIn, err)
			}
			if err := live.DeleteForm("z"); err != nil {
				t.Error(err)
			}
			now.serves(t, live, path, filepath.Base(uploaded))
		})
	}
}

// TestABackupAndARestoreInAFolderOfAnyName is GRD-R5: a folder's name can have
// characters that mean something in an address. Every file a restore opens beside
// the data file, and the snapshot in the temporary folder, is the one meant.
func TestABackupAndARestoreInAFolderOfAnyName(t *testing.T) {
	for _, folder := range []string{"my data?", "a#b 100%25", "file:data"} {
		t.Run("GRD-R5 "+folder, func(t *testing.T) {
			above := t.TempDir()
			t.Chdir(above)
			if err := os.Mkdir(folder, 0o700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("TMPDIR", filepath.Join(above, folder))
			path := filepath.Join(above, folder, "live.db")
			live, err := store.New(path)
			if err != nil {
				t.Fatal(err)
			}
			defer live.Close()
			if err := writeForm(live, restored); err != nil {
				t.Fatal(err)
			}
			snapshot, err := Export(live.DB())
			if err != nil {
				t.Fatal(err)
			}
			if err := live.DeleteForm(restored); err != nil {
				t.Fatal(err)
			}
			if err := Restore(live, snapshot); err != nil {
				t.Fatal(err)
			}
			made{word: restored}.holds(t, "after the restore", live)
			beside, err := os.ReadDir(above)
			if err != nil || len(beside) != 1 {
				t.Errorf("beside the folder there is %v, %v; want nothing", beside, err)
			}
		})
	}
}

// TestCheckingAnUploadNeverMakesOne is GRD-AC10: an upload that is gone, which a
// start in the same folder can do, is an error, and no file is made under its name.
func TestCheckingAnUploadNeverMakesOne(t *testing.T) {
	t.Parallel()
	before := made{word: old, messages: 5}
	live, path, uploaded := data(t, before, made{word: restored})
	if err := os.Remove(uploaded); err != nil {
		t.Fatal(err)
	}
	if err := Validate(uploaded); err == nil {
		t.Error("an upload that is not there was found good")
	}
	if err := Restore(live, uploaded); err == nil {
		t.Error("an upload that is not there was restored")
	}
	if _, err := os.Lstat(uploaded); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a file was made in its place: %v", err)
	}
	before.serves(t, live, path)
}
