# T8 · tests stage

Commit: the one with `Tests: T8`. No stubs. Every test is green: what 1.3.0 left is all there. Nothing for a builder.

**The data** (`testdata/upgrade/`, 1.2 MB): `go run ./testdata/upgrade/make.go` fills it in ten seconds, through pages, public
addresses, commands, OAuth and MCP. The install begins on 0.5.2 (messages without a score), goes on with 1.3.0 built from its tag,
and is killed in the middle of a waitlist email. `v1.1.0.db` is from the published image (`make.go 1.1.0` makes it alone). The
`.json` beside each is what that version itself answered when it was started again on the same data; `made-up.json` has the
passwords, tokens and keys of both; `v1.3.0.env` every setting.
Only dates are changed by hand, and in the finished file.

| Item | Test |
|---|---|
| D3, R3, AC4, AC5, AC6 | `TestOneRunOnTheOldData`: the built program, the settings of 1.3.0, one run |
| R3 | `TestAnUpgradeAsksForNothing`, `TestASecondStartChangesNothing`, `TestAnEmailCutOffIsFinishedOnce`, `TestThePublishedImagesDataOpens` |
| AC3 | `TestEveryRowIsKept`, `TestEveryColumnIsCompared`, `TestAnAgentIsToldTheSame`, `TestTheSettingsAreShownAsTheyWere`, `TestTheDownloadsAreTheSame`, `TestTheCommandsListTheSame`, `TestTheSearchFindsWhatItFound`, `TestTheOwnerSeesEverythingAgain` |
| AC4, R4 | `TestVisitorsAreAnsweredAsBefore` (31 posts to 1.3.0 and 13 to 1.1.0, each with its answer and what it stored), `TestAnOldAddressStillTakesMessages`, `TestHostileTextIsShownAsText` |
| AC5, R4 | `TestOldTokensDoWhatTheyDid` |
| AC6, R4 | `TestOldAppsRenew` |
| AC14, R8 | `TestAnOldBackupIsRestored` (page and command), `TestAWrongFileChangesNothing` (seven files; the last is undone after it was put in place) |
| the data itself | `TestTheOldDataWouldShowALoss`, `TestDatesAreMovedToToday`, `TestAChangeOfTheOldDataIsSeen` |

**Red when broken:** 32 breaks of 1.3.0's data and 13 of 1.1.0's, in a throwaway copy, each turned a named test red.

**For the next one**
- `upgraded(t)` upgrades 1.3.0 once per package run and gives each test a copy; `eachOld` runs a test for 1.3.0 and 1.1.0; `serve` and `as` open it in process; `asOwned` is the program.
- A column that a later phase renames, moves or drops fails `TestEveryColumnIsCompared` or `TestEveryRowIsKept`: change the list `everyColumn` in `upgrade_data_test.go` to look for the values where they went. A new column of an old table goes in `columnsSince`, with what an old row has there. A new table needs nothing.
- `lost` lets an answer say more than 1.3.0's, never less. `lostInSearch` allows one change more: a search gives the newest first (T9), not the best match. Any other tool keeps its order.
- `TestMain` (`shared_test.go`) fails the package when a test changed `testdata/upgrade`. It also has the folder of what is made once: `forAnyFolder` now builds the program once for all tests, not once for each.
- An install that began before 1.0 has sessions whose end is written the way Go prints a time. They are still read right; a new query on `sessions.expires_at` must not parse it.
- Exports: F1 writes more as text than 1.3.0 did. The old data has nothing that shows it, so the files are compared byte for byte.
- `support.Through` sends the program's own host name. With the public one, `/mcp` answers 403 to a proxy on the same computer (the SDK's guard, the same in 1.3.0).
