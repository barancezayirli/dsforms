# T22: choose a plan and pay, as built

## What is where

- `internal/pay/first.go`: the sums of a first payment, its day, how a price is shown.
- `internal/service/checkouts.go`: the one way to the payment page of an organization; the
  table `checkouts` stays out of a copy.
- `internal/hosted/pay.go`: the page of the plans, the page before the payment, the press
  that leads to Stripe, the way back. `await.go`: looking beside the answer for a minute.
- `templates/plan_choose.html`, `plan_pay.html`; `plan.html` has the button, the day of the
  next payment and the waiting notice. `plan-has` in `parts.html` is the list of what a plan
  has, taken from `plan.html` since both pages have it.
- Routes: `/admin/plan/choose[/{plan}]` with Stripe set up alone, and `/admin/plan/*` for
  whatever else is below, all asking `roles.ChangePlan`.

## Choices

- The address Stripe leaves by carries a hash of the way's key, so that an old link ends no
  page but its own. Leaving ends the page at Stripe: that is how it is asked.
- A price or month that changed: what a page named is kept in memory per person. After a
  restart the page comes again once.
- A paid organization has no button on the page of the plans: changing is T24 and T25.
- `internal/pay` may import nothing of ours but `internal/plan`, so `Money.Shown` has its own
  commas, the same as `sender.Count`.
- While a payment is being confirmed the page is loaded again every 5 seconds by the script.

## Guards' lists that want a line

Each was tried with its line and passed; the test files are not changed here.

- `internal/handler/templates_test.go`: `plan_choose.html` and `plan_pay.html` in
  `populatedPageDataAt` (their addresses written with `root +`) and in `pageMarkers`
  (`{"/admin/plan/choose/p1", "Nothing was paid"}`, `{"Go on to payment", "April 1, 2027"}`).
- `look_test.go`, the parts of `parts.html`: `"plan-has"`.
- `question_test.go`, `needNoQuestion`: `"plan_pay.html *": "leads to the payment page, which is where it is asked"`.
- `visit_test.go`: the addresses that show `plan_choose.html` and `plan_pay.html`; its service needs a Stripe.
- `layout_test.go`, `normallyReviewed`: `internal/handler/pay_page.go` (words and view data).
- `hosted_look_test.go`: nothing (a size was changed to one that is there).
- `e2e/support/actions.ts`, `hooks`: `again: 'a page that waits is loaded anew by hand (pay.spec.ts, without a script)'`.

## Red before this task

- `TestOneNumberOfTriesForEveryEmail` (`internal/service/exports.go`).
- `TestAWriteThatTheMainDatabaseRefusesChangesNothing`, the four export calls.

## Copy that no drawing gives

- "An extra that you ticked is not sold any more."
- "Your 1 waiting message is in the inbox." is as T22-tests.md has it.
- On the page of the plans "Added to any plan." stands without "Add or stop one at any time." until T25.

## The browser tests cannot reach their Stripe

`e2e/support/build.ts` links the program with `-X main.stripeAt=…`, and
`TestTheProgramAloneSaysWhereStripeIs` (`one_place_test.go`) allows no way for the program to
ask another address than Stripe's own. So there is no variable for it here, and the program
of the browser tests asks the real Stripe with a made-up key, which refuses it. Whoever
writes the tests decides which of the two gives way. With a variable in `hosted.go` tried
for one run, `pay.spec.ts` and `plan.spec.ts` passed (19), and the states of
`every-service-page`, `pages` and `no-script` passed but for the two lines named here.

## The findings of the strict review (1 to 8, L1, J1)

- Leaving reads a page and ends none (`Till.ReadCheckout`). Coming back asks Stripe once, within
  three seconds; after that the page shows what is kept and `AwaitPayment` alone asks, more and
  more seldom, up to the page's time.
- What is said after a payment is counted from the opening of the page (`Store.LetInSince`), and
  the number has its place in memory (`bought`, `await.go`). A restart loses it.
- `look.go` and `background.go` are unchanged. A way is forgotten in `Main.settle`. The nightly
  forgetting is called from `soldAtStripe` in `till.go`, because `Round` is in `background.go`.
- For T24 to T27: `order` takes no key mark, `forStripe` takes how long, `standsAt` is on
  `Background`, `confirmed` takes the `bought`, `PlanData` has `WaitsLong`, and
  `messagesWaiting` is gone.
- `TestTheSameChoiceIsOnePaymentPage` is red: it presses again more than an hour after the page
  was opened and wants the same page, and J1 gives a page again only while it is younger.
- Covered from the root tests only, not by `internal/hosted` itself: most of `pay.go` and the
  memory of a way in `await.go` (the package reports 73.6%; `internal/store` 87.5%).
