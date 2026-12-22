# F3 · tests stage

Three commits with `Tests: F3`; the third is for the review of 768616a. "Rough build" is a quick build of the decisions in a throwaway copy: every test here is green on it. Red and green are against 768616a.

| Case | Test | Now |
|---|---|---|
| A1 turns in the order they came: a statement, one that gives a row back, a transaction | internal/store/queue_test.go `TestWritersHaveTheirTurnInTheOrderTheyCame` | stub |
| A1 the limit counts once, for writes begun a quarter of it apart; who gives up leaves the queue | `TestSlow_AWriteWaitsOnlyOnceForItsTurn` | stub |
| A1 refused, rolled back, panicked (seven ways), cancelled at each of three places: the next has its turn | `TestAWriteThatFailsGivesItsPlaceOn`, `TestAWriteThatIsCancelledGivesItsPlaceOn` | stub |
| A1 readers do not wait behind five writes; pages, commands and a backup behind two posts | `TestReadersDoNotStandInTheQueue`, rush_test.go `TestWhatOnlyReadsDoesNotWaitForAWriter` | stub, green |
| A1 300 at once, each with 15 times what they take one by one: none refused | `TestInARushNobodyIsRefused` | red |
| A2, A3 the server, a running command and one that starts write at every step; the restore works, can't move, can't open | internal/backup/steps_test.go `TestAWriteBegunAtAnyStep`, `TestSlow_AWriteBegunAtAnyStepOfASlowRestore` | red |
| A2 the same for one write in the middle | undo_test.go `TestARestoreThatWorksHoldsTheBackup`, `TestAWriteBeforeAnUndoneRestoreIsKept` | red, green |
| A3 the upload is up to date before anything moves; one that can't be is rejected | `TestAnUploadIsBroughtUpToDateBeforeAnythingMoves`, upgrade_restore_test.go `TestAWrongFileChangesNothing` | red |
| A3 after a kill at any step, writing works again | killed_outcome_test.go | green |
| A2 a write whose file is gone or replaced is refused | queue_test.go `TestAWriteAfterTheFileIsGoneIsRefused` | stub |
| A4 closing does not wait for a last use | lastuse_test.go `TestClosingDoesNotWaitForALastUse` | stub |
| A5 a last use is when the agent asked; an older one never replaces a newer one | rush_test.go `TestSlow_AnAgentsLastUseIsWhenItAsked`, lastuse_test.go `TestAnOlderLastUseNeverReplacesANewerOne` | red, stub |
| A7 | `TestIncrementRuleHits` is gone | |

The cases of the first two commits stand in rush_test.go and are green.

## What the builder has to meet

- `func (s *Store) waiting() int` (stub in internal/store/conn.go): the writes that have begun and don't have the turn yet, the first of the queue included.
- A write's limit is the `busy_timeout` its connection was opened with, read after the hooks of the driver: the tests shorten it there. What the queue took is subtracted before SQLite waits, and the connection has its own limit again afterwards.
- `VACUUM INTO`, a query that begins with a comment or a new line, and `WITH … SELECT` read: they don't stand in the queue.
- Refused while a restore runs: exactly "A restore is running. Wait and try again."
- `.rollback` also stays after a killed restore, and the start goes on over it. So "a restore is running" can't be asked of that file alone. The rough build holds a `flock` on the data's folder during a restore.
- `backup.Store` gets a method that brings an upload up to date. The fakes embed `*store.Store`, so it reaches them, whatever its name.
- The restore gives its turn back before `Reopen`, which may have to write.
- A6 has no test: it is a rule for the compiler. A panic inside the SQLite driver has none either; one while a transaction or its rows are open has.

## How sure the rush is

Without the queue it failed 30 of 30 times, but only 1 of 10 with `-race`, where the limit grows with the slower program. With the queue all were stored after about a third of the limit. So with `-race` it proves little; `TestWritersHaveTheirTurnInTheOrderTheyCame` turned red there and is the one to trust.
