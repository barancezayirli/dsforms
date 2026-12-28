# T18, the tests

33 tests are red on `panic("todo")` or an assertion: 30 of the client, 2 of the settings, 1 of who imports the library. 4 are green by nature and were seen red on broken copies, as were the tests of the test Stripe itself. The tests of the client and of the settings were run against a throwaway version of both on Stripe's library, which is not in the repository: with it every one passes (the client's in 3.5 s with -race), and 24 faults put into it were each caught.

## What the builder needs

- **Start** in `internal/stripepay/stripepay.go`: the words above each stub are the rule. The types are in `internal/pay`, so that `hosted` never imports Stripe's library. T20 owns the rest of that package.
- **The driver** is `driver_test.go`: `opened(t)` is a Stripe with three prices, `bought`, `owes`, `picks` and `notes` set up what a call needs, `everyCall()` lists each call once. A new call of the client goes in there, or `TestEveryCallIsTried` fails.
- **Look first, then ask.** After an error, or a day later, the same key has to give the same end. What passes: read what stands; ask with `key/0`; where Stripe answers an error it kept, look again and ask with `key/1`.
- **Ten seconds are for the whole call**, not for each request. 409 `idempotency_key_in_use` is waited for within them.
- **`Checkout` with one key a minute later** must give the same page: a new `expires_at` under an old key is a 400. The page ends on the 1st at 10:00 UTC, or after 30 minutes where that is later.
- **`EndsAt` comes from `cancel_at`**, never from `cancel_at_period_end`.
- **`Preview`**: Stripe says "due" also for a sum it won't take (under 50 in dollars). That goes to `Later`.
- **Stripe's library**: no tries of its own that outlive the ten seconds, no log of its own, no redirects, only the address it is given. Its error text, its code too, can hold a part of the key.
- **News** isn't read with the types of the library: the account's version has other fields.
- **To do beside the code** (T18 touches them): AGENTS.md §3 and §4 still say five libraries and don't know the two packages; `.claude/workflow.conf` needs `stripepay` and `pay` under `sensitive=` and `internal/stripepay/stripetest/` under `tooling=`; the two settings in README and docs/hosted.md.

## The Stripe of the tests

`stripetest.New(t)`: `Sells`, `Bought`, `Pays`, `Picks`, `Advance`, `News`, `Proof`, `Does` (anything somebody does in Stripe itself), and for trouble `Meets` (once), `Breaks` (until mended), `Holds` (done, and the answer kept back). `Transport()` works without a network and in `testing/synctest`; `Serve()` gives a real address.
- It answers what the real one answered: each recorded step is done once more with it, and every field of the answer has to be the same.
- What was not tried with the real Stripe fails the test that asks for it. Try it there first, then add it.
- It has no pages for a browser. T22 needs one for paying, one for the card and one for an invoice.

## How the recorded answers were cleaned

A script kept only the fields it has on a list, and stopped at an object it didn't know. Each id became one of the same form and length with `1MadeUp…`, the same everywhere. Names and emails were made up from the start (`…@example.com`), links lead to `*.example`, invoice numbers are `MADEUP01-…`. Left out: the account, its display name, addresses and tax, the customer's own currency, bank texts, links to logs, the other things that account has. Then every word with small and capital letters in the raw answers was looked for in the clean ones: only `PaymentIntent` is in both (looked at again after the last recording). `TestTheRecordedAnswersNameNoAccountAndNoSecret` keeps it so. The raw answers are not in the repository.

## My own choices

- `News` takes a reader and not bytes: "never more than 1 MB is read" can't be tested otherwise. One byte more is allowed, to see that there is more.
- Two calls that the design's list doesn't have: `StopTries` (E11) and `Payer` (the news of a dispute names no customer).
- `stripepay.Address` is given by the program. Without an address there is no client, so nothing asks the real Stripe by itself.
- A blank anywhere in one of the settings is refused, also before and after it.
- `Change` lets go of what was noted before, as each choice does (E34).

## Questions for the lead

1. **E26**: Stripe itself lets a page be paid after the 1st. The tests have us end it on the 1st at 10:00. In the last half hour before it a page can still be paid a little later, and then is for the whole new month. My pick: leave it so, nobody pays wrongly.
2. **E34**: a smaller plan noted over an end is accepted by Stripe, and hides the end. The tests have us take the end back first, so the later choice holds.
3. **"Fix payment" (E11, T27)**: paying on the invoice's page with another card doesn't change the card of the plan, so the next month fails again. My pick: "Fix payment" leads to the card page first, and then we have it tried again; the invoice's page only where the bank asks.
4. **An extra while a smaller plan is noted** (E30): `Change` drops the note, also where the payment is then refused. My pick: whoever calls it (T24) notes it again.

## After the review

A test for each finding, named `review 0`, `I1` to `I7` and `M1` to `M8` beside the test's name. They are red on the client as it is, and every one passes on a throwaway mended copy outside the repository. `again_test.go` has what is asked twice; the others are beside the first ones.

- **The test Stripe was kinder than the real one** in these, each corrected from a new recording: the minute of the 1st, more words for a refused card, a disputed payment that is paid back, a change whose invoice is closed, a month that is still a draft when the subscription ends, the failed charge of a refused change, ten lines in an invoice, prices that are no whole sum, what a product had before, and the list of charges. Its money now has the currency of the price, and `Takes` sets the account's smallest sum.
- **Signatures that changed**: `Subscriptions(customer, after)` gives one page and where the next begins; `PayBack` gives the sum that has come back of the invoice in all. The client got only the edits that these need to compile.
- **`Checkout` ends with `pay.PaidAlready`**, an error with the subscription in it. A field could be overlooked, and would send somebody to an empty address.
- **`Preview` has one sum and `MaybeLater`** in the place of two sums: nobody knows the exact limit.
- **`ErrRequest`** is the 400 of our own request. A 400 that misses something beside (`resource_missing`) stays `ErrAway`.
- **An old `Change`** is known by its moment: what was chosen after that is not touched. Stripe has the time of each (`created` of a schedule and of an invoice, `canceled_at`). Where something else was chosen since: within a day one that was made says "done" once more, after that it is `ErrChanged`. One that was never made is `ErrChanged` at any time, so its age alone is not enough. What tells them apart is a paid invoice for those prices since that moment.
- **A change that waits for the bank** is dropped by each next choice, also by `ChangeLater` to less: its invoice is closed.
- **`Price.Monthly`** is false for a year, three months or one payment too.

## The last round

- **A `Change` that was never made is `ErrChanged` once its moment is more than an hour old**: something noted and taken back since leaves no trace at Stripe, so its age has to decide. An hour itself is still allowed. One that was made, or waits for the bank, answers as before at any age. `TestWhatWasDoneIsNotDoneTwice` wanted an unmade one done after 25 hours; now it wants `ErrChanged`.
- **A 400 `resource_missing` for something beside** stays `ErrAway`, with the field and the code as `ErrRequest` names them.

## A change has a mark

- **Recorded anew**: `mark.json` (two changes that are paid, then the 1st) and `markbank.json` (one that waits and is confirmed). In the other files only `metadata` of invoices and of `pending_update` is new. The test Stripe does as they say.
- **With `pending_if_incomplete` the mark needs no second request**: Stripe keeps it with the waiting change and on its open invoice, and puts it on the subscription once that is paid. The first try had only looked at the subscription.
- **The invoice of a month has the last mark too**, and a closed or open invoice has its mark: only a paid one says "made".
- A change that wasn't made, with another one paid after it, is `ErrChanged` at any age, also within the hour.
- The tests don't say where the mark is or how it is written: only that whole keys are told apart (210 letters were tried), that it holds no part of a secret, and that the organization stays on the subscription.

## A preview where nothing changes

- **Recorded**: `same.json`. Stripe answers with the next month, with what is noted for it, or with 404 where an end is noted. The test Stripe does the same.
- Wanted is 0 today in the currency of the prices, never "maybe later", and the month's sum of the prices asked for, also with less or an end noted.
- A smaller plan was right already (a credit isn't a sum to pay), and an extra that is taken away is `ErrChanged` before Stripe is asked. Both have a test now.

## The moment of a change

- More than a minute ahead of our clock, or on or after the end of the paid month: `ErrChanged`, with only questions asked before it and what is noted left alone.
- Up to a minute ahead is now: Stripe is asked to count from now, never from later. The key then meets another moment, which the client has to survive (a refusal that is sent again is tried).
- A change whose moment was still ahead when it was made hides nothing: sent again after a newer choice it is "done", and takes nothing back.
