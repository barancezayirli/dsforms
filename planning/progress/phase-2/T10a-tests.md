# T10, first half · tests stage

The commit with `Tests: T10`. Stubs: `internal/store/waiting.go` (types and signatures whole, bodies `panic("todo")`) and the field `Submission.Hidden`. No skips. Nothing was missing in `internal/plan`.
Red: `tdd.sh red -- go test ./internal/store -run '^Name$'`, each alone, until the stubs are gone. A rough build in a throwaway copy made all green, and each of 50 lines broken in it on purpose, and one read moved out of its write, turned a test red.

| Item | Tests in `internal/store` |
|---|---|
| AC19, D3, E5 to E7 | `waiting_test.go`: TestTheOnesAfterTheLast…, TestWhereItGoes (every kind with every room, the zero Allowance), TestASignUpOverTheLimit…, TestAWaitlistOnWhichAllWait…, TestAStoredOneIsWhole; `waiting_together_test.go`: TestTenForTwoPlaces, TestOneAddressTwice… |
| AC19: no way out | `waiting_reads_test.go`: every read answers as before (the list `reads()` in `failing_test.go`, held to be whole); every method asked with the id of a waiting one answers as for an id that never was, by reflection, a new one too |
| AC20, D4, E9 | TestMoreRoomLetsTheOldestIn, TestANewMonthAloneFreesNone, TestWhatWaitsIsToldByTheDay, TestOneLetInAsItsMonthEnds…; at once: TestLettingInTwice…, TestLetInOrDeleted… |
| AC21, E8 | TestAHiddenOneIsToldByNoMethod, TestNotSpam (40 picked, 3 places), TestHeldByHandStaysReadable, TestNotSpamTwice… |
| AC22, D2 | TestAWaveOfSpam… |
| AC23, E10, E11 | TestHeldForTheDaysOfThePlan, TestTheDaysOfAHeldOne…, TestHowLongAWaitingOneIsKept |
| AC27, R12, E4 | TestOneMessageIsCountedOnce, TestDeletingGivesNothingBack, TestTheMonthIsTheOneInUTC, TestWhateverHappens… (random steps), TestWhatWasAnsweredIsInTheFile; the sweeps of `failing_test.go`: message, reasons, rule and tally are one write |
| AC29, R18 | TestAnInstallOnlyGains…, TestAnInstallGainsOnlyWhatTheDesignNames, TestTheVersionBefore…, `schema_test.go`, the upgrade tests, `internal/backup` |

## For the builder

- `is_held` is 2 for a message that waits. So the version before, and any question for 0 or 1, does not find it. By id and in a plain `COUNT(*)` it has to be left out. `AGENTS.md` §5 needs the rule.

## For the second half, T12 and T13

- `handler` and `mcpserver` take `TakeSubmission`, `TakeHeldSubmission`, `TakeEntry`, `ReleaseHeld`, `HoldByHand`. `CreateSubmission`, `CreateHeldSubmission`, `CreateEntry`, `RestoreSubmission`, `MarkSpam` know no limit: hold by a test that no interface there names them any more.
- `ReleaseHeld` passes over what is not held; `GetHeldSubmission` says why. One with `Notified` has nothing left to send.
- The position a filled trap field is answered with comes from `CountEntries`, which leaves out who waits.
- T13: a night calls `DropWaiting`, `DropHeld` and, for held ones without days of their own, `PurgeHeldOlderThan`. It copies the tally of the month before too: letting in counts there.

## After the review

- What can't be read counts on no rule: TestARuleCountsWhatCouldBeRead…, TestAStoredOneIsWhole, TestAHiddenOneIsToldByNoMethod; TestWhatCanNotBeReadCouldBeAnything asks every method about two that differ in all but the id.
- The oldest first, within one second too: TestInOneSecondTheFirstStored…. Letting in and giving back; `DropWaiting` takes all that is over at once, so it has no order.

## Questions, with my pick

1. Which month does one that is let in count in? Pick: the one in which it began to wait. Then a new month alone frees none by itself, and the round can be asked again at any time. In the current month the store would have to keep the old limit.
2. Held by hand: takes nothing of the allowance for spam and is never hidden, for it could be read. Pick: yes.
3. A rule's hits: one that waits, or is hidden when it comes, is not counted, then or later; a rule for one address would tell who wrote. Decided: yes.
4. The version before shows sign-ups that wait and the text of hidden held ones: it asks nothing that could leave them out. Only an organization's file has them, never an install's. Pick: leave it.
5. The program dies after letting in and before sending: a message is found again (accepted, `notified` 0), a sign-up is not. Pick: T13 decides; a column would be new in the design.
6. A waiting one ends at the same time of day a month later, in a shorter month on its last day. Pick: yes.
