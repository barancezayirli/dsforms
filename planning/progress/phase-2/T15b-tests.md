# T15, second half: 3,000 organizations (tests)

Branch `phase-2/t15-many`, from 9db8c776. Tests: a46f6bd2, d1887cb0, e4274c92, a5ba4db2 and the one of the places behind.

## What is there
- `hosted_crowd_test.go` (driver) and `hosted_crowds_test.go`: four scenarios, each small and, as
  `TestSlow_`, big; a small one with the main database busy; a check of the check.
- `internal/dbfail/slow.go`: closing a database takes as long as a test says.
- GitHub: the slow tests have the sixth part (`SLOW` in test.yml), held by `e2e/workflow.spec.ts`.

## For the builder: red until it is built
- `internal/orgs/behind_test.go`, with the stub `Limits.Behind`: the work behind has places of its own.
  `TestTheUsualNumbers` wants 13: ten turns, the round, the look at changes, and what opens those with
  emails that are due. Type that number nowhere: it follows from the constant of the turns.
- `TestWhoeverWaitsForATurnOpensNothing` (internal/hosted): `tell` lists what is owed before it has a turn,
  so that as many organizations are opened as have notices, and 13 would not be enough. List it in a
  turn, with the first notice. The last look of `tellLook` (`Claimed`) belongs in one too.

## To know
- The limit emails and the notices are fair to each other: neither waited over 1.5 s for a turn in a night
  with 3,000. Most owners are told because a visitor wrote to them, long before the round comes, so the
  order of all emails said nothing, and the count is gone. Both directions are held in
  `internal/hosted/limit_mail_test.go`.
- Sizes of part six: 3,000 asked at once, and through a stop and a kill with a round; the night 1,500; the
  slow disk 1,000, by a program that is not watched for races (SQLite would be, and takes all the time).
- A rough build of the rule, on a busy computer: the night 109 s and the slow disk 108 s, with 503 to
  513 databases open, at most 2,155 files and 391 MB. The night with 3,000 took 248 s and passed.
- E12 for the design with 1,000 open: 6,000 files and 800 MB, as constants in the driver.
