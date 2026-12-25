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
