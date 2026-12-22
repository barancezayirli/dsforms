# T6 · build stage

Commits: 8247bfe (commands moved, unchanged), 9b110a6 (the build), and "Take the parked copy's suffix from backup".

Passes: `go test ./...`, `make e2e` (114), `T6-docker.sh` (every check), `make fmt-check`, `make lint`,
`make test-changed` for the affected packages, the workflow self-test.

Left: the gate ends at `test-check`, which only `test-author` can accept (guides/testing.md §7):
- `internal/cli/cli_test.go:404`, `internal/config/dbpath_test.go:413`: root-only `t.Skip`, both from the tests commit.
- `main_test.go`: two tests removed, with their `Test change:` lines in 8247bfe and 9b110a6.

Decisions:
- `DB_PATH` of `:memory:` or `file:…` is passed to SQLite as it is, unchecked, as 1.3.0 did.
- A set path whose folder is missing or unreadable is refused like the data folder.
- The log rule also applies to a set path's own log; several lost logs give their sentences one after another.
- `backup.RollbackSuffix` is exported; `config` now imports `backup`.
- Two messages of a failed restore in `internal/backup/backup.go` no longer say a start makes an empty database
  where it now refuses.
- `internal/dirstate` joins `tooling=` and `scripts/cover.sh`'s exclusions.

Seen, unchanged from 1.3.0: when `backup create` copies across filesystems and the write fails part way (a full
disk), the partial file stays under the backup name (`internal/cli/backup.go`, the `os.WriteFile` fallback).

## Fix round 1

Commits: 100c6e2 (merge of the phase branch), b47b913 (points 1 to 9 and the four picks).

Passes at b47b913: `go test ./...`, `TestRestoresBesideCommands` 10 times (100 of 100 restores worked), `T6-docker.sh`,
fmt, lint, the affected packages' tests, the browser tests (242), the workflow self-test.

The gate ends at `test-check`, on two files the merge changed: `main_test.go` (T5's reason no longer matches the
newest tests commit) and `internal/oldname/oldname_test.go`. Only `test-author` can accept them.

## Fix round 2

Commit: 47e8a28. All unit tests, `TestRestoresBesideCommands` 5 times, `T6-docker.sh` and the browser tests (242) pass.

The gate ends at its affected-tests step, on the time limit only: under `-race`,
`TestACommandThatClosesDuringTheSwapLeavesTheRestoredLog` takes 41 s (1 s without), most likely its 60 MB write.
It holds the restore mutex, so the `internal/backup` tests queued behind it are reported slow too.
The test author's to change.

## Fix round 3

Commit: acea53c. All unit tests, `TestRestoresBesideCommands` 5 times, `T6-docker.sh` and all six gate steps pass.

- `internal/sqlfile/beside.go` has the list of a database's files, what stands beside a name, and the words for
  the steps. `config` and `backup` build every message from it; `config` no longer imports `backup`.
- The restore is in `internal/backup/restore.go`.
- `TestARestoreKilledAfterAnyStep` took 8.8 s alone under `-race` and 10.1 s in one gate run (limit 10 s).

## Fix round 4

Commit: cee52a2. All unit tests, `TestRestoresBesideCommands` 5 times, `T6-docker.sh` and the browser tests (294) pass.

- D1 is not done: `internal/handler/overview_test.go:54` sets `OverviewHandler.RetentionDays`.
- D2: `form_edit.html` and `waitlist_edit.html` pass the address through `inPasted`. The part keeps
  `{{.BaseURL}}`, which `TestEmbedSnippetsRedirectToTheConfiguredOrigin` looks for.
- The gate ends at its affected-tests step on the time limit only: `TestAWaitlistWithoutAFormHasItsHome`
  (T7's, red until the driver change) takes 4.6 s alone under `-race` and 21 s among the root package's tests.

## Fix round 5

Commit: d018567. E1 to E3, D1, D2 and the docs line are done. `go test ./...`,
`TestRestoresBesideCommands` 5 times, `T6-docker.sh` and the browser tests (294) pass.

- A start that warned of a `LINK-wal` can refuse on the next one: a clean stop removes `TARGET-wal`.
  The refusal's "if you have not started the app since" covers it.
- The gate ends at its affected-tests step on the time limit only:
  `TestTheCodeToPasteIsRightForAnyAddressOfTheApp`, 4.1 s alone under `-race`. It re-times only
  the first five slow tests alone, and this one was sixth.
