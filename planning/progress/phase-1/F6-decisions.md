# F6 · a restore is one write into the running database

Decided by the lead, 2026-12-22, after a trial (six writers, two of them other programs; 2,038 writes told "done" after the restore, none lost; 12 kills half way, the old data untouched each time; no file moved or left).

Until now a restore moved the data file aside and the upload into its place under a running program, and moved it back when that failed. Each step needed a rule of its own. Now SQLite's own backup copies the upload into the database in service, in one write transaction: it happens whole or not at all, for every connection and every other program, and a program that dies half way leaves the old data.

1. All that can fail for a reason of the upload happens on the staged copy first: checked (as today), sessions, tokens in use and what else is taken out today taken out, brought to today's tables with the same code as a start, its search index too, its page size made that of the database in service (`VACUUM`), another text encoding than UTF-8 refused, closed. What needs no more than reading the live data for that (its page size) reads it.
2. Then the restore takes its turn like any other write (the program's queue, at most the same wait) and copies with `NewRestore` and `Step(-1)`. Any error: nothing has changed, and the page says so. There is no undoing, no "restart the service", no data file set aside, no connection that is swapped.
3. Whoever writes meanwhile waits its turn, and is then stored in the restored data, or is refused (busy, 503) when the time is up. Whoever reads sees the old data until it is done. A write that was told "done" before the restore's turn is replaced by the backup, as the question on the page says.
4. Afterwards the log is written into the file and made small again, as far as readers allow; that failing is no failure of the restore.
5. Goes: Store.Reopen and the swap of its handle, the look at the file's name at each connection (`same`, `movedError`), internal/backup's moves, undo and `stranded`, `ErrUnavailable`, `ErrRolledBack` where nothing returns it, handler.Restart and its guard, what internal/sqlfile holds for them alone, and their tests. The queue for writes stays (the rush).
6. Stays: what a start says and refuses when an older version's restore was interrupted (`.rollback`, GRD-AC10); a restore never touches such a file, is not stopped by it, and says nothing new about it. The sweep of old staged uploads stays.
7. Smaller is the aim: fewer lines than before, no new part, no new dependency.

## After the tests (lead)
8. Triggers and views of the upload are dropped from the staged copy before anything else is written to it; the program makes its own again. (An upload can bring some that act by themselves.) One sentence about it in docs/operations.md.
9. Moving or replacing the data file by hand under a running server is not guarded: docs/operations.md says to stop the service first, and why.
10. Two tests hung once each, 31 s and 104 s. The longest wait for a turn is 30 s, so this counts as a possible fault of the way until it is explained.
