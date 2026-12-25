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

## Choices

- Three heavy tests are split in two: all databases of a process share one lock in the Go port of SQLite, so cases side by side don't get faster.
- The same price is no more: it begins on the 1st, and nothing is paid today. A cheaper plan that has more of everything too.
- Choosing a plan leaves a noted stop of an extra as it is, and the page says so. Where all was to end, the extras go on with the new plan, and the page says that. "Keep my plan" is of the plan alone.
- After a no of the bank, or no answer to it for a day, what was noted before holds again.
- "Use another card" is there after a no, as a button that leads to Stripe's page and back to that plan. The drawing has none before.
- "Fits" is counted for the day the plan begins: an exception that ends before it doesn't count, nor an extra that stops.
- On the morning of the 1st, before the payment, a smaller plan holds at once, and the payment at ten is of the smaller one.
- Too little to be taken by itself: "today, or with the payment on the 1st", as on the first page.
- Accepted: "Keep my plan" pressed after a copy was made, and that copy put back within 24 hours, has the older wish noted again. Stripe has the same prices and no note then, as if nothing had been chosen. The page of the plan shows the note, and it can be taken back.

## After the strict review

Tried at the real Stripe on 2026-12-25, and `stripetest` answers so: a change that waits for the bank is gone after 23 hours or at Stripe's turn (10:00 UTC on the 1st), whichever is first; a difference under 0.50 USD is asked of no bank; a price that isn't sold any more can be noted for the 1st.

| Finding | Tests |
|---|---|
| C1 a: what waits for the bank ends at midnight UTC of the 1st, the page names the time, what was noted before is noted again | `TestAChangeThatWaitsForTheBankEndsWithTheMonth`, `TestThePageSaysUntilWhenItCanBeConfirmed`, `TestConfirmedInTheLastMinutes` (`hosted_change_turn_test.go`) |
| C1 b, M2: nothing else is chosen before Stripe's turn where something was noted | `TestNothingElseIsChosenInTheFirstHours` |
| C1 c: too late: noted for the next 1st, both emails once | `TestAChoiceThatComesTooLateIsNotedForTheNext1st`, `TestWhatWasNotedBeforeABiggerPlanComesTooLate`, `TestWhatIsNotedLateCanBeTakenBack`, `TestTwoMonthsTurnBeforeItIsNoted` |
| Stops of all six kinds, and one more where the bank waits, over the turn | `TestKilledAtEachStep…MonthTurn(s)` |
| I1, I2 | `hosted_change_said_test.go` |
| I3 | the lists; `TestTheBankWantsToKnowWhoItIs` holds that the page of the plan asks Stripe nothing |
| M1, M3 | `hosted_change_answer_test.go` |
| M4 | `TestACopyKeepsWhatWasChosenWithoutItsPage` (`internal/cli`) |
| M5 | `TestEveryChangeHasToFit` |

- Green before the build too, as guards of the cases beside: `TestConfirmedInTheLastMinutes`, `TestKilledAtEachStepOfMoreWhileTheMonthTurns`, `TestKilledAtEachStepOfKeepingWhileTheMonthTurns`.
- Gone over against a rough build that makes all of it green, with `-race` too, and against ten wrong ones: each is caught. No browser ran `e2e/change.spec.ts` after its one new line.
- A new table of the main database wants its line in `internal/service/open_test.go` and in `inACopy` or `inNone` of `internal/cli/backup_service_test.go`, and a new method of `Main` its line in `internal/service/failing_test.go`.
- The driver: `aPayerWithMail`, `picksUnseen` (a card that the service hasn't heard of), `asksBy` with `tillThat` (a Stripe that refuses, or says what isn't so).

Added after that, on what is built of the review by then:

| Decided | Tests |
|---|---|
| Q: what was noted before has begun, though the owner kept the plan or chose a smaller one in the place of the end | `TestWhatWasNotedHasBegunAllTheSame`; the stops of keeping and of less for an end over the turn |
| M4: a change out of a copy counts for 24 hours, and while Stripe has what it was chosen from with nothing noted | `TestAChangeOutOfACopyCounts` (`hosted_change_copy_test.go`); `TestACopyKeepsWhatWasChosenWithoutItsPage` for the moment of the copy |
| R1: reading the no of the bank undoes no newer choice | `TestTheNoOfTheBankIsReadBesideANewerChoice` |
| W 1, 2: what waits for Stripe counts as noted, and can be taken back | `TestWhatWaitsForStripeCountsAsNoted` (`hosted_change_waits_test.go`) |
| W 3: kept before midnight, and Stripe is away until five | `TestKeptInTheLastMinuteWhileStripeIsAway` |
| R2: a choice that does not get the turn of its organization changes nothing | `TestAChoiceThatDoesNotGetItsTurnChangesNothing` (`hosted_change_late_turn_test.go`) |

- Stub: the column `copied_at` of `changes`, in nanoseconds as the other times there, 0 for none. The copy gets the moment of the clock of the command that makes it (`now` in `internal/cli`).
- The owners' email of Q has the name, "We could not reach our payment provider in time", "is on the Small plan now", "again", and a link to the page of the plan. Whether whoever runs the service is told too is held by no test.
- An end that was noted counts here from midnight, ten hours before Stripe's turn. The look in between must not drop what the owner chose instead.
- That a dropped row leaves one line in the log is held by no test.
- Of W, red before the build were the cases that end with "kept", and the first plan alone over midnight. Where another plan is chosen second, it is sent from a page of before, which the built W takes while Stripe is away.
- R2 waits the ten seconds of a page, with a Stripe that answers later than anybody waits. All other places that take a turn ask whether they got it.

After the second strict review, about the first ten hours of a 1st (`hosted_change_hours_test.go`):

| Finding | Tests |
|---|---|
| N1 | `TestWhatHasComeCanNotBeKept` |
| N2 | `TestABiggerPlanOfTheFirstHoursCanBeConfirmed` |
| N3 | `TestASmallerPlanOfTheFirstHoursIsDoneAtOnce` |
| N4 | `TestAChoiceIsMeantForTheTurnThatItsPageNamed` |
| N5 a, b | `TestAWishThatIsLostOverTheTurnIsTold`, `TestARefusalOfALaterLookIsSaid` |
| N6 | `TestARefusalThatNobodyReadsAsksStripeNothing` |
| N7 | `TestALookThatGoesOverMidnightDropsNoWish`, green since phase-3/wave-2 is merged: a guard |
| N8 | `TestWhenAMonthTurnsIsSaidInOnePlace` (`one_place_test.go`); that `tellLate` and `tellLost` are one function is held by no test |
| N9 | `TestWhoeverGaveThePlanUpBuysFromMidnightOn`, and `TestWhoeverIsOnNoPaidPlanAnyMoreCanBuy` of J4 |
| All of it together | `TestTheLastWishHoldsAroundTheTurnOfAMonth`: 25 of 225 cells, any two of the four sides meet; `TestSlow_TheLastWishHoldsAroundTheTurnOfAMonth` has the others (`hosted_change_sweep_test.go`) |

- What a cell expects is worked out in the test from what was decided. On the code before the build 47 of the 225 are red, all of them by N1, N3, N4, N5 a and N9.
- A look after midnight writes `Ended` for an end that was noted, and of that `Over` says no. So whether the plan is over goes by `subscribed`, before the question whether the month is just beginning.
- Open: a plan that costs less than the smaller one that has begun, chosen in these hours while Stripe is away. The page may take it or say that the month is just beginning; the table holds only that what happens is what the page said.
- Each test was gone over against a rough build that makes it green.

At the end of the build:

| What | Tests |
|---|---|
| The package's own: what an owner reads, what is asked of Stripe and who gets an email, in each state of a change | `internal/hosted/change_more_test.go`, `change_less_test.go`, `change_turn_test.go`; the driver is `changer_test.go`, on top of `buyer_test.go` |
| What was noted says that the month is just beginning, with Stripe away too | `TestInTheFirstHoursNothingElseIsChosen` |
| An old tab of the first payment | `TestAnOldTabOfTheFirstPayment` |
| GRD-R11 | `e2e/change.spec.ts`; the last list there names, for each sentence that no browser comes to, why and the Go test |

- T25 and T26 can use `whoPays`, `offered`, `sends`, `stripeHas` and `hasNoted` of `changer_test.go`, and `noted` of `e2e/change.spec.ts`. `whoPaysOtherwise` has a Stripe that will not note something.
- `TestARefusalOfALaterLookIsSaid`: what the fake answers goes from "away" to "refused" in one step, so nothing comes through in between.
- Seen red, each in a copy with one line of the program changed: 24 of 26. The other two make no difference: the client drops what waits for the bank by itself, and the mark of an offer has the price of its plan.
