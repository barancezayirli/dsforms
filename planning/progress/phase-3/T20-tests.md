# T20 · tests stage

The commit with `Tests: T20`. Red: `tdd.sh red -- go test <package> -run '^Name$'`, one test at a time (a stub ends the whole run). Green from the start, as guards: that an install and a service without Stripe have no `/stripe/news`, that an install never asks Stripe, and that `internal/pay` reaches for nothing. Gone over against a rough build that makes them green, and wrong ones of it.

| Item | Tests |
|---|---|
| AC1, AC3, §2: what is read of Stripe, or every mistake in it | `internal/pay/catalogue_test.go` |
| AC1, AC2, AC4, AC5, E12: a list is taken over in one step | `internal/service/catalogue_test.go`, `failing_test.go` |
| E1, E3: news is noted once | `internal/service/catalogue_test.go`, `internal/hosted/till_test.go` |
| AC1, AC2, AC3, E13: within a minute, by day, at a start; what waits comes in; the emails about mistakes; Stripe away | `internal/hosted/till_test.go` |
| R15, AC31, E21, E23: who may tell, and a flood | `internal/hosted/till_test.go`, `hosted_stripe_test.go` |
| AC5, R4: without Stripe, and an install | `hosted_stripe_test.go`, `internal/cli/catalogue_test.go` |
| AC3, AC5: `plan check`, and what is refused beside Stripe | `internal/cli/catalogue_test.go`, `hosted_test.go` |
| §2: the guide | `hosted_stripe_test.go` |

## For the builder

- Stubs: `pay.ReadCatalogue`, `pay.Settings`, `Mistake.String`; `service.TakeCatalogue`, `OnSale`, `NoteNews`, `NewsToLookAt`, `NewsLookedAt`; `hosted.TakeNews`, `LookAtStripe`. `BackgroundOptions.Till` and `hostedDeps.till` are nil without Stripe; give them no typed nil. `stripeAt`, in the program and in the commands, is where Stripe is asked.
- `Start` calls `LookAtStripe` at once and each 45 s: it asks Stripe where this start has not read it yet, or news about products waits. `Round` reads always.
- The list is asked for after the news to look at was read, and only that news is looked at then. Two looks take turns, also with the round: the older answer must not win. Have them wait on a channel and not on a `sync.Mutex`: a test holds the clock there.
- An update that changes no limit must not reach the triggers of `to_look_at`: they fire by the column named, not by its value.
- Table by name: `stripe_news`. Add it to what `internal/backup` leaves out. Your table for mistakes goes into `inACopy` of `internal/cli/backup_service_test.go`, with a row made there. A new method of `service.Main` needs its line in `failing_test.go`.
- `/stripe/news` goes past three guards: `sentByOthers`, `readsItsOwnBody`, and the limits by place. The route is there only with Stripe.
- The line at the start about "no first plan" must not name `plan set` where Stripe is set up.
- docs/hosted.md: a part (`## …`) with "Stripe" in its title names both settings, `/stripe/news`, `formward plan check` and each word of `pay.Settings` in backticks.
- `astcheck.Reaches` was moved from `internal/plan` and is used for `internal/pay` too. AGENTS.md §3: `internal/service` imports `internal/pay` now.

## My choices

- A product off sale is read for its limits; what is wrong with it is no mistake, and it is never the first plan. That is how a wrong one is given up.
- Mistakes too: no `place`; no name; a setting nobody knows; a plan beside the first that costs nothing; a price below what Stripe takes; an extra that costs nothing or adds nothing; `held_days`, `agents` or `first` on an extra. `first=no` is fine.
- Of several currencies the one that most have is right.
- Nothing of ours at Stripe is a mistake, with one email.
- Several new mistakes at once may share an email. One the mail server refused goes out later. A changed value is a new mistake.
- After a start without an answer Stripe is asked each 45 s; the log says once that it is away.
- For the commands Stripe is set up where a setting of it is set. `plan check` needs both, and no database. `org exception` stays.
- News about customers is noted and left for T21. Looked at, it is kept 30 days.

## After the strict review

| Finding | Tests |
|---|---|
| I1 | `internal/hosted/till_test.go`: `TestNewsThatCanNotBeProvenIsNotEvenRead`; `hosted_stripe_test.go`: `TestOnlySoManyNewsAreOpenAtOnce`, `TestAFloodOfNewsKeepsLittle`, `TestNewsHasFiveSecondsForItsBody` |
| M1, M3, M4, L1 | `till_test.go`: `TestAStopWaitsForNoAnswerOfStripe`, `TestTheLineAboutAWrongSecretIsKeptForThat`, `TestTheLogSaysOnceThatThereIsSomethingToMend`, `TestThatNobodyCanSignUpIsSaidOnceItIsKnown`; L1 also in `TestTheProgramSellsWhatIsSetUpInStripe` |
| M2 | `till_test.go`: `TestAPriceIsChangedInTwoStepsWithoutAnEmail`, `TestAMistakeIsToldOnceItIsStillThereAMinuteLater`, `TestAMistakeFoundAtNightIsToldWithinAMinute`, `TestOnlyWhatIsStillThereIsTold`; the guide in `hosted_stripe_test.go` |
| M5 | `one_place_test.go`: `TestOneNumberSaysHowLongAHeldMessageMayBeKept`; `internal/pay/catalogue_test.go`: `TestWhatIsTakenHereIsTakenByThePlansToo` (green, a guard) |
| M6 | the program has noted the news when it answers; its comment names the test on a held clock that has it sold within a minute |
| S1 | `internal/stripepay/away_test.go`: `TestRealAsksTheRealStripe`; `one_place_test.go`: `TestTheProgramAloneSaysWhereStripeIs` |

For the builder:
- Stub: `stripepay.Real`. `askStripe` is wired already in both places, or a test would ask the real Stripe.
- The limits of I1 are counted by `handler.CountedAs`. A place in the 64 is taken and given back like that of one place; the time is set after that of every post (`bodyInTime`).
- A mistake that was seen once is a reason to look again at the next 45 s, one that was seen twice is none, also where the email was refused. Another value is another mistake.
- The line about no first plan comes from the first look (`internal/hosted`), with Stripe; without Stripe it stays at the start. A look that a stop ended says nothing at all.
- `internal/pay` may import `internal/plan` now, for the number; AGENTS.md §3 needs that.
- `TestAFewOrganizationsAreAskedAtOnce` was chance: the program counts emails for half of what may be open at once (`Orgs.Limit()/2`, 2 there), and up to 11 came together. The test now has no more come than that, after the emails of its rush.

## After the trial of the built program

| What is wanted | Tests |
|---|---|
| Whoever is refused before their body is read hears it within about a second, at every address, and the connection ends | `refused_unread_test.go`: `TestWhoeverIsRefusedUnreadHearsItAtOnce` |
| A stop isn't held up by them | `TestAStopIsNotHeldUpByWhoeverIsRefusedUnread` (the program's server and stop, over real connections; it stops once the routes have all four) |
| Whoever sends their body is served as before (green, guards) | `TestWhoeverSendsTheirBodySlowlyIsServed`, `TestALongAnswerIsNotCutShort` |
| The log has the right words for one thing and for several | `internal/hosted/till_test.go`: `TestTheLogSaysOnceThatThereIsSomethingToMend` |

For the builder:
- One place for all addresses: `newServer` in `stop.go`. net/http reads the rest of a body before it sends the header (`cw.writeHeader`), and once more when the handler has returned. An answer of more than 2 KB, as a page is, leaves while the handler still runs, so the time has to be short from the first word of the answer on, not only after the handler.
- It holds too where the time for a body was lifted (`noHurry`): the owner's post to the restore that isn't an upload is answered at once.
- Keep about a second for the rest. A body that is on its way, half a second later, still hears the whole answer. The test takes 2 seconds for the answer and 3 for the end, on a clock that stands.
- Whoever has all of their body read gets no short time: their answer may take minutes. `ResponseController` must still reach the connection through what wraps the writer (`Unwrap`), also for `Flush`.
- The log: "there is 1 thing to mend in Stripe", "there are 2 things to mend in Stripe".

Changed: `TestNewsHasFiveSecondsForItsBody` uses the shared `overPipes`. The change of its numbers to 64 places and 5 seconds is accepted: they were decided, and each time in it follows from them.
