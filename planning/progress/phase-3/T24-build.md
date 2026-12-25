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

## The reviews' findings
- Built: C, I, M, R1, Q, W, R2 and N1 to N9. The one rule of N: what was noted has come from 00:00 of the 1st (`begun`, `terms.over`), and `terms.done` asks whether Stripe has it noted or has it already.
- Two kinds of row only wait to be read (`unread`, `denied`), and no look asks Stripe about them.
- While Stripe is away between 00:00 and 10:00, what the copy here had noted says that the month is just beginning.

## Red at the end
- `e2e/change.spec.ts` GRD-R11 opens `/admin/plan` after a payment confirmed at the bank without `await stripe.tells(hosted)`; the page asks Stripe nothing, so it needs the news. With that line, only its list of unseen words is left to fill.
- `TestARefusalOfALaterLookIsSaid` and `TestAConfirmationOfWhoIsLetInCountsToo` failed once each on a loaded machine and pass alone. The first can lose a race inside its fake: the 4 s waiting loop reads `tillThat.notes` before the test sets it.

## Not covered by a test
Keeping a plan while Stripe is away (written down, done by a later look).
`TestAllOfALongListIsTold` passes its three minutes only alone under `-race`.
