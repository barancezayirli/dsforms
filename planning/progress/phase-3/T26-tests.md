# T26 · tests stage

The commit with `Tests: T26`. Red: `tdd.sh red -- go test <package> -run '^Name$'`, one test at a time (a stub ends the whole run). Green from the start: `TestWithoutStripeThereIsNoPageOfPayments` and the test Stripe's own tests. `TestEveryFormThatChangesSomethingAsksFirst` is red until our three forms are there. The browser tests need T22's pages. Gone over against a rough build of T21, T22 and T26 that makes them green, with -race and in a browser too, and against 34 wrong ones, each of which is caught.

| Item | Tests |
|---|---|
| AC23, R11: day, sum, currency and what became of each; drafts; every page of the list; three kinds of nothing (E7); after the plan; the data can't be read | `hosted_billing_test.go`, `TestAnInvoiceSaysHowMuchCameBack` in `internal/stripepay` |
| AC23, R11: the file, by role, for a former owner and from another organization; nothing of Stripe's in a page or the log | `hosted_billing_test.go`, `e2e/billing.spec.ts` |
| AC24: another card, only added, none, news that is late; Link and other ways without digits; Stripe's page doesn't open | `hosted_card_test.go`, `e2e/billing.spec.ts` |
| AC25: asked first, the last day, the end, kept in time, a minute late and twice; from Stripe's side; two owners; beside a change; an old page; more than the first plan allows; the first ten hours of a month; D11 | `hosted_cancel_test.go`, `e2e/billing.spec.ts` |
| R11, E17: whoever paid is gone; the receipts go to another owner | `hosted_card_test.go`, `internal/stripepay/calls_test.go` |
| R4: an install, and a service without Stripe; who never paid costs no question to Stripe | `hosted_billing_test.go`, `hosted_card_test.go` |
| How each state looks, 320 px, the keyboard, each address and sentence | `e2e/support/service-pages.ts`, `e2e/billing.spec.ts`, `e2e/service-ways.spec.ts` |

## For the builder

- Stubs: `Client.Receipts` and `SendReceipts` (`Client.Customer` writes an email only where there is none). `pay.Invoice.PaidBack` is new and filled by `Client.Invoices`. `Till` has T24's six calls word for word, and three of ours.
- Addresses are in `waysToPay`. The file: a redirect with `no-store` to the PDF, for an id among the invoices of this organization's customer; any other is answered as one that never was. The way back from the card asks Stripe once, so that the new card is there at once.
- The box of the question needs a name for its other button: "Cancel" beside "Cancel the plan" can't be told apart. `data-confirm-no` in the template, `No` in `handler.Question`, "Cancel" where nothing is said; both the script and `ask.html`.
- `plan_billing.html`, facts as `field-key` and `field-val`, rows in a `tbody`: day, sum, what became of it, "PDF". More than a page of them: the shared `pager`. Words of `internal/hosted` in `billing*.go`, also what the page of the plan says of a cancelled one; names of cards and dates in `internal/handler`. Another name is changed in `ofBilling` of `e2e/support/hosted.ts`.
- Lists that name what is new: `inAFrame`, `visit_test.go`, `internal/handler/templates_test.go`, as for T22.
- News is read once a minute; the browser tests don't wait for it.

## T24 beside this

- Of the test Stripe: "Only add it" on the page of the card, and an invoice's PDF. T24 needs neither; `picks` of `e2e/support/stripe.ts` is the same as T24's.
- To make one at the merge: `beginsToPay`/`paysFor`, `pricesOf`/`priced`, `unended`/`subscription`, `changesThere`/`writes`, `aside`/`there`, `stayAt`/`keepAt`, `tillBefore`/`tillWithAnEnd`; `POST /admin/plan/keep` is in `waysToPay` of both, and is one address: it takes back whatever was noted, except the end of an extra alone.

## My choices

- "Keep the plan" after midnight UTC of the last day changes nothing and says that the plan has ended, though Stripe would take it back until 10:00. In those hours of a 1st, cancelling ends the plan at once, and the question says so.
- Receipts go to the owner who presses "Send them to me", never to an address that is typed.
- "Nothing to pay" is for whoever pays nothing now and has no invoice. A plan that was given by hand has no way to cancel.
- States of an invoice: paid, partly paid back, paid back, not paid, closed. Drafts aren't shown.
- `plan.billing.none` has no state (D16), and `plan.billing.paying` is drawn anew as `.extra`. The page of the plan leads here for every owner.
- With `sells`, a browser test begins at noon on the next 12th, at Stripe and in the service, and `stripe.turnsTo(day)` sets both clocks forward (`e2e/support/clock.ts`). `support/build.ts` builds the program with one more line in Go's own `time.Now`; nothing of the program changes.

## After T22's findings

- Coming back from the page of the card asks Stripe once, and a page by itself asks nothing: gone over against a rough build that does so. No test here counted on more.
- The other card of `hosted_card_test.go` is a plain one now, and not the one that is disputed: with T27 a dispute ends the plan. The open payment may be tried by the service itself (T27) or at Stripe, and is charged to the new card either way.

## With T24 merged in, and time that passes over a step

- To cancel and to keep are written down before Stripe is asked, as every choice of T24 is, and finished by the same looks: nobody has to press again. `TestStripeIsAwayWhenSomebodyCancels` asked for the opposite and says so now. The page reads "is being confirmed", in T24's words, and not that it is done.
- `hosted_cancel_days_test.go`: the end comes on its day without news, with Stripe away, with the service off or begun anew each day; what is pressed while Stripe is away is done a minute later, also after a stop or a lost answer; a cancellation that comes too late is noted for the next 1st and told once, also over an extra or a plan that was to stop; a plan that is kept in time goes on.
- Gone over against a throwaway build of these pages on T24's code. Five things had to change beside the pages:
  - `finish` forgets a "keep" as soon as the copy here says that the plan is over, which it does at midnight. Stripe has the month for ten hours more.
  - `Turn` of a change is `PaidUntil`. Where the news of the last payment is lost that is a day that is over, and a choice made in time is told as one that came too late.
  - The comparison of the night doesn't look at `PaidUntil`, so a month that was paid without news is noticed within a week only: until then the pages name a day that is over as the next payment, and the old card.
  - The page of the plan names no next payment for a plan that ends.
  - What waits doesn't count as noted: cancelled and then kept while Stripe is away, `Keep` finds nothing to keep and the plan ends all the same; the other way round it goes on. The later press has to hold (`TestCancelledAndKeptWhileStripeIsAway`).
- My choice: kept in time and Stripe away until the plan is over there, each owner and whoever runs the service are told once that it has ended. The words are the builder's.
- The receipts have no such step: nothing is written down, and the page asks Stripe each time.

## The table around the turn of a month, with T25

`hosted_change_grid_test.go`, on the builds of T25 and T26 together: cancel, keep the plan, stop, keep and add an extra × 23:59, 00:01, 05:00, 09:59, 10:01 × nothing, an end, a smaller plan or the stop of the extra noted × Stripe there, away until 04:00, away until 13:00. `TestWhatIsChosenBesideThePlanHoldsAroundTheTurn` has 25 of the 300 cells, in which any two of the four sides meet; `TestSlow_WhatIsChosenBesideThePlanHoldsAroundTheTurn` has the others. What a cell expects is worked out in the test from what T24, T25 and T26 decided. The walk over the turn and the last questions are those of T24's table (`hosted_change_sweep_test.go`).

Red on the built code, 185 cells of two causes; with both put right in a throwaway copy all 300 are green:

- The page of payment, from 00:00 to 10:00 of a 1st: "You keep the plan … until March 31." beside "Cancel", though the question behind it says that the plan ends at once.
- The page of an extra in those hours, for whoever's plan has ended: "Your new month is just beginning", where a plan can be bought already (T24, N9).

My choices, where nothing was decided:

- To cancel and to stop an extra work in the first hours also where something was noted, and at once.
- "Keep my plan" that comes too late may say that the plan has ended or that the new month has begun.
