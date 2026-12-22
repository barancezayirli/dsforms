# F3 · build

On `phase-1/f3-rush`. From 16ec05c: 26dedcd (S3), 7fd77f7 (S1), d81b710 (S2, S4), 82b78e4 (N1).
From a2f5deb: the phase branch merged in, and 14c3455 (K1, the order of an undo). Then d131914 (K3). Last: K6.

## Where it is
- Queue: `internal/store/queue.go` (`turns`, one per pool; `writes` says what stands in it, by
  the first word of a statement alone). `conn.go` `enter` takes the queue's time off the
  connection's `busy_timeout`.
- Refused writes: `conn.go` `mayCommit`, a commit hook: is my file under the data's name.
- Restore: `internal/backup/restore.go` `takeTurn` (the turn on the data, the log), `claim` (the
  turn on the upload, whose -shm moves with it). Both held to the end. An uploaded file that can
  neither be served nor removed keeps its turn until the program stops.
- Undo: `restore.go` `rollBack`. The restored database is removed in the order -journal, -wal,
  the file, -shm (`sharedLast`), then the old one comes back, its file last. The turn is a lock
  in the -shm: removed before its file, another process makes a new -shm, finds no lock, and is
  told "stored" for what then goes. Every place that removes a database uses this order. When
  the file can't be removed, the -shm stays, and the turn with it.
- What a killed restore left: `nothingLeft` stops for a file, log or journal set aside. A -shm
  without its file is not in `sqlfile.Standing.Left`, so no start names it, and it is
  cleared. When it can't be, the restore is refused there, before anything moves (K6).
- Upload: `Store.BringUpToDate`, with the address's options, before anything moves. `Reopen`
  opens with ours alone, then gives the pool all of them.
- After a restore that could not be undone: `handler.Restart`, a guard before every route but
  `/healthz`, answers 503.
- Last use: `apitokens.go` `TouchAPITokenLater`. `Close` does not wait.

## Run
- `go test ./...` and `-race` on store, backup, root: pass. The F3 tests 20 times over: pass.
- Gate: exit 1 at 5/6, only `slow_limit`, no test failed. Alone at best:
  `TestTheOldNameStandsOnlyWhereTheListKeepsIt` 10.9 s, `TestALargeInboxAsksAndReadsNoMoreThanASmallOne`
  19.5 s, `TestEverySpellingOfAPath` 14.9 s, `TestARestoreKilledAfterAnyStep` 13.7 s (1.4 s in a
  run of its own afterwards). `make e2e-changed` (6/6, not reached): 418 passed.

## For the lead
- `main.go` is over 750 lines, as it was before.
