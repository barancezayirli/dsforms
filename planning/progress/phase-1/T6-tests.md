# T6 · tests stage

Commit: the one with `Tests: T6` on `phase-1/t6-upgrade`. Stubs: `config.ResolveDBPath`, `cli.Run` (`panic("todo")`).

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

## For the builder

- **The way in:** `var dataDir = "/data"` in `internal/config/config.go`. Keep the name, a plain string, and use it for both names: config's tests replace it, the built program gets `data` with `-X …/internal/config.dataDir=data`.
- `cli.Run` gets the words after the program's name. A refusal is `Error: <what ResolveDBPath says>` on errOut, exit 1. `Load` panics with that error. A refusal returns an empty path.
- E4's sentence is exact when both data files are there. With a parked copy in play the message names the files found (the parked copy by its full name) and `DB_PATH`.
- Two tests in `main_test.go` (T5's file, so left alone) must go in your commit, each with a `Test change:` line: `TestUnknownSubcommandDoesNotStartTheServer` reads the switch that leaves `main.go` (now `TestTheOldCommandNameInTheImage`, a wrong word), and `TestParseTokenExpiry` calls a function that moves (now `TestTheTokenCommands` and `TestACommandThatCannotWork`).
- `internal/handler/backup.go:120` (also T5's) must use `backup.StagedUploadPattern`: one line.
- The Dockerfile keeps `WORKDIR /app`, has no ENTRYPOINT, starts `["./formward"]`, and has one `RUN ln …` for the old name.
- `internal/oldname/kept.go`: remove the T6 entries with what they name; what stays (the link, the data file in the guides) gets a lasting entry.
- Say so where it is no longer true that a start makes an empty database: `internal/backup/backup.go:448,519,532`, `docs/operations.md:149`.
- Add `internal/dirstate` where `internal/oldname` is listed: `AGENTS.md`, `docs/development.md`, `scripts/cover.sh`, `tooling=`.

## Decisions, all settled by the lead

1. An old file with only a parked new copy (E2 says use, E6 says refuse), and both parked copies alone: refused, both named.
2. A zero-byte data file is used, as in 1.3.0; beside its parked copy it counts as missing; beside a file of the other name it counts as there.
3. A folder or a dangling link in a data file's place: refused and named, for a set path too.
4. A missing data folder is refused with its reason, not taken for an empty one.
5. 1.3.0 for real builds in a second, but GitHub's checkout has no tags, so no Go test does it: the script does, and T8's stored database.
6. A log (`-wal`) with something in it whose data file is missing holds messages nobody else has: refused, with the log and its data file named, nothing changed. With no path set this holds for both names, also when the other name's file is there; with a path set, for that path's own log alone. An empty log, or a `-shm` alone, does not count. A zero-byte data file counts as missing here too, since SQLite drops its log. With the parked copy there as well, the message names both. Tests: `TestALogWithoutItsDataFile` (config), `TestALogLeftBehindIsNotLost` (the program).
