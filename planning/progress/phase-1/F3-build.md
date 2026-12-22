# F3 · build

Commits on `phase-1/f3-rush`, second round (from 08da796): 594b102 (queue), 8c9b677 (the
restore's turn), 62294c3 (upload up to date, folder lock), b2f265e (last use), a993f83.

## Where it is
- Queue: `internal/store/queue.go` (`turns`, one per pool; `writes` says what stands in it).
  `conn.go` `enter` takes the queue's time off the connection's `busy_timeout`.
- Refused writes: `conn.go` `mayCommit`, a commit hook: `sqlfile.Restoring`, then the file.
- Restore: `internal/backup/restore.go` `takeTurn`: the turn, the log, the folder's lock; all
  held until the old database is removed, or until it is back. 5 s in all.
- Upload: `backup.Store.BringUpToDate`, before anything moves. The handler adds it
  (`restorable`), so `BackupStore` is `backup.Live`.
- Folder lock: `internal/sqlfile/restoring*.go`, a `flock`. On Windows a restore is refused.
- Last use: `apitokens.go` `TouchAPITokenLater`. `Close` does not wait.

## Run
- `go test ./...`: pass. `-race` on store, backup, root: 3 runs pass, 1 failed
  `TestSlow_AWriteWaitsOnlyOnceForItsTurn` (load above 80; 10 of 10 pass alone). Its writes
  begin 0.75 s apart and may wait 3 s, so a stall of 1.5 s undoes its count.
- The new tests 20 times over: pass.
- Gate, three times: exit 1 at 5/6, a test over `slow_limit`, a different set each time, none
  of them new. No test failed. `make e2e-changed` (6/6, not reached): 328 passed.
- The lead's script, 12 times: 10 stored 3000 of 3000 (slowest 5.4 to 8.7 s). Two had 303 and
  47 connections reset before an answer; every answered post was stored. `somaxconn` here
  is 128. Three runs of 08da796 in between stored all (slowest 10.1 to 14.9 s).

## Limits, for the lead
- Not less code: 516 lines came and 210 went outside tests (queue 119, folder lock 80).
- `main.go` is over 750 lines, as it was before.
