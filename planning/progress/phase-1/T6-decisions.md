# T6 · decisions

Lead, 2026-12-21, on the test author's questions:
- An old data file with only a parked new copy beside it, or only the two parked copies: refuse and name both.
- An empty (zero-byte) data file: used, as 1.3.0 did. Beside its own parked copy it counts as missing, and beside the other name's file the app refuses.
- A folder or a dangling link in the data file's place: refuse and name it, also when the path is set.
- A data folder that isn't there: refuse with the reason. It is not a new install.
- A log file (`-wal`) with something in it whose data file is missing: refuse and name both. It may hold messages that are nowhere else, and SQLite deletes it when a new data file is made beside it (tried). An empty data file beside such a log counts as missing.
- `internal/cli` and `internal/config` get the strict review.
- `var dataDir = "/data"` in `internal/config` is how the tests use another folder; there is no setting for it.

Lead, 2026-12-21, after the strict review:
- A data file that was found is opened so that it can never be created (`store.Open`); only a new install creates one (`store.New`). `ResolveDBPath` returns `config.DataFile{Path, New}`. Without this, a command running at the moment of a restore can put an empty database in the restored one's place, which 1.3.0 can do too.
- `file:` addresses, trailing slashes and links follow the same rules as a plain path.
- A parked copy beside a data file in use is named in the log at the start.
- A backup that fails part way leaves nothing under a backup's name, and the snapshot is made in a private folder.
- A refusal is a plain sentence and exit code 1, not a panic.
- SQLite opens the log by name only at the first read, so a found file is compared before opening and after that read, on every connection. If a restore got in between, the command stops without writing.
- RATE_BURST and RATE_PER_MINUTE below 1 are refused by name, before a data file is made (1.3.0 stopped on them too).
- After a failed backup no snapshot is kept.
- A restore that is undone keeps every write answered before it, also one made while the restore began.
- A linked data file: a restore changes the file the link leads to, and the link stays.
- An unfinished backup copy left by a killed command is removed by the next backup when it is older than a day.
- During a restore the old log is set aside beside the old data file (`.rollback-wal`) and comes back with it when the restore is undone.

Lead, 2026-12-21, after the second look:
- A database is up to four files: the file, `-wal`, `-shm` and `-journal`. One list in the code names them, and a restore moves or removes all of them.
- An uploaded backup is put in WAL mode before it takes the data file's place.
- A data file whose newest log is still set aside is not opened: the app says to move the log back.
- Every refusal is tested by doing what it says.
- An owner who moved the old data file back and one who deleted it leave the same files behind, so the message about a log that is still aside names both cases and what to do in each.
- Unfinished copies that 1.3.0 left in the temp folder are not removed: they are named like an owner's own backups.
- A data file that was moved, with a link in its place, and whose log was left beside the link: the app does not start until the owner has moved that log. SQLite never reads it there, and the first start would make it useless. When the file has a log of its own, it has been in use since, and the app starts with a warning.
