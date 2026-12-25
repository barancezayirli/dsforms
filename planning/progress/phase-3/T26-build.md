# T26: card, receipts and cancelling, as built

- Pages: `internal/hosted/billing.go`, `templates/plan_billing.html`; data in `internal/handler/change_page.go`.
- Cancelling is a choice like every other: written to `changes`, done by `finish`. Keeping is T24's
  `Keep`; pressed on the page of payment it also takes back the end of an extra alone, and leads back there.
- A turn that is over because the news of the last payment was lost gives way to the next one (`turnOf`).
  The night looks at every organization whose paid month is over here.
- Coming back from Stripe's page of the card (`?from=card`) asks Stripe once, so the new card is there at once.
- "Paid back" counts refunds, as what a subscription was paid does. A dispute that the bank decided
  against us is not counted.
- Invoices are a hundred to a page.
- Not drawn, so chosen here: "Keep the plan" as the other button of the question; "Email plan until ..."
  for an extra alone that ends; "We can't reach our payment provider right now." where a press got no answer; "Your plan has ended." after a keep that is too late.

## One test that is believed wrong

`hosted_cancel_test.go:623-624` asks for "You have a free organization already." with a full stop. Where
something is sold, the page says "...already: Acme zz-acme." and leads to its plans (T22), so the sentence
with the stop is not there. Not changed.

## After the strict look

- The turn of a choice is `pay.Standing.Turn`, and "the month has begun here and not yet at Stripe"
  is `pay.Turning`. T25 takes both over.
- "Payment and invoices" reads what is wanted from the 1st from what is noted, also while it waits.
- In a month that is unpaid an end and a smaller plan are taken back. A press from an older page
  says that a payment is missing.
- A subscription for nothing sold here is told of once each. Stripe's list of all leaves out what
  names no organization, so those are asked for apart (`Unnamed`): once a night for all, and when
  news names a customer. Only the organization's own customer counts.
