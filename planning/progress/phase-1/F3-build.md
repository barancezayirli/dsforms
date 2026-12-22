# F3 · build

On `phase-1/f3-rush`. Last round, from 16ec05c: 26dedcd (S3), 7fd77f7 (S1), d81b710 (S2, S4),
82b78e4 (N1).

## Where it is
- Queue: `internal/store/queue.go` (`turns`, one per pool; `writes` says what stands in it, by
  the first word of a statement alone). `conn.go` `enter` takes the queue's time off the
  connection's `busy_timeout`.
- Refused writes: `conn.go` `mayCommit`, a commit hook: is my file under the data's name.
- Restore: `internal/backup/restore.go` `takeTurn` (the turn on the data, the log), `claim` (the
  turn on the upload, whose -shm moves with it). Both held to the end. An uploaded file that can
  neither be served nor removed keeps its turn until the program stops.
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
