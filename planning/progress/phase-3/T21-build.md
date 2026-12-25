# T21 · build stage, with the strict review's findings (branch phase-3/T21-mend)

## Where it is
- `pay.Stands` (standing.go): what counts, and what begins when (a 1st at 00:00 UTC). `pay.GoesBack`
  (twice.go): how much of a payment of an ended subscription comes back. Worked out once, kept in the note.
- `service`: `Settle`, `Standing`, `KeepCustomer`, `Sold` (standing.go); `NoteDeleted`, `WasDeleted`
  (deleted.go); what outlives a stop, second subscriptions and warnings (outlives.go). Read a plan or
  extras of an organization through `InForce` or `Agreed` only.
- `hosted.Look` (look.go) is the one way in; `lookAtCustomers` goes through news, `compare` is the night's.

## For T22 and later
- Keep the customer (`KeepCustomer`) before opening a payment page, then call `Look` on the way back.
  What a look gives more room is let in at once.
- `Look` returns an error where it isn't known how it stands: show `plan.pay.closed` or go on asking.
- A late month keeps `Failed` = the open invoice's time; T27 counts the days from it.
- **T29 calls `noteDeleted(tx, id, m.now())` in the write that deletes an organization.**
- `pay.NextPayment` (T22) is not used here: the days of a payment are those of its invoice's lines.

## Decisions
- Ended for being nobody's is only what is noted as deleted. Every other unknown one with a product of
  ours: one email, nothing ended.
- Only a round believes that a subscription is gone; a mark is of one night. The mark is in memory.
- The night asks by id about those whose entry in the list differs, the marked ones and a seventh.
- A list entry has of a price that is noted for later the id alone.
- A comparison asks: what the list says other than what is kept (also the running month), and one in
  seven by its id. Failed ones are asked last (in_turn.go, in memory).
- Deleting what waits, for one that may have paid, is put off until the comparison has settled it
  (put_off.go). The nights in a row are rows of `stripe_warnings`, one per day. Held ones aren't put off.

## Sources
- The guide's event names: held against Stripe's list by the lead on 2026-12-25.
- A customer that never was: 400 `resource_missing`, `param: customer` (lead, test account, 2026-12-25).
- `start_date` (docs.stripe.com/api/subscriptions/object), invoice lines' `period`
  (docs.stripe.com/api/invoice-line-item/object), refund `amount` (docs.stripe.com/api/refunds/create),
  429 (docs.stripe.com/rate-limits), expanding `data.schedule` (docs.stripe.com/api/expanding_objects):
  from knowledge of these pages, not read again here. Partial refunds: research/phase-3-stripe.md.
