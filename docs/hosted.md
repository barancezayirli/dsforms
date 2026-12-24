# The hosted mode

## Organizations: copying the service and putting one back

With `HOSTED_DIR` set, the data is one main database and one for each
organization. There is no Backups page: the two commands below do it, with
`BACKUP_LOCAL_DIR` set.

```bash
formward backup create
formward org restore <organization> <folder or file>
```

`backup create` makes a folder `formward-backup-<date>-<time>` with `service.db`
and `orgs/<organization>.db`, as the service's own folder has them. It runs beside
the running service. The folder has that name only when all of it is on the disk.
It is called `not-whole-…` instead, the command ends with an error and the folder
stays until you remove it, when an organization's database can't be read (the
others are copied, and each that failed is named with its reason) or a restore of
an organization was cut off (the command names it: run that restore again first).
An organization made while the copy ran may be missing, and the command names it.
Only the account that ran the command can read the copy. No session, token,
connected app, invite or link from an email is in it, but it does hold every
submission, sign-up and password hash: treat it as the live data.

### Putting one organization back

`org restore` puts one organization back from such a folder, or from its file
alone. `formward org list` shows the ids. The service can be running.

- **From the copy:** forms, messages, waitlists, filter rules and settings.
- **As they are now:** members, invites, plan, the counts of the months, tokens,
  connected apps, and every other organization.
- A form made since the copy is gone. A form that was deleted since is back, at
  its old address. If that address belongs to another organization by now, the
  form comes back without one: the command names it, and its page says so.
- Nothing that waited to be sent in the copy is sent: no email, webhook or chat
  notice. Nobody who has left the organization is written to.
- A large organization takes minutes. Its visitors are asked to come again
  meanwhile, and whoever reads it sees what was there before. Nobody else waits.
- What was there before is copied into `BACKUP_LOCAL_DIR` first, and the command
  says where. The same command with that file takes the restore back. When that
  copy can't be made, nothing is replaced.
- A copy made by a newer version is refused. One made by an older version is
  brought up to date first; the file you give is only read. A copy with a value
  that does not fit its column is refused as damaged.

**If the command is stopped or fails**, run it again. It says which of three
things happened:

- *Nothing was changed.* The new run makes the restore.
- *The copy is in place* and what follows it is not done. The new run does the
  rest and stops there: it does not put the copy back a second time, so that what
  came in between stays. Run it once more if you do want that.
- *It is not known* whether the copy is in place, because the database can't be
  read. Run it again when it can.

**If the database file of an organization is gone**, run the same command: it
makes the whole database beside its place, then puts it there. Until then that
organization's visitors are asked to come again. The counts of the months come
from the main database. If the file went while the service ran, stop the service
first: it may still write into the file that is gone. A log left at that place
(`-wal` or `-journal`) stops the command: move it, and `-shm`, to another folder
and keep them.

**If the file is damaged** and the command can't copy what is there, stop the
service, move that file and what is beside it (`-wal`, `-shm`) to another folder,
and run the restore again.

What a killed command left, each a file with every message in it, is removed by
the next `backup create` or restore: in `HOSTED_DIR` and `BACKUP_LOCAL_DIR` an
hour later, in the computer's temporary folder, which other programs share, a day
later.

### Putting the whole service back

From a folder that `backup create` made:

1. Stop the service.
2. Move everything that is in `HOSTED_DIR` to another folder, the `-wal` and
   `-shm` files with it. Delete nothing until the service works again.
3. Copy `service.db` and the folder `orgs` of the copy into `HOSTED_DIR`. They
   must belong to the account that runs the service.
4. Start the service.

Everyone signs in again, agents and connected apps are connected again, and
invites and links in emails that are still out no longer work. What was still to
be sent when the copy was made is sent at the start, so it may arrive twice. A
`not-whole-…` folder lacks the organizations it named: put each back afterwards
with `org restore` from another copy.
