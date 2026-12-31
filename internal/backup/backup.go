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
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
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

// serviceTables are the further tables of the main database of the hosted service that a
// copy of it is stripped of: each holds, or stands for, something that lets somebody in or
// does something for them. Every table of that database is in a list of the tests, so a new
// one that is in neither is noticed. The rows of a purchase that is looked for are not kept in
// a copy: it is looked for an hour at most, and out of a copy what Stripe has is asked anew.
var serviceTables = []string{"email_links", "invites", "oauth_looks", "notice_addresses", "stripe_news", "checkouts", "changes", "watched_purchases",
	// The agents of whoever runs the service: each signs in again after a restore, as every app does.
	"owner_tokens", "owner_clients", "owner_auth_codes", "owner_grants", "owner_refresh_tokens", "owner_looks",
	// A deletion that waits for a person's yes does not come back with a copy: the agent asks again. The emails of
	// one that was done do, as all mail that is still to be sent.
	"deletions_asked"}

// keptRows are those of serviceTables whose rows stay, without the link that works: the
// yes of an address is kept, and no copy can say one. So is its end_key, the key of the link that
// ends its emails, which works on: whoever reads a copy can end emails on the live service.
var keptRows = map[string]string{"notice_addresses": "link_hash = NULL, until = NULL, sent_hash = NULL",
	// What was chosen of a plan is done after a restore too, without the page of the bank.
	"changes": "page = ''"}

// CopyTo is a copy of the database of an organization in the file path, which is not there
// yet, stripped like a snapshot, and one that the account which runs the program reads,
// and no other. The database may be in use. on is the disk, where it is not as the system has
// it; a copy that it has no room for is not begun (OutOfRoom). One that fails takes away what
// stands at path and beside it, so also a journal or log that somebody else has beside the
// free name: a copy goes to a folder or a name of one's own.
func CopyTo(db *sql.DB, path string, on ...Disk) error { return copyTo(db, path, on) }

// CopyServiceTo is CopyTo for the main database of the hosted service.
func CopyServiceTo(db *sql.DB, path string, on ...Disk) error {
	return copyTo(db, path, on, serviceTables...)
}

// MarkCopied notes in a copy that CopyServiceTo made at a moment that what was chosen of a plan
// comes from a copy, so that it isn't taken blindly where the copy is put back.
func MarkCopied(path string, at time.Time) error {
	return rewrite(path, func(copied *sql.DB) error {
		if _, err := copied.Exec("UPDATE changes SET copied_at = ?", at.UnixNano()); err != nil {
			return fmt.Errorf("note when the copy was made: %w", err)
		}
		return nil
	})
}

func copyTo(db *sql.DB, path string, on []Disk, also ...string) error {
	// VACUUM INTO takes an empty file, which keeps its rights.
	// A name that is taken is refused here: what follows removes what is at the name.
	if err := dbconn.CreatePrivateNew(path); err != nil {
		return err
	}
	// A copy that fails leaves nothing: on a full disk SQLite leaves its journal too.
	if err := snapshot(db, path, on, also...); err != nil {
		return errors.Join(err, sqlfile.Remove(path))
	}
	return nil
}

// snapshot writes the content of db into path, without what lets somebody in.
func snapshot(db *sql.DB, path string, on []Disk, also ...string) error {
	release, err := room(db, path, on)
	if err != nil {
		return fmt.Errorf("export: %w", err)
	}
	defer release()
	if _, err := db.Exec("VACUUM INTO ?", path); err != nil {
		return fmt.Errorf("export: vacuum into: %w", err)
	}
	// Stripped from the copy rather than excluded from the VACUUM, because
	// VACUUM INTO takes the whole database or nothing. The live one is never
	// touched: an operator taking a backup must not thereby revoke their own
	// tokens.
	return stripCredentials(path, also...)
}

// Export creates a snapshot of the DB using VACUUM INTO, with the credential
// tables emptied.
// Returns the path to the temp file. Caller must Discard it. on is as for CopyTo, of the
// temporary folder.
func Export(db *sql.DB, on ...Disk) (string, error) {
	removeOldSnapshots()
	// In a folder that is its owner's alone: until the credentials are out, and
	// while every message is in it, nobody else may read it.
	dir, err := os.MkdirTemp("", "formward-backup-*")
	if err != nil {
		return "", fmt.Errorf("export: create temp folder: %w", err)
	}
	tmpPath := filepath.Join(dir, "snapshot.db")

	if err := snapshot(db, tmpPath, on); err != nil {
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

// Abandoned is how long after it was last written what is in the computer's temporary folder
// is taken for left there: nobody can know whether a program is still at work on it.
const Abandoned = 24 * time.Hour

// RemoveOld removes from dir what a stopped backup left there more than a day
// ago: the entries of this kind, 0 for a file or fs.ModeDir, whose name matches.
// What is younger may still be written. failed says what stayed, err that dir
// could not be read.
func RemoveOld(dir string, name *regexp.Regexp, kind fs.FileMode) (failed []error, err error) {
	return RemoveOlder(dir, name, kind, Abandoned)
}

// RemoveOlder is RemoveOld for what was written to more than age ago, where the caller knows
// that nobody is at work on it.
func RemoveOlder(dir string, name *regexp.Regexp, kind fs.FileMode, age time.Duration) (failed []error, err error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.Type() != kind || !name.MatchString(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err == nil && time.Since(info.ModTime()) < age {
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
func stripCredentials(path string, also ...string) error {
	return rewrite(path, func(*sql.DB) error { return nil }, also...)
}

// rewrite is stripCredentials, with something to do before anything is written.
func rewrite(path string, first func(*sql.DB) error, also ...string) (err error) {
	db, openErr := sql.Open("sqlite", existing(path, ""))
	if openErr != nil {
		return fmt.Errorf("stripping credentials: open %s: %w", path, openErr)
	}
	defer func() {
		if closeErr := db.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("stripping credentials: closing %s: %w", path, closeErr)
		}
	}()
	// What first sets for the VACUUM holds for one connection.
	db.SetMaxOpenConns(1)
	if err := first(db); err != nil {
		return err
	}

	// Out of WAL mode before anything is written.
	//
	// An uploaded file may be a raw copy of a live database, and those are in
	// WAL mode — so the DELETE and the VACUUM would live in a sidecar until
	// Close checkpointed them into the main file, and SQLite does not report a
	// failed checkpoint as an error. A snapshot is handed over as that one file.
	// A VACUUM also cannot change the size of the pages in WAL mode.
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
	// snapshot that still holds every credential it was supposed to lose.
	// Unproven, though, not proven safe.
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
			"cleared rows would not be written to the file", path, mode)
	}

	if err := noUsageData(db); err != nil {
		return fmt.Errorf("stripping credentials: turning off the usage data: %w", err)
	}
	for _, table := range slices.Concat(credentialTables, also) {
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
		strip := "DELETE FROM " + present
		if set, ok := keptRows[table]; ok {
			strip = "UPDATE " + present + " SET " + set
		}
		if _, err := db.Exec(strip); err != nil {
			return fmt.Errorf("stripping credentials: clearing %s: %w", present, err)
		}
	}
	if _, err := db.Exec("VACUUM"); err != nil {
		return fmt.Errorf("stripping credentials: rewriting %s: %w", path, err)
	}
	return nil
}

// noUsageData takes out of a copy whether an install tells its usage data, and what it sent, so that a copy that is
// started on tells nothing until somebody turns it on there (internal/store keeps these among the settings).
func noUsageData(db *sql.DB) error {
	// A file of an older version has no settings, and one that is not sound may have them without their names.
	var has bool
	if err := db.QueryRow("SELECT EXISTS (SELECT 1 FROM pragma_table_info('settings') WHERE name = 'name' COLLATE NOCASE)").Scan(&has); err != nil || !has {
		return err
	}
	_, err := db.Exec("DELETE FROM settings WHERE name GLOB 'usage_data*'")
	return err
}

// rejected wraps a refusal that came before the live database was touched, and
// adds ErrNotAttempted where the failure was not the upload's: SQLite says so, it
// was of a database the program made for itself, or the file system failed, as
// where the staged upload is gone: nothing that is in a file does that.
//
// One function for every step that still reads the staged file, so the two
// cannot drift into disagreeing about the same error.
func rejected(err error) error {
	var file *fs.PathError
	if machineFault(err) || errors.Is(err, sqlfile.ErrOwnDatabase) || errors.As(err, &file) {
		return fmt.Errorf("%w: %w: %w", ErrRejected, ErrNotAttempted, err)
	}
	return fmt.Errorf("%w: %w", ErrRejected, err)
}

// OfTheMachine reports whether an error of a database is the computer's: a disk that is
// full or does not answer, not what is in the file.
func OfTheMachine(err error) bool {
	return machineFault(err) || errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EFBIG) || errors.Is(err, syscall.EDQUOT)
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
		15, // SQLITE_PROTOCOL: something else held its log for ten seconds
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

// ErrDamaged says that a database is one, and not a sound one.
var ErrDamaged = errors.New("integrity check failed")

// Validate checks that a file is a valid Formward SQLite database.
func Validate(path string) error { return validate(path, "users", "forms", "submissions") }

// ValidateWork is Validate for the database of an organization, which has nobody in it.
func ValidateWork(path string) error { return validate(path, "forms", "submissions") }

func validate(path string, tables ...string) error {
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
		return fmt.Errorf("validate: %w: %s", ErrDamaged, result)
	}

	return requireTables(db, tables...)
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

// The outcomes of a restore that did not work. Nothing has changed after any of them.
//
// Callers must be able to tell them apart: to say that a file is invalid when it
// is not sends the operator to export and upload again what was fine already.
var (
	// ErrRejected: refused, and the database is as it was. Every error of a
	// restore is one.
	ErrRejected = errors.New("backup: restore rejected")
	// ErrNotAttempted: refused, and not because of the uploaded file. Another
	// write that did not end, a disk that would not take the write.
	//
	// Passing Validate is not the line, and neither is reaching it. Every step on
	// the staged upload can fail either way, and is sorted by machineFault through
	// rejected. This sentinel claims the operator's file is fine, so it belongs
	// only where that is known.
	//
	// Wrapped alongside ErrRejected rather than instead of it, because the
	// guarantee an operator needs first — your database is as it was — is the
	// same one, and a caller asking only that must not have to learn a second
	// name for it.
	ErrNotAttempted = errors.New("backup: restore not attempted")
)

// StagedUploadPattern matches the temp files the handler stages beside the
// database while a restore is in flight.
const StagedUploadPattern = "formward-import-*.db"

// stagedUpload is what becomes of that pattern, and what SQLite keeps beside such
// a file: the program puts digits there and nothing else, so any other name is a
// person's. earlierStagedUpload is what versions before the new name called them.
// A process stopped during a restore may have left one for the next version.
var (
	stagedUpload        = withItsFiles(`formward-import-[0-9]+\.db`)
	earlierStagedUpload = withItsFiles(`dsforms-import-[0-9]+\.db`)
	// A file that was sent and put aside, such as that of a freebie (sqlfile.PutAside).
	asideUpload = regexp.MustCompile(`^formward-freebie-[0-9]+$`)
)

// withItsFiles matches a database's name and the names of the files beside it.
func withItsFiles(name string) *regexp.Regexp {
	endings := make([]string, 0, len(sqlfile.Files()))
	for _, ending := range sqlfile.Files() {
		endings = append(endings, regexp.QuoteMeta(ending))
	}
	return regexp.MustCompile("^" + name + "(" + strings.Join(endings, "|") + ")$")
}

// filesNamed lists what is in dir under one of these names, and nothing when there
// is no dir. Only the names are matched: the folder is named by whoever set the
// program up, and may hold what a pattern would read as more than itself.
func filesNamed(dir string, names ...*regexp.Regexp) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var found []string
	for _, entry := range entries {
		if slices.ContainsFunc(names, func(name *regexp.Regexp) bool { return name.MatchString(entry.Name()) }) {
			found = append(found, filepath.Join(dir, entry.Name()))
		}
	}
	return found, nil
}

// SweepStagedUploads removes leftover restore uploads from dir, each with what
// SQLite keeps beside a file while it is made ready.
//
// A process killed during a restore leaves them there — up to the upload limit,
// on the data volume, with nothing to clean it up. Several interrupted restores
// quietly fill the disk that the database needs.
//
// Called at startup, where "in flight" cannot be true: nothing has begun a
// restore yet, so every match is certainly stale. Doing it on a timer instead
// would have to distinguish a live staging file from an abandoned one.
//
// Returns the number removed. A failure to remove one is not fatal — a leftover
// file wastes space, and refusing to boot over it would be the worse trade.
func SweepStagedUploads(dir string) (int, error) {
	matches, err := filesNamed(dir, stagedUpload, earlierStagedUpload, asideUpload)
	if err != nil {
		return 0, fmt.Errorf("sweep staged uploads: %w", err)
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
