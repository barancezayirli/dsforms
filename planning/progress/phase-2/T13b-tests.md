# T13, second half · tests stage

`backup create` on the hosted service and `formward org restore` (AC31, the line of AC29 on `backup create`). The commits with `Tests: T13` on this branch. The one stub is `internal/cli/hosted_backup.go`: `var now = time.Now`, the clock of both commands. Everything goes through `cli.Run` or the built program, so the build is free in how it does it. Red: `tdd.sh red -- go test ./internal/cli -run '^Name$'`, and `go test .` for the two of the root. Until the copy is built, the tests of the restore are red at `backup create`: what each of them notices was shown on a rough build in a throwaway copy, whose lines were broken one at a time.

| Item | Tests, in `internal/cli` where no other is named |
|---|---|
| The copy: whole, stripped, 0700/0600 | `backup_service_test.go`: TestABackupOfTheServiceIsAWholeFolderOfIt, TestNothingInACopyLetsAnybodyIn (every table of the main database is in `inACopy` or `inNone`), TestACopyIsForTheAccountOfTheServiceAlone |
| Beside the open service; made meanwhile | TestACopyIsMadeBesideTheOpenService, TestACopyWaitsForNobodyWhoWrites |
| Can't be read, can't be written, killed, twice in a second | TestAnOrganizationThatCanNotBeReadIsNamed, TestACopyThatCanNotBeWritten, TestACopyThatIsKilled, TestTwoCopiesOfOneSecond |
| Put back: folder or file, running or stopped; all else as it was; the log; the path only read | `putback_test.go`: TestAnOrganizationIsPutBack |
| Taken back; addresses; plan; who left; older versions; triggers | TestARestoreCanBeTakenBack, TestAnAddressOfSomebodyElseIsNotTaken, TestFormsComeBackBeyondThePlan, TestWhoeverLeftGetsNoEmailOfTheFormsThatComeBack, TestACopyOfAnOlderVersionIsPutBack, TestACopyThatDoesThingsByItself |
| Refused, each with its sentence; no room; usage | TestACopyThatCanNotBePutBackChangesNothing (19), TestWithoutACopyOfWhatIsThereNothingIsReplaced, TestARestoreOnAFullDisk, TestTheWordsOfTheRestoreCommand |
| Owes nothing | `box_test.go`: TestEveryColumnOfACopyIsKnown names every column of an organization's tables; one that is new fails until it is said what a restore makes of it. TestAfterARestoreNothingOfTheCopyGoesOut |
| Killed at each step, visitors, round, two at once, refused questions | `putback_steps_test.go` |
| Its file is gone | `restore_lost_test.go`; TestTheRoundWhileALostOneIsPutBack; root TestVisitorsWhileALostOrganizationIsPutBack |
| Not known whether it is in place | TestARestoreWhoseWriteIsNotMade |
| A form or waitlist whose address is somebody else's | root `hosted_no_address_test.go` |
| The open service | root `hosted_putback_test.go` |

## For the builder

- Pinned: a folder `formward-backup-YYYY-MM-DD-HHMMSS` with `service.db` and `orgs/<id>.db`, as HOSTED_DIR has them; one that is not whole begins with `not-whole-`. The copy of what a restore replaced is a file in BACKUP_LOCAL_DIR that has neither name.
- Pinned words: "another organization", "whose", "not a copy", "damaged", "newer version", "has no copy", "no such file", "is a link", "is a pipe", `there is no organization "x"`. After a kill: "cut off" with "nothing was changed" or "in place"; an error after the copy is in place says "in place", and no other does.
- An organization's file does not hold its id today: the copy has to write it in. A file without it is refused.
- `ReleaseWaiting` marks a notice as owed where `notified` is 0, so what waits or is held keeps 0; only what is in is settled as told.
- The round lists addresses, then looks for the forms, then calls `AddressGone`: a restore between the two loses the address of a form that came back. TestTheRoundWhileAnOrganizationIsPutBack shows it; it has to look again in the write.
- A `backup create` made with no room leaves nothing behind, an unfinished folder neither.
- The write that puts back makes and drops no table, index or trigger in the live file, not even one of its own to note how far it came. Where another program did, the next write of whoever has the database open fails with "no such table: submissions" (237 of 1735 writes in a probe; none for a program that only opens, writes, copies or attaches). `PRAGMA schema_version` has to be what it was.
- Two mistakes the kill test found in the rough build: a marker that is made before it is filled reads as one of a finished restore; taking away the note in the database before the marker makes the next run say that nothing was changed.
- `stepped_test.go` runs the command as a process and halts it over and over (SIGSTOP); each look is one place where it may be killed. A halted one keeps its locks, so its state is judged in a copy of the files.

## For the builder, second round

- A lost file: made beside the live path under an unfinished name, closed, on the disk, then given its place in one step that refuses where a file is. No before-restore copy: there was nothing. One that came there meanwhile: exit 1, "meanwhile", untouched. An unfinished one of a killed run goes at the next.
- What was made after the copy is known from the lost file alone, so its addresses stay in the main database until the round notes them as gone. The tests leave them out.
- The counts of the months come from `usage` in the main database, or a full month would begin again at nothing (`docs/operations.md` says the opposite today).
- Three answers of a failure: "in place", "nothing was changed", "not known" with "same command again". Not known: the file, the note and the before-restore copy all stay, and neither other answer is given.
- Pinned words: "This form has no address any more. A new form gets a new one.", the same for a waitlist; "no address" in the waitlists and in `list_forms`, which then has no `submit_path`; "can't be shown right now" where the main database can't be asked. The question before a form is deleted does not say that the address stops working: it goes on, for somebody else.
- A list asks for its addresses once. An install asks nothing more: the counts of queries in TestAnInstallKnowsNothingOfLostAddresses are those of ac465487.

## For the builder, third round

| Finding | Tests, in `internal/cli` where no other is named |
|---|---|
| C1 who else can write meanwhile | `putback_order_test.go`: TestNobodyElseWaitsWhileTheRowsAreWritten. Asked from inside, at the rows as they are written and at each copy as it is opened (`moments` in `seams_test.go`): the turn of the main database is free. At most a quarter of what is written comes after the last row |
| I1, M2 one that can't be read | TestAnOrganizationThatCanNotBeReadIsNamed (one line each, no part of it in the folder), TestEachThatCanNotBeReadHasItsOwnReason, TestACopyThatCanNotBeWritten, TestACopyWhosePlaceGoesAway |
| I2 in place, and cut off | TestARestoreThatIsInPlaceIsFinishedAndNotMadeAgain, TestARestoreThatIsKilled, the same for a lost file |
| I3 addresses first | TestAnAddressThatCanNotBeNotedRefusesTheWholeRestore |
| I4 types, dates, states | `putback_given_test.go`: TestACopyWithAWrongValueIsRefused, one of each kind through the command; `internal/store/replace_test.go`: TestEveryColumnRefusesAValueThatIsNotItsOwn, over every column of the schema |
| M1 | `internal/hosted/limits_test.go`: TestAFormThatIsThereKeepsItsAddress, for a delete and for a form that is made |
| M3, M4 | `leftovers_test.go` |
| M5 | TestWhatIsGivenIsOpenedOnce, TestAFolderThatIsPutTogetherIsRefused |
| The note, the lock, the mark, the kinds, who left | TestTheNoteOfARestoreThatWasCutOff, TestARestoreThatCanNotBeNoted, TestOneRestoreWaitsForTheOther, TestASecondRestoreThatIsNotMade, `addresses()` in `box_test.go`, TestWhoeverLeftGetsNoEmailOfTheFormsThatComeBack |

- A restore that is in place is finished whatever copy is given, and the command ends there with 0: "in place", "second time", "same command", and the path of the kept copy. For a lost file there is no kept copy.
- Pinned words: "damaged" for a wrong value, "is a link" for `orgs`, "is not a copy of an organization" for a socket or a folder, "not whole" with the id and "org restore" for a copy made while a restore is cut off. One that is at work is no such case.
- What a killed restore left in the folder of the copies goes after an hour, and never from one at work: the lock tells. In the temporary folder it goes after a day, whose service ever it is of: TestWhatAKilledRestoreLeftIsCleared, red until `clearLeftovers` does so.
- A `-wal` or `-journal` without its database: TestALogWithoutItsDatabaseIsNotTouched. The look at the log of the file that was made: TestADatabaseWhoseRowsAreInItsLogGetsNoPlace.
- `list_forms` asks five questions, always; the note of the token's use goes on beside them and comes fourth, fifth or sixth. `Queries.OfTheRequestAlone` in `internal/dbfail` leaves out what `underway.Work` does, for a sweep that refuses one question after another.
- A halted command keeps its locks. In about one halt of fifty nobody can begin to read one of the databases, and SQLite says "locking protocol (15)" after ten seconds. `halts` leaves none there, and what reads a database beside a halted one asks `midway` first (`locks_test.go`: TestAProgramIsNotHaltedWhereNobodyCanRead).
- Code 15 is a busy database: asked again as it is opened, and told in the same words. TestARestoreThatSomebodyHoldsUp, and `internal/dbconn/busy_test.go`.
- Dead: the sentence about an earlier restore that was made; the exception for the search tables in `Usable`; the look at the mark after a write that failed, where the mark is there (no way was found to a commit that reports an error and is made: a guard, if it stays); a sweep in `Stage` once the command has its own.

## No test notices

A place that goes away while organizations are copied: whichever line sees it first, the command ends with the same error.

Syncing files and folders to the disk; a second `chmod`; `quick_check` before a copy, beside what SQLite itself reports; a lock around the command where the write to the main database holds the second one up already; a member who left, came back and has another address by now (either reading holds).

## Open, with a pick

- A copy that is not whole stays until its owner removes it.
- A returned organization over its plan's forms gets them all.
