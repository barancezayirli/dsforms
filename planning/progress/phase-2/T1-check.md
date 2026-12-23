# T1 · check of the tests, and the tests of the review round

Commits: `c4dabb3` tests in their packages and the missing ones (green); `a09795b` the review's A1 to A5 (red); one fix of a test; this note; the accept commit.

## Checked

- 52 of 56 listed files differ from `9082cd6` in names of packages alone (and one wrapped line). `oauth`, `users`, `sessions` and `apitokens_test.go` stand in access the same way. Nothing was lost or weakened.
- The copied helpers and `store/people_test.go` are gone: the tests that needed them were about people and moved. `isBusy` is `dbconn.Busy`.
- The sweep over methods in trouble is one, `internal/dbfail/sweep.go`, asked by the store and by access.
- 31 breaks of the code in a copy: all red, three of them only after a test was added for it.

## For the builder

| | Red now | To do |
|---|---|---|
| A1 | `dbconn/wait_test.go`, "a short wait" | `ping(db, wait)` takes the wait and doesn't heed it (the only stub) |
| A2 | green, `layout_test.go` `TestAPageTakesNoDatabaseFromBelowTheStore` | nothing; a new name of access goes in its list |
| A3 | green, `layout_test.go` | nothing |
| A4 | `store/kinds_test.go`, `work_test.go` `TestTwoCanOpen…`, `backup/lacking_test.go` `TestACopyOfAnOrganizations…` | `OpenWork`, `New`, `Open` |
| A5 | nothing uses them | remove `Connector.InLine` and `Store.pool` (with `s.pool = pool`) |

- A4, from a trial that made all of it green: look at the file before `dbconn.OpenFile`, which writes the WAL mode into it. Look with `mode=rw` and no pragma but the wait: with `mode=ro` a journal left by a killed write can't be rolled back, and `TestDoingWhatARefusalSays…` fails. Clean the path and stat it first (`sqlfile.Clean`, the error of `OpenFile`): `TestEverySpellingOfAPath` and `TestAFileThatGoesBetween…` hold both.
- The error of `OpenWork` on an install's file has the word "install" in it.
- dbconn stands at 89 to 90% until `InLine` goes, then 92.1.

## Decided

- A5 is not weaker: a write that gave up in the queue has no code of SQLite in its error, so each kind of write is asked while the program itself has the turn. A use of a token tells nobody, so the pool's own count of who waits for its one connection does. The order in the queue is dbconn's test.

## Questions, with my pick

1. `access.FirstAdmin` hides an error: when the question who has the default password fails, a start goes on with no warning and no word. It was so before T1. Pick: return it. The failing test is ready with the lead.
2. A file with tables of forms, no people and no number: today `OpenWork` takes it and `New` makes an install of it. A4 doesn't say. Pick: leave it, no version made one but this branch.
