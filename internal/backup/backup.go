package backup

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/barancezayirli/formward/internal/sqlfile"
	_ "modernc.org/sqlite"
)

// credentialTables are the tables a snapshot is stripped of before it leaves
// the instance.
//
// api_tokens holds long-lived MCP credentials. They were in every snapshot
// until it was noticed that restoring one *resurrects tokens revoked since it
// was taken* — and revocation is a security action, so a restore silently
// undoing it is the wrong direction to fail in, the more so because whoever was
// revoked may still be holding the string. A backup is also a file that gets
// copied to laptops and object stores, and it had no business carrying
// credential material it does not need.
//
// sessions are here for the same reason, and were left out of the first version
// of this on reasoning that did not survive being tested. The claim was that
// dropping them would sign every operator out of a restored instance. Both
// halves were wrong: a restore signs out whoever performs it regardless, since
// their session postdates the snapshot, and keeping them brings back sessions
// that were deliberately destroyed — a logout, a password change, the cascade
// from a deleted user. internal/handler/auth.go calls that last one a guarantee
// the product makes, and a restore was quietly breaking it.
//
// The cost is real and documented: a restore no longer brings live tokens back
// either, so they are re-minted after a recovery, and everyone signs in again.
// Clients and people visibly stopping is the better failure than a revoked
// credential quietly working again.
//
// The OAuth tables follow the same rule. Codes and refresh tokens are bearer
// secrets; a grant is what lets a refresh token mint access, so restoring one
// would revive a connection the operator disconnected; and a client without its
// grants is only an unapproved registration. A restore disconnects every OAuth
// client, which signs in again.
//
// TestEverySchemaTableIsClassified fails on a table that is in neither this
// list nor the test's list of data tables, so a new credential table cannot be
// forgotten here silently.
var credentialTables = []string{
	"api_tokens", "sessions",
	"oauth_clients", "oauth_auth_codes", "oauth_grants", "oauth_refresh_tokens",
}

// Export creates a snapshot of the DB using VACUUM INTO, with the credential
// tables emptied.
// Returns the path to the temp file. Caller must Discard it.
func Export(db *sql.DB) (string, error) {
	removeOldSnapshots()
	// In a folder that is its owner's alone: until the credentials are out, and
	// while every message is in it, nobody else may read it.
	dir, err := os.MkdirTemp("", "formward-backup-*")
	if err != nil {
		return "", fmt.Errorf("export: create temp folder: %w", err)
	}
	tmpPath := filepath.Join(dir, "snapshot.db")

	_, err = db.Exec("VACUUM INTO ?", tmpPath)
	if err != nil {
		Discard(tmpPath)
		return "", fmt.Errorf("export: vacuum into: %w", err)
	}

	// Stripped from the copy rather than excluded from the VACUUM, because
	// VACUUM INTO takes the whole database or nothing. The live one is never
	// touched: an operator taking a backup must not thereby revoke their own
	// tokens.
	if err := stripCredentials(tmpPath); err != nil {
		Discard(tmpPath)
		return "", err
	}
	return tmpPath, nil
}

// snapshotFolder is what Export calls the folder it makes a snapshot in.
var snapshotFolder = regexp.MustCompile(`^formward-backup-[0-9]+$`)

// removeOldSnapshots removes the snapshots that backups which were killed left in
// the temporary folder: every message is in one. What cannot be removed is said,
// and does not stop the backup.
func removeOldSnapshots() {
	failed, err := RemoveOld(os.TempDir(), snapshotFolder, fs.ModeDir)
	for _, err := range append(failed, err) {
		if err != nil {
			log.Printf("export: could not remove an old snapshot: %v", err)
		}
	}
}

// RemoveOld removes from dir what a stopped backup left there more than a day
// ago: the entries of this kind, 0 for a file or fs.ModeDir, whose name matches.
// What is younger may still be written. failed says what stayed, err that dir
// could not be read.
func RemoveOld(dir string, name *regexp.Regexp, kind fs.FileMode) (failed []error, err error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.Type() != kind || !name.MatchString(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err == nil && time.Since(info.ModTime()) < 24*time.Hour {
			continue
		}
		if err == nil {
			path := filepath.Join(dir, entry.Name())
			if kind == fs.ModeDir {
				err = os.RemoveAll(path)
			} else {
				err = os.Remove(path)
			}
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			failed = append(failed, err)
		}
	}
	return failed, nil
}

// Discard removes a snapshot Export made, with the folder it was made in.
func Discard(path string) {
	if err := os.RemoveAll(filepath.Dir(path)); err != nil {
		log.Printf("export: could not remove the snapshot %s: %v", path, err)
	}
}

// existing is the address of a database that must be there: opening one that is
// gone is an error, and makes nothing.
func existing(path, options string) string {
	return sqlfile.Address(path, "mode=rw"+options)
}

// stripCredentials empties the credential tables in a snapshot and rewrites the
// file so the rows are gone rather than merely unlinked.
//
// The VACUUM is the load-bearing half. SQLite frees a deleted row's page
// instead of rewriting it, so without it the digests stay in the file and a
// grep finds them — this function would have looked like it worked while
// shipping exactly what it was written to remove. Pinned by
// TestDeleteAloneLeavesTheBytesInTheFile.
func stripCredentials(path string) (err error) {
	db, openErr := sql.Open("sqlite", existing(path, ""))
	if openErr != nil {
		return fmt.Errorf("stripping credentials: open %s: %w", path, openErr)
	}
	defer func() {
		if closeErr := db.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("stripping credentials: closing %s: %w", path, closeErr)
		}
	}()

	// Out of WAL mode before anything is written.
	//
	// An uploaded file may be a raw copy of a live database, and those are in
	// WAL mode — so the DELETE and the VACUUM would live in a sidecar until
	// Close checkpointed them into the main file, which is the only file Import
	// renames into place. Relying on that was the first version of this, and
	// SQLite does not report a failed checkpoint as an error: Close returns nil
	// and the unstripped main file gets renamed, a restore reporting success
	// while resurrecting every revoked token and logged-out session. Import's
	// own wal_checkpoint handling records the same lesson one screen below.
	//
	// Switching the journal mode removes the failure instead of detecting it.
	// There is then no sidecar to checkpoint, nothing can be left outside the
	// file that is renamed, and no -wal is left beside a staged upload. It
	// lasts only for the strip: the store opens with journal_mode(WAL), so a
	// restored database is back in WAL on the next open.
	//
	// The result row is what has to be checked, not the error: PRAGMA
	// journal_mode answers with the mode it ended up in, so a switch that did
	// not happen is reported in the row rather than as a failure.
	//
	// Every way this has been made to fail — a reader holding a snapshot, a
	// writer holding the file, an exclusive lock, an open transaction, a
	// read-only file — came back as a coded error caught just below, and the
	// silent case has not been reproduced with this driver. The guard stays
	// because the PRAGMA's contract allows it and the cost of being wrong is a
	// restore that reports success while resurrecting every credential it was
	// supposed to remove. Unproven, though, not proven safe.
	var mode string
	if err := db.QueryRow("PRAGMA journal_mode=DELETE").Scan(&mode); err != nil {
		return fmt.Errorf("stripping credentials: taking %s out of WAL mode: %w", path, err)
	}
	if !strings.EqualFold(mode, "delete") {
		// No result code, because there was no error to carry one. So machineFault
		// cannot sort it and it defaults to the file, as Validate's own codeless
		// refusals do. Saying "not your file" on a guess is the claim that sends
		// an operator hunting something that is not there.
		return fmt.Errorf("stripping credentials: %s is still in %q journal mode, so the "+
			"cleared rows would not be written to the file that gets restored", path, mode)
	}

	for _, table := range credentialTables {
		// Skipped when absent rather than failing.
		//
		// A database from before these tables existed is exactly the file this
		// is here to clean, and an unguarded DELETE against it refuses the whole
		// restore — closing the recovery path for every older backup and for the
		// raw database copy operations.md invites. The names are this package's
		// own constants, never input.
		// NOCASE, because the DELETE below resolves table names
		// case-insensitively while sqlite_master compares with BINARY. A schema
		// declaring API_Tokens was read as absent and left intact.
		var present string
		switch err := db.QueryRow(
			"SELECT name FROM sqlite_master WHERE type='table' AND name = ? COLLATE NOCASE", table,
		).Scan(&present); {
		case errors.Is(err, sql.ErrNoRows):
			continue
		case err != nil:
			return fmt.Errorf("stripping credentials: looking for %s: %w", table, err)
		}
		// The name as the schema spells it, not as this package spells it.
		if _, err := db.Exec("DELETE FROM " + present); err != nil {
			return fmt.Errorf("stripping credentials: clearing %s: %w", present, err)
		}
	}
	if _, err := db.Exec("VACUUM"); err != nil {
		return fmt.Errorf("stripping credentials: rewriting %s: %w", path, err)
	}
	return nil
}

// rejected wraps a refusal that came before the live database was touched, and
// adds ErrNotAttempted where SQLite says the failure was not the upload's.
//
// One function for every step that still reads the staged file, so the two
// cannot drift into disagreeing about the same error.
func rejected(err error) error {
	if machineFault(err) {
		return fmt.Errorf("%w: %w: %w", ErrRejected, ErrNotAttempted, err)
	}
	return fmt.Errorf("%w: %w", ErrRejected, err)
}

// machineFault reports whether an error is the machine's rather than the
// uploaded file's, by the result code SQLite itself assigned it.
//
// Unrecognised is the file's, and so is an error carrying no code at all. The
// caller uses this to decide whether to tell an operator their file is fine,
// which is a claim, and a claim nobody has established is not one to make — the
// same direction the zero value takes everywhere else here. Getting it wrong in
// this direction costs a re-upload; wrong in the other sends someone hunting a
// server problem that does not exist.
func machineFault(err error) bool {
	// The driver's error type, declared here rather than imported, so this does
	// not turn a blank driver import into a real dependency.
	var coded interface{ Code() int }
	if !errors.As(err, &coded) {
		return false
	}
	// SQLite's primary result code; the high bits are the extended reason, which
	// only ever refines one of these.
	switch coded.Code() & 0xff {
	case 5, // SQLITE_BUSY: something else holds the file
		6,  // SQLITE_LOCKED
		7,  // SQLITE_NOMEM
		8,  // SQLITE_READONLY: the staging directory, which Formward chose
		10, // SQLITE_IOERR
		13, // SQLITE_FULL: no room for the VACUUM's second copy
		14: // SQLITE_CANTOPEN
		return true
	}
	return false
}

// turnWait is how long a restore waits for its turn: far less than a writer of
// the store does, so that visitors do not wait behind a restore for longer.
const turnWait = 5 * time.Second

// holdOpen opens the database and reads from it once, which is when SQLite
// takes the shared lock it keeps until the connection closes. With no database
// at path there is nothing to hold, and nil is returned: the swap fails on that
// by itself and says so.
func holdOpen(path string) (*sql.DB, error) {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil, nil
	}
	db, err := sql.Open("sqlite", existing(path, fmt.Sprintf("&_pragma=busy_timeout(%d)", turnWait.Milliseconds())))
	if err != nil {
		return nil, err
	}
	var version int
	if err := db.QueryRow("PRAGMA schema_version").Scan(&version); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return db, nil
}

// Validate checks that a file is a valid Formward SQLite database.
func Validate(path string) error {
	db, err := sql.Open("sqlite", existing(path, ""))
	if err != nil {
		return fmt.Errorf("validate: open: %w", err)
	}
	defer db.Close()

	// Integrity check
	var result string
	if err := db.QueryRow("PRAGMA integrity_check").Scan(&result); err != nil {
		return fmt.Errorf("validate: integrity check: %w", err)
	}
	if result != "ok" {
		return fmt.Errorf("validate: integrity check failed: %s", result)
	}

	return requireTables(db, "users", "forms", "submissions")
}

// rowQueryer is the part of *sql.DB that requireTables uses.
type rowQueryer interface {
	QueryRow(query string, args ...any) *sql.Row
}

// requireTables refuses a schema that does not declare every one of tables, and
// says which one it is missing.
//
// A schema it could not read is a different answer and gets a different error.
// Collapsing the two told an admin their backup was missing "users" when the
// read had simply failed, and sent them to re-export a file that was fine.
//
// NOCASE for the reason stripCredentials gives: every query that then uses
// these tables resolves their names case-insensitively, so a database declaring
// Users works and must not be refused as missing it.
func requireTables(db rowQueryer, tables ...string) error {
	for _, table := range tables {
		var name string
		switch err := db.QueryRow(
			"SELECT name FROM sqlite_master WHERE type='table' AND name = ? COLLATE NOCASE", table,
		).Scan(&name); {
		case errors.Is(err, sql.ErrNoRows):
			return fmt.Errorf("validate: missing required table %q", table)
		case err != nil:
			return fmt.Errorf("validate: looking for table %q: %w", table, err)
		}
	}
	return nil
}

// rollbackSuffix names the file the previous database is parked under while the
// replacement is proven to open. It lives beside the database deliberately: the
// rename that moves it must be on one filesystem to be atomic.
const rollbackSuffix = RollbackSuffix

// RollbackSuffix is what a restore adds to the database's name for the copy it
// sets aside.
const RollbackSuffix = sqlfile.Aside

// The three outcomes of a restore, which need three different responses and used
// to be one error value.
//
// Callers must be able to tell "your file was refused and nothing changed" from
// "the restore failed but your database is still serving" from "there is no
// working database now". The handler used to print "the uploaded file may be
// invalid or corrupted" for all three — wrong for two of them, since the file
// had already passed Validate, and it sends the operator to re-export and
// re-upload against a process that can no longer answer.
var (
	// ErrRejected: refused before the live database was touched.
	ErrRejected = errors.New("backup: restore rejected")
	// ErrNotAttempted: refused, and not because of the uploaded file — this
	// instance was not in a state to accept it. A leftover parked database, a
	// write-ahead log another request is pinning, a disk that would not take the
	// write.
	//
	// Passing Validate is not the line, and neither is reaching it. Both it and
	// stripCredentials read the staged upload, so both fail either way, and both
	// are sorted by machineFault through rejected. This sentinel claims the
	// operator's file is fine, so it belongs only where that is known.
	//
	// Wrapped alongside ErrRejected rather than instead of it, because the
	// guarantee an operator needs first — nothing was touched, your database is
	// as it was — is the same one, and a caller asking only that must not have to
	// learn a second name for it. This says whose fault it was, which is what
	// decides whether re-exporting the file could possibly help. It could not:
	// telling them it was rejected sends them to redo the one thing that was
	// already fine.
	ErrNotAttempted = errors.New("backup: restore not attempted")
	// ErrRolledBack: the swap failed and the previous database is back in service.
	ErrRolledBack = errors.New("backup: restore rolled back")
	// ErrUnavailable: the swap failed and so did the recovery. The process has no
	// working database and only a restart will fix it.
	ErrUnavailable = errors.New("backup: database unavailable")
)

// StagedUploadPattern matches the temp files the handler stages beside the
// database while a restore is in flight.
const StagedUploadPattern = "formward-import-*.db"

// earlierStagedUploadPattern is what versions before the new name called them. A
// process stopped during a restore may have left one for the next version.
const earlierStagedUploadPattern = "dsforms-import-*.db"

// The sweep takes every file of a staged upload. A raw copy of a live database arrives in WAL mode, so opening it to clear the
// credential tables creates these. Without them in the sweep, a crash mid-strip
// leaks a file up to the size of the database, forever, on the volume the sweep
// exists to keep from filling.
// SweepStagedUploads removes leftover restore uploads from dir.
//
// The upload is staged next to the database so the final rename cannot cross a
// filesystem. The cost is that a process killed between staging and the swap
// leaves the file there — up to the upload limit, on the data volume, with
// nothing to clean it up. Several interrupted restores quietly fill the disk
// that the database needs.
//
// Called at startup, where "in flight" cannot be true: nothing has begun a
// restore yet, so every match is certainly stale. Doing it on a timer instead
// would have to distinguish a live staging file from an abandoned one.
//
// Returns the number removed. A failure to remove one is not fatal — a leftover
// file wastes space, and refusing to boot over it would be the worse trade.
func SweepStagedUploads(dir string) (int, error) {
	var matches []string
	for _, pattern := range []string{StagedUploadPattern, earlierStagedUploadPattern} {
		for _, ending := range sqlfile.Files() {
			found, err := filepath.Glob(filepath.Join(dir, pattern+ending))
			if err != nil {
				return 0, fmt.Errorf("sweep staged uploads: %w", err)
			}
			matches = append(matches, found...)
		}
	}
	var removed int
	for _, m := range matches {
		if err := os.Remove(m); err != nil {
			log.Printf("sweep staged uploads: %s: %v", m, err)
			continue
		}
		removed++
	}
	return removed, nil
}

// Store is what Import needs to swap the database file underneath a running
// process: the handle to close, the way to open the replacement, and the way to
// bring the upload up to date before it takes the data's name.
//
// Declared here rather than taking *store.Store because those methods are the
// whole dependency. Naming them drops store from this package's non-test
// build entirely — only the tests still import it, since swapping a database
// needs a real one — and the set is small enough to read as what it is, which
// matters when the operation is "replace the database".
type Store interface {
	Live
	BringUpToDate(path string) error
}

// Live is the database in service.
type Live interface {
	DB() *sql.DB
	Reopen(path string) error
}

// importMu serializes restores.
//
// Two overlapping Imports both close the live handle and then contend for one
// fixed park path: the second can rename the first's parked database away, or
// swap its upload into place between the first's swap and reopen. Every outcome
// is some interleaving of two half-finished swaps over one file.
//
// Admin-only, so the reach is small, but it costs a mutex to remove entirely and
// there is no sensible concurrent behaviour to preserve — a second restore while
// the first is mid-swap should wait, not race.
var importMu sync.Mutex

// rename and remove are variables only for the tests, which look at the folder as
// it is after each of them: that is what a restore leaves that is killed there.
// Every file a restore moves or removes goes through them.
var rename, remove = os.Rename, os.Remove
