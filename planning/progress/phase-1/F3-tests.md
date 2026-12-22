# F3 · tests stage

Commit: the one with `Tests: F3`. No stub: nothing new is called. "Rough build" is the wait at 30000 in open.go and backup.go, in a throwaway copy.

| Case | Test | Now | On the rough build |
|---|---|---|---|
| Every connection waits 30 s: first start, a rush, a second start, eight commands, a restore | rush_test.go `TestEveryConnectionWaitsHalfAMinuteForItsTurn` | red | green |
| A file that was there, and an address with options, get the same | internal/store/open_test.go `TestAFoundFileIsOpenedAsANewOneIs` (5000 is now 30000) | red | green |
| A writer keeps its turn for 6 s: five kinds of post are stored once and answered as usual | rush_test.go `TestSlow_APostWaitsForAWriterThatTakesLong` | red | green |
| A write that began before a restore and gets its turn after it is not said to be stored and lost | internal/backup/restore_test.go `TestAWriteThatOutlivesARestoreIsNotSaidToBeStored` | red | still red |
| Whichever query fails, the turn never comes, or only a part can be stored: never "stored" | rush_test.go `TestAPostThatCannotBeStoredIsNeverAnsweredAsStored` | green | green |
| Health check, 16 pages, a second start, commands that read: answered while another writes | rush_test.go `TestWhatOnlyReadsDoesNotWaitForAWriter` | green | green |

Green today, so broken in the copy and seen red: the return after a failed store in submit.go (accepted, held) and waitlist_submit.go; a write in the health check. The restore's own connection left at 5000 is red too.

The `queries` driver (data_failure_test.go) also notes how long each connection waits, and can shorten it.

## For the builder

- internal/store/open.go:29 and internal/backup/backup.go:291 (`holdOpen`) say 5000. Put the wait in one place.
- The restore: `Import` closes the pool, but a query that has its connection goes on, in the file that was set aside. With 200 posts waiting and a restore, all 200 were answered as stored, 174 of them after the restore was done, and none is in the data file. A longer wait makes this likelier. The test allows both ends: refused, or in the restored database.
- An address with a `busy_timeout` of its own gets ours: the driver runs ours last.
- Comments that say 5 seconds: quarantine_test.go:1709 tells what happened then and can stay.

## Looked for, and what was found

- Nothing else gives up earlier: the server has no time limits of its own, the store uses no request's context, the pool has no size. Only the health check has a limit (2 s), and it asks the file for nothing that waits.
- These wait for a writer and could answer at once (measured with 5 s): opening an unread message (it is marked read first), each agent's request (the token's last use, up to two waits), a post that a rule matched (the rule's count first, then the message: 10.2 s, so up to 60 s).
- A restore while something reads for long (a backup of a big file) keeps every writer waiting as long as it waits itself: 5 s today, 30 s then.
- The staged upload's own connections wait for nothing. Only the restore uses that file.
- The lead's script on the rough build, 2 × 1,000 posts, busy machine: 2,000 of 2,000 stored, the slowest after 14.8 s.
- All other quick Go tests pass on the rough build and none became slow. The 23 tests on 1.3.0's (and 1.1.0's) data pass today and on it.
