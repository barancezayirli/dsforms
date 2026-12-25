# T27 build: a payment fails, is disputed or is paid back

Built on phase-3/T27-build, with the tests of phase-3/T27-mend up to 8f7a9442. H1 to H11 and G1 to G4 are built;
H12 waits for T29.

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

## For the lead to try at the test account
- `PutBack`: update with `create_prorations`, then the pending prorations deleted.
- A failed charge names its `payment_method`; the recorded answers were pared of it, so only
  `refused_way_test.go` covers the reading of it.

## Red on this branch
- `hosted_cancel_test.go:678` `TestAThirdFreeOrganizationIsNotMade`: so on phase-3/T26-build alone.
- `hosted_buys_anew_test.go:152`: forbids any request to `/refunds`, and the night asks for them (first choice).
- `hosted_change_test.go:212` `TestTheNamedSumIsTakenOrNone/a_higher_price,_not_heard_of`: since the mend's
  stripetest refuses a price that is no longer for sale.
