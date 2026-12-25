# T27 build: a payment fails, is disputed or is paid back

Built on phase-3/T27-build, with the tests of phase-3/T27-mend (d41f00d1), feature/phase-3 (T24, T29) and
phase-3/T26-build (ac9cd47a) merged in. H1 to H12 and G1 to G4 are built.

## Where it is
- `internal/pay/missing.go`: the two weeks, what went back, what is undone.
- `internal/stripepay`: oldest open invoice and its refused card, disputes, `GoneBack`, `PutBack` (`change.go`).
- `internal/hosted`: `failed.go` (the look), `failed_mail.go`, `failed_pages.go` (notice and `/admin/plan/fix`).
- `internal/service`: tables `missing_payments` and `payment_emails`, both new. Nothing stored is changed.

## Choices
- The night asks Stripe for refunds and disputes of 8 days: money that goes back changes no subscription.
- What Stripe refuses for good is noted (in `stripe_warnings`), asked no more, and its email is owed until it goes.
- A lost dispute counts by when it is seen: Stripe gives no time for it.
- `PutBack` takes the month's own start as the proration date, so that the sum is as before.
- Not drawn: the disputed and confirm wording, the runner's email, "Your plan has ended."

- A deletion (H12) is finished by `finishDeletion` alone (`removing.go`, `endDeleted`): the organization stays
  until Stripe has closed the bill and given back what is owed. A bill it refuses to close goes to whoever runs it.

## For the lead to try at the test account
- `PutBack`: update with `create_prorations`, then the pending prorations deleted.
- A failed charge names its `payment_method`; the recorded answers were pared of it, so only
  `refused_way_test.go` covers the reading of it.

## Red on this branch
- `change_turn_test.go:166` `TestAPlanThatIsKeptTooLate/nothing`: the old expectation; T26's 88929736 has the new one.
- `TestThePartsAreTheOnesOfTheDesign`: so on phase-3/T26-build (88929736) alone.
- `change.spec.ts:185` GRD-R11: so on phase-3/T26-build (582ce8f7) alone.
- Seen once each: `TestAPressThatWaited.../to_keep_the_plan` (about 1 run in 120), `TestAVisitorAsItIsDeleted`
  (disk I/O error on its copy of the database).

## A refund on April 1 before 10:00
It ends the plan (H3; `TestAMonthIsPaidBackByTheDayItWentBack`). The table of grid-all (a6c570c6, dbe37696) has no
red cell for it, so nothing was changed.
