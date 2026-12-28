# T19: the build

Emails are a number a month, an extra adds to a plan, and `org exception` takes the place of
`org extra`. A self-hosted install has no new table, word or query.

## For the lead

- **The number and the count.** `service.TakeEmail` takes one in one write, only while one is
  left. `internal/hosted/plan_mail.go` alone takes and gives back: a message and a confirmation
  there, an email to a waitlist through `broadcaster.Worker.May` and the new `Sent`.
- **Not only additions in the main database.** The two switch columns go, as
  `testdata/phase-2.sql`'s tests ask, and `limit_emails` is made anew with its rows, because its
  table checks which kinds it takes. Both are in the one write of the start.
- **A new rule: so many counts wait at once.** Counting is a write, so a busy main database held
  every organization with an email open, and visitors were told to come again
  (`TestOrganizationsAreClosedWhileTheMainDatabaseIsBusy`). Now half as many as may be open wait;
  the rest stay owed and are told when a place is free (`mail_waits_test.go`).
- **A test changed:** `internal/hosted/notify_test.go` came in by a merge after T19's tests and
  named the switches. Same expectations, with a number.
- **A name kept:** `handler.PlanLine.Extra` marks what an exception gave (the page says
  "agreed"), because `internal/handler/templates_test.go` names the field.
- With all emails of the month used, a page no longer says that the missed emails are on their
  way, also where those were the ones that used the last.
- A send that panics stays counted: nobody knows how far it got.
