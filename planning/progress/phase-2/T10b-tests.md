# T10, second half · tests stage

The commit with `Tests: T10` and `phase-2/T10b`. Stubs: `internal/handler/limits.go` (`Limits`, `NoLimits`), `Store.NextPosition`, `mcpserver.Limits`; the fields `Limits` and `serverDeps.limits`; `plan.FullError` whole. No skips. Red: `tdd.sh red -- go test . -run '^Name$'`. A rough build in a throwaway copy made all green, and each of its lines that was broken on purpose turned a test red.

| Item | Tests (root unless named) |
|---|---|
| AC19, D3, E6: the visitor learns nothing | `hosted_limits_test.go`: TestAVisitorCanNotTellThatTheMonthIsFull (each answer beside an install's) |
| AC19, R10, E5 | TestManyVisitorsForTwoPlaces, TestThePlanIsAskedAtEachMessage |
| AC19, E4, E13: the count | TestAMessageIsKeptWhenThePlanCanNotBeRead, TestACountThatFails…, TestTheCountHoldsUpNoVisitor, TestTheServiceKnowsWhatWasCounted, TestAStopLosesNoCount |
| AC19, AC21, E7, E8: no word goes out | TestOfWhatWaitsNothingIsSent. `hosted_waiting_test.go`: TestNothingShowsWhatWaits, TestNoPageHasAnything… (every page, each role), TestAnIDOfWhatWaitsIsNone (every route and tool), TestTheFormSaysHowManyWait, TestAHiddenOneShowsWhy…, TestDeletingOpensNoHiddenOne |
| AC21, R14: "Not spam" | `hosted_release_test.go`: 40 with 3 places, one, a plan that can't be read |
| AC22, D2 | the wave at the start of TestAVisitorCanNotTell… |
| AC23, E10 | TestAHeldOneIsKeptForTheDaysOfThePlan |
| AC18, R6, E5 | `hosted_making_test.go`; `internal/service`: TestAnOrganizationHasNoMoreForms…, TestTheLastFormAtTheSameMoment |
| AC29, R18 | TestAnInstallHasNoLimit, TestAProgramThatWasToldNoLimits…, TestNoWayInWithoutAnAllowance (`limits_guard_test.go`), TestEveryStorageFieldIsWired |
| In a browser | `e2e/limits.spec.ts`: how many wait, one of two given back, a hidden one, one form too many; light and dark, 320 and 1280 |

Green at once: TestNothingShowsWhatWaits, TestNoPageHasAnything…, TestAnIDOfWhatWaitsIsNone, TestAnInstallHasNoLimit, TestADeleteThatIsHalfDone…: each was seen to fail in the copy.

## For the build

- `Limits` has the one method the tests need. What else the pages ask (the days, making, deleting, the copy of the count) you add there; `NoLimits` answers it for an install. Only `handler.NoLimits` says `store.NoLimit()`.
- `service.AddAddress` asks the limit in its own write and answers `*plan.FullError`, so a page, a later tool and another program ask one place. Waitlists have no number.
- Give the place back (`AddressGone`) when the form itself can't be written; T13 mends what a crash leaves. Delete the form first, then its address.
- `layout_test.go`: whatever names `internal/service` stands in `hosted.go` or a package of the service. `internal/handler/limits.go` goes into `sensitive=`.
- "waiting for you" is said of unread ones on a form's page already. `e2e/pages.spec.ts` wants each word of a template shown by an install: words only the service says are given by Go, or stand in its `unseen` with the test that has them.
- Delete the five old methods and their entries; `store.CountEntries` stays for the pages.

## For later tasks

- `h.allows(plan.Change{…})`, `h.except`, `h.fate(id, word)`, `h.joined`, `h.counts`, `h.puts()`, `h.hides()`, `writes(t, r, n, …)` (each visitor from an address of their own), `wellMade` in `e2e/support/well-made.ts`.
- T12: `howMany` and `aboutLimits` say what is read as "so many wait"; the numbers of Home and the lists are compared with those before anything waited.
