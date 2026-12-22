# T6 · tests stage

Commits: the ones with `Tests: T6` on `phase-1/t6-upgrade`.

| Where | Holds |
|---|---|
| `internal/config/dbpath_test.go` | the table of all 16 mixes × path not set, empty, old, new, third (R5, AC7–AC10); zero-byte file, folder, dangling link; unreadable folder (E5); a log without its data file; `Load` |
| `internal/cli/cli_test.go` | every command in-process: words and exit codes of 1.3.0, taken by running a build of its tag (R6, AC11, D13) |
| `datafile_test.go` | the built program: server and every command agree (AC12), AC7 with the log, AC8, AC9, AC10, the sweep, D4, the example settings |
| `commands_test.go` | the Dockerfile's own link and start command, the 1.3.0 guide's lines, a backup while visitors write, the Compose files (D12) |
| `internal/backup`, `internal/oldname` | the sweep takes both names; nothing waits for T6 any more |
| `T6-docker.sh` | the lead runs it: 1.3.0 built from its tag, upgraded in place. About 25 s once the images are there |

Tried on a throwaway build of T6: all green, and the script passed. There, 22 deliberate breaks each turned a named test red.
Green today, red when broken: `TestTheComposeFilesKeepTheirNames`, `TestThePersonChooses…`, the existing-install half of `TestTheExampleSettings`, `TestTheDataFolderOfTheImage`. `TestABackupByCommandWhileVisitorsWrite` is red only because no path is set; with one it holds today.

## For the fix round (the review's points 1 to 9)

Tried on a throwaway fix: all green on macOS and Linux, `T6-docker.sh` too, and each of 38 deliberate breaks turned a test red.

| Point | Red now |
|---|---|
| 1, 2 backups | `TestASnapshotIsMadeWhereNobodyElseCanRead`, `TestABackupOnAnotherFilesystem`, `TestABackupThatCannotBeWritten`; green today: `TestABackupKeepsTheRightsItHad`, `TestADownloadedBackupLeavesNothingBehind` |
| 3 refusals | `TestASettingTheServerCannotUse`, and every test that uses `refuses` |
| 4 a restore meanwhile | `internal/store/open_test.go`, `TestARestoreBetweenLookingAndOpening`, `TestARestoreWhileItLooks`, `TestOnlyANewDataFileIsMade`, `TestCheckingAnUploadNeverMakesOne`; `TestRestoresBesideCommands` is red in most runs, not in all |
| 5, 6, 7, 9 | `internal/config/dbpath_ways_test.go`, `dbpath_test.go`; the program in `datafile_restore_test.go` |
| 8 | `TestAStartWarnsOfAParkedCopy` |

- **Ways in, keep the names:** `rename` and `resolve` in `internal/cli`, `lstat` in `internal/config` (every look at a name in the folder goes through it), `rename` and `remove` in `internal/backup` (every file a restore moves or removes).
- `Load` still panics and `Load().DBPath` is the file's name, also when the setting is an address: the sweep, the restore and the Backups page work on it. What `store.Open` gets is `DataFile.Path`.
- `mode=rw` is not enough. SQLite opens the file, and opens its log by name when it first reads. With a restore between the two, the first write destroys the restored file. Comparing the file at the path before opening and after the first read (`os.SameFile`) is enough for the test.
- One look is not enough: with the file aside at the first and the parked copy gone at the second, a restore looks like a new install. Look again before saying so.
- What 1.3.0 opens decides a spelling: without `file:`, what comes after `?` is dropped, `mode=memory` too, and nothing is unescaped; a link is followed before `..`.
- "Found both" counts a change in a file's log as the file's last change.
- `RATE_BURST` and `RATE_PER_MINUTE` below 1 are refused by name, before a data file is made.
- A failed write keeps no snapshot any more, so "Temp file preserved at" goes.

## For the second fix round (what a restore leaves, links, old copies)

| What | Red now |
|---|---|
| an undone restore | `undo_test.go`: a write before it is kept, and a command that had the file open goes on. Green today: a restore that works; `TestACommandThatClosesDuringTheSwap…`, which is what `holdOpen` is for |
| killed after any step | `killed_test.go`, `killed_outcome_test.go` in `internal/backup`: the folder after each file moved or removed, for the three ways a restore ends |
| parked logs | `TestAParkedLog` (config), `TestAStartWarnsOfAParkedCopy`, `TestALeftoverStopsTheNextRestore` |
| a link | `TestARestoreThroughALink`, `TestALinkInTheDataFilesPlace`, `TestSomethingElseInTheDataFilesPlace` |
| `internal/sqlfile` | the last `mode=` counts, not the first; one `%` that escapes nothing leaves the others alone; a link to `..` from inside |
| old unfinished copies | `TestABackupRemovesOldUnfinishedOnes` |
| added after the build, green | `TestAnUndoingThatCannotRemoveTheRestoredFileSaysWhatToDo` (does by hand what the message says), `TestABackupGoesOnBesideUnfinishedOnesItCannotRemove` (both warnings) |

- **Undoing over a file that was put in place:** remove it and its log before the old log comes back. Between the two, the restored file would be read with the old one's log.
- **A link:** `DataFile.Path` is the file it leads to, so the restore, the sweep and the Backups page work there. What lies beside the link is still looked at and warned of. An unfinished upload 1.3.0 left beside a link is no longer swept.
- `ParkedCopies` names the logs too. An empty parked log, or a parked `-shm`, does not count in the lookup. A next restore stops while either is left.
- The program's test for another disk runs on Linux (`/dev/shm`) and is skipped elsewhere.

## For the third fix round (the fourth file, and messages followed to the word)

| What | Where |
|---|---|
| `-journal` | `journal_test.go` and `killed_test.go` in `internal/backup`; `TestALogWithoutItsDataFile`, `TestAParkedLog` (config). `dirstate.HalfWritten` leaves a real one |
| every message followed | `advice_test.go` (config), `TestARestoreThatCannotBeUndoneSaysWhatToDo`, `TestARestoreKilledAfterAnyStep`, `TestALeftoverStopsTheNextRestore`, `TestALogThatIsStillAside` (the program) |
| `..` after a folder that is not there | `TestCleanIsTheSameFile`, `TestEverySpellingOfAPath` |
| old snapshots | `TestOldSnapshotsAreRemoved`, and one each for the command and the page |

- **The words a message may use to say what to do** are at the top of `internal/dirstate/advice.go`: whole names, never "it" or "both", one sentence for each way.
- **A log still aside beside its file:** no kill leaves that, but an owner does who deletes `FILE.rollback` after the start's warning and not its log. So the refusal asks: "If you moved FILE.rollback back to FILE, move FILE.rollback-wal to FILE-wal. If not, move FILE.rollback-wal to another folder." With a log beside FILE already, only the second.
- **Whose log is beside the empty place:** judged by kind, since a restore moves the journal and the log one after the other. A log is the parked file's unless that has its own log aside too; a journal is, unless that has its own journal aside too or the place has an empty file. What is not its own goes to another folder. `StopsOf` has a run with a journal and a log, both needed.
- **A linked data file:** what to do is said for the link's name and the target's name each on its own (`TestDoingWhatARefusalSaysAboutALink`). A copy beside the link is moved to the target's name, never onto the link.
- **Links:** one counter and one limit on the way to the file and to its folder (`TestHowManyLinksAreFollowed`); a loop anywhere gets the refusal for a loop (`TestALoopOfLinksIsRefused`, the program).
- A file with nothing in it and a journal, and nothing parked, is a new install that was stopped while it was made. It starts.
- Undoing removes the restored file's journal before the file. Killed between the two, a start opens a file with half a write in it, and warns of the parked one. Only somebody who takes the restored file out of WAL mode gets there.

## For the last round (a log beside a link, and quicker tests)

- **Still aside beside its file:** only a log of the same kind beside FILE says that FILE has been in use since. With FILE-journal and FILE.rollback-wal, or FILE-wal and FILE.rollback-journal, the refusal asks whether the file was moved back.
- **A log or journal beside a link, the target there:** once the app has started, that log put beside the target would undo every message since. So the server and every command refuse first, and the owner's own "if" decides (`TestALogLeftBesideALinkIsRefused`). When the target has a filled log of the same kind, it has been in use since: the app starts and warns, and says one thing, to move the old log to another folder (`TestAStartWarnsOfALogBesideALink`).
- **The same, the target missing:** the owner's own "if" decides: moved there, and the app not started since. Then the log goes with the file; if not, to another folder.
- **A copy beside the link, the target missing, and a log beside either:** the first refusal names all of it, and has a way for the target and a way for the copy. By kind again: what is beside the link is the copy's own, unless the copy has one aside.
- **Tests that refuse one query after another** use SQLite's shared cache (`watchQueries`), so a new connection does not read the schema again.

## Decisions, all settled by the lead

1. An old file with only a parked new copy (E2 says use, E6 says refuse), and both parked copies alone: refused, both named.
2. A zero-byte data file is used, as in 1.3.0; beside its parked copy it counts as missing; beside a file of the other name it counts as there.
3. A folder or a dangling link in a data file's place: refused and named, for a set path too.
4. A missing data folder is refused with its reason, not taken for an empty one.
5. 1.3.0 for real builds in a second, but GitHub's checkout has no tags, so no Go test does it: the script does, and T8's stored database.
6. A log (`-wal`) with something in it whose data file is missing holds messages nobody else has: refused, with the log and its data file named, nothing changed. With no path set this holds for both names, also when the other name's file is there; with a path set, for that path's own log alone. An empty log, or a `-shm` alone, does not count. A zero-byte data file counts as missing here too, since SQLite drops its log. With the parked copy there as well, the message names both. Tests: `TestALogWithoutItsDataFile` (config), `TestALogLeftBehindIsNotLost` (the program).
