# T18, the build

`internal/stripepay` (stripepay.go, guard.go, read.go, change.go, news.go), the two settings in `internal/config`, and what the tests' note listed beside the code. No test is changed. Narrow tests only: `internal/stripepay/...` with -race, `internal/config`, and the root's guards on the library and the real address. No gate yet.

## How it holds together
- `guard.go` reads every answer whole, up to 8 MB, and lets through no success that isn't an object of Stripe: the library would read `{}` as an empty list. Redirects are refused there. Of what failed only the number of the answer is kept.
- The library: its client type, no retries of its own, no log, no telemetry.
- Each change looks first. A key gets `/0`, and another only where Stripe says it repeats itself (`Idempotent-Replayed`, https://docs.stripe.com/api/idempotent_requests) or that the key was used for something else. A new 500 is not asked again within the same call.
- News: the library checks the sum, our clock the age; the body is read with types of our own.

## Choices
- A new price takes the place of one of the same product, or else of the same kind (`formward` = plan or extra). A change at once that would take something away is `ErrChanged`: it was never tried with Stripe, and belongs on the 1st.
- `CancelAtEnd`, `KeepAsIs`, `EndNow` and `StopTries` send no key: twice is the same as once.

## The fix round (findings 0, I1 to I7, M1 to M8, M10)
- `ErrMissing` comes from one function, `missing`, used only where the request asks for the thing itself; everywhere else the same answer is `ErrAway`.
- `ErrRequest` names the field and code only where they look like Stripe's names; anything else is "not named".
- A customer is made with a key of the organization's, without an email, which is written after: two owners share one.
- A choice closes the invoice of a change that waits for the bank (`drop`), then lets the schedule go, then the end.
- An old `Change` is told by what is newer than its moment: a schedule, an end, or the invoice of another change. It was made only where an invoice with its mark is paid: each change sends its whole key in `metadata` (research, "Tried after the review"). A moment more than a minute ahead, or not before the end of the paid month, is `ErrChanged`; one a little ahead is now, and the invoice of the change itself says from when something else is newer. A day (24 h) after its moment, a change that was made and then replaced is `ErrChanged` rather than "done"; one that was never made is `ErrChanged` more than an hour after it.
- `Subscription` reads the 30 last invoices once, and the customer's charges; each refunded or disputed charge costs one request to find its invoice.
- A subscription whose items come cut is `ErrAway` (twelve came whole when tried); the lines of an invoice are read on.

## Requests in one call
Usual case 1 to 4. More: `Subscription` one for each charge paid back or disputed, each old price and each invoice of more than ten lines; `Change` and `Preview` one for each new price; `ChangeLater` up to 7 where a note and an end are taken back first; `PayBack` two for each payment of the invoice beside the three; `Subscriptions` is one for each page.
