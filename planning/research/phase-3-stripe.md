# Stripe as the seller: what was tried

Tried on 2026-12-24 in a Stripe test account, API 2026-09-30.endive, with Managed Payments, test clocks and a real browser. Every sum and product was made up. `[RAN]` tried, `[DOC]` only read, `[⚠]` not checked. Ids, keys and the account stay out of this file.

## The first payment
- `[RAN]` Checkout, `mode=subscription`, `managed_payments[enabled]=true`, `subscription_data[billing_cycle_anchor_config]` = day 1 at 10:00 UTC, `proration_behavior=create_prorations`: only the days left are taken, then the whole sum on the 1st.
- `[RAN]` On the 1st before 10:00 UTC the first payment covers only the hours up to 10:00; after 10:00, the month up to the next 1st.
- `[RAN]` Days left below the smallest sum Stripe takes (0.23 and 0.07 were tried): the page says "added to next invoice" and "You won't be charged today". The subscription is active, its invoice is paid with 0 due, and the sum is on the customer's balance for the next invoice. `payment_status` says `paid` all the same.
- `[RAN]` A page lives 24 hours by the real clock. Only an open one can be ended; for one that is ended or paid, 400: read it instead.
- `[RAN]` Pages show dates in the customer's own time and sums in their own currency; the subscription stays in ours. That is why the payment is at 10:00 UTC and not at midnight.
- `[RAN]` The pages and the bank statement carry the display name of the Stripe account.

- `[RAN]` `billing_cycle_anchor_config` with an hour alone takes the minute and the second from the moment the subscription began: 10:58 and not 10:00. Both have to be sent as 0.
- `[RAN]` A bigger plan by our own client took 4.2 of its 10 seconds; every other call under 3.

## Changing
- `[RAN]` `invoices/create_preview` gives exactly the sum that is taken afterwards.
- `[RAN]` A bigger plan, or an extra: `proration_behavior=always_invoice` with `payment_behavior=error_if_incomplete`. Paid at once. If the card is refused: 402 `card_declined`, the plan unchanged, no invoice left.
- `[RAN]` If the bank wants a confirmation: 402 `subscription_payment_intent_requires_action`, nothing changed. Asked again with `pending_if_incomplete`: the plan stays, `pending_update` lives for 23 hours, and the invoice's `hosted_invoice_url` lets the customer confirm. The bigger plan is there once it is paid.
- `[RAN]` For a card that is simply refused, `pending_if_incomplete` leaves an open invoice that Stripe tries again. So it is used only after `requires_action`.
- `[RAN]` A smaller plan or a stopped extra for the 1st: a schedule made from the subscription, two phases, `end_behavior=release`, no proration. It began on the 1st, with one invoice of the new sum.
- `[RAN]` While a schedule is on, cancelling is refused. Release it first. A schedule stays on for the month after its change: release it once the change has begun.
- `[RAN]` `cancel_at_period_end` true, then false: everything as before.

## The card
- `[RAN]` The short form of the customer page (`payment_method_update`) changes only the customer's card, not the one the plan is paid with, and the API refuses to set that one. On the full page, at the plan, "Change payment method" does it, and that card paid the next month.
- `[RAN]` Adding a card there is not enough: it has to be chosen for the plan and saved.
- `[RAN]` A setting of our own for that page has no "Pause" and no "Cancel".

## A payment that fails
- `[RAN]` Refused on the 1st: `past_due`, the invoice open, one try. The next try follows the account's own setting, unless `auto_advance=false` is set on that invoice: then there was none in the 7 days that followed, and `invoices/{id}/pay` tries when we say.
- `[RAN]` Wants a confirmation on the 1st: `past_due`, the payment `requires_action`. Confirmed on the invoice's page: active again.
- `[RAN]` Ended with `DELETE`: `canceled` at once, but its open invoice stays open until it is voided. Ended a second time: `resource_missing`.

## Paid back, disputed
- `[RAN]` Paid back in part or in full: the subscription stays active and the invoice stays paid. Only the charge says so (`amount_refunded`, `refunded`).
- `[RAN]` Disputed: the subscription stays active and the invoice paid. The disputed sum was not the sum that was paid (2.25 of 2.34), so the two are never compared.

## Asking twice
- `[RAN]` Three requests at once with one key: one is done, the others get 409 `idempotency_key_in_use`. The same key with other values: 400 `idempotency_error`.
- `[RAN]` News carries the API version of the account unless its address was made with one. We read only the id and ask.

## Tried after the review
- `[RAN]` A card that is refused has more codes than `card_declined`: `expired_card`, `processing_error` and `incorrect_cvc` came back too. All are 402 with the type `card_error`.
- `[RAN]` Paying back a payment that is disputed says `succeeded` and gives back only what isn't disputed: 9 of 234.
- `[RAN]` Voiding the invoice of a change that waits for the bank drops the change: `pending_update` is gone, the plan as before.
- `[RAN]` For about an hour after the 1st at 10:00 the month's invoice is a draft. A subscription ended in that hour leaves it a draft: nothing was charged in the three hours that followed.
- `[RAN]` A setting taken off a product: the news names only what is left, and what was there before in `previous_attributes.metadata`.
- `[RAN]` `charges` by customer says in one list which payments were paid back or disputed, and `invoice_payments` finds the invoice of one.
- `[DOC]` The smallest sum of a payment depends on the currency of the bank account that is paid out to, not only on the price's own (https://docs.stripe.com/currencies). So a page can't know it exactly.
- `[RAN]` A change can carry a mark of ours. With `error_if_incomplete`, `metadata` in the same request is on the subscription only if the change went through, and each invoice from then on keeps it as it was (`parent.subscription_details.metadata`). With `pending_if_incomplete` Stripe leaves the metadata out without a word: there the mark goes on the open invoice itself. So "was this change made?" is answered by a paid invoice with its mark, not by comparing prices.

## Not checked
- `[⚠]` What a customer can change with Link outside of our pages. The design doesn't count on it (E25: the next look writes down what Stripe says).
- `[⚠]` Whether paying an open invoice with another card on its page also makes that the plan's card.
- `[⚠]` News itself, sent by Stripe to an address of ours. Tried when `News` is built.
