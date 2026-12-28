# T21 · tests stage

The commit with `Tests: T21`. Red: `tdd.sh red -- go test <package> -run '^Name$'`, one test at a time (a stub ends the whole run). Green from the start: what a customer's news is no reason for, and what the test Stripe forgets. Gone over against a rough build that makes all of them green, with -race too, and against 34 wrong ones: 31 are caught, and the other three alone make no difference there, since another place does the same.

| Item | Tests |
|---|---|
| E1, E2, E3: same news twice, a hundred times, in the wrong order; none; not to be noted; Stripe away | `internal/hosted/look_test.go` |
| E4: two looks, the older answer last, many at once; two organizations apart | `look_test.go`, `internal/service/standing_test.go` |
| E23: not ours, nobody's, another organization's, one that is gone, many that are gone | `look_test.go`, `look_odd_test.go` |
| E24, E25: a copy put back, Stripe's list of several pages, changed or ended without us | `look_test.go` |
| "No such thing": once, twice, again there, several, another account, a refused key | `look_odd_test.go` |
| AC32: stopped after each step, by the database, by Stripe and in between; a killed program | `look_stops_test.go`, `hosted_paid_test.go` |
| E6: a second subscription | `look_odd_test.go`, `look_stops_test.go` |
| R7: open, left, run out, refused, still thinking (E33); what waits comes in; AC17 a sending goes on | `look_test.go`, `look_days_test.go` |
| R14, E9, E22: the turn of a month, a year and two Februaries, Stripe there and away | `internal/pay/standing_test.go`, `standing_test.go`, `look_days_test.go` |
| D11, E14, AC4, AC5: falling back, an exception, off sale, a plan that was given | `standing_test.go`, `look_days_test.go` |
| R15, R16: what nobody expects, and what the log says of it | `look_test.go`, `standing_test.go` |
| R4: no Stripe, no customer | `look_test.go` |
| Only a look writes | `hosted_paid_test.go` |

## For the builder

- Stubs: `pay.Stands`; `service.Settle`, `Standing`, `KeepCustomer`; `hosted.Look`. `Till` has five more calls. `LookAtStripe` and `Round` do the rest: the guard wants `Settle` called in `internal/hosted/look.go` alone, and the SQL that writes `subscriptions` and `subscription_extras` in `internal/service/standing.go` alone.
- What is noted for later begins by the clock, with no write: `InForce` and `Agreed` both have to know it, in one read. "The first plan" is the one that is first then.
- The rule of one free organization stays in the database (older tests write past the program): let the trigger pass a fall-back only.
- Turns are channels, not a `sync.Mutex`: tests hold the clock there. Take the moment before the first question.
- News that names only a payment: `Payer`. Several news of one organization are one look, with one question of how it stands.
- A stop between ending a second subscription and paying it back needs a note that was written before the first of the two. One that ended before the other began is no second one. Which of two stands: see the review below.
- "No such thing" is judged after the whole round, or the one that is looked at first falls. A table of your own goes into the lists of `open_test.go` and `backup_service_test.go`, a method of `service.Main` into `failing_test.go`.
- Only what this program can't know is an error of `Look`; the log says it once (`say`), with our id of the organization at most.
- `Forgets` of the test Stripe is new. `shop.at` moves both clocks.

## My choices

- What is noted for a 1st begins at 00:00 UTC of it; an end on another day keeps its time.
- A plan that was given by hand and never paid stays, also when an extra beside it ends.
- An answer of the same moment counts; one from a clock that was ahead gives way.
- Late counts like paid here. What comes of it is T27's.
- "No such thing" for several stays so, night after night, also where Stripe knows others of ours: somebody has to look. Where one alone pays, an account with nothing of ours in it counts for nothing either, and whoever runs the service is told (review).
- An organization that isn't there: changed by the review, see below.
- An email that whoever runs the service didn't get, since the mail server refused, goes out later.
- `org plan` by command still writes a plan. The next look has the last word for whoever pays.
- T20's test of a customer's news said that it waits; now it is looked at, so that part is gone. Its card may be written down, and nothing else.

## After the review: C1, I1, I3, I5

| Finding | Tests |
|---|---|
| C1: deleted by an owner, never here, another business's, one that has ended | `look_odd_test.go` (`TestWhatADeletedOrganization…`, `TestADatabaseThatNeverHadThem…`, `TestAnotherBusiness…`, `TestOneThatHasEndedForSomebody…`), `internal/service/deleted_test.go`, the lists of tables |
| I1: looks alone never believe it, also where one pays | `TestOneAnswerThatItIsGoneIsNotBelieved`, `TestTheKeyOfAnotherAccount…` |
| I3: paid and going on before late or ending, one that isn't ours, written down before the other is ended | `TestTheOneThatIsPaidAndGoesOnStands`, `TestOneThatIsNotOursStandsForNothing`, `TestNothingIsEndedBeforeTheOtherIsWrittenDown` |
| I5: the real answers for a customer that never was or was deleted | `stripetest_test.go`, `internal/stripepay/calls_test.go`, `TestACustomerOfAnotherAccountIsNoTrouble` |

- Changed tests: one that is gone was ended when it was the only one; now it is ended where it was noted as deleted, however many there are. A look an hour later believed "no such thing"; now only the round does. With one payer and a wrong key no email was fine; now there has to be one.
- Stubs in `internal/service/deleted.go`, for the table `deleted_organizations` (id, when), which is in a copy. **T29 calls `noteDeleted(tx, id, m.now())` in the write of `DeleteOrganization`**, where it sets `leaving_at`: from then on nobody finds the organization, and a stop before the rest goes loses nothing. `NoteDeleted` is the same in a write of its own, and `WasDeleted` asks.
- A list of a customer that never was is `ErrMissing` only where the field is `customer`; any other missing field stays `ErrAway`.
- The email about an unknown one names our id of the organization and says "data folder".

My choices:

- What is paid back of the one that is ended: see S1 below.
- One that is for a product that was never sold here isn't ended either beside one of ours, also where it names one of our organizations.
- An open invoice of the one that is ended is closed with T27 (E11), not here.

## After the review: I2, I4, M1 to M5, L1

| Finding | Tests |
|---|---|
| I2: a mark is of one night | `TestAMarkIsOfOneNightAlone` |
| I4: a quiet night, Stripe away or busy or hanging, the rest beside it | `internal/hosted/look_night_test.go`; "noted for the 1st" in `TestWhatChangesAtStripeWithoutUs` holds already and has to go on |
| M1: ended only while another one stands | `TestASecondOneThatIsAloneMeanwhileStands` |
| M2: an email that is still to go out asks nothing of Stripe | `TestAMailServerThatRefuses…`, `internal/service/outlives_test.go` |
| M3: Stripe's own start | `TestTheOneThatBeganEarlierStands`, `TestASubscriptionSaysWhenItBegan` |
| M4: tables of their own, in a copy | `TestOnlyStripesNewsIsKeptAsNews`, `outlives_test.go`, the lists of tables |
| M5: the guide says what of a card is in a copy | `hosted_stripe_test.go` |
| L1: a look lets in what waits at once | `TestALookLetsInWhatWaitsAtOnce` |

- Stubs: `internal/service/outlives.go` with its two tables, `second_subscriptions` and `stripe_warnings`; `pay.Subscription.Began`, which `Subscription` and `Subscriptions` both fill.
- What is noted for the 1st has to show in Stripe's list, or a quiet night doesn't see that somebody changed it there.
- Which seventh it is may not depend on what the program remembers: it can start anew each day.

My choices:

- Two tables and not one: the two have no column in common.
- After one 429 the comparison stops; after "away" five organizations at most were asked about. A quiet night with 14 who pay asks about five at most, with 18 requests at most (40 took too long to test).
- The log's line for it is the one there is: "Stripe: its subscriptions couldn't be compared".

## After the review: S1, only days that were paid for twice

| What | Tests |
|---|---|
| The rule | `internal/pay/twice_test.go` |
| The days of a payment, and a part given back once | `TestAPaymentSaysWhichDaysItWasFor`, `TestAPartIsPaidBackOnce` in `internal/stripepay/calls_test.go`, `everyCall` |
| Bought anew, dearer, cheaper, changed or paid late before, stopped on the way, ten times over, three at once | `internal/hosted/look_share_test.go`, and the sums in `TestTheOneThatIsPaidAndGoesOnStands` |

- Stubs: `pay.PaidTwice`, `pay.Payment.From` and `Until`, `PayBackPart` (client and `Till`). `service.Second` has `Since` (as the build named it already), the moment to count from, since a look after a stop may not find the other one any more, and `Back`, for the email that goes out later.

Where the rule was written another way, and why:

- The days are those that Stripe names on the lines of the invoice, and not from when it was paid until the 1st: a month that is paid on the 10th was for the time from the 1st on, and counted from the 10th too much would come back.
- With three at once each one is counted from the earliest one that goes before it (the one that stands, then the earlier ones), and not only from the one that stands. Otherwise days on which only the two that end were there stay paid twice.
- "The same day gives back all" is by the second: all but the hours that were used. By whole days somebody could buy anew each night and pay for next to nothing.
- `PayBackPart` is told how much is to be back in all, not how much more: so what came back by hand counts, and asked twice under any key it is paid once.
- Nothing is given back by us of a payment that is disputed: a part of one was never tried at Stripe, and the bank decides.

Gone over against a rough build on top of phase-3/T21-mend (68a961ff): all of the review's tests can be met, and seven wrong versions of this rule are each caught.

The build's new method `Sold` belongs into `reading()` of `internal/service/failing_test.go`, and this is the line, accepted here: `"Sold": func(f *filled) error { return third(f.Sold([]pay.Price{{ID: "price_1", Product: "prod_1"}})) },`

A second subscription that is noted on the last evening of a month and ended only after the turn: `internal/hosted/look_turn_test.go`, green when it was written. What is owed is worked out once it has ended, so the new month goes back too, once. A version that leaves out what was billed after the note is caught.

Seven slow tests are made cheap, on 2026-12-25: fewer organizations and nights, and in `TestAllOfALongListIsTold` somebody else is sending most of what is listed. Each was seen to fail with its fault again: the look that stops after the first page, a goroutine for each organization, a night that asks about all, the same seventh each night, a seventh by the place in the list, and the code of before the third review for the other three.
