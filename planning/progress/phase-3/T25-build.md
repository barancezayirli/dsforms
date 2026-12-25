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

Mend (D1 to D9): a stop of an extra is its own fact (table `stopped_extras`), "Email until March 31" stands in the
Extras row and the smaller plan's Now row; every press takes T24's turn (`looked`).

Left red, none of it an extra's code:

- `e2e/pay.spec.ts:66` wants "5,000 emails a month" on the plan's card; D1 has the card list the plan alone.
- `e2e/pay.spec.ts` GRD-R11 does not see "plan now.": the same on phase-3/T26-build alone.
- `e2e/every-service-page.spec.ts` ask.html: no state shows the cancel question with a smaller plan noted
  ("The change to the ... plan is dropped.", T26's). The wider search for questions came with the phase.
- `hosted_see_plans_test.go:243` wants "Add email" with all emails used where bigger plans have more; the
  rule and `TestTheEmailsOfALimitLeadToThePlans` want "See plans" there.

`e2e/support/hosted.ts`: `uses` counts in the month of the Stripe clock, as `excepts` does.
