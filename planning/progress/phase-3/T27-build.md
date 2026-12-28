# T27 build: a payment fails, is disputed or is paid back

Built on phase-3/T27-build, with T27-mend, feature/phase-3 and T26-build merged in: H1-H12, G1-G4, I, J, K.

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
- For the lead to try: `PutBack`'s proration, and the `payment_method` a failed charge names.

## The turn of the month (I1 to I6, J1 to J4)
- One walk over the months (`pay/missing.go`, `months`) says what each should have been for, and whether
  one went back whole in its time, since which the plan is over. `MonthGone`, `Undone`, `Due` and
  `DueSince` ask it.
- What was billed beyond that goes back once: to the card what the card paid (a refund marked as ours),
  to the customer's balance what a credit paid (a transaction marked with the invoice).
- While a month is put back, what is wished from a 1st on is in `Later`, with that 1st in `NextFrom`: pages,
  presses and the standing go by it. Once the 1st has passed the row moves on (`movedOn`).
- The row names its `Subscription`, and each reader goes by it, the extras query too; '' (older rows) means
  whichever stands. A newer note hands an unfinished one to whoever runs the service (`handsOn`).
- A month still a draft when its plan ends is never charged; what a credit line paid of it goes to the balance.
- Every way to a page of Stripe asks again who is there.

## Red on this branch (K)
- `turn_waits_test.go:180` was the test's: the control had its choice noted at Stripe, past our page. It
  presses our page now, which knows its own choice.
- "Email stopped" was the test's: the lines `PutBack` left are 2200, May and June are 1100 each. Every cell
  has its exact sums now, July and the balance too.
- Red, one decision: killed between the two lines that `PutBack` deletes, and off until May, 3300 are lost.
  `TestAWishKeepsItsDateThoughNothingRunsUntilMay`, "cancelled" and "Email stopped", after request 29.
- Seen under a load above 70, pass alone: `TestKilledAtEachStepOfAMonthThatFails`, `TestAPlaceLost...`,
  `TestAWrongPasswordIsCounted...`, `TestTheQuestionSaysWhatIsLeftInOneSentence`.
