# T25 · tests stage

The commit with `Tests: T25`. Red: `tdd.sh red -- go test . -run '^Name$'`, one test at a time (a stub ends the whole run). Gone over against a rough build of T21 to T25 that makes the Go tests of extras green, and in a browser `extras.spec.ts` but for its last test, which wants the words in `extra*.go`, and against 35 wrong ones: 30 are caught, four make no difference, since another check does the same, and one is allowed: no item says that an owner may not send the form that another owner of the organization opened. `TestWithoutStripeThereAreNoExtras` is green from the start: it holds what must not come.

| Item | Tests |
|---|---|
| AC16, AC17, R8, R9, E27: the sum on the page of an extra is the sum that is taken, on eight days of a month, counted by hand; the 1st after it | `hosted_extras_test.go` |
| AC16, AC17, D6: on the first plan, through the payment page and back, left without paying, another choice before it is paid | `hosted_extras_test.go`, `e2e/extras.spec.ts` |
| AC16, AC4: on each plan, one that is withdrawn, two extras, none; the numbers on one line; the emails of the month | `hosted_extras_test.go` |
| R7: emails go out from the moment it is paid to the last second of the month; what waited comes in | `hosted_extras_test.go` |
| R9, E26, E30: time, a price, a plan, a card between the page and the click; what a form sends; what is no extra | `hosted_extras_test.go` |
| E8, E33: the bank says no, or wants it confirmed | `hosted_extras_test.go`, `e2e/extras.spec.ts` |
| AC16, E9, E22: stopped, kept, kept too late, added again in the same month and after it | `hosted_extras_stop_test.go` |
| E30: beside a smaller plan, the first plan, an end or another extra that is noted, in fifteen orders (`TestAnExtraBesideAPlanThatChanges`, `TestAnExtraBesideAnother`) | `hosted_extras_stop_test.go` |
| AC16, R12: a plan that ends, a month that is unpaid; AC4, E10: one that isn't sold any more, one that gives forms | `hosted_extras_stop_test.go` |
| AC11, R5: who may, at every address | `hosted_extras_stop_test.go`, `hosted_pay_who_test.go` |
| AC15, E4, E5: pressed at once by two owners, while the plan changes, later, after a restart | `hosted_extras_twice_test.go` |
| AC10, E2, E7: Stripe is away before and after it does it; ten seconds in all; nobody else is held up | `hosted_extras_twice_test.go` |
| AC32, E30, E34: killed before and after each request to Stripe | `hosted_extras_twice_test.go` |
| AC21, R19: each page without email, for an owner, an admin and a member; where "Add email" leads; whoever has it already | `hosted_no_email_test.go`, `internal/handler/limits_plans_test.go` |
| AC40: every place of a limit of emails, and the two emails about it | `hosted_see_plans_test.go` |
| AC5, AC42: a service without Stripe, and an install | `hosted_no_email_test.go`, `hosted_choose_test.go` |
| How each state looks, 320 px, the keyboard | `e2e/support/service-pages.ts`, `e2e/extras.spec.ts` |

## For the builder

- One stub: `Plans.AddEmail` of `internal/handler`, the address of the way to more emails. Its zero value is today's behaviour. It is filled only with Stripe set up. What was noted for the 1st counts from midnight on, before Stripe is asked again.
- Addresses: `GET` and `POST /admin/plan/extras/{extra}`, and `POST` below it to `/card`, `/stop` and `/keep`; `{extra}` is the id of T19. Without Stripe there is none of them. Everything else is T24's way of a change: what is written down before Stripe is asked holds an extra too.
- Each extra on the page of the plan and on that of the plans is a `<div data-extra="id">` that begins with its name, and then "on" or "until March 31". What follows the last one has no "Add", "Stop" or "Keep it" of its own.
- "Stop" asks with a box or with `ask.html`. `data-confirm-no` ("Keep email") and `Question.No` come with T26; whoever is first brings them.
- The box of a page without email stands above the field of the address ("the address below").
- `needNoQuestion` of `question_test.go` gets the forms to add, to keep and for another card, each with its reason: the first names the sum, the second takes something back.
- The words of `internal/hosted` are in `extra*.go`, the template is `plan_extra.html`. Another name, and the sentences that `plan.html` gets, are changed in `ofExtras` of `e2e/support/hosted.ts`. A sentence that no browser comes to goes into `unseen` of `extras.spec.ts`, with its Go test.

- The states of the list were looked at in a browser with the rough build. What is left to do there is the style: a name of 60 letters in the row of an extra, and the sums beside their words at 320 and 390 px.

## My choices

- "Every month" is the price of the extra alone, as it is drawn. The whole sum of the next payment stands beside its day.
- "Keep it" where all was to end keeps the extra alone, on the first plan. "Keep my plan" leaves a stopped extra stopped (T24).
- Nothing is added while the plan runs out or a month is unpaid. Where an extra alone was stopped, another can be added.
- To add one that ends is to keep it. Kept in the last second it goes on, and after midnight it is over.
- One that gives forms can be stopped where more forms were made: all work, and none is new. The question says how many there are to be.
- One that isn't sold any more can be kept until its last day.
- An extra of emails alone is "email" in a sentence ("Add email", "Stop email?") where there is one of them; any other goes by its name, in quotes (D8).
- "Emails this month" stands where Stripe is set up and there are any. Without Stripe the page is as it was.
- An admin sees that row and what the plan has, and no extra, price or button.
- "Add email" leads to its page, or to the page of the plan where several extras give emails. Whoever has it, and used it up, reads "See plans", or "Ask us for more" where no plan has more or an exception says how many there are.

## Changed beside it

- The helpers for a row, for whoever may not, for the end of questions and for what a form sends are shared with T24's tests. New for both: a long value of a form is changed in some sixty places.
- A program that is killed needs two steps to be tested, not four: a note alone is one request.
- `beside`, `tabsTo`, `fitsAcross`, `cents` and `paid` stood in two specs and are in `e2e/support` now.
- After T22's findings: a page that is opened asks Stripe nothing. `extras.spec.ts` has the news told after the payment is confirmed at the bank.

## With T24 merged in, and time that passes over a step

`hosted_extras_days_test.go`, with the days of `hosted_days_go_by_test.go`, which T26 has too, word for word. Gone over against a throwaway build on T24's code and against thirteen wrong ones: twelve are caught. The last, a turned month that the night doesn't see, is caught by T26's `TestTheMorningAfterATurnThatNobodyToldOf`.

- An extra ends on its day without news, with Stripe away, with the service off or begun anew each day. To stop and to keep are written down before Stripe is asked, and nobody presses again.
- Two things that are chosen while Stripe is away both hold. T24 keeps one change for each organization, and works out the next one from the copy of what Stripe has: the second would wipe the first. What waits has to count as noted, on the pages too.
- Stopped too late: it stops with the next month, and is told once in T24's words. Kept in time, with Stripe away over midnight: it goes on. `finish` drops that today where the extra was all that is paid, since the copy here says that it is over.
- Paid on the last evening, or waiting for the bank then: paid once, there afterwards or gone with the month, and what was noted beside it isn't lost.
- `Turn` of a change isn't always `PaidUntil`: where the news of the last payment is lost, that is a day that is over.

My choices:

- Stopped in the first ten hours of a 1st it ends at once and isn't charged for that month, as T26 has it for a plan. The question says so and names no day.
- Added in those hours, where something was noted: T24's sentence of the month that is just beginning, and no sum.
- Kept in time and Stripe away until the extra is over there: it stays over, nothing is charged for it, and each owner and whoever runs the service are told once. The words are the builder's; they name the extra and the organization.
- An extra around the turn of a month, in every order with what was noted: the table of `hosted_change_grid_test.go`, written up in `T26-tests.md`.

## After the strict look

`hosted_change_after_test.go`, one choice after another, held against what each of them does to the wish (`aWish`):

- D4: `TestAnExtraThatWasStoppedStaysStopped` (email stopped, then any two choices of the plan or "Keep it") and `TestAnExtraAloneThatWasStoppedStaysStopped` (a plan bought beside extras that were stopped, all or one). After each: what Stripe has noted, both pages, "Email until March 31" on the page of payment and on those of the plans, and what April costs.
- D5: `TestTwoChoicesWhileStripeIsAwayOverTheTurn`, a second press while the first still waits: each two choices once, the rest in `TestSlow_`, with Stripe back before and after its own turn. One email for each owner that names the plan and the extra where both differ from the last wish, and one for whoever runs the service, whose words are the builder's.
- To keep an extra of a plan that was cancelled keeps it alone, as in the table of the grid. To keep the plan after that brings back the plan beside it.
- D5 on the pages: after each two choices the page of the plan and that of payment offer, and say, what the last wish leaves, not what Stripe has noted.

`hosted_extras_seen_test.go`:

- D1: the card of the plan has what the plan gives, "What you use" what there is in all. D2: `limits_words_test.go`. D3: an envelope beside each extra that gives emails, another icon beside any other.
- D6: from midnight on it is over, with Stripe away: at 00:00, 03:00 and 09:59, alone and beside a plan.
- D7: a refusal is said once, for six choices. D8: "email" where one extra gives emails alone, on sale or theirs; else the name in quotes.
- D9: with the news of the last payment lost, the first hours are those of the clock, in the question to stop and in that to cancel. Held by what is asked, so the names in `pay` are the builder's.

Decided beside it: where a month's emails are used, or nearly, the button is "See plans" where a plan has more, and "Add email" where the extra alone has. A plan without emails keeps "Add email" (AC21, form.notify.extra).

`questionsOfTheService` follows a question to the functions and constants that its words come from. So it has the first hours and "and its extras" too, which three more states of the page that asks show.

## The build, judged

- The package's own tests: `extra_turn_test.go` and `change_press_test.go` of `internal/hosted`, in time that passes by itself: stopped, kept, refused, too late, in the first hours, and a plan up, down and kept. `internal/hosted` has 89.2% from its own tests, before those of `billing.go`. Of nine wrong builds eight are caught; the ninth makes no difference.
- The changed tests are taken: new names in lists, each with its reason; names that two tasks had; helpers that are shared; more that the Stripe of the tests does as the real one. The guard of "can change the plan" had lost what doesn't end the sentence there, and has it again but for one sentence of the owner's.
- `untilItHas` waits for what it wants, with a deadline: twenty tries were over before the service asks again.
