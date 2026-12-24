# T15, second half: 3,000 organizations (tests)

Branch `phase-2/t15-many`, from 9db8c776. Tests: a46f6bd2, d1887cb0, e4274c92, a5ba4db2 and the one of the places behind.

## What is there
- `hosted_crowd_test.go` (driver) and `hosted_crowds_test.go`: four scenarios, each small and, as
  `TestSlow_`, big; a small one with the main database busy; a check of the check.
- `internal/dbfail/slow.go`: closing a database takes as long as a test says.
- GitHub: the slow tests have the last two of seven parts (`SLOW_A`, `SLOW` in test.yml), held by
  `e2e/workflow.spec.ts`. Both say with -v what each test took: here 313 s and 239 s, on a busy machine.

## For the builder: red until it is built
- What a gathered write could not write is kept for the next one, whoever's it is, and for the stop:
  `internal/service/kept_writes_test.go`, and in `internal/access/lastuse_test.go`
  `TestUsesThatGotNoTurnGoWithTheNextOfAnybody`. Two of them are green and have to stay so: one that
  is gone is not kept, and what is kept never replaces a newer one that came or was written meanwhile.
- `TestOneThatFailsTwiceIsOneThatFailed` (internal/hosted): the round counts one twice whose tally is
  refused in a later write than its own turn.

## To know
- The limit emails and the notices are fair to each other: neither waited over 1.5 s for a turn in a night
  with 3,000. Most owners are told because a visitor wrote to them, long before the round comes, so the
  order of all emails said nothing, and the count is gone. Both directions are held in
  `internal/hosted/limit_mail_test.go`.
- Sizes there: 3,000 asked at once, and through a stop and a kill with a round; the night 1,500; the
  slow disk 1,000, by a program that is not watched for races (SQLite would be, and takes all the time).
- A rough build of the rule, on a busy computer: the night 109 s and the slow disk 108 s, with 503 to
  513 databases open, at most 2,155 files and 391 MB. The night with 3,000 took 248 s and passed.
- E12 for the design with 1,000 open: 6,000 files and 800 MB, as constants in the driver.
- More than 128 connections that the program has not taken yet are reset by a Mac (`kern.ipc.somaxconn`),
  tried with a listener that takes none for 3 seconds: 128 of 300 were answered, and all of 100. So the
  crowd comes in a hundred at a time (`comes`), and asks all at once when it is in.
- On a test's clock `support.Passes` waits, and never `synctest.Wait` alone: SQLite sleeps for a
  microsecond until it has a lock. `internal/hosted` has a test that holds this.
