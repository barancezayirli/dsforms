# T21 · build stage

## Commits (branch phase-3/T21)
`a364b4d4` internal/pay · `fe4c6bb1` internal/service · `e1ca0497` internal/hosted, docs/hosted.md ·
`8c51da47` what the log says again. No test changed. No change was needed in hosted.go or stripepay.

## Where it is
- `pay.Stands` (internal/pay/standing.go): what counts, and what begins when (a 1st at 00:00 UTC).
- `service.Settle`, `Standing`, `KeepCustomer` (internal/service/standing.go); table `subscriptions`.
  What is noted for later is read by the clock in the same statement as the plan (`planNow`,
  `extrasNow`): read a plan or extras of an organization through `InForce` or `Agreed` only.
- `hosted.Look` (internal/hosted/look.go): the one way in. `lookAtCustomers` goes through news
  (after what is sold, in `atStripe`), `compare` is the night's.

## For T22 and later
- Keep the customer (`KeepCustomer`) before opening a payment page, then call `Look` on the way back.
- `Look` returns an error where it isn't known how it stands: show `plan.pay.closed` or go on asking.
- A late month keeps `Failed` = the open invoice's time; T27 counts the days from it.

## Decisions
- No new method of `service.Main`: what has to outlive a stop is a row of `stripe_news`
  (kind `formward.second`, written before a second subscription is ended; `formward.gone` and
  `formward.left`, what the owner of the service was told, so that a restart doesn't tell again).
- "No such thing": the first answer is remembered in memory, so a restart is slower by one look.
  While it is so of two organizations nothing is written.
- The trigger on moving to the first plan lets a fall-back pass by `subscriptions.falls`, set and
  cleared within the one write.
- The night asks for Stripe's list page by page, then about each organization that pays or is
  kept as paying, by id: the list doesn't have what is noted for the 1st, the card or the payments.
- Which of two subscriptions is the earlier one goes by the first payment that is named of each.

## Source
Event names in the guide: https://docs.stripe.com/api/events/types (written from knowledge of it,
not read again here). Every call to Stripe is T18's, as tried there.

## Run
`go test -race -p 1` of pay, service, hosted and the root package (with its guards): all pass,
hosted in 923 s and the root in 2322 s on a loaded machine. Vet and gofmt clean. The gate and
the browser tests were not run.
