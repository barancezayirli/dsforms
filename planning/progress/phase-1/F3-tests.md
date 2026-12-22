# F3 · tests stage

Seven commits with `Tests: F3`; the fourth is for the simpler lock, the fifth for the order of an undo (its table row is against 025b568). "Rough build" is a quick build of the decisions in a throwaway copy: every test here is green on it. Red and green are against a931317 with the phase branch merged in.

| Case | Test | Now |
|---|---|---|
| S1 the server, an open command and one that starts write at every step; the restore works, can't move, can't open. Who starts in the middle waits, and is stored or told in a sentence | internal/backup/steps_test.go `TestAWriteBegunAtAnyStep`, `TestSlow_AWriteBegunAtAnyStepOfASlowRestore` | red |
| S1 the same with a command that is another process | `TestACommandThatStartsDuringARestore` | red |
| K1 another process asks once after each file that is moved or removed; also when the upload can be neither served nor removed | asking_test.go `TestAnotherProcessWritesAtAnyStepOfARestore` | red, green with the undo's new order |
| K3 what may lie alone after a restore that was killed: shared memory stops nothing and is warned of nowhere, a file, log or journal set aside stops the next restore; after a kill at each step the next one works | leftover_test.go, killed_outcome_test.go `TestTheRestoreAfterOneThatWasKilled`, killed_test.go `TestALeftoverStopsTheNextRestore`, config `TestSharedMemoryAloneIsNothing` | the first two red against 14c3455, green now |
| K4 only the shared memory can't be removed: the advice names no file that is gone | `Stays` in journal_test.go | green |
| K6 something that can't be removed has a name that a move or its undo needs: refused before anything moves. Of the data file's own names only the move can tell: refused, or undone with everything back | blocked_test.go | `.rollback-shm` red against d131914, the rest green |
| S1 nothing opens the data file beside SQLite: whoever opens a file stands in a list, with why | own_file_test.go `TestNothingOpensTheDataFileBesideSQLite` | red |
| S1 a kill before the first step and after each one, an undo's included | killed_outcome_test.go `TestARestoreKilledAfterAnyStep` | green |
| N1 after a restore that could not be undone: page, agent and open command say "restart the service" | restore_undone_test.go | red |
| S2 no bare RETURNING, and no write that begins with WITH, outside a transaction | internal/store/returning_test.go | red |
| S2 restoring a message waits its turn and gives the message back | queue_test.go `TestAMessageIsRestoredInItsTurn` | green |
| A1 order, readers, failed and cancelled writes, a rush, a file that is gone | queue_test.go | green |
| H5 the limit counts once: SQLite is given what the queue left | `TestAWriteWaitsOnlyOnceForItsTurn`, `TestAWriteThatGivesUpLeavesTheQueue` | green |
| A2 to A5, and the first two commits | undo_test.go, lastuse_test.go, upgrade_restore_test.go, rush_test.go | green |

## Tests that went, and what proves it instead

- internal/sqlfile/restoring_test.go: its lock goes. The steps test and the other process prove what it was for.
- `TestSlow_AWriteWaitsOnlyOnceForItsTurn`: the two under H5. The test's own clock gives the least and the most a write waited; nothing has to be quick.
- The queue's cases with a bare RETURNING: the same cases in a transaction, and returning_test.go.

## What the builder has to meet

- The tests read `s.pool.turns` (`mu`, `taken`, `line`). `waiting`, `has`, `asking` and `TouchAPIToken` are used by none.
- **An address with an option that writes**, `?_pragma=user_version(77)`: the server's opening of the restored file then waits 30 s for the restore's own turn, and the restore is undone. `TestARestoreThroughEveryWayToNameTheDataFile` shows it. The rough build brings the upload up to date with the address's options, opens it with ours alone, and gives the pool all of them for later connections.
- The upload's -wal and -shm move before its file: the lock is on the -shm. When the file then can't move and they stay, no test turns red: the old ones replace them, or they are empty.
- An undo removes the -journal, the -wal, the file, then the -shm. After the journal is gone the start can open a torn restored file until that is gone too, for the steps of the -journal and the -wal. It warns of the whole one, as before.
- "Restart the service" has to reach whoever asks: today the page goes to the login and an agent gets 401 "invalid token".
- A file without a log is no file that nobody writes to: `openRead` (immutable) made `TestAPostDuringARestoreIsKeptOrRefused` fail once in 80. It has its own reader now.

## How sure the rush is

`TestInARushNobodyIsRefused` measures the computer and fails only when some are refused three times running. It is the one test that a very uneven computer could still upset. The order test needs no clock. The chat address tests have a network in memory (memory_network_test.go): they failed once when other programs had used every port of the computer. Other tests that connect still need a free one.
