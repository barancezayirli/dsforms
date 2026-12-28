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

## Recorded for the tests (2026-12-24, API 2026-12-16.endive)
The answers are in internal/stripepay/stripetest/testdata, with made-up names in the place of ours.
- `[RAN]` **The sums.** The first payment is a share of one month counted from its own start: of 28 days for somebody who comes on 31 January. A change is a share of the month that ends on the 1st, and what is credited is a share of what was charged, not of the price. Each line is rounded by itself.
- `[RAN]` **A page over the 1st can still be paid**, and is then for the whole new month: 21 was shown when it was opened, 1000 was taken, and the subscription runs from 1 February 10:00 to 1 March 10:00. So E26 holds only if we end the page ourselves: `expires_at` takes any time from 30 minutes after opening on.
- `[RAN]` **Too small to take, also in the middle of a month:** an extra for 15 begins at once, its invoice is paid with 0, and the 15 are on the balance. But the preview says `amount_due` 15: it doesn't say that nothing is taken today.
- `[RAN]` **The moment of a sum:** `proration_date` an hour back gives the same sum in the preview and in the change.
- `[RAN]` **Several things noted.** A second schedule: 400. An item changed while one is on: accepted, and an extra that is added then is also in what is noted (this one was tried by itself and is not in testdata). An end while one is on: 400, also in the month after its change has begun. A schedule made while the end is noted: **accepted**, and `cancel_at_period_end` then says false although the subscription still ends. Only `cancel_at` tells.
- `[RAN]` **The bank asks.** `pending_update` names only the items that change. Any other change drops it, also one that is refused itself: its invoice is void. A monthly payment that waits: our own `pay` answers 402 `invoice_payment_intent_requires_action`, and the number of tries stays 0.
- `[RAN]` **An open invoice paid on its page with another card:** paid, active again. But the plan keeps its old card, and so does the customer; the next month was refused again.
- `[RAN]` A subscription that is late can be cancelled for the end.
- `[RAN]` **Asked twice.** The search for a customer finds one only about a minute after it was made. A refusal of the card (402) is kept for its key like a 500; what is refused for its form isn't.
- `[DOC]` Stripe's library writes a log of its own to stderr unless it is told not to, and tries again by itself with pauses (read in its code, v87.3.0).
- `[RAN]` **News** was read from the list of events. It has the version of the account (2024-06-20 here), where an invoice names its subscription in other fields. The news of a dispute names the payment and no customer.

## Tried after the review
- `[RAN]` A card that is refused has more codes than `card_declined`: `expired_card`, `processing_error` and `incorrect_cvc` came back too. All are 402 with the type `card_error`.
- `[RAN]` Paying back a payment that is disputed says `succeeded` and gives back only what isn't disputed: 9 of 234.
- `[RAN]` Voiding the invoice of a change that waits for the bank drops the change: `pending_update` is gone, the plan as before.
- `[RAN]` For about an hour after the 1st at 10:00 the month's invoice is a draft. A subscription ended in that hour leaves it a draft: nothing was charged in the three hours that followed.
- `[RAN]` A setting taken off a product: the news names only what is left, and what was there before in `previous_attributes.metadata`.
- `[RAN]` `charges` by customer says in one list which payments were paid back or disputed, and `invoice_payments` finds the invoice of one.
- `[RAN]` `billing_cycle_anchor_config` with an hour alone: a sign-up at 12:58:17 made every month turn at 10:58:17. Minute and second 0 have to be sent too.
- `[RAN]` `proration_date` before the month that runs now, such as from a page that was opened before the 1st: 400, without a code or a field.
- `[RAN]` A change that the bank refuses leaves a failed charge in the customer's list of charges, but no invoice.
- `[RAN]` An invoice has ten lines in itself and says `has_more`; the rest is at `invoices/<id>/lines`. The twelve items of a subscription came whole, also in the list.
- `[RAN]` A price with parts of a cent has no `unit_amount` at all, only `unit_amount_decimal`. One in steps has neither.
- `[RAN]` A refund can answer `pending` and stay so, while the charge counts it as given back at once. Paying back a disputed payment a second time: 400 `charge_disputed`.
- `[RAN]` `previous_attributes.metadata` has a setting that is new as `null`.
- `[RAN]` The time of a charge is the real one, also for a customer in a test clock.
- `[DOC]` The smallest sum of a payment depends on the currency of the bank account that is paid out to, not only on the price's own (https://docs.stripe.com/currencies). So a page can't know it exactly.
- `[RAN]` A change can carry a mark of ours. With `error_if_incomplete`, `metadata` in the same request is on the subscription only if the change went through, and each invoice from then on keeps it as it was (`parent.subscription_details.metadata`). With `pending_if_incomplete` the mark is not on the subscription yet, but in `pending_update.metadata` and on the open invoice in the same place. The subscription gets it when the bank has confirmed; closing the invoice drops it (recorded: `mark.json`, `markbank.json`; the same with API 2026-09-30 and 2026-12-16). An invoice also takes metadata of its own. So "was this change made?" is answered by a paid invoice with its mark, not by comparing prices.
- `[RAN]` A preview where nothing changes, with the same prices or with none named, is the invoice of the next month (`period_end` and `created` are the 1st), and not of today. With less noted for the 1st it is that smaller sum. With an end noted: 404 `invoice_upcoming_none`. A smaller plan, or an extra taken away, gives a credit with nothing due (recorded: `same.json`; the extra that is taken away was only looked at).

## Not checked
- `[⚠]` What a customer can change with Link outside of our pages. The design doesn't count on it (E25: the next look writes down what Stripe says).
- `[DOC]` The header of signed news. The `stripe` command would have used a login of its own, so it wasn't used. The proof is made as Stripe documents it, and is the same that its own library makes.
- `[⚠]` What Stripe's message about a wrong key shows of it. The tests take it that its first and last letters are there, so none of the message goes into our log.
- `[DOC]` A dispute that is lost. (Won: tried, see the end.)
- `[⚠]` The smallest sum in another currency than ours.

## Asked again on 2026-12-25 [RAN]

- Subscriptions, or invoices, of a customer that this account never had: 400 `resource_missing` with `param: customer`, not an empty list. Of a customer that was deleted: an empty list.
- One subscription that this account never had: 404 `resource_missing`.
- After the customer's email was changed, the next invoice has the new one as `customer_email`; the card's billing email stays the old one. `receipt_email` is empty on both. Receipts of Managed Payments are sent by Link "directly to the customer" [DOC: docs.stripe.com/payments/managed-payments]. Which address that email itself goes to can't be seen in test mode [⚠]: to be looked at with the first live payment.
- `[RAN]` **Over a turn (2026-12-25).** `pending_update.expires_at` is the earlier of 23 hours and the subscription's turn. At the turn the change that waits is gone and its invoice void, and the month goes on at the old price: nothing can be paid late. A difference under 0.50 USD isn't asked of the bank: the change is done at once, its invoice says "paid" with 0 paid, and the sum goes to the customer's balance.
- `[RAN]` A schedule takes a price that is no longer for sale, whether it was archived before or after it was noted, and charges it on the 1st.
- `[RAN]` **A dispute that was won** (evidence `winning_evidence`): the dispute says `won` and its `balance_transactions` have the sum taken and given back, but the charge says `disputed: true` for good. So whether money is lost is read from the dispute's own `status` (`won` and `warning_closed` lose none), never from the charge's mark. The list of disputes takes `charge` and `payment_intent` as filters.
- `[RAN]` **When a dispute was won (2026-12-27).** Open, its `balance_transactions` are one: `amount` below zero, `type: adjustment`, `reporting_category: dispute`, `created` as that of the dispute. Won, that one is as it was, and there is a second one: the same `amount` above zero, `type: adjustment`, `reporting_category: dispute_reversal`, `created` when it was won (13 s after the first here). The dispute's own `created` stays. So the moment at which the money came back is known for good, and needs no note of ours.
- `[RAN]` After a dispute was won its payment is paid back as any other: a part (50 of 369) and then all that was left succeeded, and the charge is `refunded: true`. Only one that is open or lost is refused.
- `[RAN]` **A card that was removed (2026-12-25).** For a moment the subscription still names it as `default_payment_method`, and expanded it has its brand and last four digits, but its `customer` is null. Then Stripe takes it off the subscription by itself and sends `payment_method.detached` and `customer.subscription.updated`. A new month that finds no card: the subscription is `past_due`, the invoice open with a try counted (`attempt_count` 1), its payment `requires_payment_method` without a last error, and `invoice.payment_failed` is sent; Stripe's own later tries count on. Paying an open invoice then gives 400 with code `missing` and param `card`, and counts a try (`attempt_count` 1). With the removed card given by its id: 400, no code, param `payment_method`. A dearer price for the subscription: 400 `resource_missing` with **no** param, unlike a customer or a subscription that isn't there.
- `[RAN]` Closing (`void`) an invoice twice, or paying a closed one, is 400 `invalid_request_error` with neither code nor param.
- `[RAN]` An invoice item belongs to an invoice only where it names it (`invoice`): else a new invoice has a sum of 0 and is `paid` as soon as it is finalized.
- `[RAN]` **A change that was given back (2026-12-25).** After its payment is refunded, Stripe goes on counting it as paid: with the former price put back by `proration_behavior=none` the 1st is right, but the same change again costs 0. With `create_prorations` and its two pending invoice items deleted, the same change costs what it did, and the 1st has the former price. So also for a subscription of Managed Payments. An item that is deleted twice is `resource_missing`.
- `[RAN]` An update of a subscription refuses a price that is off sale ("The price specified is inactive"), and one whose product is archived, also where that was its price before. A schedule takes it (above).
- `[RAN]` **An inquiry (2026-12-25).** The charge says `disputed: true`, the dispute `warning_needs_response`, and its `balance_transactions` are empty: no money is taken. A dispute has taken it at once.
- `[RAN]` **What is noted for a month that is unpaid (2026-12-25).** A `past_due` subscription, also of Managed Payments, takes an end (`cancel_at_period_end`) and lets it be taken back, and takes a schedule with a smaller plan and lets it be released. It stays `past_due`, and its invoices stay as they were.
- `[RAN]` **Payment pages of a customer that isn't there (2026-12-25).** The list of pages (all, or the open ones) and a new page are 400 `resource_missing` with `param: customer`, both for a customer that never was and for one that was deleted. That is unlike subscriptions and invoices, whose list is empty for one that was deleted. A price that never was: the same code with `param: line_items[0][price]`.
- `[RAN]` **A preview of a price that is off sale (2026-12-25).** `invoices/create_preview` refuses an inactive price (400, `param: subscription_details[items][0][price]`) and a price of an archived product (400, no `param`), as the update does. So a sum can't be named for such a price: the prices are read again.
- `[RAN]` **A plan added in the last minute of a month (2026-12-25, with a clock).** Email alone since the month before, and a plan added beside it on the 1st at 09:59, a minute before the month turns. The preview is 0, with one line of 0. The change with `error_if_incomplete` answers `active` at once; its invoice is a `subscription_update`, `paid`, with `total` 0, `amount_paid` 0 and `attempt_count` 0. At 10:00 comes the usual `subscription_cycle` as a draft with both prices whole, which is paid an hour later.
- `[RAN]` **An ended subscription (2026-12-27).** It takes new `metadata` (200, still `canceled`). Anything else sent with it is refused: 400 `invalid_canceled_subscription_fields`, "A canceled subscription can only update its cancellation_details and metadata."
- `[RAN]` **News of a schedule (2026-12-27).** Making or releasing one sends `customer.subscription.updated`, with `schedule`. Phases of it that are changed by hand send only `subscription_schedule.updated`.
- `[RAN]` **An end for a later month, by hand (2026-12-27).** `cancel_at` two months away, then `cancel_at_period_end=false`: taken, and `cancel_at` is gone. The same with ours put over it (`cancel_at_period_end=true`, which makes `cancel_at` the end of the month): `false` takes it away, and the later end doesn't come back.
- `[RAN]` **A discount by hand (2026-12-27).** 50% off a month of 1100: `subtotal` 1100, `total` 550, `amount_paid` 550, `starting_balance` and `ending_balance` 0, and `total_discount_amounts` has one `amount` of 550. The line keeps its `amount` of 1100 and has the 550 in `discount_amounts`. So what is less than the lines is no credit from the balance.
- `[RAN]` **A month that is given up by hand (2026-12-27).** The open invoice of a `past_due` subscription is voided, or marked as uncollectible: the subscription is `active` at once, and still so 15 days later.
- `[RAN]` **A customer that was deleted (2026-12-27).** A new customer with the idempotency key of the deleted one gives the deleted id back. A payment page and the page of the card (`billing_portal/sessions`) for it are 400 `resource_missing` with `param: customer`.
- `[RAN]` **A smaller plan over an end for a later month (2026-12-27).** A schedule made from a subscription with an end by hand two months away has `end_behavior=cancel` and one phase up to that later end. Then the phases of ours (this month with the old price until its end, one month with the smaller, `proration_behavior=none`) with `end_behavior=release`: taken, and the `cancel_at` of the subscription is gone. So the end needn't be taken back first, as long as `release` is sent with the phases. Where it is taken back first, the schedule is made with `release`.
- `[RAN]` **A discount on two lines (2026-12-27).** Lines of 1100 and 700. 50% off: `subtotal` 1800, `total` and `amount_paid` 900, `total_discount_amounts` one of 900, and in `discount_amounts` of the lines 550 and 350. 10.00 off: 800, one of 1000, and 611 and 389, in proportion and with the right sum.
- `[RAN]` **The tax code of a product (2026-12-28).** A product that is made without one has `tax_code: null`. A payment page of Managed Payments for its price is refused: 400 `invalid_request_error` with neither code nor param, and only the message says that the product tax code is missing. One with a tax code that isn't eligible, such as general goods or general services, is refused in the same way, and the message says that it is ineligible for Managed Payments. With the code of software as a service for a business the page opens. The product itself takes each of them without a word, and nothing on it says whether it is eligible.
- `[RAN]` **That refusal is kept for its key (2026-12-28)**, unlike one of a request that is wrong in its form: with the product mended the same request under the same key was refused again, and under a new key the page opened. How long is what holds for every answer that Stripe keeps: a day `[DOC]`.
- `[RAN]` **Such a product and a subscription that runs (2026-12-28)**, bought through a payment page of Managed Payments, on a test clock, with a product without a tax code and then with an ineligible one (general services). `invoices/create_preview` takes both, so a page shows a sum for what can't be bought. A bigger plan (`always_invoice`, `pending_if_incomplete`) is refused: 400 `invalid_request_error` with neither code nor param, "Invalid subscription_items[0]: the product tax code is missing. …" or "this product tax code is ineligible for Managed Payments. …". Nothing is charged and the subscription is as it was. An extra as a further item is refused in the same way, also with `subscription_items[0]`. With the product mended the same key gets the refusal again.
- `[RAN]` **Such a product in the phases of a schedule (2026-12-28).** A smaller plan from the turn on: 400 with neither code nor param, "Invalid phases[1].items[0]: this product tax code is ineligible for Managed Payments. …", in the same words where the tax code is missing. The schedule that was made before with `from_subscription` stays as it was made, and at the turn the old plan goes on and is paid.
- `[RAN]` **The tax code of what was sold stays (2026-12-28).** `tax_code=""` on a product that Managed Payments has sold: 400 with neither code nor param, "This product's tax code cannot be updated to a Managed Payments ineligible code because the product has already been used with Managed Payments." There is no news of it.
- `[⚠]` Not tried: taking the tax code off a product that was never sold; another code for one that a payment page is open for, or that is only noted for the 1st; an ineligible code for one that was sold (the words above say that it is refused too); and whether a refused schedule keeps its key. The Stripe of the tests takes it that it does.
