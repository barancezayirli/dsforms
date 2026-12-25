# T25 · build stage

Adding, stopping and keeping an extra. Pages: `internal/hosted/extra.go`, `templates/plan_extra.html`,
rows in `parts.html` (`extra-rows`). A change of an extra is a row of T24's `changes`, finished by `finish`;
`overThere` adds the one case of its own (kept in time, ended at Stripe all the same: it stays over, told once).

Choices:

- `data-confirm-no` and `Question.No` are T26's commit 61349d55, taken by cherry-pick so that T26's red tests stay out.
- "Add email" stands on each box and email about emails, also where the plan has some and all are used.
  It is not offered to whoever has the extra.
- The words of the first hours and the counts of the stop question are built outside the question's literal
  (`fewer`, `whenItStops`): no browser comes to them; `extras.spec.ts` lists the first hours in `unseen`.
- Lists that name what is new: `inAFrame`, the addresses of `visit_test.go`, the parts (`extra-rows`, also in
  AGENTS.md), `normallyReviewed`, `learnsOfALimit`, `limitPlaces`, three states in `service-pages.ts`,
  the routes of `buyer_test.go`'s harness, `unseen` of `extras.spec.ts`.
- phase-3/T26-build is merged. Names that two tasks' tests both declared are renamed in T26's
  (`aCell` to `aTableCell`, `toKeep` to `toStay`), and its second entry for `POST /admin/plan/keep` is gone.

Left red:

- `hosted_extras_test.go:284` wants a payment page that was left to be ended. Since b78fc226, after these
  tests were written, leaving ends nothing.
- `hosted_see_plans_test.go:386,388` wants "See plans" on a broadcast with all emails used, where
  `limits_plans_test.go` and the emails' test want "Add email".
- `hosted_cancel_test.go:623,624` and `e2e/change.spec.ts` (its last step) fail the same on the branch
  they come from.
- `hosted_change_grid_test.go:191`: the sentence of the page of payment at 00:01, T26's.

`e2e/support/hosted.ts`: `uses` counts in the month of the Stripe clock, as `excepts` does.

Own tests: `internal/hosted/extra_test.go`. From the package's own tests `internal/hosted` stays under 90%
(82%): `finish`, `tellGone` and most edges of stop and keep are asked by the root tests alone.
