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
	"sync"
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
//  1. The upload is made ready and brought up to date, the log written into
//     FILE, FILE held open, and the turn to write taken on the upload:
//     nothing moved.
//  2. FILE is set aside: refuses; FILE.rollback goes back, and the journal or
//     log still beside FILE stays.
//  3. Its journal, log and shared memory are set aside, in that order: refuses;
//     all of them go back.
//  4. The upload's log and shared memory, then the upload, get FILE's names:
//     until the upload has its name as after step 3, then opens the restored
//     file, warns of what is aside.
//  5. It is opened. The journal, log, file and shared memory set aside are
//     removed, in that order: opens the restored file, and warns until the
//     file set aside is gone.
//
// Undone after step 3 or 4, so that nothing of one database meets the other:
//
//	a. The restored journal, log, file and shared memory are removed, in that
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
// The restore takes the turn to write on FILE before step 1, so that no write is
// unfinished when it begins, and on the upload before anything moves. The second
// lock is in the upload's shared memory and goes with it to FILE's names. Both
// are kept until the database set aside is removed, or, when it is undone, until
// its files are back. So who opens the restored file waits, and is stored if the
// file stays; and whose file is gone when its turn comes is refused by the store.
func Import(s Store, uploadedPath, dbPath string) error {
	importMu.Lock()
	defer importMu.Unlock()

	// Through rejected, not a bare wrap: each of these reads or rewrites the
	// staged file, so a flaky volume or a memory-capped container fails it for
	// reasons the upload had nothing to do with.
	if err := ready(s, uploadedPath); err != nil {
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
	giveBack, err := takeTurn(s.DB(), held)
	if err != nil {
		if held != nil {
			err = errors.Join(err, held.Close())
		}
		return fmt.Errorf("%w: %w: %w", ErrRejected, ErrNotAttempted, err)
	}
	release := func() {
		giveBack()
		if held != nil {
			if err := held.Close(); err != nil {
				log.Printf("import: warning: close the database that was set aside: %v", err)
			}
		}
	}
	defer release()

	upload, over, err := claim(uploadedPath)
	if err != nil {
		return rejected(err)
	}

	// Close before any filesystem operation so no write races the rename.
	if err := s.DB().Close(); err != nil {
		log.Printf("import: warning: close old db: %v", err)
	}
	err = swap(s, uploadedPath, dbPath, release)
	// An uploaded database that can neither be served nor removed keeps its turn
	// until the program ends, so that nobody is told "stored" for what the way back
	// from there would move away.
	if now, statErr := os.Stat(dbPath); !errors.Is(err, ErrUnavailable) || statErr != nil || !os.SameFile(upload, now) {
		over()
	}
	return err
}

// claim takes the turn to write on the upload, which nobody else has a reason to
// hold, until over is called. file is the upload as it is on disk.
func claim(uploadedPath string) (file os.FileInfo, over func(), err error) {
	db, err := holdOpen(uploadedPath)
	if err != nil {
		return nil, nil, fmt.Errorf("claim the upload: %w", err)
	}
	if db == nil {
		return nil, nil, fmt.Errorf("claim the upload: there is no %s", uploadedPath)
	}
	giveBack, err := turnOn(db)
	if err == nil {
		file, err = os.Stat(uploadedPath)
	}
	over = func() {
		if giveBack != nil {
			giveBack()
		}
		if err := db.Close(); err != nil {
			log.Printf("import: warning: close the upload: %v", err)
		}
	}
	if err != nil {
		over()
		return nil, nil, fmt.Errorf("claim the upload: %w", err)
	}
	return file, over, nil
}

// turnOn takes the turn to write on a database, which there is when no write is
// unfinished. It is the caller's until giveBack.
func turnOn(db *sql.DB) (giveBack func(), err error) {
	ctx := context.Background()
	turn, err := db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := turn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return nil, errors.Join(err, turn.Close())
	}
	return sync.OnceFunc(func() {
		_, err := turn.ExecContext(ctx, "ROLLBACK")
		if err = errors.Join(err, turn.Close()); err != nil {
			log.Printf("import: warning: give back the turn to write: %v", err)
		}
	}), nil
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
func ready(s Store, uploadedPath string) error {
	if err := Validate(uploadedPath); err != nil {
		return err
	}
	if err := stripCredentials(uploadedPath); err != nil {
		return err
	}
	// Now, while it can still be refused: under the data's name nothing is
	// written into it until the restore is over.
	if err := s.BringUpToDate(uploadedPath); err != nil {
		return fmt.Errorf("bringing %s up to date: %w", uploadedPath, err)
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
// whatever still got a database there. Shared memory alone is nothing to keep, so
// it is cleared. Where that fails the restore is refused: found once files have
// moved, it would stop the undoing as well.
func nothingLeft(dbPath string) error {
	beside, err := sqlfile.LookOnDisk(dbPath)
	if err != nil {
		return fmt.Errorf("%w: %w: cannot check what a restore may have left: %w",
			ErrRejected, ErrNotAttempted, err)
	}
	if len(beside.Left) == 0 {
		alone := dbPath + rollbackSuffix + sqlfile.Shared
		if err := remove(alone); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%w: %w: something is in the way that holds no messages and cannot be cleared: %w. "+
				"To restore again, remove %s", ErrRejected, ErrNotAttempted, err, alone)
		}
		return nil
	}
	return fmt.Errorf("%w: %w: a restore did not finish, and what it set aside is still there: %s. "+
		"Your messages may be in it. To restore again, %s",
		ErrRejected, ErrNotAttempted, sqlfile.List(beside.Left), sqlfile.Away(beside.Left))
}

// takeTurn takes the turn to write on the database in service, and with it writes
// the log into the file, so that what is set aside is whole. With turnWait over,
// or no write of its own possible, there is an error and nothing has moved. held
// is nil with no database at the path, which the swap says by itself.
func takeTurn(db, held *sql.DB) (giveBack func(), err error) {
	if held == nil {
		return func() {}, nil
	}
	ctx, deadline := context.Background(), time.Now().Add(turnWait)
	giveBack, err = turnOn(held)
	if err != nil {
		return nil, fmt.Errorf("the current database is still being written: %w", err)
	}
	pooled, err := db.Conn(ctx)
	if err == nil {
		err = errors.Join(flush(ctx, pooled, deadline), pooled.Close())
	}
	if err != nil {
		giveBack()
		return nil, err
	}
	return giveBack, nil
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
// so that nothing new finds it. In every other move it goes last, so that no log
// is left beside a missing file, and who finds it finds its locks.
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

// sharedLast is the order in which every database is removed. The locks are in the
// shared memory: with that gone and the file still there, another process makes a
// new one, finds no lock in it, and writes into a file that is about to go.
func sharedLast() []string {
	return []string{sqlfile.Journal, sqlfile.Log, "", sqlfile.Shared}
}

// drop removes what there is of the database at path, and stops at the first file
// that stays.
func drop(path string) error {
	for _, part := range sharedLast() {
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
	// database precisely so this cannot fail with EXDEV. The log and shared memory
	// go first: the turn to write is in them.
	if err := move(uploadedPath, dbPath, sqlfile.Files()); err != nil {
		return rollBack(s, dbPath, true, release, fmt.Errorf("the uploaded database could not be put into place: %w", err))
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
// swapped says that something of the upload may have the database's names.
//
// Not named recover — that is a builtin, and shadowing it inside a package that
// may one day want a deferred recover is a trap for the next reader.
func rollBack(s Store, dbPath string, swapped bool, release func(), cause error) error {
	aside := dbPath + rollbackSuffix
	if swapped {
		if err := drop(dbPath); err != nil {
			_, there := os.Lstat(dbPath)
			return stranded(dbPath, !errors.Is(there, fs.ErrNotExist), cause, err)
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
// that the uploaded database is still there.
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

// Restore puts the uploaded database in the place of everything in s, whole or not at
// all. With ErrRejected nothing has changed, with ErrNotAttempted beside it the upload
// is not the reason.
func Restore(s Store, uploadedPath string) error {
	panic("todo")
}
