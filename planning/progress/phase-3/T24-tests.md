# T24 · tests stage

The commit with `Tests: T24`. Red: `tdd.sh red -- go test . -run '^Name$'`, one test at a time (a stub ends the whole run). Gone over against a rough build of T21, T22 and T24 that makes them green, in a browser and with -race too, and against 42 wrong ones: 35 are caught, and seven make no difference there, since another check does the same.

| Item | Tests |
|---|---|
| AC13, R8, R9, E27: the sum on the page is the sum that is taken, on eight days of a month, counted by hand; the 1st after it | `hosted_change_test.go` |
| AC13, R3: an extra beside it, one that costs more by now or isn't sold any more | `hosted_change_test.go` |
| AC13, E26, E30: time, a price, an extra, a note, a card between the page and the click; two tabs; what a form sends | `hosted_change_test.go` |
| AC13, AC24, E8: the bank says no, by five cards, and another card | `hosted_change_test.go`, `e2e/change.spec.ts` |
| AC13, E33: the bank wants to know who it is: yes, no word, never, another choice meanwhile | `hosted_change_test.go`, `e2e/change.spec.ts` |
| R12, E30: a month that is unpaid; AC4: a plan that was withdrawn | `hosted_change_test.go` |
| AC15, E4, E5: pressed at once by two owners, two plans at once and one after the other, later, after a restart | `hosted_change_twice_test.go` |
| AC10, AC16, E2, E7: five troubles at two places, up and down; no sum can be had; paid, and then away; ten seconds in all; nobody else is held up | `hosted_change_twice_test.go` |
| AC32, E30, E34: killed before and after each request to Stripe, in six kinds of a change | `hosted_change_twice_test.go` |
| AC14, R8, E9, E10, E22: a smaller plan from the 1st, kept after all, too late, more forms meanwhile, on the morning of the 1st | `hosted_less_test.go` |
| AC6, R10, D14: what doesn't fit, with invites, exceptions and extras, on the page and at the click; a dearer plan that is smaller | `hosted_less_test.go` |
| AC14, E30: the last choice holds: eleven notes, and two of them by each way a change can end | `hosted_less_test.go` |
| AC11, R5: who may, at every address | `hosted_less_test.go`, `hosted_pay_who_test.go`, `hosted_choose_test.go` |
| How each state looks, 320 px, the keyboard | `e2e/support/service-pages.ts`, `e2e/change.spec.ts` |

## For the builder

- No stub is new but the calls of `Till`, which `*stripepay.Client` has. The driver is `hosted_changing_test.go`. T25 can use `offerOn(v, page, "Add and pay ")` and `presses`.
- Addresses: the same `GET` and `POST /admin/plan/choose/{plan}`, and new `POST /admin/plan/choose/{plan}/card` and `POST /admin/plan/keep`. Without Stripe there is none of them.
- What was chosen, and what is to be noted after it, is written down here before Stripe is asked: `Change` takes a note away first, also where the bank says no. Every look finishes what is left: news, the night, the page, the minute of `AwaitPayment`. A look beside a change that is under way must leave it alone.
- `AwaitPayment` ends once somebody pays, and whoever changes a plan pays already.
- While the bank waits Stripe has no note, and ours still counts: for the page, and for whatever is chosen next.
- A note begins at midnight UTC on the 1st, and Stripe takes its payment at ten. What is kept in between comes too late.
- There is no news of what is only noted.
- The words of `internal/hosted` are in `change*.go`, the templates are `plan_change.html` and `plan_down.html` (which has the page that doesn't fit). Another name, and the sentences that `plan.html` gets, are changed in `ofChanging` of `e2e/support/hosted.ts`. A sentence of an unpaid month or of an extra that stops goes into `unseen` of `change.spec.ts`, with its Go test.

## My choices

- Three heavy tests are split in two: all databases of a process share one lock in the Go port of SQLite, so cases side by side don't get faster.
- The same price is no more: it begins on the 1st, and nothing is paid today. A cheaper plan that has more of everything too.
- Choosing a plan leaves a noted stop of an extra as it is, and the page says so. Where all was to end, the extras go on with the new plan, and the page says that. "Keep my plan" is of the plan alone.
- After a no of the bank, or no answer to it for a day, what was noted before holds again.
- "Use another card" is there after a no, as a button that leads to Stripe's page and back to that plan. The drawing has none before.
- "Fits" is counted for the day the plan begins: an exception that ends before it doesn't count, nor an extra that stops.
- On the morning of the 1st, before the payment, a smaller plan holds at once, and the payment at ten is of the smaller one.
- Too little to be taken by itself: "today, or with the payment on the 1st", as on the first page.

## Not tried with the real Stripe

A bigger plan in the last minutes before the turn, where the days left cost nothing, and a change that waits for the bank over the turn. The test Stripe fails a test that gets there.
