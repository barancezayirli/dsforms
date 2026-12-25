# T18, the build

`internal/stripepay` (stripepay.go, guard.go, read.go, change.go, news.go), the two settings in `internal/config`, and what the tests' note listed beside the code. No test is changed. Narrow tests only: `internal/stripepay/...` with -race, `internal/config`, and the root's guards on the library and the real address. No gate yet.

## How it holds together
- `guard.go` reads every answer whole, up to 8 MB, and lets through no success that isn't an object of Stripe: the library would read `{}` as an empty list. Redirects are refused there. Of what failed only the number of the answer is kept.
- The library: its client type, no retries of its own, no log, no telemetry.
- Each change looks first. A key gets `/0`, and another only where Stripe says it repeats itself (`Idempotent-Replayed`, https://docs.stripe.com/api/idempotent_requests) or that the key was used for something else. A new 500 is not asked again within the same call.
- News: the library checks the sum, our clock the age; the body is read with types of our own.

## Choices
- `Subscription` names the last 12 paid invoices. Each costs a request, inside the ten seconds.
- A new price takes the place of one of the same product, or else of the same kind (`formward` = plan or extra). A change at once that would take something away is refused: that was never tried with Stripe, and belongs on the 1st.
- `CancelAtEnd`, `KeepAsIs`, `EndNow` and `StopTries` send no key: twice is the same as once.
- The smallest sum is 50 for every currency; only the dollar's was tried.

## For the test author
- No test has a call on something that isn't there other than `Subscription`. `Change`, `ChangeLater` and `PayAgain` said "Stripe doesn't answer" for it until it was found by hand.
