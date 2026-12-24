# T14 · tests stage

The commits with `Tests: T14`. Stubs: `(*hosted.Background).Limits(o) *Limits` and `.Mail(organization, m) Emails` (`internal/hosted/limit_mail.go`); new fields `BackgroundOptions.Accounts`, `broadcaster.Worker.May`. No skips. Red: `tdd.sh red -- go test <package> -run '^Name$'`, and `make e2e E2E_ARGS="limits.spec.ts -g waitlist.write.plan"`. A rough build in a throwaway copy made all green in internal/hosted (with -race) and internal/broadcaster; the pages were not built there. The root package and the others ran on it too: five tests that counted every email, or waited for one on a plan without them, were adapted. Of 11 of its lines broken one at a time 9 made a test fail; one of the others changes nothing, and one is under "Not pinned".

| Item | Tests |
|---|---|
| AC24, R13: the two emails | `internal/hosted/limit_mail_test.go`: who, when, once for a limit; refused, unsure, stopped, killed; two programs; true when it goes out; the new month; a hanging mail server; turns with the notices |
| AC32: words and names | the same file; `names_test.go`: `HostileNames`, `NameIsQuoted`, `SaysTheSame`, the invite and every email of an account |
| AC25, R16: a plan without emails | `internal/hosted/plan_mail_test.go`: every way, plan unread, stop and go on, slots; `internal/broadcaster/may_test.go` |
| AC25, R15: the pages | `internal/handler/limits_mail_test.go`; `e2e/limits.spec.ts` |
| The wiring | `hosted_mail_plan_test.go` |
| `limit_emails` | `internal/service/open_test.go`; the design's §2 has its row |

Green today, each seen to fail on a broken line: TestEveryEmailOfAnAccountSaysInItsTextWhatItsPageSays, TestAnInstallSaysNothingOfAPlan.

## For the build

- `Accounts.mail` (`internal/hosted/letters.go:34`) makes a new error of the text: `handler.Unsure` and `context.Canceled` no longer see what it was. Wrap it, with the text it has.
- `StartSender` (`internal/hosted/background.go`) sets `Worker.May`. One that may not send must leave `sending`, and `SendMail` passes it by, or its place is kept from the others.
- A new message and a sign-up are stored as told of (`TakeSubmission`: notified 1). Where the plan can't be read right before the send they have to become owed: `store` has no such write yet.
- `serverDeps.sendMailer` is a `*mail.Mailer` (`routes.go:41`). Made an interface, the nil one of `main.go:233` would no longer be nil.
- `owes` (`internal/handler/owed.go:109`) says on the quarantine page what would be sent, and knows no plan.
- The page of a plan is addressed through `urlsafe.Root`: `root_guard_test.go` refuses "/o/" written by hand.
- `internal/service/failing_test.go:218` asks every method of the main database in trouble: new ones need a line there, a `Test change:`.

## Settled, unless the owner says otherwise

- A name stands always in “ ”, set apart, also in the invite, which is drawn without: what a name says can't be told from an honest one. In it no line breaks, no sign that turns, no quotes of these, and nothing an email program makes a link of.
- The title counts all that waits now, with sign-ups as in T12's box: "2 messages and 1 sign-up are waiting for you".
- A plan of 0 messages: "<name> has no messages in its plan."
- The box: "Email is not in your plan". On the page to write also "3 people on this list" and "You can still export them."; on an email that stopped "1 of 3 people got it" and that it goes on by itself.

## Not pinned

- "Not spam" by an agent: there is no such tool.
- Old ones wait, and the plan changes in the new month: whether that month's new number is told.
- 3,000 organizations in one night: the test has 14 with six open; the number is for the check by hand.
