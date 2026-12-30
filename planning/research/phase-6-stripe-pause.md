# Stripe: a paused subscription, over the 1st and back (T60, E8)

Tried on 2026-12-30 in Stripe's test mode, API 2026-12-16.endive (that of stripe-go v87.3.0), with test clocks. Every sum, product and person was made up; sums are in cents of a made-up price (small 1000, big 3000, extra 500 a month). `[RAN]` tried, `[DOC]` only read, `[CODE]` read in our code, `[⚠]` not checked.

## What was tried, and how
- `[RAN]` **Managed Payments works with a test clock, and no person is needed.** The customer is made on the clock, the page is opened by our own `internal/stripepay` `Checkout`, and an automated browser fills it with Stripe's test card. The subscription says `managed_payments.enabled: true`, `billing_mode: flexible`, anchor the 1st at 10:00 UTC.
- `[RAN]` The API alone can't make one: `POST /v1/subscriptions` answers 400 `parameter_unknown managed_payments`.
- `[RAN]` Every case below ran on such subscriptions. The pause is `pause_collection[behavior]=void`. Our code noted the smaller plan, the end and the changes, and read the results.
- `[RAN]` On such a subscription `default_payment_method` can't be set by the API (400, "cannot be updated for Subscriptions created by Checkout Sessions with Managed Payments enabled"). To make a payment fail, the card was put on the customer and the subscription's own one detached.

## 1. Paused mid-month, then the 1st `[RAN]`
| When (clock) | What |
|---|---|
| pause | `status: active`, `pause_collection: {behavior: void}`. One event, `customer.subscription.updated` |
| 1st 10:00 | the month's invoice is made, a **draft**. The period moves to the next month. `invoice.created`, `customer.subscription.updated` |
| 1st 11:00 | `payment_intent.created`, `payment_intent.canceled`, `invoice.updated`, `invoice.finalized` (open), `invoice.voided`, in this order |
| after | invoice `void`, 0 paid, 0 tries. No charge, nothing on the balance. `status` stays `active` and stays paused |

- No `invoice.upcoming` or `invoice.payment_failed` for a paused one; those that were not paused got `invoice.upcoming`. No `invoice.paid` where there is a sum to pay. Where the balance or credit lines cover all of it, `invoice.paid` comes and **then** `invoice.voided`.
- Each further 1st does the same (two voided months in a row).
- `[DOC]` The same is said by https://docs.stripe.com/billing/subscriptions/pause-payment: status unchanged, invoices go on and are voided, no upcoming invoice emails or webhooks.

## 2. A smaller plan or an end waits for the 1st `[RAN]`
- **Smaller plan** (our schedule), then paused: it **takes effect on the 1st at 10:00** as noted. The voided invoice is of the smaller sum. The pause stays, also when the schedule is released on the next 1st. `[DOC]` Same page: scheduled updates still take effect, and a phase change does not remove the pause.
- **Noted while paused** (`ChangeLater` on a paused one, over big+extra): taken, and happens the same way.
- **End** (our `CancelAtEnd`), then paused: the end happens at the turn, `customer.subscription.deleted`, no invoice, nothing charged. `pause_collection` is still on the object. It can't be removed: 400 `invalid_canceled_subscription_fields`. Restoring has nothing to resume.

## 3. A bigger plan or an extra while paused `[RAN]`
**Charged at once and paid.** The pause does not reach the invoice of a change made with `always_invoice`.

| Asked by our `Change` | Charged |
|---|---|
| small to big on the 20th, month paid | 769 (lines -384, +1153) |
| then an extra | 192 |
| small to big on the 14th, **in a month whose invoice was voided** | 1065 (lines **-533**, +1598) |

- The last row: Stripe credits "unused time" of the old plan although that month was never charged. It is the same after resuming: whoever upgrades in the rest of a voided month pays 1065 and not 1598.
- Our `Preview` shows the same sums, and our `Change` goes through, because the status is `active`.

## 4. An invoice that was open or failing at the pause `[RAN]`
**The pause does nothing to it.** `[DOC]` Same page: invoices from before the pause go on being retried unless voided.

| Case | What happened while paused |
|---|---|
| Stripe's tries on | tried again: 8 tries 13 days after the turn, 9 in all, then `customer.subscription.deleted`. The subscription is `canceled`, the invoice stays `open`, and it can't be resumed |
| Stripe's tries on, the card good again | **the retry takes the money** (1000): invoice `paid`, `active`, still paused |
| `auto_advance=false` on it (our `StopTries`) | no try, `past_due` over the 1st (the new month's invoice is voided beside it). Resumed: `past_due`, the invoice still open |
| the same, the card good again, then our `PayAgain` | **paid while paused** |
| the open invoice voided by us | `active` at once, still paused, no more tries |
| resumed with the invoice open, tries on | retries go on; canceled after the last one |

What follows the last retry is a setting of the account; this sandbox cancels `[RAN]`. That of the live account was not looked at `[⚠]`.

## 5. Resumed `[RAN]`
| Resumed | At once | Later |
|---|---|---|
| mid-month, after a voided 1st | nothing: no invoice, no waiting line, balance 0. One `customer.subscription.updated` | the next 1st: the whole month, paid |
| mid-month, before any 1st passed, pause and resume within one month | nothing | the next 1st: paid |
| on a 1st after the void (13:00) | nothing; that month stays voided | the next 1st: paid |
| **at 10:30 on a 1st**, the invoice still a draft | | **that draft is charged at 11:00, the whole month** |

Paused at 10:30 on a 1st, with the draft made: it is voided, nothing is charged.

`[⚠]` Resumed on a 1st before 10:00 UTC: not run. By the above, that day's invoice is charged. Our own month begins at 00:00.

## 6. Twice `[RAN]`
Pause, resume, pause, over the 1st, resume, over the 1st: each voided month and each charged month as above. A second pause or resume in a row is answered normally; one event came of the two.

## 7. What the customer is sent
- `[⚠]` Nothing can be seen in test mode. No event of Stripe says that an email went out.
- `[DOC]` https://docs.stripe.com/payments/managed-payments/how-it-works: Link always sends receipts, invoices and refund notes after a payment, and some subscription emails. Renewal, expired-card and failed-payment emails are settings of the account. With renewal emails off, one still goes before the 12-month anniversary (6 and 12 months in Australia and the UK).
- `[DOC]` The pause page: no upcoming invoice emails for invoices of a paused time. Neither page speaks of an email about the pause itself.
- So a retry or a change that is paid during a pause brings a receipt `[⚠]` (follows from the two lines above).
- `[DOC]` The customer can also cancel, and change the card, on Link's own site, suspended or not.

## E7 to E9
| Line | Holds? |
|---|---|
| E7 steps, emails and lists wait | not a matter of Stripe; not looked at |
| E8 "paused, invoices of that time are void" | **yes** for the invoices of the month. **No** for a change paid at once (3) and for an invoice from before (4) |
| E8 "what it paid is not paid back by itself" | yes. But a later change credits unused time of a voided month (3) |
| E8 "restored: charged again from the next 1st" | yes mid-month. **No** between about 10:00 and 11:00 of a 1st. Not possible once the subscription ended (a noted end, or the last retry) |
| E8 "Stripe is away: tried again" | ours; not looked at. The draft hour makes a late pause count: voided if it arrives before 11:00 on the 1st, charged and paid if after |
| E8 "the month's end and the nightly comparison know the pause" | nothing reads `pause_collection` today (below) |
| E9 twice | Stripe takes a second pause or resume without complaint; on a canceled one both fields are refused (tried for resume) |
| "A suspended organization is not charged" (§6) | **not by the pause alone**: see 3, 4 and the pages below |
| §5 "pausing does something else on the 1st than its guide says" | it did what the guide says |

## What in our code would misread it, or go on charging
1. `[CODE]` `stripepay/read.go` `summary` does not read `pause_collection`. `[RAN]` A paused one reads `Active`, all its prices, and a `PaidUntil` that moves on each month, though nothing was paid; the voided month is in no `Payments`. After resuming mid-month it reads as a paid plan until the 1st.
2. `[CODE]`+`[RAN]` **A void invoice is not taken for a failed one.** `invoice()` makes it `InvoiceClosed`, `paid()` leaves it out, `Stands` has no `Failed`. `invoice.voided` is listened to and only gives a reason to look. The bill list shows each such month as "closed" with its sum (`hosted/billing.go` `stateOf`).
3. `[CODE]` `hosted/failed.go` `whatIsMissing`, for a subscription that was late when it was paused, goes by the invoice alone:
   - `tryAgain` calls `PayAgain` on the seventh day, or with a new card: that takes the money while paused (`[RAN]` in 4);
   - owners are written that the payment did not go through;
   - 14 days after it first failed `endUnpaid` cancels the subscription, so there is nothing to resume;
   - an organization restored after those 14 days is past the end already: one try, then ended.
4. `[CODE]` `hosted/change_press.go` is the one place that calls `Change`, and nothing in it or in `stripepay` knows of a pause. E6 closes the pages to a suspended organization. A restored one in a voided month gets the upgrade of 3.
5. `[CODE]` A payment page that is open at the suspension can be paid for up to 24 hours (`checkout.go`); what it makes is not paused. `EndCheckout` ends one.
6. `[RAN]` A change that waits for the bank (`pending_update`, 23 hours) **stays payable under a pause**: its invoice paid gives the bigger plan and takes the money (769), still paused. `DropWaiting`, before or after the pause, voids it. See 12.
7. `[CODE]` More than one subscription of an organization (`hosted/look.go` `counts`): E8 says "its subscription".
8. `[CODE]` A month paid back in full, or a dispute that is lost or two weeks open, ends the subscription whether it is paused or not (8).

## 8. A refund or a dispute during a pause
All on a month paid before the pause. `[RAN]` Stripe keeps the pause and `status: active`, and voids the next 1st as before.

| Case | Our read (`StandsDue`) `[RAN]` | What the program then does `[CODE]`, not run |
|---|---|---|
| all paid back (`PayBack`) | `Ended`, gone back | `hosted/failed.go` `endPaidBack` calls `EndNow`: the paused one is cancelled, nothing is left to restore |
| part paid back (`PayBackPart`) | `Active` | nothing |
| disputed, open | `Late` | owners are written; ends on the 14th day, paused or not |
| dispute won | `Active` | nothing |
| dispute lost | `Ended`, gone back | as with all paid back |

The test clock does not stamp refunds and disputes (they carry the real date). So the 14 days, and a refund of a month that is over, could not be tried `[⚠]`.

## 9. Waiting lines and balance when the month's invoice is voided `[RAN]`
| At the pause | After the void | Next paid 1st |
|---|---|---|
| waiting lines, a charge (-578, +1734) | **gone** | 3000, the month alone: 1156 is never charged |
| waiting lines, a credit (-1733, +578) | **gone**, nothing on the balance | 1000: the customer's 1155 is lost |
| credit on the balance, 300 or 5000 | stays | used (paid 700; paid 0) |
| debt on the balance, 200 | stays | charged with it (1200) |

## 10. `PutBack` `[RAN]`
Right in all four: paused after a change in a paid month; a change made and paid back in a voided month, paused and resumed; the same after a smaller plan had begun under the pause. The smaller plan is back, no line waits, balance 0, the pause stays, the next 1st is as it would be.

## 11. `EndNow` on a paused one `[RAN]`
- With a failing open invoice: cancelled, the invoice voided, no further try, nothing charged.
- A `DELETE` alone (no void): the invoice stays `open`, `auto_advance` turns false, no further try.
- At 10:30 on a 1st, the invoice a draft: cancelled, nothing charged by 1 March, but **the draft stays a draft** (`auto_advance` still true). `EndNow` voids open ones only `[CODE]`.

## 12. A waiting change, more `[RAN]`
Left alone under the pause it runs out as without one: invoice void, `customer.subscription.pending_update_expired`. Paid with `POST /v1/invoices/{id}/pay` with no parameters (the only form Managed Payments takes) and a good card on the customer; its hosted page was not filled in `[⚠]`.

## Not tried `[⚠]`
A bank confirmation on the hosted page; `resumes_at`; live mode. Stripe's other pause (`POST /v1/subscriptions/{id}/pause`, status `paused`) is another thing and was not run: `[DOC]` https://docs.stripe.com/billing/subscriptions/pause stops invoices altogether, credits unused time unless told not to, and refuses a subscription with a schedule.

## Tried later
2026-12-30, test account, API 2026-12-16.endive: `pause_collection` and `metadata` in one request are both taken, other metadata stays, also while a change waits for the bank (`pending_update`); `pause_collection=""` with an empty mark in one request takes both away. Not tried: a subscription made through Managed Payments.
2026-12-30, test account with a test clock: the pause and our mark both survive the 1st when a schedule brings a smaller plan, noted before the pause or after it, and stay after the schedule has let go.
2026-12-30, test account with a test clock: the price of a paused subscription can be changed, with `proration_behavior` `none` and `create_prorations`. The pause stays, nothing is billed at once, and after the pause the next month is billed at the new price, with the prorations where there are some.
