package backup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/sqlfile"
)

// Import replaces the live database with an uploaded one. It ends with the
// upload in service, with the previous database back in service and every write
// it took, or with ErrUnavailable.
//
// A database is up to four files: FILE, FILE-journal, FILE-wal and FILE-shm.
// SQLite plays a journal or a log into whatever file has the name it is beside,
// so they move together, and the upload is put in WAL mode while it is staged,
// so that no journal is made under FILE for it. FILE.rollback, with its own
// journal, log and shared memory, is the previous database set aside.
//
// The steps, and what a start finds after a kill behind each. "Refuses" names
// what to move where.
//
//  1. The upload is made ready, the log written into FILE, and FILE held open:
//     nothing moved.
//  2. FILE is set aside: refuses; FILE.rollback goes back, and the journal or
//     log still beside FILE stays.
//  3. Its journal, log and shared memory are set aside, in that order: refuses;
//     all of them go back.
//  4. The upload becomes FILE: opens the restored file, warns of what is aside.
//  5. It is opened. The journal, log, shared memory and file set aside are
//     removed, in that order: opens the restored file, and warns while one is
//     left.
//
// Undone after step 3 or 4, so that nothing of one database meets the other:
//
//	a. The restored journal, log, shared memory and file are removed, in that
//	   order: as after step 4, and once the file is gone, as after step 3. Killed
//	   between a journal and its file, a start opens a file with half a write in
//	   it and warns of the one set aside.
//	b. The old journal, log and shared memory come back: refuses; FILE.rollback
//	   goes back and what has come back stays.
//	c. The old file comes back: everything is as it was.
//
// A write that lands after step 1 is in the journal or log alone, which is why
// they are set aside with the file and never removed before the restore stands.
//
// Step 1 is made while the restore has the turn to write. A write that waited for
// it is refused by the store when its turn comes, and so is one that comes after
// the store's connections were closed: neither goes into the file that is set
// aside and is said to be stored.
func Import(s Store, uploadedPath, dbPath string) error {
	importMu.Lock()
	defer importMu.Unlock()

	// Through rejected, not a bare wrap: each of these reads or rewrites the
	// staged file, so a flaky volume or a memory-capped container fails it for
	// reasons the upload had nothing to do with.
	if err := ready(uploadedPath); err != nil {
		return rejected(err)
	}
	if err := nothingLeft(dbPath); err != nil {
		return err
	}
	// Held until the swap is done. SQLite removes a log, by name, when the last
	// connection to its file closes. A command that closed during the swap would
	// remove the restored database's log; while this connection is open, none is
	// the last one. It is not a claim on the file, so it keeps nobody out.
	held, err := holdOpen(dbPath)
	if err != nil {
		return fmt.Errorf("%w: %w: cannot hold the current database while it is "+
			"set aside: %w", ErrRejected, ErrNotAttempted, err)
	}
	release := func() {
		if held != nil {
			if err := held.Close(); err != nil {
				log.Printf("import: warning: close the database that was set aside: %v", err)
			}
		}
	}
	defer release()

	// Before the pool is closed: the restore's turn to write.
	if err := takeTurn(s.DB(), held); err != nil {
		return err
	}

	// Close before any filesystem operation so no write races the rename.
	if err := s.DB().Close(); err != nil {
		log.Printf("import: warning: close old db: %v", err)
	}
	return swap(s, uploadedPath, dbPath, release)
}

// ready makes the staged upload the file that will be in service, and refuses one
// that cannot be.
//
// It is stripped again on the way in, not only on the way out. Export is the
// wrong place for that to live alone: a snapshot taken before it existed still
// carries credentials, and operations.md explicitly tells people they can drop in
// a raw copy of the database file. Either would walk a revoked token or a
// logged-out session straight back into a live instance.
//
// Stripping is the one step that can fail either way. The file can be what stops
// it — a trigger on api_tokens, a schema that will not leave WAL mode. The
// machine can be too: the VACUUM writes a second copy of the whole database,
// which is the most space-hungry moment in a restore.
func ready(uploadedPath string) error {
	if err := Validate(uploadedPath); err != nil {
		return err
	}
	if err := stripCredentials(uploadedPath); err != nil {
		return err
	}
	return toWAL(uploadedPath)
}

// toWAL puts the upload in WAL mode while it still has its own name, so that who
// first opens it under the live one has no reason to make a journal there.
func toWAL(path string) error {
	db, err := sql.Open("sqlite", existing(path, ""))
	if err != nil {
		return fmt.Errorf("preparing %s: %w", path, err)
	}
	var mode string
	err = db.QueryRow("PRAGMA journal_mode=WAL").Scan(&mode)
	if err = errors.Join(err, db.Close()); err != nil {
		return fmt.Errorf("preparing %s: %w", path, err)
	}
	// SQLite answers with the mode it ended up in, and reports no failure when
	// closing could not write the log into the file.
	beside, err := sqlfile.LookOnDisk(path)
	if err != nil {
		return fmt.Errorf("preparing %s: %w", path, err)
	}
	if !strings.EqualFold(mode, "wal") || len(beside.Logs) > 0 {
		return fmt.Errorf("preparing %s: it is in %q journal mode, with %d files beside it", path, mode, len(beside.Logs))
	}
	return nil
}

// nothingLeft refuses the restore while anything is left of one that did not
// finish. Setting aside is a rename, which overwrites its destination, so the
// next restore would silently destroy what may be the only copy of the messages.
// config.ResolveDBPath refuses a start that would hide it; this holds for
// whatever still got a database there.
func nothingLeft(dbPath string) error {
	beside, err := sqlfile.LookOnDisk(dbPath)
	if err != nil {
		return fmt.Errorf("%w: %w: cannot check what a restore may have left: %w",
			ErrRejected, ErrNotAttempted, err)
	}
	if len(beside.Left) == 0 {
		return nil
	}
	return fmt.Errorf("%w: %w: a restore did not finish, and what it set aside is still there: %s. "+
		"Your messages may be in it. To restore again, %s",
		ErrRejected, ErrNotAttempted, sqlfile.List(beside.Left), sqlfile.Away(beside.Left))
}

// takeTurn waits for the turn to write, which there is when no write is
// unfinished, and with it writes the log into the database, so that what is set
// aside is whole. Then everything that is waiting to be written is dropped, so
// that none of it goes into that file behind the restore and is said to be
// stored. With turnWait over, or no write of its own possible, it refuses the
// restore while nothing has moved. held is nil with no database at the path,
// which the swap says by itself.
func takeTurn(db, held *sql.DB) (err error) {
	if held == nil {
		return nil
	}
	refused := func(err error) error {
		return fmt.Errorf("%w: %w: %w", ErrRejected, ErrNotAttempted, err)
	}
	ctx, deadline := context.Background(), time.Now().Add(turnWait)
	turn, err := held.Conn(ctx)
	if err != nil {
		return refused(err)
	}
	// Closing only gives the connection back to held, which keeps its hold.
	defer func() { err = errors.Join(err, turn.Close()) }()
	if _, err := turn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return refused(fmt.Errorf("the current database is still being written: %w", err))
	}
	defer func() {
		if _, rolled := turn.ExecContext(ctx, "ROLLBACK"); rolled != nil {
			err = errors.Join(err, refused(rolled))
		}
	}()

	pooled, err := db.Conn(ctx)
	if err != nil {
		return refused(err)
	}
	defer func() { err = errors.Join(err, pooled.Close()) }()
	if err := flush(ctx, pooled, deadline); err != nil {
		return refused(err)
	}
	return pooled.Raw(func(conn any) error {
		if waiting, ok := conn.(interface{ DropWaiting() }); ok {
			waiting.DropWaiting()
		}
		return nil
	})
}

// flush writes the whole write-ahead log into the database file, waiting until
// deadline for those who read an older state of it.
//
// The result row is what has to be checked, not the error. wal_checkpoint does
// not report contention as a failure: a reader holding a snapshot returns
// (busy=0, log=53, checkpointed=52) with a nil error, so an Exec-and-check-err
// guard passes in precisely the case it exists to catch. One concurrent admin
// request is enough to produce it. PASSIVE, because every other kind wants the
// turn to write, which the restore has on another connection.
func flush(ctx context.Context, conn *sql.Conn, deadline time.Time) error {
	for {
		var busy, walFrames, flushed sql.NullInt64
		if err := conn.QueryRowContext(ctx, "PRAGMA wal_checkpoint(PASSIVE)").
			Scan(&busy, &walFrames, &flushed); err != nil {
			return fmt.Errorf("cannot flush the current database to disk, so it "+
				"cannot be safely set aside: %w", err)
		}
		// A database not in WAL mode reports -1 for both counts: nothing to flush.
		if walFrames.Int64 <= 0 || flushed.Int64 >= walFrames.Int64 {
			return nil
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("%d of %d write-ahead frames could not be written "+
				"to the database file, most likely because another request is holding a "+
				"read snapshot; retry the restore", walFrames.Int64-flushed.Int64, walFrames.Int64)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// fileFirst is the order in which a database is set aside: the data file first,
// so that nothing new finds it. In every other step it goes last, so that no log
// is left beside a missing file.
func fileFirst() []string {
	files := sqlfile.Files()
	last := len(files) - 1
	return append(files[last:], files[:last]...)
}

// move gives the files of the database at from the names of the one at to. A
// journal, log or shared memory that is not there is passed over; a data file is
// not.
func move(from, to string, order []string) error {
	for _, part := range order {
		err := rename(from+part, to+part)
		if err != nil && (part == "" || !errors.Is(err, fs.ErrNotExist)) {
			return err
		}
	}
	return nil
}

// drop removes what there is of the database at path, and stops at the first file
// that stays.
func drop(path string) error {
	for _, part := range sqlfile.Files() {
		if err := remove(path + part); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// swap sets the previous database aside, puts the upload in its place and opens
// it, and undoes that when one of them fails.
func swap(s Store, uploadedPath, dbPath string, release func()) error {
	aside := dbPath + rollbackSuffix
	if err := move(dbPath, aside, fileFirst()); err != nil {
		return rollBack(s, dbPath, false, release, fmt.Errorf("cannot set the current database aside: %w", err))
	}
	// Same filesystem by construction — the handler writes the upload beside the
	// database precisely so this cannot fail with EXDEV.
	if err := rename(uploadedPath, dbPath); err != nil {
		return rollBack(s, dbPath, false, release, fmt.Errorf("the uploaded database could not be put into place: %w", err))
	}
	if err := s.Reopen(dbPath); err != nil {
		return rollBack(s, dbPath, true, release, fmt.Errorf("the restored database could not be opened: %w", err))
	}
	// Only now is the previous database genuinely disposable. Left behind it is a
	// full second copy of the database sitting next to the live one, doubling
	// disk use on every restore.
	if err := drop(aside); err != nil {
		log.Printf("import: warning: could not remove the previous database %s: %v", aside, err)
	}
	return nil
}

// restartIsSafe is what every message of a restore that left no database says: a
// start refuses where something is missing, and makes nothing.
const restartIsSafe = "A restart is safe: if something is missing, it stops and says what to do"

// rollBack puts the previous database back and returns the right sentinel.
// swapped says that the upload has taken the database's name.
//
// Not named recover — that is a builtin, and shadowing it inside a package that
// may one day want a deferred recover is a trap for the next reader.
func rollBack(s Store, dbPath string, swapped bool, release func(), cause error) error {
	aside := dbPath + rollbackSuffix
	if swapped {
		if err := drop(dbPath); err != nil {
			return stranded(dbPath, true, cause, err)
		}
	}
	if _, err := os.Lstat(aside); err == nil {
		if err := move(aside, dbPath, sqlfile.Files()); err != nil {
			return stranded(dbPath, false, cause, err)
		}
	}
	// Before the database is opened again, so that nothing of the swap is left in
	// the way of it.
	release()

	// Reopen never makes a file, so it would fail on a missing one by itself.
	// Looking first gives a message that says so.
	if _, err := os.Stat(dbPath); err != nil {
		return fmt.Errorf("%w: restore failed (%w) and there is no database at %s: %w. "+
			restartIsSafe, ErrUnavailable, cause, dbPath, err)
	}
	if err := s.Reopen(dbPath); err != nil {
		return fmt.Errorf("%w: restore failed (%w) and the previous database "+
			"could not be reopened: %w. "+restartIsSafe, ErrUnavailable, cause, err)
	}
	return fmt.Errorf("%w: %w", ErrRolledBack, cause)
}

// stranded is the error of a restore that can neither be finished nor undone, and
// says from what is there how to have the previous database again. restored says
// that the uploaded database could not be removed.
func stranded(dbPath string, restored bool, cause, reason error) error {
	said := fmt.Errorf("%w: restore failed (%w) and the previous database could not be moved back: %w. "+
		restartIsSafe, ErrUnavailable, cause, reason)
	beside, err := sqlfile.LookOnDisk(dbPath)
	if err != nil || beside.Parked == "" {
		return errors.Join(said, err)
	}
	parked := append([]string{beside.Parked}, beside.ParkedLogs...)
	var do, leave string
	if restored {
		do, leave = sqlfile.Return(parked, nil, false)
		do = sqlfile.Away(append(beside.Logs, dbPath)) + " and then " + do
	} else {
		do, leave = sqlfile.Return(parked, beside.Logs, false)
	}
	return fmt.Errorf("%w. To have the previous database back, stop the server, then %s.%s", said, do, leave)
}
