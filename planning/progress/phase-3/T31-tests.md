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
| What the journeys found | `hosted_journey_found_test.go` |

## Red

J4 (T22) is in `hosted_buys_anew_test.go`, which came with phase-3/J4: on the 1st the plan that was ended is over at 00:00, and Stripe ends it at 10:00; whoever wants to buy in between is sent back. It is red until its build is merged. J1, J2 and J3 were red and are green since the builds of T21 and T22.

The rest is green from the start. Each was held against a broken program: one customer for all, no look at Stripe's list at night, a setting that is logged, a token that opens a page, no guard against other sites, Stripe's answer in the log, a gap on the 1st.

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
- Every run of the tests makes the first three, of nine steps each: about 11 s of processor time with `-race`, where a step takes ten times as long. Enough for each step to come once are 60.
- 800 journeys took under 5 minutes on a busy computer, without `-race`: 30,000 nights, 1,900 payments, 1,100 second subscriptions, 2,200 lost and 2,200 late news, 3,100 stops and kills, 455 payments that went back whole and 87 in part, 40 months that weren't paid.
- **A new step** is a function in `hosted_journey_steps_test.go` that picks by chance and gives a `deed`, or nil where it can't be done now. It goes into `chances`, into `whileHeld` when it can come while Stripe is asked, and its name into `mustHappen`. What makes it more likely stands beside it (`state`). What has to be true for it goes into `hosted_journey_true_test.go`.
- Its measure: 200 journeys against older builds of T21 find their faults by themselves. At a4ca5683: a night that deletes what a payment nobody has seen has room for (103, 122, 123), the paid subscription ended and the unpaid one kept (67), a sum given back that is wrong (17, 190). At the first build the second of these comes in 15 of 200.
- What isn't in it: opened databases are never closed for being idle, and what comes back each minute runs for 15 seconds of each wait. Both took most of the time.

## With Stripe beside the tests of phase 2

`WITH_STRIPE=1 go test . -skip '^TestSlow_|WithoutStripe|^TestEveryAddressOfPayingAsksForAnOwner$|^TestEveryRouteIsCalledInTheProof$|^TestAnInstallHasNoAddressOfTheService$|^TestAnInstallIsTheSameWithTheSettingsOfStripe$'`: each service of the tests sells plans. Left out are those that compare with a service without Stripe.

Run on December 25 with phase-3/J4 merged, 4 minutes at a load of 70 to 100: all pass but the two of J4, which are red without Stripe too (`TestEachOfTwoThatAreAlikeShowsItsOwn` was mended after that run and then run by itself). As this note had the command before, it did not hold: the install test compares with a service without Stripe, and three walks (`TestEachRoleAtEveryAddress`, `TestOneNoticesNothingOfTheTroubleOfAnother`, `TestEachOfTwoThatAreAlikeShowsItsOwn`) met the addresses of paying, for which they have no call. They leave those out now (`onlyWithStripe`): who may ask there is held in `hosted_pay_who_test.go`, and without Stripe no such address exists, so the usual run asks for as much as before. None of it was a fault of the program.

## Changed on the way

- The test Stripe counted months in the time zone of the computer; now in UTC, as Stripe does.
- `centsIn` reads "$0".
- `internal/service`: the lists in `failing_test.go` and `deleting_test.go` know what the merge of T21, T22 and T25 brought together.

## Still to come, with the tasks that are merged later

- Steps for a change of plan (T24), an extra (T25), the card and the invoices (T26), a failed payment (T27), deleting an organization (T29).
- One customer from the sign-up to the deletion, with each sum as the page named it.
- In the copy that is put back: a deletion. For the two organizations: neither sees the other's invoices (T26).
- `notHere` in `e2e/every-service-page.spec.ts` has no payment page left (R24). Phone, dark and long foreign names come by the list of pages itself.
- The long run, once the builders are done.
