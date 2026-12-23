# T4 · tests stage

Commit: the one with `Tests: T4`. New: `internal/plan/plan.go` (types whole, functions are stubs), `plan_test.go`, `leaf_test.go`.
All tests went green on a rough build in a throwaway copy. Of 21 lines broken there, 20 turned a test red; the last one changed nothing a caller can see.
Red: `tdd.sh red -- go test ./internal/plan`, and each test alone with `-run 'Name$'`. Run them alone until the stubs are gone: the first panic stops the rest.

| Item | Test | Now |
|---|---|---|
| AC17, R10: an exception changes only what it names | TestAnExceptionChangesOnlyWhatItNames | red |
| AC17: three share a plan, one gets an exception | TestAnExceptionIsForOneOrganizationAlone | red |
| AC17, E10: the last day, in UTC; then as a smaller plan | TestAnExceptionHoldsThroughItsLastDayInUTC, TestWhenAnExceptionIsOverTheRoomIsThatOfASmallerPlan | red |
| AC17, AC24: a plan of 3; near and full | TestAPlanOfThreeMessages, TestTheEdgesOfALimit, TestTheAnswersHoldForEveryNumber | red |
| AC18, AC19, D4: as many as fit | TestAsManyAsFitAndNoMore | red |
| R15, D2: which limit, and its number | TestEachAnswerNamesItsLimitAndHasItsNumber | red |
| AC17: left out, below zero, 0 | TestAPlanWithASettingLeftOutIsNoPlan, TestANumberBelowZeroIsRefused, TestAPlanIsWhatWasSet | red |
| AC17, R18: no limits, and never by accident | TestSelfHostedHasNoLimits, TestABigNumberIsStillALimit, TestNothingIsOpenByAccident | red |
| R12: the month | TestTheMonthIsTheCalendarMonthInUTC | red |
| AGENTS.md §3: a leaf, no clock | TestThePackageTakesNumbersAndGivesAnswers | green; red in the copy with a `time.Now()` |

## For the builder

- `Near` stays true when the limit is full or over (3 of 3 is both): T14 and T12 ask `Full` first.
- `used*5` overflows for a very big number; the test has such numbers.
- `Held` is measured against `Plan.Messages`, never `HeldDays`.
- `Check` and `New` name the setting ("held days", "waitlist mail"; capitals, spaces, `-` and `_` are free) and no other one.
- To do in the build: `internal/plan` into `sensitive=` of `.claude/workflow.conf`, and into the package lists of AGENTS.md §3.

## Decided here, for the lead to confirm

- A switch left out of a new plan is refused too, not only a number.
- An exception without a last day never holds.
- "No limit" is `Room.Unlimited`, which only `NoLimits` gives. A plan can't have it for one number.
- `NoLimits` has no answer for the switches: T10's interface says yes for them itself.
