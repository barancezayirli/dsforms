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
- A lost dispute counts from when the bank took the money.
- `PutBack` takes the month's own start as the proration date, so that the sum is as before.
- Not drawn: the disputed and confirm wording, the runner's email, "Your plan has ended."
- A deletion (H12) is finished by `finishDeletion` alone (`removing.go`, `endDeleted`): the organization stays
  until Stripe has closed the bill and given back what is owed. A bill it refuses to close goes to whoever runs it.

## For the lead to try at the test account
- `PutBack`: update with `create_prorations`, then the pending prorations deleted.
- A failed charge names its `payment_method`; only `refused_way_test.go` covers the reading of it.

## The turn of the month (I1 to I6)
- One walk over the months (`pay/missing.go`, `months`) says what each should have been for. What was
  billed beyond it goes back once: to the card what the card paid (a refund marked as ours), to the
  customer's balance what a credit paid (a transaction marked with the invoice).
- An invoice that isn't paid yet says nothing of what was charged: the change stays noted until it is.
- A month still a draft when its plan ends is never charged; what a credit paid of it goes to the balance.
  Not tried at the test account: that Stripe leaves such a draft, and never finalizes it later.

## Tests thought wrong
- `turn_grid_test.go`, the 14 cells "plan off, Big; 1+3 back": buying Big took the note back at Stripe, so
  nothing holds it that could be put back.
- `turn_rest_test.go:343` (`monthsAre`, 6 cells of the second change): April has two charges there by
  construction, both given back; it allows one. With that alone relaxed they pass.
- `paid_back_test.go:345` expects April to go on after March's dispute is lost; I4 (`turn_test.go`) says it has ended.

## Red on this branch
- Seen on phase-3/T26-build alone: `TestAPlanThatIsKeptTooLate/nothing`, `TestThePartsAreTheOnesOfTheDesign`,
  `change.spec.ts:185` GRD-R11. Not run again since feature/phase-3 (1bbb0d20) came in.
- Seen once each: `TestAPressThatWaited.../to_keep_the_plan`, `TestAVisitorAsItIsDeleted` (disk I/O error).
