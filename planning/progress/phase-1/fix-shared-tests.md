# fix-shared · tests stage
Findings P1 to P15 are of the audit at the phase's end. Counts: Go 1,724 tests at the top and 6,106 with subtests before, 1,731 and 6,114 after; Playwright 717 before, 722 after. No name is gone.

| Item | Now one | Seen |
|---|---|---|
| P2 | `cookieOf`, `sendAs` under `doAdminRequestAs` (internal/handler/admin_test.go); an error of either is no longer dropped | the same tests red as before, on 3 breaks |
| P3 | `allTemplates` (templates_test.go), one parse for all | the same, on 4 |
| P4 | `ownprocess.LogOf(t)`, `ownprocess.Logged(do)` (internal/ownprocess/log.go) | the same, on 11 |
| P5 | e2e/support/parts.ts; `pageOf` in support/pages.ts | the same, on 3 |
| P13 | `support.Within` (testdata/upgrade/support), each caller with its own limit | the same, on 2 |
| P14 | `brokenWords` (e2e/support/expect.ts), with `{ whole: true }` for names in a list, which may not break at a hyphen; 5 cases more in helpers.spec.ts | names nothing less, on 4 breaks of the style |

| Red | Test |
|---|---|
| S1 | TestByFormSaysThatItsNumbersAreOfAllTime |
| S2 | TestAnInboxWithoutMessagesLeadsToTheCode |
| S3 | TestANameThatNobodyCanSeeIsNoName, TestEveryPlaceNamesTheSenderByOneRule, TestWhoWroteAndWhat, TestTheAddressStandsUnderTheNameUnlessItIsTheName |
| S4 | TestNginxLetsThroughWhatTheAppTakes, against the largest `MaxBytesReader` of the program |
| S5 | TestTheGuideNamesWhatFormsAndProxiesDoDifferently, one paragraph of "What looks different" for each |
| P1, P6, P8 | TestWhatHasOnePlaceIsNotWrittenAgain (repeats_test.go): it names 4, 7 and 4 places; P6 has one more than the audit, in maketable |

After the review of the build: P6 holds for the keys of a map that go into an empty list alone. It misses a map whose type another package declares, and a list made outside the loop's block; it still names all 7 places of before.
S3 has a table of every other name that is shown: TestANameOfBlanksIsNoNameWhereverOneIsShown (blank_test.go), 6 places, red.
