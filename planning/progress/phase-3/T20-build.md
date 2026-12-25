# T20 · build stage

## Commits (branch phase-3/T20)
`5a0a1198` internal/pay · `1277f055` service (+ sender.OneLine) · `00efb58c` hosted ·
`ec4f1218` cli, config.Stripe · `5b39e50f` router.go, hosted.go, docs, AGENTS.md §3 · then the last

## Red, for the test author or the lead (no test changed for these)
New with this task:
- `layout_test.go:421` takes `pay.Mistake.Why` (the stubbed field) for the reason of an exception.
  Needs `internal/pay/catalogue.go` let through, or the guard by type.
- `hosted_addresses_test.go` wants `"internal/hosted/till.go tellMistakes"` in its list:
  the only address there is CONTACT_EMAIL, and Accounts.mail takes addresses out.
- `layout_test.go:258`: `internal/service` may import `internal/pay` now.
- `internal/service/open_test.go` (list of tables): add `stripe_news`, `stripe_mistakes`.
Red on a904079d too (before this task's build):
- `install_words_test.go` (guides of an install), `hosted_webhook_test.go` (stripepay "reaches
  out without a guard"), `TestAFewOrganizationsAreAskedAtOnce` (no email a minute after).

## Test changes made, each as the tests note asks
`failing_test.go` (lines for KeepMistakes, MistakesTold, a mistake in the filled one),
`backup_service_test.go` (stripe_mistakes in a copy). Added tests: money, line, config.Stripe,
an email that may have arrived.

## Decisions
- News is only noted; the 45 s look does the work (a look per news would ask once for each).
- News looked at is forgotten after 30 days in `RoundDone`.
- Mistakes are kept in `stripe_mistakes` by their sentence; told once. A crash between the
  email and the note sends it once more.
- A plan's id is Stripe's product id; a new one where a plan made by command has it.

## For T21 and T22
- Customer news waits in `stripe_news`; nobody looks at it yet (`NewsToLookAt(pay.ACustomer)`).
- The guide lists only the product and price events; add the others there.
- `internal/hosted/till.go`: `Till` has `Catalogue` and `News`; the turn is `atTill.turn`.
- Restricted keys were never tried against Stripe (no source note): the guide says so.

## Run
`go test -race -p 1` of pay, sender, config, service, hosted, cli, backup, mail and the root
package: all pass but the six of the root and the list of tables named above. Vet is clean.
The gate and the browser tests were not run.
