# T25 · build stage

Adding, stopping and keeping an extra. Pages: `internal/hosted/extra.go`, `templates/plan_extra.html`,
rows in `parts.html` (`extra-rows`). A change of an extra is a row of T24's `changes`, finished by `finish`;
`overThere` adds the one case of its own (kept in time, ended at Stripe all the same: it stays over, told once).

Choices:

- `data-confirm-no` and `Question.No` are T26's commit 61349d55, taken by cherry-pick so that T26's red tests stay out.
- "Add email" stands on every box and email about emails, also where the plan has some and all are used.
  It is not offered to whoever has the extra.

Tests that are left red, none of them changed here:

- `hosted_extras_test.go:284` wants a payment page that was left to be ended. Since b78fc226 (T22), after these
  tests were written, leaving ends nothing.
- `hosted_see_plans_test.go:385,387` (T26) wants "See plans" on a broadcast with all emails used, where T25's
  `limits_plans_test.go` and `hosted_see_plans_test.go` want "Add email".
- `hosted_extras_twice_test.go:263,272` fail on some runs: `untilItHas` gives up after about three seconds, and
  what goes on asking Stripe asks again after four. With more tries both pass.
- `internal/hosted/buyer_pages_test.go:125` is red on phase-3/T24 by itself.
