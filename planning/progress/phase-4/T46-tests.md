# T46 · Tests of the whole of it

## Hosted (ACT-AC48)

`hosted_whole_way_test.go`, on `beyond` of `whole_way_test.go`. That helper got `meets`, which holds one of
those beyond the program at a moment.

| Case | Test | Stands |
|------|------|--------|
| 1, 2, 4: the plan loses the three and has them again | `TestThreeThingsThatAPlanLosesAndHasAgain` | green |
| 2: what is left out is said, of the freebie too | `TestAFreebieThatThePlanDoesNotHaveIsSaid` | **red** |
| 2: the Formward name | `TestTheFormwardNameGoesByThePlanToo` | red, `until T44` |
| 3: the plan loses them at each request to Twenty | `TestNothingIsHalfDoneWhenThePlanLosesTheThree` | green |
| 3: while an email and a download are under way | `TestAnEmailAndADownloadAreWholeWhenThePlanLosesTheThree` | green |
| 5: two organizations, the same visitor | `TestTwoOrganizationsWithTheSameVisitor` | green |
| 6: all the way, from a page of another site | `TestAMessageGoesAllTheWayOnTheService` | green |
| 7: one side away, then leaving the waitlist | `TestOneSideIsAwayWhileAllElseIsDone` (Slack, Discord, webhook, Twenty) | green |
| 8: the update with the data of phase 3 | `TestTheServiceIsUpdatedWithWhatTheVersionBeforeLeft` | green |

**The red one.** A message that comes while the plan has no freebie has no line of it, on its page or to an
agent. Twenty has one. E12 wants what is left out said. The store is told that there is no freebie, so it
notes no run (`allows` in `internal/hosted/limits.go`).

**Proved already, not written again**
- Twenty alone: `TestAPlanWithoutTwenty`, `TestTwentyIsNotAddedWithoutThePlan`, `TestWhileThePlanCanNotBeReadARunWaits`.
- The freebie alone: `TestAPlanThatLosesTheFreebieTakesNoneBack`, `TestAnEmailThatWaitsGoesByThePlanAsItIsThen`.
- The plan: `TestEachPageSaysTheSameOfWhatAPlanHas`, `TestAWrongSettingInStripeChangesNothing`.
- The update, each file alone: `TestADatabaseFromBeforeTheThreeAnswersNo`, `TestAProductFromBeforeHasNoneOfTheThree`, `TestTheOldSettingsAreSteps`.
- Without a mail server three ways fail at once, so case 7 leaves it to `happened_again_test.go`.

**How**
- `testdata/hosted-phase-3/` has the tables of both data files as the program of phase 3 (f4469e04) made them.
  The test puts today's rows into them, so it is not a folder that phase 3 itself had written to.
- Each organization has a key of Twenty of its own, and a new one for each moment of case 3: the calls with
  one key are apart by the computer's clock.
- Wrong builds that each turn a test red: Twenty without asking the plan, Twenty that fails for the plan, a
  freebie's email without asking the plan, an email counted twice, an update that gives Twenty, old settings
  that become no steps, a sending that counts who had left, a leaving that writes nothing.

**With T44** (tried on a throwaway merge with 282662f5): the test of the name is green, and
`TestAFreebieThatThePlanDoesNotHaveIsSaid` stays red. `isPlain` in `freebie_support_test.go` allows no name
on the plain page, so it has to be widened with T44. Until then these are red there:
`TestAPlanThatLosesTheFreebieTakesNoneBack`, `TestThreeThingsThatAPlanLosesAndHasAgain` and
`TestTwoOrganizationsWithTheSameVisitor`.

**Not run:** the full suite, the browser specs, and Linux (no test here uses synctest).
