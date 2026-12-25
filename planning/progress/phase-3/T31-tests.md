# T31 · tests stage: the table over all parts

`hosted_all_grid_test.go`, from the commits with `Tests: T31`. Red: `tdd.sh red -- go test . -run '^TestWhateverIsChosenOnWhateverStands$'`.

Beside it, each by its name, what it showed to be missing:

| Test | What is wanted |
|---|---|
| `TestACancelThatWaitsForStripeLetsItBeDeleted`, `TestAKeepThatWaitsForStripeLetsItNotBeDeleted` | The page that asks whether to delete, and the press, go by the last wish, also while Stripe hasn't heard of it |
| `TestACancelInTheFirstHoursIsSoOnEveryPage` | Cancelled between the turn here and that at Stripe: over at once on every page, plan and email together |
| `TestWhatStripeTakesAfterADeletionGoesBack`, `TestKilledAsWhatWasTakenAfterADeletionGoesBack` (`internal/hosted`) | Below |

## Money that is taken after a deletion

What Stripe takes after an organization was deleted goes back by itself, each payment once, and whoever runs the service is told once. What was paid before the deletion stays paid. "After" counts from the first step of the deletion, which is noted with its time (`deleted_organizations`). It holds for each way that such a payment is found: the subscription that was known and goes on at Stripe, one that nobody knew of, a page that was paid late, and news of one that has long been gone. Tests of T29 that had such a payment stay taken were changed, and in their drivers time passes between a payment and a deletion.

| Side | What it has |
|---|---|
| What is paid | a plan, a plan with email, email alone |
| How the month stands | paid; unpaid on day 0, 7 and 14, and paid after it or not; disputed, won or lost after it; given back. Around the 1st: April is unpaid; a March that failed on its 1st and is over; the same with Stripe away since the 14th |
| What was noted | nothing, an end, a smaller plan, the stop of email |
| What is chosen | bigger, smaller, cancel, keep, add email, stop email, keep email, delete the organization (cancelled first where that is asked) |
| When | in March, and five moments around April 1; Stripe there, or away until the afternoon |

Any two sides meet in the few cells that always run. `TestSlow_` has each choice on each of what stands once, with the moment and Stripe going round.

What must always hold is one list, `holds`, `saysTheWish`, `isGoneAll` and `cameToAll`. What a cell comes to is worked out from the last wish (`aLastWish`) and never from the program.

## What the other two tables left out

- A payment that failed on a 1st, at the next turn: over, or with Stripe away over its end.
- A smaller plan noted beside a failed month.
- A month given back that is unpaid, disputed or lost: Stripe refuses that for what is disputed, and the table asks it to. Where the running month is unpaid it is the one before that goes back, which changes nothing.

## My choices

- A plan that was to be kept, and whose month went back unheard: its owner is told once that it couldn't be kept.
- An end or a cancellation in the first ten hours of a month is so at once on every page, also while Stripe is away.
- While a month is missing the row of email is not held against anything: nothing was decided for it.

## Gone over against wrong builds

The few cells that always run turn red with each of five: a month that went back is never seen, one before it ends the plan, 30 days for 14, a late wish that is told to nobody, and a deletion that leaves what is at Stripe to the night. Two choices one after the other are in `hosted_change_after_test.go`, and no cell here has them.
