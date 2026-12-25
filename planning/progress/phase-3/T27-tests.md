# T27 · tests stage

The commit with `Tests: T27`. Red: `tdd.sh red -- go test <package> -run '^Name$'`, one test at a time (a stub ends the whole run). The browser tests need the pages of T22 and T26. Gone over against a rough build of T21, T22, T26 and T27 that makes them green, with -race and in a browser too, and against 37 wrong ones: 34 are caught, and the other three do nothing that anybody could see.

| Item | Tests |
|---|---|
| AC26, R12: one email for each owner and failed month, whatever is told and wherever it stops; who owns it that day; none that is no longer true; a mail server that hangs | `internal/hosted/failed_test.go`, `failed_crossing_test.go` |
| AC26: the notice on every page, for owners alone; the page as drawn; no brand and no digits | `hosted_failed_test.go`, `e2e/failed.spec.ts` |
| AC27, E22: 14 whole days, the end, Stripe away or answering late, no news at all; more forms than the first plan has | `internal/hosted/failed_test.go`, `hosted_failed_test.go` |
| AC28, R14: the try of day 7; another card, the same card; two owners at once and beside our own try; an answer that is lost | the same two |
| AC28, R14: a new card whose owner never comes back; two cards; its news twice, lost, or beside its owner; nothing open; stops | `internal/hosted/failed_card_test.go`, `hosted_failed_test.go` |
| AC27, AC32, R14: paid at, stopped at and killed at each step | `internal/hosted/failed_crossing_test.go` |
| AC29, E28: paid back in all, in two parts, in part; an earlier month; a change alone; stops | `internal/hosted/paid_back_test.go`, `internal/pay/missing_test.go` |
| R13, D10, E32: a dispute, open, won, won too late, lost; with the next month paid meanwhile | `internal/hosted/paid_back_test.go`, `internal/stripepay/dispute_test.go`, `hosted_failed_test.go` |
| E33: the bank wants it confirmed | `hosted_failed_test.go`, `e2e/failed.spec.ts` |
| AC41: the words of the email, its days in UTC, a hostile name, the log. In light and in dark: `internal/letter` | `internal/hosted/failed_mail_test.go` |
| R4: an install, and a service without Stripe | `hosted_failed_test.go`, `hosted_billing_test.go` |

## For the builder

- New fields: `pay.Payment.DisputedAt`, `pay.Invoice.OpenSince` (when Stripe first tried to take it, an hour after `At` for a month: the 14 days begin there), `pay.Standing.Disputed`. `Payment.Disputed` is an open dispute alone; a lost one is `PaidBack`. `Till` has `PayAgain` and `StopTries`.
- An end at Stripe is `EndNow`, which closes the open invoice too. One that was stopped between the two is found by the next start. What was paid while it ended goes back by `PayBack`.
- For E28 `ChangeLater` notes the former plan for the 1st. They have it at once by our own standing. Nothing is charged or given back for it.
- New tables and what writes to them go into the lists of `internal/service/open_test.go` and `failing_test.go`, and into those of the backup.
- `/plan/fix` (page, and by POST "Try this card again" or "Confirm the payment") and `/plan/fix/card`. Stripe's page of the card leads back to `/plan/fix` with something behind it that says so: only with another card than the refused one the bank is asked, once.
- The look and the way back ask with the same key, of the invoice and the card: so both together ask once. Whoever comes back after the look has done it reads the same.
- `plan_fix.html`; words in `internal/hosted/fail*.go`, those of the email in one that ends in `_mail.go`. Another name is changed in `ofFailing` of `e2e/support/hosted.ts`. Lists that name what is new: as for T26.
- That the bank asks shows in the open invoice alone: no try is counted on it (`Invoice.Tries` is 0). `Standing` has no field for it yet; the notice, the page and the email need one.
- The page names the card that was refused, also when another one is chosen by then and Stripe didn't answer.
- The browser tests have the service ask Stripe by "Change on the payment page" and back (`asksStripe`), as T26's way back does.
- Of the test Stripe: a dispute has `created`, from the documentation and not recorded yet: to be looked at with the next recording. `PoorLink` is Link that is refused; its words are made up.

## My choices

- Whoever becomes an owner after the failure gets no email, and sees the notice. Whoever is none any more when it goes out gets none.
- An email that goes out after day 7 doesn't promise the try. After 14 days none goes out.
- A dispute of any month still open counts, 14 days from the dispute. Lost, one of an earlier month changes nothing. Where the next month was paid meanwhile and the 14 days end, that month is given back with the plan.
- All of the month paid back, and a change of it not: the plan ends, and nothing more goes back by itself.
- A dispute has a notice, a page and an email of its own words, and no button to pay. "Confirm the payment" is the button where the bank asks. Neither is drawn.
- Back from Stripe's page without another card asks the bank for nothing. Decided since: a new card is tried once with the open payment by the look that follows its news, or by the night, also after day 7 and before the plan is ended, whether its owner comes back or not. Refused, it changes nothing and no email goes out. The try of day 7 is made beside it, unless the card was found on that day.
- `plan.failed.page` is drawn anew as `plan.failed.pay`.

## After T22's findings

- Coming back asks Stripe once, and a page by itself asks nothing. In `TestStripeIsAwayWhileItIsPutRight` the way back was in vain, so the news of the card puts it right, and the link once more reads what is so by then.
- `hosted_card_test.go` is as on T26's branch: a plain card, and the open payment tried by the service.

## After T21's last round, and time that passes over a step

- A charge says `disputed` for good, so the dispute's own `status` counts: `won` and `warning_closed` lose nothing, and the payment is kept, paid back and given back as any other from then on. `lost` is `PaidBack`, all of it, and not `Disputed`: three tests of `calls_test.go` that came from T21 say so here.
- `failed_days_test.go`: nobody is there for the first try, for the seventh day, for the end, or until the month after it has begun; a start each day; the end on the 1st, before, at and after Stripe's hour; a month that fails while the one before is disputed; what was noted for the 1st meanwhile.
- Of several open invoices the oldest is `Subscription.Open`: Stripe goes on with the next month, and by the newest one the 14 days would begin anew each month.
- The try of the seventh day is made as soon as it can be, also some days later, once and before the end. That is my choice.
- Gone over against the rough build with T21's mend of the client: all green, and red with each of eight wrong ones.

## A step that Stripe refuses for good

`internal/hosted/failed_refused_test.go`. Only Stripe that is away puts a step off, and what comes after it. A request that it refuses as it is written (`pay.ErrRequest`) is done with, and the next step is made in the same look. Gone over against the build: `TestAwayFromTheThirteenthDayToTheSixteenth` and "and the last one is paid" are guards, the others are red there, and all are green with a throwaway mend.

- The try: none without a card, and one that is refused as a request counts as made for that card and invoice, with one line in the log. What Stripe says to a payment without a card is in the next section.
- `StopTries` comes before the try and the end, for a dispute with a later open month too.
- To give back for a second subscription (`ask`, `owed`) comes before all that is done about a missing month: the email, the seventh day, the end.
- To give back a late payment, or to close what is open, after the end: the other payments, a change that is paid back and what was noted of their next plan wait for it, and it is asked for each minute.
- The emails hold nothing up.

My choice: what Stripe refuses to give back or to close is asked for no more, and whoever runs the service is told once, with the organization and that it wasn't done. The words are the builder's.

New in the test Stripe: `Refuses`, `Removes` for a card, and a month without a card isn't paid.

## Without a card

`internal/stripepay/card_removed_test.go`, `hosted_no_card_test.go`, `internal/hosted/failed_refused_test.go` and `TestACardThatIsTakenAway` of the test Stripe. What Stripe answers was tried at a test account on 2026-12-25, over a turn too, and the test Stripe answers so:

- A card that was removed is still named by the subscription for a moment, digits and all; only its `customer` is null (`Detaches`). Then Stripe takes it off and tells `payment_method.detached` and `customer.subscription.updated` (`Removes`). In both there is no card, and the tests go through both.
- A month that finds no card fails as after a bank's no: one try is counted, `invoice.payment_failed` is told, and the two weeks begin. Its payment has no error of a bank.
- To pay without a card is refused with the code `missing` of the field `card`, and counts as a try. So `Standing.Confirm` can't come from `Invoice.Tries`: the payment itself says it, with `requires_action`. How the client tells it is the builder's.
- A dearer price without a card is refused with `resource_missing` and no field: `pay.Refused`. With any field, also one that we can't read, it is "away" as before. `TestWhatIsMissingBesideIsNamedInTheLog` has that one exception now.
- To close twice, or to pay what is closed, is refused without a code.

Not tried, and taken so in the test Stripe: the sentences of the refusals but the one for closing twice, and that Stripe goes on trying a month that found no card, as after a bank's no.

The page of a bigger plan may say that there is no card before anybody presses, or after.

## A late one whose month is paid back

`TestALateOneWhoseMonthIsPaidBackEndsAtOnce` in `internal/hosted/paid_back_test.go`: a month failed while nobody was there, the next one was paid with another card and is given back. Nothing was noted of it, and the first look ends it. That a change which was paid back is undone once in a look can't be seen from outside, so no test holds it.

Against the build this one and `TestThatTheBankAsksIsToldByItsOwnSigns` are red, and green with a throwaway mend. The others of both sections are green there.

## The table of what is chosen meanwhile

`hosted_failed_grid_test.go`: 7 choices, 8 states, 3 notes, the middle of the month and the five moments around the next turn, Stripe there or away: 824 cells, of which 47 always run (any two kinds meet) and the others in `TestSlow_`. Each is held against what was decided: what is taken, what the pages say, who is told, what is there in the end, and what was paid by month, so that a month that is paid twice shows as two.

Left out, since it can't come together: a payment that failed on a 1st and the next turn (it is over or paid on the 15th; only a dispute goes over it); a smaller plan that is noted beside a failed month; giving back a month that isn't paid, is disputed or is lost. There it is given back after another card or a dispute that was won.

Red on the builds of T26 and T27 together, both only by joining them:

- The notice of a payment that is missing stays from midnight on, though an end that was noted has come: `Owed` asks after `At`, which forgets what `Over` reads.
- "Keep the plan" and "Keep my plan" stand on the pages while a month is unpaid, and `Keep` does nothing then and says nothing.

Not decided, and either is accepted here: whether "keep" works while a month is unpaid or its button isn't there (my pick: it works, since it brings no debt); and a March that is given back in March and heard of in April only, because Stripe was away or its news was lost (my pick: the day on which it went back counts, so that the plan ends and April is not taken).
