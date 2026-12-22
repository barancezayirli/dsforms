# F3 · tests stage

Two commits with `Tests: F3`; the second holds the cases of F3-decisions.md. No stub. "Rough build" is a quick build of the decisions in a throwaway copy: every test here is green on it.

| Case | Test | Now |
|---|---|---|
| Every connection waits 30 s: first and second start, a rush, eight commands, a rush after a restore | rush_test.go `TestEveryConnectionWaitsHalfAMinuteForItsTurn`, internal/store/open_test.go `TestAFoundFileIsOpenedAsANewOneIs` | red |
| A writer keeps its turn for 6 s: six kinds of post are stored once, answered as usual | `TestSlow_APostWaitsForAWriterThatTakesLong` | red |
| Whichever query fails: a rule's count is the number of stored messages it decided, held and accepted | `TestARuleCountsTheMessagesItDecided` | red |
| The rule is removed between the look and the store: stored all the same | `TestARuleThatIsGoneDoesNotLoseTheMessage` | green |
| An agent is answered while another writes; one waiting write for each token; a withdrawn token 401; the last use is recorded later | `TestAnAgentDoesNotWaitForAWriter` | red |
| A restore with a long read or a long write in the way gives up, says so, changes nothing; the post behind it is stored | `TestSlow_ARestoreGivesUpBeforeTheVisitorsDo` | red |
| Six kinds of post sent during a restore are in the restored data or refused; the next ones are stored there | `TestAPostDuringARestoreIsKeptOrRefused` | red |
| A write that began before the swap and gets its turn after it | internal/backup/restore_test.go `TestAWriteThatOutlivesARestoreIsNotSaidToBeStored` | red |
| Whichever query fails, the turn never comes, or a part can't be stored: never "stored" | `TestAPostThatCannotBeStoredIsNeverAnsweredAsStored` | green |
| Health check, 16 pages, a second start, commands that read: answered while another writes | `TestWhatOnlyReadsDoesNotWaitForAWriter` | green |

Seen red on a broken line in the copy: both green ones of the first commit, the rule that is gone (a missing rule refuses), a restore that waits 30 s, a write for each request (50 waited), a last use never recorded.

## For the builder

- internal/store/open.go:29 says 5000. The restore's own wait stays 5 s: `holdOpen` (internal/backup/backup.go:291) can stay, and `flush` needs it on its connection, which must not go back to the pool with it.
- `flush` ignores `busy` when every frame was written, so a restore goes on over a write that is not finished yet. That is the long write.
- `Import` closes the pool, but a query that has its connection goes on, in the file that was set aside: 200 posts waiting, 200 answered as stored, none kept.
- `writingStore` in restore_test.go embeds the store, so a method you add to `backup.Store` reaches it.
- One restore runs at a time in a process, so in a full run the restore tests wait for each other.
- An address with a `busy_timeout` of its own gets ours: the driver runs ours last.

## Looked for, and what was found

- Nothing else gives up earlier: the server has no time limits, the store uses no request's context, the pool has no size. The health check has 2 s and asks the file for nothing that waits.
- There is no restore by command, only on the Backups page. operations.md has a restore by hand, with the server stopped.
- The upload is checked before the restore takes its turn. A message stored in that time is replaced like any from before the restore. No test covers it: see the report.
- The lead's script with 30 s, 2 × 1,000 posts, busy machine: all stored, the slowest after 14.8 s.
- The 23 tests on 1.3.0's (and 1.1.0's) data pass today and with 30 s.
