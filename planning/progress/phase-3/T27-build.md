# T27 build: a payment fails, is disputed or is paid back

Built on phase-3/T27-build, with the tests of phase-3/T27 up to 095829af.

## Where it is
- `internal/pay/missing.go`: the two weeks, what went back, what is undone.
- `internal/stripepay`: oldest open invoice, disputes, `GoneBack` for the night, "no card", `requires_action`.
- `internal/hosted`: `failed.go` (the look), `failed_mail.go`, `failed_pages.go` (notice and `/admin/plan/fix`).
- `internal/service`: new tables `missing_payments` and `payment_emails`. Nothing stored is changed.

## Choices
- The night asks Stripe for refunds and disputes of 8 days: money that goes back changes no subscription.
- What Stripe refuses for good is asked no more; the runner is told by email, again until that email goes.
- Not drawn: the disputed and the confirm wording, the runner's email, "There is no card for this plan any more."

## Red, and why (no test changed)
- `internal/hosted/look_share_test.go:498` (`.../lost`): a lost dispute of the running month ends the plan at once, so
  the test's later cancel meets a canceled subscription.
- `e2e/billing.spec.ts:223`: it pays back the whole running month and goes on. PAY-AC29 ends the plan then.
- `every-service-page.spec.ts`, plan.html: "Payment and invoices" is 19 px high for a finger. `templates/plan.html` is T26's.
- `internal/service`, `TestAWriteThatTheMainDatabaseRefusesChangesNothing`, "RefusalRead": so on phase-3/T26-build too.
- `internal/hosted/look_night_test.go:64` fails by chance, by which organizations fall on a night: a night costs 5
  requests and 3 for each one asked about, and the test allows 18. The two lists of the night made it likelier.

## Coverage from each package's own tests
pay 96.7, stripepay 93.4, stripetest 92.0, service 91.8, handler 92.6, hosted 79.5 (with the two red ones; what
it runs in processes of its own is not counted, and the pages are also tested from the root package).
