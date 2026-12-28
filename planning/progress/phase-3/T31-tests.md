# T31 · tests stage

The commits with `Tests: T31`. Written while T24 to T27, T29 and T30 are being built: what needs them is named below.

| Item | Tests |
|---|---|
| AC42: words of prices and payments in emails, tools, commands and guides | `install_words_test.go` (the list has them now) |
| AC42: the same in every page of an install | `e2e/pages.spec.ts`, `ofTheServiceAlone` in `e2e/support/program.ts` |
| AC42: data of 1.3.0, with and without the two settings: the same pages and rows, no table more, the payment addresses are none, no word in the log, no request to Stripe; the first start does the work of a night | `install_paid_test.go` |
| AC42: an install that runs from the evening of the last day to the 2nd, by a clock of the test, with the two settings and without | `install_turn_test.go` (slow), below |
| AC42: no table and no column beside the named ones after the upgrade | held already, `TestAnUpgradeGainsOnlyWhatTheDesignNames` |
| AC42: the tests of phase 2 with Stripe beside each service | a command, below |
| R5: an admin, a member, another owner, somebody of none, nobody | held already, `hosted_pay_who_test.go`: the addresses are read off the program |
| R5: an agent's token, and a form sent from another site | `hosted_pay_others_test.go`, the same addresses |
| R15: key and secret, and how each begins, in the log, pages, emails, the file of an organization, copies and every other file; also with a wrong key, of which Stripe shows a part | `hosted_pay_others_test.go` |
| R14: a journey by chance | `hosted_journey_test.go`, `_steps_test.go`, `_true_test.go` |
| R14, D7: a year with twelve payments on the 1st | `hosted_year_test.go` |
| R14: two organizations of one owner at the same moment; the service put back from an older copy (E24) | `hosted_whole_test.go` |
| R14, R20 to R22: one customer by the pages alone, from the sign-up over a payment, email added beside it, stopped, kept and stopped again, a bigger plan with which it stays stopped, a smaller one noted and taken back, another card, where receipts go, the file of each invoice, a plan cancelled and kept, the last day of email and the file with everything to the deletion of the organization and the account. Stripe took each sum that a page named and no other; then no row, file, page or email has anything of them, and no night asks Stripe of them | `hosted_customer_test.go` |
| AC25, AC16, AC19, AC21, R7: whoever stops paying is on the first plan from midnight on, with all that they have. Later they pay for email alone, stop, keep and stop that, and its last day passes. Whoever writes or joins a waitlist while there are no emails is thanked and is there, no email goes out, and none comes later | `TestACustomerWhoStopsPayingStays`, `hosted_customer_test.go` |
| R14, E24: the same service put back from a copy from before they left: on the first plan, nothing taken, nothing asked to be changed; they can pay or leave again | `hosted_customer_test.go` |
| R14, R5: the invoices of two organizations, each page of the plan, and the addresses, ways back and forms of one in the session of the other | `hosted_whole_apart_test.go` |
| R24, R4, AC5: no address below the plan, nor that of the news, on a service without Stripe, on one that has it no more, and on an install | `hosted_whole_apart_test.go`, by the routes of the program |
| AC26 to AC28, R12: the same customer, whose May the bank refuses: one notice, one email, the try of the seventh day, and another card on the ninth pays it | `livesHere`, `hosted_customer_test.go` |
| AC26, AC27: nobody does anything about June: all goes on until two minutes before the fourteen days are over, and then they are on the first plan with all that they made; nothing is taken in July; they pay again as the same customer | `TestACustomerWhoNeverPutsItRight` |
| R13, D10, E32, E33: June to confirm at the bank, July disputed and won, August disputed and lost | `TestACustomerWhoseBankHasQuestions` |
| AC29, E28: a part of May goes back, all of a change, and all of June | `TestACustomerWhoGetsMoneyBack` |
| AC19: at each of these somebody writes and joins a waitlist: they are thanked and are there, and an email about it goes out as long as there are emails, and never later | the same tests |
| What the journeys found | `hosted_journey_found_test.go` |

## Red

J4 (T22) is in `hosted_buys_anew_test.go`, which came with phase-3/J4: on the 1st the plan that was ended is over at 00:00, and Stripe ends it at 10:00; whoever wants to buy in between is sent back. It is red until its build is merged. J1, J2 and J3 were red and are green since the builds of T21 and T22.

Two finds of the journeys were red, and are green on phase-3/T27-build, in `hosted_journey_found_test.go`:

- `TestAPlanThatHasJustEndedOwesNothing` (T24, T25): the page of a plan or an extra that finds the subscription ended says that a payment is missing, and has no way to buy. Opened again it is right.
- `TestWhatStripeTookIsNotShownAsUndone` (T24, T25): Stripe took what was chosen, and can't be read in the look right after it. The page then shows what was before, without a word. `finish` forgets the choice before the look that takes it over (`askAll`), so nothing asks again either. In the test Stripe no news comes of a schedule; whether the real one sends any then isn't checked here.

A third was none: where what is left of a month is exactly half a cent, the page and the payment page can be a cent apart. The real Stripe, asked at twelve such moments on December 25, went up at some and down at others by no rule that was found. So `TestTheDaysLeftCostTheNearestCent` (`internal/pay`) takes either cent there and the nearest one at every other minute, and the journey allows a cent at such a moment alone (`stripetest.HalfACent`).

The rest is green from the start. Each was held against a broken program: one customer for all, no look at Stripe's list at night, a setting that is logged, a token that opens a page, no guard against other sites, Stripe's answer in the log, a gap on the 1st.

The one customer, the copy, the two organizations and the service without Stripe were held against six: Stripe's news kept for ever, a subscription that the deletion doesn't end, a file that it leaves, no look at Stripe, the addresses of paying without Stripe, and an offer that counts in any organization. Each made at least one of them red. That no page shows an invoice of the other counts since T26: the files of each organization are counted, and none leads out of the other.

What names a customer longest is what Stripe told of them: 30 days (design §1), and the test looks after that.

## An install over the turn of a month

`go test . -run '^TestSlow_AnInstallLivesThroughTheTurnOfAMonth$'`: 21 s with the building of the program, at a load of 60 to 70.

- It is the whole program, as `main` starts it. `program_clock_test.go` builds it with `testdata/heldclock` in the place of the clock, in each file of the program that reads it, by `go build -overlay`; no file of the program is changed for it. The test then moves the clock on by the hour.
- That the clock counts is seen in the install's own work: what is held for 30 days on the 1st goes with the work of that day, and not before; what is due on the 3rd stays.
- That the test Stripe would hear of it is seen in the service: the same program over the same hours asks it in the night of the 1st.
- Held against an install that asks Stripe each hour of the 1st: this one is red, and `install_paid_test.go`, with a first start alone, isn't.
- SQLite's own `datetime('now')` stays with the clock of the computer, so sessions and what is left of OAuth aren't deleted by it here.

## The journey

- One: `JOURNEY=57 go test . -run '^TestAJourneyByChance$' -v`. Many: `JOURNEYS=2000 go test . -run '^TestAJourneyByChance$' -timeout 60m`. From a number on: both. A failure prints its number and all that happened.
- A number is the same journey until a step is added or changed. So a find becomes a test of its own.
- Every run of the tests makes the first three, of nine steps each: about 20 s of processor time with `-race`, where a step takes ten times as long. Enough for each step to come once are 250.
- 800 journeys took under 5 minutes on a busy computer, without `-race`: 30,000 nights, 1,900 payments, 1,100 second subscriptions, 2,200 lost and 2,200 late news, 3,100 stops and kills, 455 payments that went back whole and 87 in part, 40 months that weren't paid.
- **A new step** is a function in `hosted_journey_steps_test.go` that picks by chance and gives a `deed`, or nil where it can't be done now. It goes into `chances`, into `whileHeld` when it can come while Stripe is asked, and its name into `mustHappen`. What makes it more likely stands beside it (`state`). What has to be true for it goes into `hosted_journey_true_test.go`.
- Its measure: 200 journeys against older builds of T21 find their faults by themselves. At a4ca5683: a night that deletes what a payment nobody has seen has room for (103, 122, 123), the paid subscription ended and the unpaid one kept (67), a sum given back that is wrong (17, 190). At the first build the second of these comes in 15 of 200.
- Of what is paid it chooses another plan, adds, stops and keeps email, cancels and keeps the plan, picks another card and asks for the receipts. A press that names a sum takes that sum once or none, also with trouble at Stripe. What the page said after a press that ends or keeps something is what Stripe has a day later; where it says that it is being confirmed, nothing is held.
- Of a month that isn't paid (T27) somebody presses what the page offers: the same card, another one, or the bank's page to confirm. The bank takes a payment back and decides later, a card is taken away, and an owner deletes the organization (T29), one of the two at most.
- What is true then, a day later: one notice names the payment that has been missing longest and the day on which the plan ends, and no plan goes on after that; without such a payment nothing says so. Each owner has one email about each. An end for want of a payment gives back what was paid after it, and nothing else. Of a deleted organization nothing goes on at Stripe, nothing is owed, and what is paid later goes back or whoever runs the service is told.
- When something went back or was decided counts, not how it stands at the end: a dispute that is won after the plan ended brings nothing back (E32), and all of a month that is over ends nothing (AC29).
- Chance starts at 242, so that the first three come to a payment, a second one, a refused card, a month that isn't paid, a killed program, email added and an organization that is deleted, in few nights.
- With T27's steps 1 to 800 are green on December 25, at a load above 100 (400 of them in 87 to 146 s). Seven breaks were tried: the end after 21 days, the try on day 9, no email, a month that went back and ends nothing, a change that went back and stays, another card that isn't tried, a deletion that ends nothing at Stripe. Each makes the customer's tests red, and 250 journeys all but the second.
- In the last minutes before 10:00 UTC on the 1st email or a bigger plan costs nothing. The real Stripe does it at once, with a paid invoice of 0, and bills the new month whole (tried on December 25); so does the test Stripe now (`TestMoreInTheLastSecondsCostsNothing`). The page of payment then lists that invoice as "$0 paid". Start 147, number 2 came there.
- What isn't in it: opened databases are never closed for being idle, and what comes back each minute runs for 15 seconds of each wait. Both took most of the time.

## With Stripe beside the tests of phase 2

`WITH_STRIPE=1 go test . -skip '^TestSlow_|WithoutStripe|^TestEveryAddressOfPayingAsksForAnOwner$|^TestEveryRouteIsCalledInTheProof$|^TestAnInstallHasNoAddressOfTheService$|^TestAnInstallIsTheSameWithTheSettingsOfStripe$'`: each service of the tests sells plans. Left out are those that compare with a service without Stripe.

Run on December 25 with phase-3/J4 merged, 4 minutes at a load of 70 to 100: all pass but the two of J4, which are red without Stripe too (`TestEachOfTwoThatAreAlikeShowsItsOwn` was mended after that run and then run by itself). As this note had the command before, it did not hold: the install test compares with a service without Stripe, and three walks (`TestEachRoleAtEveryAddress`, `TestOneNoticesNothingOfTheTroubleOfAnother`, `TestEachOfTwoThatAreAlikeShowsItsOwn`) met the addresses of paying, for which they have no call. They leave those out now (`onlyWithStripe`): who may ask there is held in `hosted_pay_who_test.go`, and without Stripe no such address exists, so the usual run asks for as much as before. None of it was a fault of the program.

## Changed on the way

- The test Stripe counted months in the time zone of the computer; now in UTC, as Stripe does.
- `centsIn` reads "$0".
- `internal/service`: the lists in `failing_test.go` and `deleting_test.go` know what the merge of T21, T22 and T25 brought together.

## Still to be built, each with its smallest red test

M1 to M10 and "With T27" are built (835ed576), and Q1 to Q3 are red. What stood here before is built: a cancellation or a keep that waits for Stripe counts, a cancellation in the first ten hours is so on every page, and what Stripe takes after a deletion goes back once.

| Item | Red test | What should happen |
|---|---|---|
| M1 | `./internal/hosted TestASecondSubscriptionIsStillOwedAfterADeletion` | A second subscription that was found before a deletion is ended after it, and what was paid for it goes back, whichever customer it is of |
| M2 | `./internal/hosted TestWhatACreditPaidAfterADeletionGoesBackToTheBalance` | One email, which says what happened: the card's part went to the card and the credit to the balance |
| M3 | `./internal/hosted TestWhatIsBoughtAnewHasNoPartInAChoiceThatWaited`, `TestWhoeverBuysIsLookedAtFirstWhereAChoiceWaits` | A choice is of the subscription it was made for. Whoever buys is looked at first |
| M4 | `./internal/service TestARowThatOnlyWaitsIsNoChoice` | Where nothing waits to be asked, what Stripe has counts |
| M5 | `./internal/hosted TestWhatIsRefusedAfterADeletionIsLeftByOneEmail` | One email, which says that a part is to be done by hand |
| M6 | `./internal/hosted TestAPaymentInTheSecondOfADeletionGoesBack` | A payment in the same second as the deletion goes back |
| M7 | `./internal/service`, the lists and `deleted_test.go` | `DeletedAt` gives the time, and `WasDeleted` goes |
| M8 | `./internal/hosted TestWhatTheOldPlanOwesOutlivesANewChoice` | What an old subscription owes goes back though something is chosen for the new one, and nothing is asked by hand where nothing is owed |
| M10 | `./internal/hosted TestOneSecondSubscriptionHoldsUpNoOther` | A second subscription that can't be ended, or whose bill can't be closed, holds up neither the other one nor the one that stands, on a look and in a deletion. A bill that fails only for now is closed later, and one that is refused for good is told of once |
| Q1 | `./internal/hosted TestASecondSubscriptionOfAnotherOrganizationByNowIsLeftAlone` | One that was noted and is of another organization at Stripe by now is not touched, on a look and in a deletion, and its note goes |
| Q2 | `./internal/hosted TestWhatIsTakenAfterADeletionIsToldOfThoughTheMonthBeforeWentBack` | What is taken after a deletion goes back and is told of once, also where the month before had gone back |
| Q3 | `./internal/hosted TestTwoThingsThatAreRefusedOfOneSubscriptionAreBothToldOf` | Whoever runs the service is told once of each thing that is refused, not once for a subscription |
| With T27 | `./internal/service TestWhatIsWishedBesideAMonthThatIsPutBack`, `. TestThePagesFollowWhatIsWishedBesideAMonthThatIsPutBack` | While a month is put back, `Later` from `NextFrom` on is the wish. Without a date, or of another subscription, what Stripe has counts |

A bigger plan can't be chosen while Stripe takes no refund for the old one: its page asks to try again. Nothing is lost by it, so no test asks for more. A bigger plan whose request never came to Stripe leaves nothing that waits, and is no case of M3.

## The table over all parts

`hosted_all_grid_test.go`. Red: `tdd.sh red -- go test . -run '^TestWhateverIsChosenOnWhateverStands$'`, by M2 in the one cell with a credit.

| Side | What it has |
|---|---|
| What is paid | a plan, a plan with email, email alone |
| How the month stands | paid; unpaid on day 0, 7 and 14, and paid after it or not; disputed, won or lost after it, or lost before it; given back. Around the 1st: April is unpaid; a March that failed on its 1st and is over; the same with Stripe away since the 14th |
| How they came to it | since February; in March email was added, was added and given back, or was stopped and is over; a bigger plan was given back, or disputed and lost |
| What was noted | nothing, an end, a smaller plan, the stop of email |
| What is chosen | bigger, smaller, cancel, keep, add email, stop email, keep email, delete the organization (cancelled first where that is asked) |
| When | in March, and five moments around April 1; Stripe there, or away until the afternoon |

Any two sides meet in the few cells that always run (53). Two slow tests, `TestSlow_WhateverIsChosenAroundTheFirst` (202) and `TestSlow_WhateverIsChosenInAMonth` (292), have each choice on each of what stands for each of what is paid. What was noted, the moment and Stripe take turns there: all of it multiplied took 25 minutes on GitHub. Where April is taken from somebody who was deleted, a credit that pays a part and a second subscription that is still to be ended take turns beside it (`besideADeletion`), without a cell more. What goes back around the turn is in T27's own table (`internal/hosted/turn_grid_test.go`) and not here.

What must always hold is one list, `holds`, `saysTheWish`, `isGoneAll` and `cameToAll`. What a cell comes to is worked out from the last wish (`aLastWish`) and never from the program.

### What the other two tables left out

- A payment that failed on a 1st, at the next turn: over, or with Stripe away over its end.
- A smaller plan noted beside a failed month.
- A month given back that is unpaid, disputed or lost: Stripe refuses that for what is disputed, and the table asks it to. Where the running month is unpaid it is the one before that goes back, which changes nothing.

### My choices

- A plan that was to be kept, and whose month went back unheard: its owner is told once that it couldn't be kept.
- March, disputed and lost in April, went back in March: the plan is over and April goes back (T27, I4). The table had the older rule until T27 was merged.
- An end or a cancellation in the first ten hours of a month is so at once on every page, also while Stripe is away.
- While a month is missing the row of email is not held against anything: nothing was decided for it.

### Gone over against wrong builds

The few cells that always run turn red with each of five: a month that went back is never seen, one before it ends the plan, 30 days for 14, a late wish that is told to nobody, and a deletion that leaves what is at Stripe to the night. Two choices one after the other are in `hosted_change_after_test.go`, and no cell here has them.

## The parts on GitHub

Sixty-four, twenty-five of them slow; 20 jobs run at once, and the browser job begins first. Run 52211150643 (feature/phase-3, T27 merged) had four parts stopped after fifteen minutes. What it was:

- Each request of the pages' driver in `internal/hosted` made accounts of its own, and each went on sweeping every hour for all the months that a test lets go by. A program has one now, which sweeps nothing (`unswept`). What is bought anew over an old mending: 13 seconds of processor time instead of 101.
- The wishes that are stopped at each request (T27 J1, K2) are slow tests now, in four; the cells without a stop still always run.
- The tables of the root were 322 of 796 cells far. They are dealt out in even shares (`support.Share`), and `TestEachShareOfATableHasItsTest` holds each cell to one share and each share to a test. Of the grid of the turn the biggest third is in two: what went back, and what was lost at the bank.

Every cell is as it was: 864 of the wishes and 1265 of the root's tables have the same names before and after. A cell in which a choice waits for Stripe doesn't wait out the minute in which it is asked again (`settledButForStripe`).

Run 52229842566 (a99292d7) had one of the thirty-four stopped after fifteen minutes and eleven more above ten. What it was:

- My prices were wrong. A second of processor time here without `-race` is about 12 seconds of a part in `internal/hosted`, not 6, and 3 or 4 in the root, and each test costs about one more. A part is as long as all that is in it, since its packages share the processors. With that the time of each ordinary part comes out within a quarter, but for P2, which took half as long.
- Each test in `internal/hosted` filled a folder of its own, a quarter of the processor time of P8 to P13. A folder is made once now and copied (`newFolder`); under `-race` the small tests take 13 % less.
- The tables of T27's disputed changes came in between (`TestTheMonthTurnsWithinTheTwoWeeks` alone 28 seconds of processor time). They stay ordinary tests, in parts with less beside them.
- Of the grid of the turn two more slow tables are in two, by what went back and what was lost: 544 and 442, 442 and 442 cells, which are the 986 and 884 from before.

The log of each part ends with what its packages and its longest tests took (`scripts/test-log.sh`), so the next cut can go by that. Each part should take five to eight minutes and all of it about eighteen.

Run 52249269230 (05b8af4a) took 20 minutes, its longest Go part 10 (P28, which is in two now). `TestSlow_ARoundThroughAThousandOnASlowDisk` was red: half of the visitors beside the round had their answer within 722 ms, and those without one within 110. In the five runs before it stood alone, since the search in `internal/store` was over while the night before it still ran, and it was 307 to 469 ms. The cut had put a table of `internal/hosted` beside it.

- Not the program: on Linux, in a container, a99292d7 and 05b8af4a in turn, seven pairs, each version once alone or once with that table beside it. The new one was quicker in five, the same in one and slower in one, a pair in which its visitors without a round waited longer too. `insists` never asked again in four runs that counted it.
- The neighbour: on two processors half of the visitors beside the round waited 12 to 26 % longer with it in three pairs of three, and those without a round about as long as before. On four processors it made no difference. So the direction is shown and not the whole size of it.
- It stands behind `TestSlow_ANightInWhichFiveHundredAreOverTheirLimit` again, in one part, and `e2e/workflow.spec.ts` fails where a slow test of another package stands beside a slow crowd. The bounds are as they were.

Run 52295291506 (8961d549) had P4 and P28 stopped after fifteen minutes, and P3, P1 and P12 took 11 to 12. What it was:

- `TestANoteStaysUntilSomethingBiggerIsBought`: 14 of its 412 cells waited 57 seconds each, for the minute in which the program asks about a choice that waits for Stripe. It asks by the real clock, and the test's own stands still meanwhile. The rows of 2026-12-28 end that by a next start, and share the way up to each kill: 50 seconds of processor time here instead of 73.
- `TestWhatWasTypedStandsInQuotesInTheLog`: 68 % of its processor time went into opening a connection for each query, which only a query that is refused needs. Its databases keep them now but for the one that is swept (`Unwatched`, `Watched`): 10.3 seconds instead of 20.4, with as many requests of the same kinds.
- The two slow tables of what is noted before and after a purchase have 686 and 300 cells. They are in three and two shares, with the same names as before.

By the times of that run, a second of processor time of the root taken as six of a part, no part takes more than 8.2 minutes. The longest is the one with the two crowds, which stay together.

Run 52334140162 (baeb8488) had P4 stopped again, in `TestALineOfTheLogNamesWhatWasFound`, whose service was still being asked after 633 seconds. My price had added it up like any other test, and it is one request after another: a part can't be shorter than that. Nothing grows with the requests, and 7dcce17b asked as much (2453 requests, 12700 connections; now 2494 and 12400).

- With the race detector and alone the service takes 334 seconds of processor time here, 56 % of it to read the schema for each new connection, of which there are five for each request. To put the data back is 7 %, 74 milliseconds where something was written. The process shares one cache now (`dbfail.OneCache`).
- What the service is asked is in four shares, each a process of its own. The longest takes 30 seconds here with the race detector, where all of it took 401.
- A query is refused by who asks it (`dbfail.WithoutAnother`) and no longer by its number, which a note beside the request moves. The 316 kinds of requests are the same, and 1876 queries are refused.
- `TestSlow_StoppedWhileAWishWaitsForTheNextMonth` alone took 9.6 minutes. It is in two, by what is off sale.
- The tests of a late purchase and of a line that is refused came in since, about a tenth of all. No part is estimated above 8 minutes, by the times of this run and 6.5 or 11 seconds of a part for one of processor time of the root or `internal/hosted`.

The browser job took 15.4 minutes. Two halves are not worth it while the Go parts need longer than that: they would take a place from those. `--shard` goes by the number of tests, and `every-service-page.spec.ts` alone has a third of the time, so the first half would have two thirds.

## Still to come, with the tasks that are merged later

- `notHere` in `e2e/every-service-page.spec.ts` has no payment page left (R24). Phone, dark and long foreign names come by the list of pages itself.
- The long run, once the builders are done.
