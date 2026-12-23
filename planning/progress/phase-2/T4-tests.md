# T4 · tests stage

Commit: the one with `Tests: T4`. New: `internal/plan/plan.go` (types whole, functions are stubs), `plan_test.go`, `leaf_test.go`.
Red: `tdd.sh red -- go test ./internal/plan`, and each test alone with `-run 'Name$'`. Run them alone until the stubs are gone: the first panic stops the rest.

| Item | Test | Now |
|---|---|---|
| AC17, R10: an exception changes only what it names | TestAnExceptionChangesOnlyWhatItNames | red |
| AC17: three share a plan, one gets an exception | TestAnExceptionIsForOneOrganizationAlone | red |
| AC17, E10: the last day, in UTC; then as a smaller plan | TestAnExceptionHoldsThroughItsLastDayInUTC, TestWhenAnExceptionIsOverTheRoomIsThatOfASmallerPlan | red |
| AC17, AC24: a plan of 3; near and full | TestAPlanOfThreeMessages, TestTheEdgesOfALimit, TestTheAnswersHoldForEveryNumber | red |
| AC18, AC19, D4: as many as fit | TestAsManyAsFitAndNoMore | red |
| R15, D2: which limit, and its number | TestEachAnswerNamesItsLimitAndHasItsNumber | red |
| AC17: left out, below zero, 0 | TestAPlanWithASettingLeftOutIsNoPlan, TestANumberOutOfBoundsIsRefused, TestAPlanIsWhatWasSet | red |
| AC17, R18: no limits, and never by accident | TestSelfHostedHasNoLimits, TestABigNumberIsStillALimit, TestNothingIsOpenByAccident | red |
| R12: the month | TestTheMonthIsTheCalendarMonthInUTC | red |
| AGENTS.md §3: a leaf, no clock | TestThePackageTakesNumbersAndGivesAnswers | green; red in the copy with a `time.Now()` |

## The fix round (M1 to M6): the newest commit with `Tests: T4`

| Item | Test | Now |
|---|---|---|
| M1 no limit from `NoLimits` alone | TestARoomCantBeGivenNoLimitFromOutside (green: the field had to go for the method); `Unlimited()` in three tests | red |
| M2 days up to 3650; `NewException` | TestANumberOutOfBoundsIsRefused, TestAnExceptionNeedsALastDay | red |
| M4 only `InForce` answers | TestOnlyWhatIsInForceAnswers | red |
| M5 the leaf's fixtures; dates in three zones | TestThePackageTakesNumbersAndGivesAnswers, the three tests of dates | green |
| M6 every setting, every limit | TestEverySettingIsKnownEverywhere (green), TestAllLimitsAreAllThereAre, TestEachLimitIsAnsweredByItsOwnUse | red |

Both rounds: green on a rough build in a throwaway copy, and red there for each line broken on purpose.
`astcheck.Constants` reads the constants of a type; the tests of `AllChecks` and `AllScopes`, which had a copy each, use it too.
For the builder: move `Room` from `Plan` to `InForce`; fill `NewException`, `Unlimited`, `AllLimits`; 3650 in `Check` ("held days", "last day" name the setting).
M3 is the comment on `Usage.Held`, still to write: no test here can hold it, T10's do.

## For the tasks that use it

- T3: make and read each exception through `NewException`; `org extra` asks for a last day.
- T10: `Usage.Held` is this month's held messages that came within the allowance; deleting one never lowers it. Its interface says yes for the switches itself, `NoLimits` has only the limits.
- T12, T14: `Near` stays true when a limit is full or over (3 of 3 is both): ask `Full` first.
- All: `Effective` gives an `InForce`, and only that has `Room`. `Of` says nothing when `Unlimited()`.
- `Held` is measured against `Plan.Messages`, never `HeldDays`. A switch left out of a new plan is refused too.
