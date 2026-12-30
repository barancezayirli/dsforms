# T46 · Tests of the whole of it

## Hosted (ACT-AC48)

`hosted_whole_way_test.go`, on `beyond` of `whole_way_test.go`. That helper got `meets`, which holds one of
those beyond the program at a moment.

| Case | Test | Stands |
|------|------|--------|
| 1, 2, 4: the plan loses the three and has them again | `TestThreeThingsThatAPlanLosesAndHasAgain` | green |
| 2: what is left out is said, of the freebie too | `TestAFreebieThatThePlanDoesNotHaveIsSaid` | green since 78747073 |
| 2: the Formward name | `TestTheFormwardNameGoesByThePlanToo` | green since T44 |
| 3: the plan loses them at each request to Twenty | `TestNothingIsHalfDoneWhenThePlanLosesTheThree` | green |
| 3: while an email and a download are under way | `TestAnEmailAndADownloadAreWholeWhenThePlanLosesTheThree` | green |
| 5: two organizations, the same visitor | `TestTwoOrganizationsWithTheSameVisitor` | green |
| 6: all the way, from a page of another site | `TestAMessageGoesAllTheWayOnTheService` | green |
| 7: one side away, then leaving the waitlist | `TestOneSideIsAwayWhileAllElseIsDone` (Slack, Discord, webhook, Twenty) | green |
| 8: the update with the data of phase 3 | `TestTheServiceIsUpdatedWithWhatTheVersionBeforeLeft` | green |

**What was red, and is mended.** A message that comes while the plan has no freebie has no line of it, on its page or to an
agent. Twenty has one. E12 wants what is left out said. The store is told that there is no freebie, so it
notes no run (`allows` in `internal/hosted/limits.go`).

**Stopped at random, on the service too** (`hosted_whole_stop_test.go`): `TestTheServiceIsStoppedAtRandom` (4 numbers,
about 4 s beside the build), and `TestSlow_TheServiceIsStoppedAtRandom` (12 numbers). The visitors, the stops and the
checks are those of `whole_stop_test.go`. Added is the way in that only the service has: messages wait over the
limit, on arrival or given back from the quarantine, and are let in between two kills by a bigger plan or by the
night. The first start is always a night with room for some of them.
- The program is built with the two lines of its guard about this computer replaced (`program_guard_test.go`),
  as the held clock is, or it would reach none of those that stand here.
- A new month frees nobody: a message counts in the month in which it began to wait.
- What a start does not come to in Twenty it leaves to its next look, 45 s later, so a run has 8 s before a stop.
- Wrong builds, all red: freed without steps, without the freebie, with its steps twice, a night that deletes who waits.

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

**With T44** (merged from `phase-4/t44-lists`): the test of the name is green. `isPlain` takes whether the page
has the name, and each caller says so.

**Not run:** the full suite, the browser specs, and Linux (no test here uses synctest).

## Installs (ACT-AC50)

`whole_install_test.go`, `whole_hostile_test.go`, `whole_update_test.go`, `whole_stop_test.go`, on `beyond` of `whole_way_test.go`.

| Case | Test | Stands |
|------|------|--------|
| 1: no word of a plan | `TestNothingThatAFormDoesSpeaksOfTheService`: every page of an install, held against its routes, each step done and each refused, and each email | green |
| 2: every kind of step, 10 MB, 20,000 messages of this month | `TestAMessageGoesAllTheWay` | green |
| 3: no mail server | `TestWithoutAMailServerAllButTheEmailsIsDone` | green |
| 4: an install is updated | `TestAnUpdatedInstallTellsAndAnswersAsBefore`, from 1.1.0 and 1.3.0 | green |
| 5: the update is killed, an old backup is put back | `TestAnUpdateThatIsKilledIsDoneOnce`, `TestAnOldBackupPutBackHasEachSettingOnce` | green |
| 6: stopped at random | `TestAnInstallIsStoppedAtRandom` (4 numbers), `TestSlow_AnInstallIsStoppedAtRandom` (12 numbers) | green |
| 6: what waited over a stop | `TestWhatWaitedOverAStopDoesNotWaitForTwenty` | green since 99422ee0 |
| 7: hostile text | `TestWhateverIsTypedStaysTextAllTheWay` | green |

**What was red, and is mended.** Thirty messages wait as the program starts, and the form has an email, Twenty and a waitlist.
The last email goes after 20 s: the emails of a message wait for all emails of the one before, and one of
those stands behind Twenty, which has no turn left (`inLine` in `internal/steps/steps.go`). ACT-AC20 and E17
want no other step to wait for it. The order of the waitlist's numbers has to stay.

**Proved already, not written again**
- 1: `TestNoToolOfAnInstallSpeaksOfTheService`, `TestNoCommandOfAnInstallSpeaksOfTheService`, `TestNoGuideOfAnInstallSpeaksOfTheService` (the settings are in `.env.example`), `e2e/pages.spec.ts`.
- 4: every setting of the example: `TestOneRunOnTheOldData`, `TestTheSettingsAreShownAsTheyWere`; held ones: `TestNoOldMessageIsToldAnew`. The switch of the name after an update is T44's `TestAnInstallShowsNoNameUntilItIsSwitchedOn`.
- 5: at each write: `TestTheUpdateIsCutOff`.

**The stop at random.** `STOPS=<number>` repeats it; a failure prints it. The number settles the messages, who
refuses, and at which request the program is killed or stopped; the order between messages running at once is
the computer's. It ends by force, or as it is asked to: with everybody answering, or nobody any more. By E5 a
step may be done once more for each time that it was cut off, the freebie's email too. With all well in the end
only what is refused for good or was tried five times may have failed; each address has its confirmation and its
freebie. Wrong builds, all red: a step given up after a kill, a claim that nobody takes up again, a stop that
counts as done (seldom: 6 of 40 numbers), a confirmation or a freebie that is not sent after a kill, either sent
twice, a message stored just after the answer. An install has no limit, so nothing is ever freed there: that way in is the hosted side's.

**For the ui-checker (case 8)**, on a phone, in dark, by keyboard alone, with long foreign names:
- "After a submit": empty, all kinds of steps, one failing; the choice of kinds; the page of each kind.
- Freebie: none, a file, a link, no mail server; its email; who got it, with "Send again".
- Twenty: not connected, connected, key refused; what goes where. A message with all lines done, and failed.
- Ready-made form: settings, the form alone and in a frame, refused. Thanks: plain, file, link, after 30 days, removed.

**Wrong builds** that each turn a test red: formulas in the export, no escaping for Slack or on a page, runs
never taken up again, a second freebie for one address, a page that always promises an email.

**Run:** each file once with `-race`; the one test with synctest once on Linux (red there for the same reason, no hang).
**Not run:** the full suite and the browser specs.
