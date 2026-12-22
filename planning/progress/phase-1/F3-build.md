# F3 · build

Commits on `phase-1/f3-rush`: ba0ebdf (the wait), e30b35e and eccb3ab (restore),
5aeea19 (rule count), 996d525 (last use), then this note.

## Where it is
- Wait: `internal/store/open.go` `turnWait` (30 s); a restore's own: `backup.turnWait` (5 s).
- Refused writes: `internal/store/conn.go` (`mayCommit`, a commit hook on every connection).
- The restore's turn: `internal/backup/restore.go` `takeTurn` and `flush`. One 5 s for the turn
  and the log. It holds the turn, writes the log into the file (PASSIVE), calls `DropWaiting`.
- Rule count: `store.Submission.RuleID`, counted in both writers' transaction.
- Last use: `Store.TouchAPITokenLater`; `Store.Close` waits for what is under way.

## A write is refused when
1. it began before `DropWaiting`. One that begins after it waits up to 2 s (`closeWait`) for
   the pool to close, so that it is not committed in between (found by the 20 runs);
2. a restore dropped what waited and has closed the pool;
3. its file is neither the data file nor set aside as `.rollback` (commands beside the server).

## Run
- `go test ./...` and `-race` on store, backup and the root: pass. The new tests 20 times: pass.
- Gate: exit 1 both times, at the slow-test limit only (load 32 to 70), no test failed. The
  flagged tests of the root package take no longer than on c1679c6 on the same machine.
  `make e2e-changed` (the gate not reached): 328 passed.
- The lead's script, 3 waves of 1000: 3000 of 3000 stored, slowest 10.9 s (c1679c6: 285 refused).

## Limits, for the lead
- A server write that begins between `DropWaiting` and the closing of the pool is still said to
  be stored, and replaced, if the restore takes more than `closeWait` from the one to the other
  (nothing but the call that closes is in between). `internal/backup/undo_test.go` requires
  writes made there to succeed, so they can't be refused outright.
- The same holds for a command's write (not a post) committed while the files are renamed:
  those tests require it to succeed while the restore can still be undone.
- A refused `UPDATE ... RETURNING` by itself (restoring a held message) reports SQLite's
  "constraint failed (531)": the reason is put in place for Exec and for transactions.
- A write that waited is refused also when the restore is then undone.
- The log is no longer emptied before it is set aside; it goes with the file, as before for
  anything written after the checkpoint.
- `main.go` is over 750 lines, as it was before.
