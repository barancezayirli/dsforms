# T3 · tests stage

Commit: the one with `Tests: T3` on `phase-1/t3-name`. No `panic` stubs and no skips. `internal/oldname/kept.go` is the list, which the build completes.

## Where the tests are

| Item | Test | Now |
|---|---|---|
| AC1, R1, R2 | `internal/oldname`: `TestTheOldNameStandsOnlyWhereTheListKeepsIt`, every file git tracks, one list | red |
| AC1 | `internal/oldname`: spelling, what fails the search, a new file | green: they test the search |
| R2 | `TestHistoryKeepsTheOldName` · `TestWithNoPathSetTheOldDataFileIsOpened` (`name_test.go`) | green, hold today |
| AC1 | `TestNoPageShowsTheOldName` (`internal/handler/name_test.go`), all 26 pages with data | red |
| AC1 | `TestTheWebsiteSaysFormwardAndIsOtherwiseAsBefore`, against `testdata/website.txt` | red on the title and logo; the texts hold |
| R1 | `TestTheCommandsSayFormward` (also D6 by command, and D13, which holds) | red |
| R1, D7 | mail, webhook, digest, test message, backup download | red; the plain JSON fields hold |
| AC2 | mcpserver: `TestAnAgentMeetsFormward`; `TestARefusedProgramIsToldFormward`; `TestSignInAnswersSayFormward` | red; tool names and the warning hold |
| D6 | `TestNewTokensStartWithTheNewPrefixes`, `TestAnAppConnectedBeforeTheNewNameRenewsItsAccess`, `TestCreateTokenShowsTheValueExactlyOnce` | red |
| D6 | `TestATokenMadeBeforeTheNewNameWorksAsItDid` | green, holds today |

A trial rename in a throwaway clone turned everything green. There, each green test above went red on a broken line (expired tokens: only with both checks broken, the store's and the SDK's).

## For the builder

- The list names what a task must still remove. An entry that keeps nothing fails, so take it out with the thing. Give a new entry enough words around the name; the bare name is refused.
- `git add` a new file before running the search: it reads what git tracks.
- The module path script must leave `CHANGELOG.md`, `planning/`, `docs/design/`, `reference/` and `internal/oldname/` alone, but for the imports.
- Exact answers: realm `formward`, "a Formward API token is required", resource name `Formward`, digest "Formward: 1 submission held for review", download `formward-backup-<day>.db`.
- The logo `ds<em>forms</em>` counts as the old name and is not on the list: change it now, T5 restyles it.
- `internal/handler/backup.go:120` keeps `dsforms-import-` until T6: `SweepStagedUploads` looks for that name only.
- `internal/handler/page.go:190` shows a made-up file name when there is no path; not on the list.
- Add `internal/oldname` where `internal/astcheck` is listed: AGENTS.md, `docs/development.md`, `scripts/cover.sh`, and `tooling=` in `.claude/workflow.conf`.
- The search can't read pictures: `docs/screenshots/*.png` show the old name.

## Decisions

- Help uses `formward <command>` now, as the epic says, though the image's program is `dsforms` until T6. Only the help for an unknown command must also say "Formward".
- The visitor's thank-you page must not have the old name; it need not have the new one (D9, T5).
- `TestWithNoPathSet…` holds until T6, which replaces it.
- Check stage: the sweep tests again hold the files of an existing install (`dsforms.db`, its log, parked copy and backups) beside the new names, and the Backups page is tested to name `dsforms.db` when that is the file in use. Every other change of the build is accepted.
