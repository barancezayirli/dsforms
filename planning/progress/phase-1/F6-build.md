# F6 · build: a restore is one write into the running database

## How it is
- `internal/backup/restore.go`: `Restore` makes the staged upload ready (`ready`: check, refuse another
  encoding, drop triggers, views and the search index, page size, strip, this version's tables), then
  `Store.CopyFrom`. Every error is `ErrRejected`; `ErrNotAttempted` beside it says that the file is fine.
- `internal/store/conn.go`: `CopyFrom` is the one place that reaches the driver's connection. It has its turn
  in the queue, then `NewRestore` and `Step(-1)`, then `emptyLog`, which waits for nobody.
- Every wait begins with a statement: SQLite counts its tries per connection and only a statement begins to
  count anew. Without it a copy on a connection that was refused before is refused at once.
- The old search index goes before the `VACUUM`, which can give rows new numbers.

## What went
`Store.Reopen`, the look at the file's name (`same`, `movedError`, the commit hook), `away`, the moves and the
undo, `ErrRolledBack`, `ErrUnavailable`, `handler.Restart` and its guard. Program code outside `.claude`:
26,160 lines at e9b663c, 25,565 now.

## The two hangs (decision 10)
Not seen again, and no cause found in this build.
- Read: nobody holds the queue, SQLite's lock or an open read while waiting for another of them. A transaction
  uses only itself. Every wait for a turn ends after 30 seconds, queue and SQLite together.
- Run beside six programs that write and compute, at a load of 50 to 230, with all goroutines written down for
  whoever takes too long: 3,858 rounds of single tests (684 of them half with -race; limit 10 s, 30 s with
  -race), 24 of the whole package and 44 of the restore and visitor tests of the root with -race. None hung.
  An earlier 185 had five over 10 s, all with -race, all at work and none waiting.
- With -race and this load the slowest single test took 22.6 s, where it takes 1.5 s run by itself: a computer
  that is busy enough explains such times without a hang. It does not prove that it was so.
- A log that is emptied with a wait does hang (every round of `TestALongLookHoldsNobodyUp`): it has none here.
- A backup of 139 MB: the copy takes 0.8 s, `SELECT 1` never over 0.1 s, a write at most 3.4 s.

## For the lead
- `TestAVisitorWhileBackupsAreRestored` failed in 2 of the 44: `/healthz` gave 503, since `SELECT 1` had no
  answer within its 2 seconds, in both programs in the same second. Two programs that share no data point to
  the computer and not to the restore, but this is not proven. The test can fail on a very busy computer.
- `sqlfile.LookOnDisk` and `Standing.Left` are used by `beside_test.go` alone now. They can go with those lines.
