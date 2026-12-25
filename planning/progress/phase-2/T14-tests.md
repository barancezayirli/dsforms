# T14 · tests stage

The commits with `Tests: T14`. No skips. Red: `tdd.sh red -- go test <package> -run '^Name$'`, and `make e2e E2E_ARGS="limits.spec.ts -g <name>"`.

| Item | Tests |
|---|---|
| AC24, R13: the two emails | `internal/hosted/limit_mail_test.go`: who, when, once for a limit; refused, unsure, stopped, killed; two programs; true when it goes out; the new month; a hanging mail server; turns with the notices |
| AC32: words and names | the same file; `names_test.go`: `HostileNames`, `NameIsQuoted`, `SaysTheSame`, the invite and every email of an account |
| AC25, R16: a plan without emails | `internal/hosted/plan_mail_test.go`: every way, plan unread, stop and go on, slots; `internal/broadcaster/may_test.go` |
| AC25, R15: the pages | `internal/handler/limits_mail_test.go`; `e2e/limits.spec.ts` |
| The wiring | `hosted_mail_plan_test.go` |
| `limit_emails` | `internal/service/open_test.go`; the design's §2 has its row |
| Fix round, I1, M1, M7 | `internal/hosted/limit_again_test.go`; `internal/service/limit_emails_test.go` |
| M2, M3; M4; M5 | `internal/handler/limits_mail_test.go`, `e2e/limits.spec.ts`; `plan_mail_test.go`; `names_test.go`, `internal/letter/letter_test.go` |

## For the fix round

- One stub: `(*service.Main).LimitSent(LimitEmail)`, for an email that was sent or may have arrived. `SettleLimit` stays for one that says nothing that is so any more. The column goes into §2's table, whose row says it.
- `NoteLimit` settles the other numbers of the month and kind in the write that notes one, and asks with a plain read first. `LimitFailed` never un-settles.
- With `anyNumber` (a month that ended): a number that is noted is as in its month, but an owner who was told any number of it hears no more; another number is not noted while one is.
- The email of an ended month says the number of today, also where the plan changed since.
- M3: the rule belongs beside `.field` in `static/parts.css`.
- M4: the unread plan is one line for an organization until it can be read, whoever asks; the worker says nothing of it.
- Gone as needless, as a second check does the same: in `limitEmail` for "near" `room.Near()` and "none waits"; `kind DESC` in `LimitsDue`. What bounds work or a wait is a rule and pinned: the turn before `take`, the return on an empty list and the tries of its `LimitsDue` in `lookAtLimits` (TestManyMessagesLeaveOneSendingWaiting), `ctx.Err()` before `inTurn` (TestANightThatIsEndedWaitsForNoFurtherTurn), `Accounts` at the nightly registration (TestWithoutAMailServerANightDoesNoWorkForLimits). `arrived` in `OweEmail` changes nothing, and stays for the rule of `waiting.go`.
- `Worker.May` keeps its error for `internal/broadcaster/may_test.go`; the service itself gives none any more.
- Green today, each seen to fail on a broken line: the tests of `internal/handler/answered_test.go`, the box alone on the page to write, and in `limit_again_test.go` those of two owners, trouble, the night alone, few left, a stop, no mail server.

## Settled, unless the owner says otherwise

- A name stands always in “ ”, set apart, also in the invite, which is drawn without: what a name says can't be told from an honest one. In it no line breaks, no sign that turns, no quotes of these, and nothing an email program makes a link of.
- The title counts all that waits now, with sign-ups as in T12's box: "2 messages and 1 sign-up are waiting for you".
- A plan of 0 messages: "<name> has no messages in its plan."
- The box: "Email is not in your plan". On the page to write also "3 people on this list" and "You can still export them."; on an email that stopped "1 of 3 people got it" and that it goes on by itself.
- A number that was given up after three tries is not noted again, also after more room between: else each look would try it anew (pinned).

## Not pinned

- "Not spam" by an agent: there is no such tool.
- 3,000 organizations in one night: the test has 14 with six open; the number is for the check by hand.
