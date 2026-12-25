# T22 · tests stage

The commit with `Tests: T22`. Red: `tdd.sh red -- go test <package> -run '^Name$'`, one test at a time (a stub ends the whole run). Green from the start: `TestWithoutStripeNobodyComesToThePlans`, and the pages of the test Stripe. Gone over against a rough build of T21 and T22 that makes them green, in a browser and with -race too, and against 47 wrong ones: 46 are caught, and the last makes no difference, since another check does the same.

| Item | Tests |
|---|---|
| AC1, R1: three plans and extras as in Stripe, a change there; 1, 2 and 5 plans, odd names, no agents; nothing on sale | `hosted_choose_test.go` |
| AC4, R3: a plan that is no longer sold, theirs and another's; a plan, an extra, a price that never was | `hosted_choose_test.go`, `hosted_pay_test.go` |
| AC5, R4: without Stripe, and on an install | `hosted_choose_test.go` |
| AC7, R9, D7, E26, E27: the sum of the days left, by the recorded answers of the real Stripe and at 260 moments; our page, the payment page, the invoice; time that passes between them; over the turn of a month | `internal/pay/first_test.go`, `hosted_pay_test.go` |
| AC7: 0, 1, 42 wait, and more than there is room for | `hosted_pay_test.go` |
| AC8, E2: back before Stripe's word, for an hour, for each owner; by news alone; by hand, made up, another organization's | `hosted_pay_test.go`, `internal/hosted/await_test.go`, `e2e/pay.spec.ts` |
| AC9, E29: left, an old link, another choice, one that has run out | `hosted_pay_test.go`, `e2e/pay.spec.ts` |
| AC10, E5, E7: five troubles at three places, then "Try again"; ten seconds in all; nobody else is held up | `hosted_pay_twice_test.go`, `e2e/pay.spec.ts` |
| AC15, E5, E6, E29: pressed at once, later, after a restart; two owners; paid meanwhile, and in that very moment; a price that changed; who pays already | `hosted_pay_twice_test.go`, `hosted_pay_test.go` |
| AC8, AC10: a page was open, may have been paid, and Stripe is away | `hosted_pay_twice_test.go` |
| AC11, R5, E17: every address of paying, by each role and from outside; an admin's page; an owner who is one no more | `hosted_pay_who_test.go` |
| R5, R9: what a form sends, and which host it names | `hosted_pay_test.go` |
| AC12, R6, R15: no field for a card, no number of one anywhere, nothing of Stripe's in the log | `hosted_pay_who_test.go`, `hosted_pay_test.go`, `e2e/pay.spec.ts` |
| The way to a page is kept | `internal/service/checkouts_test.go` |
| How each state looks, 320 px, the keyboard | `e2e/support/service-pages.ts`, `e2e/pay.spec.ts` |

## For the builder

- Stubs: `pay.Money.Shown`, `MaybeLater`, `NextPayment`, `DaysLeft`; `service.Checkout`, `KeepCheckout`, `CheckoutOver`; `Background.AwaitPayment`. `Till` has three more calls. `stripepay/change.go` has the rule of `MaybeLater` and a `turn` of its own: make them one.
- Addresses: `GET /admin/plan/choose`, `GET` and `POST /admin/plan/choose/{plan}`, by the id of the plan. They are registered with Stripe set up alone, each asks for `roles.ChangePlan`, and so does whatever else is below `/admin/plan/`: an admin is answered the same at one that never was. What T24 to T27 add goes into `waysToPay` of `hosted_pay_who_test.go`, or the guard names it.
- The way back leads to `/admin/plan`, the other one to the page of the plans, each with a mark in the query. The mark says nothing: Stripe is asked. The page asks once itself, so that whoever paid sees it at once, and `AwaitPayment` goes on beside it.
- `Checkout` of the client is safe to ask again with the same key, also after an error that Stripe keeps for a day. Keep the key before the first question. What was asked for and never answered may be open too, and is ended before another one opens.
- Which prices and which next payment were named to somebody is kept here and never in the form. Where either is another one by now, the page comes again.
- Templates are called `plan_choose.html` and `plan_pay.html` in the browser tests, a card has `data-plan` with the id, facts are `field-key` and `field-val`, and the words of `internal/hosted` are in `pay*.go`. Another name is changed in `ofPaying` of `e2e/support/hosted.ts` and in `service-pages.ts`.
- Lists that name what is new: `question_test.go` (the pay form needs no question: the payment page is one), `inAFrame` in `visitor_pages_test.go`, `visit_test.go`, `internal/handler/templates_test.go`. The table `checkouts` stays out of a copy. How a date is written stays in `internal/handler`: the browser tests read each quoted sentence of `pay*.go` and `plan.go` as one of a page.
- `no-script.spec.ts` and `pages.spec.ts` are red for `/admin/organization/data` too. That is T28's, and was so before.

## How a browser test pays

`test.use({ sells: sold })` gives the test an account at a Stripe of its own (`stripe`), and puts every organization on its first plan. The program that answers is `e2e/support/stripe`; one runs for the whole run, since the address is built in. `support/stripe.ts`: `pays(page)`, `pays(page, 'is refused')`, `pays(page, 'the bank asks')` and then `saysToTheBank(page, true)`, `leaves(page)`, `sums(page)`; `stripe.breaks('* *', 'away')` and `mends`, `does('POST', …)` for whoever works there, `tells(hosted)` for its news, which it never sends by itself. Its clock is the real one: hold a sum against the next page and never against a number. The pages of an open invoice and of the card are there for T26 and T27.

## My choices

- Between our page and the click it can only get cheaper. Where a price or the month is another one by then, nothing opens before the new sum was shown.
- An extra that was ticked and is no longer sold: the page comes again and says so. It isn't left out in silence.
- "Being confirmed" stays longer than a minute, for every owner, until Stripe says something. It ends once the page can't be paid any more and Stripe says that it wasn't. An admin doesn't see it.
- Where the earlier page can't be ended since Stripe is away, no other opens. "Nothing was paid." of `plan.pay.closed` is left out wherever a page was open before, for the same choice too: that one may have been paid. Keep its address when the way is kept again.
- One message: "Your 1 waiting message is in the inbox." The number is that of those that came in. It is said once.
- The date of a payment has its year, as it is drawn.
- Prices: `$1,234.50`, `$0`, `€`, `£`, and any other currency with its code behind.
- The extras on the page of the plans have no "Add" yet: T25 brings it.
- All questions to Stripe for one press have ten seconds together.

## After the strict review

Findings 1, 2, 3 and 5: `hosted_pay_way_test.go`, with `TestWhatIsWrittenLaterIsOfItsOwnWay` in `internal/service` and `TestAPageThatIsOnlyReadStaysAsItIs` in `internal/stripepay`. Stubs: `Till.ReadCheckout` with `pay.PageOpen`; `Main.KeepPage` and `Main.CameBack`, each a write of its own for one key.

- Leaving only reads. Any old "left" link says how the page that is kept stands now: "Nothing was paid, and nothing changed." where Stripe says so, and nothing of the kind once somebody has paid on it. No test asked before that leaving ends a page, so none was changed for that.
- `CameBack` is written once Stripe says that the page was paid, also where the subscription can't be read yet: then every owner reads that it is being confirmed, after a restart too. Where Stripe says nothing at all, the same is on the page, as `TestBackBeforeStripesWord` has it, and it isn't written down. It goes with Stripe's word that nothing was paid.
- A way is over with the look that takes its payment over, with a page that Stripe says has ended unpaid, and with a subscription that has ended: then the first press opens another page.
- The page of an owner who is one no more goes on (design E17). That a page ends with its organization is T29's: nothing deletes one yet.

Findings 4, 6, 7, 8 and the lead's L1: the same file, `internal/hosted/await_test.go`, `internal/hosted/pay_named_test.go`, `e2e/pay.spec.ts`. Gone over against a rough build of all of it that makes them green, in a browser and with -race too.

- Coming back asks Stripe once, and then `AwaitPayment` alone asks: every few seconds for a minute, tens of times in the hour after it, more seldom then, and never after the page's time. Asked for after that time it does nothing.
- "A short moment" is 3 seconds for all that one answer asks, by both links. The page of the plan by itself asks nothing.
- The words after the first minute are mine: "Your payment is still being confirmed. This goes on by itself, and you can leave this page." Between one minute and an hour either sentence is right.
- The number of messages that came in is counted from the opening of the page to the first coming back, whoever let them in, and said once. The way itself is forgotten by then, so the number has a place of its own. A restart between the two is not asked for.
- Where the plan ends with the month the page names no next payment. T26's words, "Small plan until March 31, 2027.", would fit; none is asked for here.
- `TestWhoIsBackFromThePaymentPageHasItWithinSeconds` has it paid first and Stripe silent, since nobody waits any more for a page on which nothing was paid.
