package backup

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/store"
)

// schema changes what an upload says of itself, without touching the rows.
func schema(do string) string { return "PRAGMA writable_schema = ON; " + do }

// An upload that opens and is damaged inside is refused as the upload's fault, and
// everything is as it was. Each of these answers a simple question as if it were whole.
func TestADamagedUploadIsRefused(t *testing.T) { // T15-AC2, F6
	t.Parallel()
	for name, damage := range map[string]func(t *testing.T, path string){
		"its second half is not there": func(t *testing.T, path string) {
			content, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, content[:len(content)/2/4096*4096], 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"rows without what the table demands": func(t *testing.T, path string) {
			change(t, path, "CREATE TABLE theirs (x TEXT); INSERT INTO theirs VALUES (NULL)", schema("UPDATE sqlite_master SET sql = 'CREATE TABLE theirs (x TEXT NOT NULL)' WHERE name = 'theirs'"))
		},
		"an index that lacks rows": func(t *testing.T, path string) {
			change(t, path, "CREATE INDEX theirs ON submissions (created_at) WHERE id = ''", schema("UPDATE sqlite_master SET sql = 'CREATE INDEX theirs ON submissions (created_at)' WHERE name = 'theirs'"))
		},
		"sessions nobody here can read": func(t *testing.T, path string) {
			change(t, path, "DROP TABLE sessions", schema("INSERT INTO sqlite_master (type, name, tbl_name, rootpage, sql) VALUES ('table', 'sessions', 'sessions', 0, 'CREATE VIRTUAL TABLE sessions USING theirs(x)')"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			before := made{word: old, messages: 5}
			live, path, uploaded := data(t, before, made{word: restored, messages: 60})
			damage(t, uploaded)
			blamesTheUpload(t, Restore(live, uploaded))
			before.serves(t, live, path, filepath.Base(uploaded))
		})
	}
}

// TestAnUploadThatCanNotTakeWhoLeftIsToBlame: who left since it was made is carried into it, and what its
// own rows or indexes refuse then is damage of the upload, whatever SQLite calls it.
func TestAnUploadThatCanNotTakeWhoLeftIsToBlame(t *testing.T) { // T32 of phase 4, F6, E54
	t.Parallel()
	const list = "INSERT INTO waitlists (id, name) VALUES ('w1', 'Spring')"
	for name, damage := range map[string][]string{
		"an index that can't read a link": {"CREATE INDEX zz ON waitlist_entries(json_extract(leave_key, '$')) WHERE leave_key <> ''"},
		"a person without an address": {schema("UPDATE sqlite_master SET sql = replace(sql, 'email       TEXT NOT NULL', 'email       TEXT') WHERE name = 'waitlist_entries'"),
			"PRAGMA writable_schema = RESET", "UPDATE waitlist_entries SET email = NULL"},
		"a rule that refuses each link": {"CREATE UNIQUE INDEX zz ON waitlist_entries(leave_key <> '') WHERE leave_key <> ''"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			before := made{word: old, messages: 5}
			live, path, uploaded := data(t, before, made{word: restored, messages: 60})
			change(t, uploaded, list, "INSERT INTO waitlist_entries (id, waitlist_id, email) VALUES ('e1', 'w1', 'a@example.org'), ('e2', 'w1', 'b@example.org')",
				"INSERT INTO waitlist_left (waitlist_id, person, left_at) VALUES ('w1', 'x', '2026-01-01 00:00:00')")
			for _, q := range []string{list, "INSERT INTO waitlist_entries (id, waitlist_id, email, leave_key) VALUES ('e1', 'w1', 'a@example.org', 'zz-one'), ('e2', 'w1', 'b@example.org', 'zz-two')"} {
				if _, err := live.DB().Exec(q); err != nil {
					t.Fatal(err)
				}
			}
			change(t, uploaded, damage...)
			blamesTheUpload(t, Restore(live, uploaded))
			before.serves(t, live, path, filepath.Base(uploaded))
		})
	}
}

// Somebody who reads the upload at that moment, a program that copies it, is not its
// fault. This one is so old that there is nothing in it to be cleared: what is asked of
// it last is its new copy.
func TestAnUploadThatIsBeingReadIsNotToBlame(t *testing.T) { // T15-AC2, F6
	t.Parallel()
	before := made{word: old, messages: 5}
	live, path, uploaded := data(t, before, made{word: restored, messages: 5})
	drop := []string{"DROP TABLE submissions_fts", "PRAGMA journal_mode = DELETE"}
	for _, table := range credentialTables {
		drop = append(drop, "DROP TABLE "+table)
	}
	change(t, uploaded, append([]string{"PRAGMA foreign_keys = OFF"}, drop...)...)

	reader, err := sql.Open("sqlite", uploaded)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	conn, err := reader.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if _, err := conn.ExecContext(context.Background(), "BEGIN"); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRowContext(context.Background(), "SELECT count(*) FROM submissions").Scan(&n); err != nil || n != 5 {
		t.Fatalf("%d messages, %v", n, err)
	}
	for step, err := range map[string]error{"the restore": Restore(live, uploaded), "its new copy": rejected(stripCredentials(uploaded))} {
		if !errors.Is(err, ErrRejected) || !errors.Is(err, ErrNotAttempted) {
			t.Errorf("T15-AC2 %s is refused with %v, want that the upload is not the reason", step, err)
		}
	}
	if err := errors.Join(conn.Close(), reader.Close()); err != nil {
		t.Fatal(err)
	}
	before.serves(t, live, path, filepath.Base(uploaded))
}

// When it is the database in service that can't be read, the upload is not to blame:
// to export it again and send it again would not help. It makes five uploads ready, each
// written to the disk many times: not in parallel, it does not wait for the others' turns.
func TestADatabaseInTroubleDoesNotBlameTheUpload(t *testing.T) { // T15-AC2, F6
	before, upload := made{word: old, messages: 5}, made{word: restored, messages: 5}
	live, _, uploaded := data(t, before, upload)
	q := dbfail.Watch(t, live.DB())
	var err error
	q.Each(t, func() {
		upload.at(t, uploaded)
		err = Restore(live, uploaded)
	}, func(refused string) {
		if !errors.Is(err, ErrRejected) || !errors.Is(err, ErrNotAttempted) {
			t.Errorf("T15-AC2 %s: %v, want that the upload is not the reason", refused, err)
		}
		q.Unwatched(func() { before.holds(t, refused, live) })
	})
	if err != nil { // with none refused
		t.Errorf("T15-AC2 when all is well again it is not restored: %v", err)
	}
}

// A backup that can't be finished is an error, and nothing of it stays: every message
// is in one.
func TestABackupThatCantBeFinishedLeavesNothing(t *testing.T) { // T15-AC2
	for name, trouble := range map[string]func(t *testing.T, live *store.Store, temp string){
		"the folder for it is not there": func(t *testing.T, _ *store.Store, temp string) {
			t.Setenv("TMPDIR", filepath.Join(temp, "gone"))
		},
		"the database can't be read": func(t *testing.T, live *store.Store, _ string) {
			if err := live.Close(); err != nil {
				t.Fatal(err)
			}
		},
		"the sign-ins can't be taken out": func(t *testing.T, live *store.Store, _ string) {
			person, err := live.GetUserByUsername("admin")
			if err == nil {
				_, _, err = live.CreateAPIToken(person.ID, "theirs", []string{"read"}, nil, 0)
			}
			if err == nil {
				_, err = live.DB().Exec("CREATE TRIGGER kept BEFORE DELETE ON api_tokens BEGIN SELECT RAISE(ABORT, 'no'); END")
			}
			if err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			live, _ := testStore(t)
			defer live.Close()
			temp := t.TempDir()
			t.Setenv("TMPDIR", temp)
			trouble(t, live, temp)
			path, err := Export(live.DB())
			if err == nil || path != "" {
				t.Errorf("T15-AC2 the backup is said to be at %q, %v; want an error", path, err)
			}
			if left, err := os.ReadDir(temp); err != nil || len(left) != 0 {
				t.Errorf("T15-AC2 %q stays in the temporary folder (%v)", left, err)
			}
		})
	}
}

// A snapshot that can't be removed is named in the log: every message is in it.
func TestASnapshotThatCantBeRemovedIsNamed(t *testing.T) { // T15-AC2
	if os.Geteuid() == 0 {
		t.Skip("root may remove every file")
	}
	folder := filepath.Join(t.TempDir(), "formward-backup-1")
	path := filepath.Join(folder, "snapshot.db")
	if err := errors.Join(os.Mkdir(folder, 0o700), os.WriteFile(path, []byte("every message"), 0o600), os.Chmod(folder, 0o500)); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(folder, 0o700)
	said := ownprocess.Logged(func() { Discard(path) })
	if !strings.Contains(said, path) || !strings.Contains(said, "permission denied") {
		t.Errorf("T15-AC2 the log says %q, want %s and why", said, path)
	}
}
