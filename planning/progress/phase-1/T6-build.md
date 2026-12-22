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
