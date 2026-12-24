# T15, second half: 3,000 organizations (tests)

Branch `phase-2/t15-many`, from 9db8c776. Tests: a46f6bd2, d1887cb0, e4274c92.

## What is there
- `hosted_crowd_test.go` (driver) and `hosted_crowds_test.go`: four scenarios, each small and, as
  `TestSlow_`, with 3,000; a small one with the main database busy; a check of the check.
- `internal/dbfail/slow.go`: closing a database takes as long as a test says.
- GitHub: the slow tests have the sixth part (`SLOW` in test.yml), held by `e2e/workflow.spec.ts`.

## For the builder: red until it is built
- `internal/underway/gathered.go` (stub), `gathered_test.go`: one write for any number of keys.
- `service.Main.CopyTallyLater` (stub), `internal/service/gathered_test.go`, `last_later_test.go`.
- `internal/access/lastuse_test.go`: one write for the uses of all tokens. One that is refused, with its
  app, is rolled back alone and named in the log.
- `internal/hosted/limits_test.go`: the organization's work ends once its tally is handed on.
  `TestAnEarlierReadingNeverReplacesALaterOne` is green now and goes red when two readings of one
  organization are handed on in no order.
- `internal/hosted/queued_test.go`, `TestTheLookOfOneSenderWaitsForNoOther`: the order that `notes` in
  background.go keeps is needed within one organization only.
- `internal/mcpserver/built_test.go`: `byScope` holds functions by now, which still give what was built at
  the start. `TestEachSetOfRightsHasOneServer` is green now and has to stay so.
- `TestOrganizationsAreClosedWhileTheMainDatabaseIsBusy`: all of it together, in the built program.

## To know
- `Latest` still serves `limit_mail.go`, one key at a time. Its `needless` has no user once the last use of
  an organization is gathered. Looking at a page again then waits as a write that changes nothing.
- A rough build of all this made every test above green, and the one that is asked at once with 3,000.
- The night and the slow disk with 3,000 were not run since they wait for progress (a hundred further
  within `support.Hangs`). What the sixth part takes is not known before that.
- E12 for the design with 1,000 open: 6,000 files and 800 MB, as constants in the driver.
