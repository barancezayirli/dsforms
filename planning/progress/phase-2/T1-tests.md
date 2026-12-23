# T1 · tests stage

One commit with `Tests: T1`. One stub: `store.OpenWork` (`store.go`). No skips. A trial move in a clone passed all of it but "two at once", which the move alone can't (question 1).

| ORG-AC29 | Test | Now |
|---|---|---|
| the directions; statements apart | `layout_test.go`: `TestAccountsAndConnectionsStandBelowTheStore`, `TestPeopleAndWorkHaveTheirStatementsApart` | red |
| length, strict review, own files, `RETURNING` also for the new folders | `layout_test.go`, `own_file_test.go`, `returning_test.go` | red |
| no table for people, no "admin", no warning, the work goes on | `work_test.go`, 5 tests | red (stub) |
| an organization's file as a backup | `lacking_test.go`: `TestAnOrganizationsDatabaseIsNoBackupOfAnInstall` | red (stub) |
| two open it at once | `work_test.go`: `TestTwoCanOpenADatabaseForTheFirstTime` | red **on today's code** |
| the tables of an install: new, from 1.3.0, from 1.1.0 | `schema_test.go`, `testdata/schema-*.txt`, told by `sqlite3` of files the program made at b245afe | green, seen red |
| one queue | `queue_test.go`: `TestPeopleAndMessagesStandInOneQueue` | green, seen red |
| an open session | `upgrade_use_test.go`: `TestAnOpenSessionOfTheOldFileGoesOn` | green, seen red |
| passwords, tokens, apps, one file | there: `TestOneRunOnTheOldData`, `TestOldTokensDoWhatTheyDid`, `TestOldAppsRenew`, `TestAnUpgradeAsksForNothing` | green |
| a person deleted | there: `TestDeletingAUser…` (2), `TestNoSessionOutlivesAChangeBesideIt`, `TestAWriteThatFailsHalfWayKeepsNothing` | green |

"Seen red" was in clones: a pool of its own for people, a default changed, an `ALTER` or an index lost, no warning, another hash.

## The proof that nothing was lost (the lead, once)

    go run planning/progress/phase-2/T1-same.go [-but name]... <the Tests: commit> <head> [new=old]... ; echo $?

It compares the three packages, their tests, and every other folder with itself. Its head says what counts as no difference, how a new name is said, and `-but`. The builder gives the full command in its note. 0: the same but for `-but`, whose lines are printed: read those. The trial move gave 0; one character of a body, a comment, a text, a table, a test or a caller, and a lost comment, function or test, each gave 1. It does not see the order of pieces.

## For the builder

- The move is one commit, with nothing else in it. The fix of question 1 comes after it, or the proof shows it as a difference.
- `own_file_test.go` expects the file to be made by `dbconn.Create` in `open.go`: `New` and `OpenWork` both need it, later `service` too. Another name: change it there and in `datafile_restore_test.go`.
- `access` may import `dbconn`, `sender`, `underway`; `dbconn` only `sqlfile`. A statement on people stands in the store in `store.go` alone.
- `failing_test.go` and `stored_test.go` read no file by name. They, and the other tests of the store, need `access.` or `dbconn.` in front of words when the types move: one `Test change:` line each.
- What tests ask inside: `busy_test.go` (`turns`) and `stored_test.go` (`writes`) have one test each that goes to `dbconn`. `queue_test.go` counts the queue in `inLine`: today `Store.pool` is there for it alone, so keep it, with a method `InLine()` on the connector. `passwordHash`, `hashToken`, `newSecret`: move the tests that use them to `access`, with a small `mustNew` there.
- `oauth_token_test.go:35` has a variable called `access`, which hides the package.
- `runAlterMigrations`, `schema` and `prepare` are cut in two; `api_tokens.grant_id` gets its index after its `ALTER`.
- `AGENTS.md` §3 and §5 (decision 0004) name the packages and where SQL lives.

## Questions, with my pick

1. Two that open a file for the first time at once: today 10 to 73 of 120 openings are refused, "database is locked" (SQLite waits for nobody as a file becomes a WAL one) or a second "admin". The task has the case, and says it changes no code. Pick: fix both in a second commit of T1; six lines did it in the trial.
2. "Open sessions still work": a browser of 1.3.0 itself signs in once more, because of the cookie's new name (GRD-D5). The test holds the session under today's name. Pick: leave it.
