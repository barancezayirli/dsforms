package dirstate

import (
	"bytes"
	"database/sql"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

// journalStart is how SQLite's rollback journal begins.
var journalStart = []byte{0xd9, 0xd5, 0x05, 0xf9, 0x20, 0xa1, 0x63, 0xd7}

// HalfWritten makes the database at path what a process leaves that is killed in
// the middle of a write, in a file that is not in WAL mode: some pages are new,
// and path-journal holds the old ones. SQLite puts them back when it next opens
// path, which then holds what it held before. The write was deleting everything.
//
// The files are taken from a real write while it goes on, which is what a kill
// leaves. The file at path is written in place, so who has it open still does.
func HalfWritten(t testing.TB, path string) {
	t.Helper()
	copied := filepath.Join(t.TempDir(), "copy.db")
	write(t, copied, read(t, path))
	file, journal := duringAWrite(t, copied, "DELETE FROM submissions", "DELETE FROM forms")
	if journal[16]|journal[17]|journal[18]|journal[19] == 0 {
		t.Fatal("the journal is of a new database, so this tests something else")
	}
	write(t, path, file)
	write(t, path+"-journal", journal)

	alone := filepath.Join(t.TempDir(), "alone.db")
	write(t, alone, file)
	if whole(t, alone) {
		t.Fatal("the file is whole without its journal, so this tests nothing")
	}
}

// AddLog puts a log beside a file HalfWritten made, so that it needs both: do is in
// the log alone, which is of the file as its journal makes it.
func AddLog(t testing.TB, path, do string) {
	t.Helper()
	copied := filepath.Join(t.TempDir(), "copy.db")
	write(t, copied, read(t, path))
	write(t, copied+"-journal", read(t, path+"-journal"))
	db, err := sql.Open("sqlite", copied)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	// The file's first page says that it has a log, so it has to be in the log too.
	for _, one := range []string{"PRAGMA journal_mode = WAL", "PRAGMA wal_autocheckpoint = 0", do, "PRAGMA user_version = 1"} {
		if _, err := db.Exec(one); err != nil {
			t.Fatalf("%s: %v", one, err)
		}
	}
	write(t, path+"-wal", read(t, copied+"-wal"))
}

// HalfMade is the same for a new database: path has nothing in it yet, and
// path-journal says so.
func HalfMade(t testing.TB, path string) {
	t.Helper()
	copied := filepath.Join(t.TempDir(), "copy.db")
	write(t, copied, nil)
	_, journal := duringAWrite(t, copied)
	write(t, path, nil)
	write(t, path+"-journal", journal)
}

// duringAWrite gives the file and its journal as they are while a write is part
// way into the file.
func duringAWrite(t testing.TB, path string, deletes ...string) (file, journal []byte) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	do := func(all ...string) {
		t.Helper()
		for _, one := range all {
			if _, err := db.Exec(one); err != nil {
				t.Fatalf("%s: %v", one, err)
			}
		}
	}
	const fill = "WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 24) INSERT INTO filler SELECT i, randomblob(3000) FROM n"
	do("PRAGMA journal_mode = DELETE")
	if len(deletes) > 0 { // pages to write over
		do("CREATE TABLE IF NOT EXISTS filler (i INTEGER PRIMARY KEY, b)", "DELETE FROM filler", fill)
	}
	// So few pages are kept in memory that the others go to the file at once.
	do("PRAGMA cache_size = 1", "PRAGMA cache_spill = 1", "BEGIN IMMEDIATE")
	do(deletes...)
	if len(deletes) > 0 {
		do("UPDATE filler SET b = randomblob(3000)")
	} else {
		do("CREATE TABLE filler (i INTEGER PRIMARY KEY, b)", fill)
	}
	file, journal = read(t, path), read(t, path+"-journal")
	do("ROLLBACK")
	if !bytes.HasPrefix(journal, journalStart) || len(deletes) > 0 && binary.BigEndian.Uint32(journal[8:]) == 0 {
		t.Fatal("the journal was not in use yet")
	}
	return file, journal
}

// whole: SQLite finds nothing wrong with a file, and it still has its forms.
func whole(t testing.TB, path string) bool {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var state string
	var forms int
	return db.QueryRow("PRAGMA integrity_check").Scan(&state) == nil && state == "ok" &&
		db.QueryRow("SELECT count(*) FROM forms").Scan(&forms) == nil && forms > 0
}

func read(t testing.TB, path string) []byte {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return content
}

func write(t testing.TB, path string, content []byte) {
	t.Helper()
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
}
