# T24 · build stage (branch phase-3/T24)

## Where it is
- `service/changes.go`, table `changes`: what was chosen and isn't finished, one for an organization (kind, prices, what was noted before, what is noted after, the month it was for, the bank's page). No copy of the service takes it. `Extras`, `ThenInForce`, `ChangesDue`.
- `hosted/change.go`: what is paid and noted (`terms`), the signed offer of a page, and `finish`, which every look does after it has read the subscription (`askAll` in look.go). A wish that isn't finished is taken up by the 45-second look; one that waits for the bank only by the night, the page and after its time.
- `hosted/change_pages.go`: `plan_change.html` (bigger) and `plan_down.html` (smaller, and either size without room), the card page, keeping the plan, and what the page of the plan says.
- A form sends one signed `offer`: organization, plan, key, moment, and a mark of all that the page named. Anything else that holds by the click has the page come again.

## For T25 and T26
- Note a stop of an extra, or an end, by keeping a `PaidChange` with `Before` and `After` and calling `askAll` in the organization's turn (see `Keep`).
- `terms.then(plan)` is what holds from the 1st; `terms.staying` leaves out an extra that stops.
- `notes` says what else is noted; `thenSays` the sum of every month.

## Choices without a drawing
- A row "Extras" on the page of a bigger plan; "Every month" there leaves out an extra that stops.
- A month that is unpaid: the page of a plan says so and has only "Cancel" (T27 gives it "Fix payment").
- Stripe away: "We cannot say what it costs right now. Try again in a few minutes."

## Lines the guards want (a test author's; none added here)
- `internal/service/failing_test.go`: reads `ChangesDue`, `Extras`, `PaidChange`, `ThenInForce`; writes `KeepPaidChange`, `PaidChangeOver` (`Sold`, of T21, is missing too).
- `internal/service/open_test.go`: the table `changes`.
- `internal/handler/templates_test.go`: data for `plan_change.html` and `plan_down.html`, and a `pageMarkers` entry for each (the two pages of T22 want the same).
- `name_test.go`, `visit_test.go`: the same two pages.
- `question_test.go` `needNoQuestion`: `plan.html`, `plan_change.html`, `plan_down.html` (the page is the question).
- `layout_test.go`: `internal/handler/change_page.go` (words and data, nothing sensitive).
- `e2e/support/actions.ts`: the hook `again` (of T22).
- `e2e/change.spec.ts` `unseen`: the sentence of an unpaid month (`TestWhileAMonthIsUnpaidNothingElseIsBought`), "stops after" (`TestTheLastChoiceHoldsWhereItIsMore`), what stops with held spam, emails and agents (`TestWhatStopsIsSaidAndStopsNobody`), "Your change is being confirmed" (`TestStripeIsAwayInTheMiddleOfAChangeToLess`, which does not ask for its words).

## Red before this task
`TestOneNumberOfTriesForEveryEmail` (`exports.go`), `TestThePartsAreTheOnesOfTheDesign` (`plan-has`, T22),
`internal/oldname` (`hosted_stripe_test.go`: "GuardsForms" holds the old name), the export calls of the
refused-write sweep in `internal/service`.

## Not covered by a test
Keeping a plan while Stripe is away (written down, done by a later look).
`TestAllOfALongListIsTold` passes its three minutes only alone under `-race`.
