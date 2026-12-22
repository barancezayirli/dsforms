# F6 · tests: a restore is one write into the running database

Design: F6-decisions.md. Every test looks from outside: a store and its file, other programs, the running server.
Stub: `backup.Restore(s Store, uploadedPath string) error` (`panic("todo")`). It takes the place of `Import`; what `Store` asks for is the builder's (the tests pass `*store.Store`).
Nothing in the store needs a stub.

| Rule | Test |
|---|---|
| told "stored" → it is there, before, during, after, in the server and in two other programs; refused → nowhere; nobody sees a mix; for a restore that works, is refused, has no turn | internal/backup `TestWhoeverIsToldThatItIsStoredFindsIt`. Of what one writer was told, the end is there without a gap: that needs no moment to be known |
| it waits like any write; a long look holds nobody up; two at once; a second at once | `TestARestoreWaitsForItsTurn`, `TestALongLookHoldsNobodyUp`, `TestTwoRestoresAtOnce` |
| killed at any moment; no room at any size | `TestARestoreThatIsKilled` (moments told by bytes written), `TestARestoreWithNoRoomForIt` (halves in on the smallest size that is enough) |
| the data, search, signed out, nothing beside it, the room given back | `made.serves` in all of these, `TestTheRoomOfARestoreIsGivenBack` |
| uploads: page sizes, WAL, without its log, shrinking files, reserved bytes, no index; 1.1.0, 1.3.0 | `TestABackupOfEveryKindIsRestored`, `TestTheDataOfAnOlderVersionIsRestored`; refused ones: root `TestAWrongFileChangesNothing`; UTF-16 in the first test |
| triggers and views of a stranger | `TestAnUploadThatDoesThingsByItself`: refused, or restored and they do nothing |
| `.rollback` files are untouched and in nobody's way | `TestWhatAnOlderVersionSetAsideStays`, internal/handler `TestBackupImportTellsTheOperatorWhichOutcomeHappened` (also a folder nobody may write in) |
| a visitor is stored or told "Busy right now", 503; nobody hears "restart"; /healthz stays well | root `TestAVisitorWhileBackupsAreRestored`, `TestARestoreThatHasNoTurn` (T14-M3, T14-M4) |
| a link, any name of the file | as before: datafile_restore_test.go |

## For the builder
- Bring the upload to the page size BEFORE the migration, or drop the index first: a `VACUUM` may give rows new numbers, and the search index goes by them.
- The copy needs the driver's own connection: `guarded` hides `NewRestore`. Take the queue's turn first, then `Step(-1)`; the copy keeps SQLite's lock to the end.
- `wal_checkpoint(TRUNCATE)` waits for readers as long as busy_timeout says, and nobody can write meanwhile: 0 for that one statement.
- Triggers and views: dropping all of them before anything else is written, and letting the migration make ours again, is enough.
- AGENTS.md (276 to 290, 657), docs/operations.md ("What happens if a restore fails"), docs/development.md:34 and comments in main.go speak of the old way.
- root tests open their usual store with `cache=shared` from the start (`oneCache`), since the store can't be opened again any more. Same time as before.

## What went
Steps, moves and undoing: internal/backup asking, blocked, contracts (one test moved), journal, killed, killed_outcome, leftover, steps, undo; store open_undone_test.go,
`TestReopen*`, `TestARestoreBetweenOpeningAndReading`; root restore_undone_test.go, the steps in visitor_restore_test.go, the last three of rush_test.go.
Given up with decision 5: a write into a data file that its owner moved away or replaced under the running server is not refused any more (`TestAWriteAfterTheFileIsGoneIsRefused`).

## Added after the review (F6-findings.md)
- G1 root `TestWhoReadsDuringARestoreNeedsNoNewConnection`: 16 stay open after a rush, before, during and after a restore, and no more than 16.
- G2 a case of `TestABackupOfEveryKindIsRestored`, beside two that stay allowed: more columns and a stranger's CHECK, names in capitals.
- G4 `TestAnUploadWithoutAColumnOfOurs`, `TestAnUploadThatNobodyCouldUse`. A restore for each column took over a minute with -race, so one upload lacks all, and the reason names each as "users.id" and no other. A computed column counts as none (`pragma_table_info` leaves it out).
- For the build: the empty database may not lie beside the data file (`TestARestoreThatIsKilled`), and no room for it is `ErrNotAttempted`.
- G3 `Left` and `LookOnDisk` are asked by no test now.
