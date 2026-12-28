# T32 · the test stage

Branch `phase-4/t32-steps`, from `feature/phase-4` at 03aab948. All cases have a test, each is red on a stub or an assertion.

## Where they are
- `internal/store/runs_test.go`, `steps_before_test.go`: R1, AC6, AC7, AC8, R4, "Try again". `internal/steps/steps_test.go`: AC5, R2, AC12, AC14, R7, by a runner on a test's clock.
- `internal/webhook/steps_test.go`, `internal/mail/steps_test.go`: what is tried again, one `Formward-Run` for each try, the same email and notice as before.
- `internal/handler/steps_test.go`: the visitor's answer, "Not spam" twice. `internal/hosted/steps_test.go`: AC7, AC12, AC14 and R7 where nobody opens the organization.
- `upgrade_steps_test.go`: the data of 1.1.0 and 1.3.0, a kill and a stop of the program, one list of kinds.

Seen green against a throwaway: store, steps, webhook, mail. **Never seen green**: handler, hosted, root, and the old tests changed below. A fault in one of those is mine: say so, and it is judged in `Mode: check`.

## Stubs (`panic("todo")`)
`internal/store/steps.go`, `internal/store/runs.go`, `internal/steps/steps.go` (`Message`, `Due`), `internal/webhook/steps.go`, `internal/mail/steps.go`. The tables are in `internal/store/schema.go:31` and `:80`, with `forms.steps_made`.

## Defaults
- (default) `RunPutBack` gives a claim back without counting the try, `NextRun` says when the next is due, `Runs` lists a message's. `Runner.Until` cuts off at a stop.
- (default) 10 minutes is the claim and more than a step's own time. A clock ahead by more than 6 h puts nothing off.
- (default) Words of `why`: `internal/store/runs.go:17`. An install without a mail server is `no_server`, a kind nobody does `nobody_does`.
- (default) From before the update: an install fails what is over a day old with `old`; an organization lets it wait, as it was promised.
- (default) "Not spam" makes a run that waited due at once; its tries go on counting. So on an install a notice is given up after five however often it is given back (`TestAnInstallTriesAsOftenAsItIsAsked`), then "Try again".
- (default) `StepKinds` has the five of today; Twenty and the freebie come with T36 and T37. The most steps of a form is T34's.
- (default) `UpdateForm` changes the first step of each kind and keeps its id. An email that may have arrived is done.

## For the builder
- Handlers keep `Notifier` and `Webhook`, or the drivers of phases 1 to 3 don't compile. The run's target goes into the form that they are given.
- Read an unreadable value as an error (`TestARowThatCanNotBeReadIsAnError`); add both tables to `restored` and `states` in `internal/store/replace.go`; no sort in the query for steps when many are let in (`TestAPieceCostsTheSameHoweverManyWait`, an index by `form_id, place, id`).
- What the runs replace (`OwedMessages`, `ClaimMessage`, `Unclaim`, `SendFailed`, `MarkNotified`, `MarkChatTold`, `OweEmail`, for messages) is still called by `claims_test`, `drop_test`, `failing_test`, `quarantine_test`, `internal/handler/answered_test.go:75` and `internal/hosted/plan_mail_test.go:58`. Those parts go with the methods, each with its "Test change:" line.
- `internal/hosted/sending_test.go:403` still wants the words "claim the email of submission m1" in the log.
