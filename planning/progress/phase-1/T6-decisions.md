# T6 · decisions

Lead, 2026-12-21, on the test author's questions:
- An old data file with only a parked new copy beside it, or only the two parked copies: refuse and name both.
- An empty (zero-byte) data file: used, as 1.3.0 did. Beside its own parked copy it counts as missing, and beside the other name's file the app refuses.
- A folder or a dangling link in the data file's place: refuse and name it, also when the path is set.
- A data folder that isn't there: refuse with the reason. It is not a new install.
- A log file (`-wal`) with something in it whose data file is missing: refuse and name both. It may hold messages that are nowhere else, and SQLite deletes it when a new data file is made beside it (tried). An empty data file beside such a log counts as missing.
- `internal/cli` and `internal/config` get the strict review.
- `var dataDir = "/data"` in `internal/config` is how the tests use another folder; there is no setting for it.
