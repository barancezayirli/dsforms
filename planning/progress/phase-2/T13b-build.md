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

- The note is `restoring-<organization>` in HOSTED_DIR. It is there before anything changes; the mark,
  the addresses that go and the kept copy's path are added once every row is in. The write notes the
  mark in `PRAGMA user_version`, so the next run knows whether it was made.
- One restore at a time for a service: a lock on its folder. `backup create` takes it without waiting,
  to clear what a killed restore left and to see which restore was cut off.
- Order: the rows in the organization's write, then the main database's turn (who left, addresses),
  the organization commits, main commits.
- A lost file is made as `orgs/.unfinished-<pid>-<id>.db`: rows first, then a small write with the main
  turn, then `os.Link` to its place. A `-wal` or `-journal` left at that place refuses the command.
- A form or waitlist whose address is another's: `Base.Answering` (nil on an install). The list of
  forms says "No address" too, so that a form's page asks the main database what the list does.

## Left

- An account that was deleted takes its former addresses with it (`former_emails` cascades). Once its
  leavers are settled, a form of an older copy can write to such an address again. See the callers of
  `Main.DeleteUser` before an account can be deleted by anybody.
- A restore of another service on the same computer that runs for more than an hour could have its
  staged copy cleared: the temporary folder is shared and the lock is per service.
- `TestAnAddressThatCanNotBeLookedUpIsNotGuessed` (list_forms) failed in two runs of the whole root
  package and passes alone: the number of questions to the main database varies from call to call.
- No test notices: syncing to the disk, a `-wal` beside a lost file, the check of the made file's log.
