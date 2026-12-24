# T15, second half: 3,000 organizations (tests)

Branch `phase-2/t15-many`, from 9db8c776. Commits: a46f6bd2, d1887cb0, and this note.

## What is there
- `hosted_crowd_test.go`: the driver. A folder of organizations copied from one database, the built
  program, visitors by a printed seed, and `notKept`, which reads every database at the end.
- `hosted_crowds_test.go`: four scenarios, each with 30 organizations (limits 5 and 10) and, as
  `TestSlow_`, with 3,000: asked at once and held open by slow posts; a stop and a kill; a night with a
  third over their limit; a round on a slow disk. One more breaks each promise on purpose.
- `internal/dbfail/slow.go`: closing a database takes as long as a test says.
- `internal/hosted/limits_test.go`: `TestManyMessagesLeaveOneCopyWaiting`.
- GitHub: the slow tests have the sixth part (`SLOW` in test.yml), held by `e2e/workflow.spec.ts`.

## State
- Green: the four small ones, the check of the check, the stop and the kill with 3,000.
- Red, for the build: `TestManyMessagesLeaveOneCopyWaiting`; with 3,000 the ones that are asked at once,
  the night, and the round on a slow disk. The lead has the places in the report.
- Not run: the gates; anything on GitHub. The sixth part has ten minutes. While the three are red they
  take longer than that together.

## For the lead
- With 1,000 open the test holds 7,000 files and 1,000 MB. Those are stand-ins until the design has its own.
- The big tests build with the race detector where the suite does. The program they run is the released
  build, but for the slow disk, where no memory is held.
- `within` ends after `support.Hangs`, three minutes. A round of 3,000 may need more on a busy computer.
  If it still does after the fixes, wait for progress instead of the end. Do not raise the number.
