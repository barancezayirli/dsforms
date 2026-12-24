# T13, second half: the build

`backup create` on the hosted service and `formward org restore`. Contract and pins: T13b-tests.md.

## Where it is

- `internal/cli/hosted_backup.go`: the copy. `restore.go`, `restore_cut.go`: the restore and its note.
- `internal/backup`: `CopyTo`, `CopyServiceTo`, `Stage`, `RestoreOrganization` (the same `restore` as an install's).
- `internal/store/replace.go`: the one write (`Restoring.Replace`) and what a copy no longer owes.
  `label.go`: a copy says whose it is and of when, in a table `formward_copy` that only a copy gets.
- `internal/service/putback.go`: holds the main database's turn to write; who left, then the addresses.
  `copy.go`: `MadeIn`, `AfterOthers`. `addresses.go`: `AddressLost`, for the round.
- `internal/dbconn/attached.go`: one write that reads a second database.

## Decided in the build

- The note is `restoring-<organization>` in HOSTED_DIR. The write notes a mark in `PRAGMA user_version`
  of the organization's database, so the next run knows whether it was made.
- One restore at a time for a service: a lock on the folder of the service, which ends with the program.
- Turns are taken in one order, the organization's and then the main database's.
- An organization whose database file is gone gets one made; a refused restore removes it again.
- `sender.Counted` is what `handler`'s `counted` did, now for the commands too.

## Left

- The page of a form whose address is another organization's: not built, no test (T13b-tests.md, "Open").
- An account that was deleted takes its former addresses with it (`former_emails` cascades). Once its
  leavers are settled, a form of an older copy can write to such an address again. See the callers of
  `Main.DeleteUser` before an account can be deleted by anybody.
- A damaged database file has to be moved away before a restore (docs/operations.md says so); the
  counts of the months then begin at nothing in the new file.
- No test notices: syncing to the disk, the lock of one restore at a time.
