# Operations

## Managing users

From the admin UI: **Users** to add or remove people, **Account** to change your
own password. Changing a password signs out every session on every device,
including the current one.

Passwords are bcrypt at cost 12, 12 characters to 72 bytes, enforced in the store so
it applies to every path that sets one.

From the command line — useful when you are locked out:

```bash
# List users
docker compose exec dsforms ./formward user list

# Add a user
docker compose exec dsforms ./formward user add alice secretpassword

# Reset a password
docker compose exec dsforms ./formward user set-password admin a-new-passphrase

# Delete a user
docker compose exec dsforms ./formward user delete alice
```

The seeded `admin` / `admin` account is written directly rather than through the
normal path, which is why it is shorter than the minimum and why the first run
warns you to change it.

## Stopping and restarting

On SIGTERM or Ctrl-C the server takes no new visitor, finishes the requests,
emails and webhooks under way, and ends within 8 seconds, inside the 10 that
Docker waits; a second signal ends it at once. On a very busy computer those 10
may cut a stop short, so give it more (`stop_grace_period: 20s`, as
`docker-compose.yml` does, or `docker stop -t 20`). What it could not finish is
counted in one log line (`stopped before these were done: 2 emails, 1 webhook`):
a message's email or webhook named there is not sent again, and a waitlist email
goes on after the next start. A waitlist email that was with the mail server
when the program ended, however it ended, is not sent again: the page lists it as
one that may have arrived.

## The daily summary

With `DIGEST_TO` set, an email with the messages that wait in the quarantine goes
out every day at 8:00 in the server's time zone. A container uses UTC; for another
one, set `TZ`, for example `TZ=Europe/Berlin`. The log says at the start which
one is used. On a day when nothing waits, or when the server is off at 8:00,
there is no email. The next one has all that still waits.

## Where your data is

Inside the container the data file is in `/data`. With our `docker-compose.yml`
that is the `data` folder beside the compose file on your computer. With the
`docker run` command of the README it is a Docker volume;
`docker volume inspect` shows where that is.

To choose another data file, set `DB_PATH` in `.env`, with the path as the
container sees it, for example `DB_PATH=/data/formward.db`, then run
`docker compose up -d`.

Stop the service before you move, rename or replace the data file, or a file
beside it. A running server keeps the file open that it started with: it would go
on in the one you moved away, and what it stores there is missing in the new one.

## Backups

From the admin UI: **Backups** downloads a full snapshot, or restores from one.

From the command line:

```bash
# Set BACKUP_LOCAL_DIR in .env first
docker compose exec dsforms ./formward backup create
```

The snapshot is a standard SQLite file taken with `VACUUM INTO`, so it is safe
to take while the server is running and it is compacted — expect it to be
smaller than the figure the Backups page reports, which is the on-disk footprint
including the write-ahead log.

Other accounts of the same machine can read the files that `backup create`
writes. To keep them private, run the command with `umask 077`, or close the
folder with `chmod 700`. A script that copies the files from another account
stops working then.

```bash
docker compose exec dsforms sh -c 'umask 077 && ./formward backup create'
```

You can open it with any SQLite client, or drop it in as a direct replacement
for the live database. Stop the server, then move the old database **and its
`-wal` and `-shm` files** aside before putting the new one in place: SQLite
replays a leftover `-wal` over whatever file it finds, which would write the old
database's last transactions into your replacement. Move rather than delete —
that `-wal` may hold writes the old database never checkpointed: a stop writes
them into the file, but a server that was killed, or stopped in the middle of a
long write, leaves them there.

Move all three into a directory together, keeping their names. SQLite finds a
log only at `<database>-wal`, so renaming them apart — `formward.db.old` beside
`formward.db-wal.old` — detaches the log and the writes in it stop being visible.
They are still in the file: name it for the database it belongs to, here
`formward.db.old-wal`, and it is found again, as long as nothing has opened that
database for writing in the meantime. Not `formward.db-wal` — that name now
belongs to the database you restored, and SQLite would replay these frames over
it.
An install made before the rename has `dsforms.db`, and the same holds for it.

Restoring through the Backups page is the safer route and does none of this by
hand: the server goes on running, and what is not finished changes nothing. A
restore that works on the wrong snapshot cannot be undone, though. Take your own
copy first.

**API tokens, login sessions and OAuth connections are not in a snapshot.**
They are cleared from
the copy, and the copy is rewritten so the hashes are gone from the file rather
than merely unlinked. Two reasons: a backup gets copied to laptops and object
stores and had no business carrying credential material, and — the sharper one —
restoring a snapshot used to undo revocation. A token you revoked, a session you
logged out of, a session cascaded away with a deleted user: all of them came
back and worked again.

They are stripped on the way in as well as on the way out, so restoring through
the Backups page cleans a snapshot taken by an older build, or a raw copy of a
database file, before anything is replaced.

**Whether a file is cleaned depends on how it gets there.** The stripping lives
in export and restore; starting the server on a database file does not clean it.
A snapshot from the Backups page was stripped when it was made, so copying it
into place is fine on this count — but a file you copied yourself from a live
database, or one from a build before any of this existed, still carries its
tokens and sessions, and putting it at `DB_PATH` by hand makes them work again.
Restore that kind of file through the Backups page instead, which strips it on
the way in. The upload is capped at 100MB and must be a SQLite database rather
than an archive — there is no decompression on that path.

One thing to know about where such a file came from: **`cp` is not a way to copy
a running SQLite database.** It takes the main file without the `-wal` beside
it, so what you get is whatever the last checkpoint left: internally consistent,
opening cleanly, passing the integrity check, and missing every write since.
That is the dangerous outcome, because nothing downstream can tell. The read is
not atomic either, so the copy can come out torn instead — usually the louder
failure, since a torn file tends to refuse to open or fail the integrity check,
though one torn mid-checkpoint can be structurally valid and pass. Use the
Backups page, `formward backup create`, or `VACUUM INTO` against the live
database itself.

**A snapshot is still sensitive.** Nothing but the API tokens, the login
sessions and the OAuth connections is stripped, so the file holds every submission, every waitlist entry with its email and IP,
every user's bcrypt password hash, and every form's webhook URL — which is
itself a credential for the Slack or Discord channel it posts to. Treat a
snapshot as you would the live database, not as something safe to pass around.

**And a restore is a whole-database replacement.** Everything the stripping does
not remove comes back as the snapshot had it: an account you deleted since
returns with its password hash, and a password you changed reverts to the old
one. Clearing tokens, sessions and connections keeps only those out; it does not
make a restore safe to run without looking at what the snapshot predates.

The cost is the other side of that. **After restoring, your API tokens are gone
and everyone is signed out, including you.** MCP clients stop working until you
mint new tokens, and clients connected through OAuth sign in and are approved
again. That is deliberate: a client or a person visibly stopping is a
better failure than a revoked credential quietly working again — and the
operator performing a restore was always signed out by it anyway, since their
own session postdates the snapshot.

**An email to a waitlist that was still going out when the snapshot was made
does not go on after a restore.** The snapshot can't know who got it since, and
sending the rest would reach some people twice. Everyone it had not reached by
then is on the email's page, marked as not sent, with that reason. Whoever
should still get it needs a new email. This too is done by the Backups page: a
file put at `DB_PATH` by hand is used as it is, and an email that waits in it
goes out at the start.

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

## What happens if a restore fails

Your data stays as it was. A restore copies the backup into the running database
in one step, which happens whole or not at all, also when the server is stopped
or the power fails in the middle of it.

- The uploaded file is checked and made ready before that. A file that is not a
  valid Formward database is refused: *"That file was rejected. Your database is
  unchanged."*
- What acts by itself in the uploaded file, its triggers and views, is taken out
  first, and Formward makes its own again.
- A restore can also be refused because of this instance: another write that does
  not end, or a disk with no room. For a short time a restore needs room for
  several copies of the backup. The message then says that it is not because of
  the file, because the obvious next step otherwise is to re-export and re-upload
  the one thing that was already fine. The server log names the obstacle.
  Where a failure could be either — the disk filling up while the upload is
  being read or cleaned, say — Formward goes by the reason SQLite gives. When
  that reason does not say, it reports the file as rejected rather than guess:
  so if re-uploading fails the same way, the server log is the place to look.
- Whoever sends a message meanwhile waits a moment, and it is stored in the
  restored data. If it takes too long, they are told that it is busy, and that
  nothing was stored. What was stored before the restore is replaced, like all
  other data.

## If a restore of an older version was interrupted

Up to version 1.3.0 a restore moved the data file aside, with what SQLite keeps
beside it (`-journal`, `-wal` and `-shm`), to names with `.rollback` in them. If it
was interrupted, your messages may be in those files. A restore today does not
touch them, and a restart is safe: if something is missing, the start stops and
says what to do.

The server and every command refuse to start where opening the data file would
leave messages behind: the data file is missing while its `.rollback` copy, a
log or a journal is there, or a `.rollback-wal` or `.rollback-journal` is still
there beside a data file that is back. The message names every file. To do what
it says:

- *Move `FILE.rollback` back to `FILE`* (and each file it names with it, to the
  name it gives). *Leave `FILE-wal` where it is* when it says so.
- *Put `FILE` back* from wherever you have it, *or move* the log or journal *to
  another folder* if you do not need what is in it.
- A log or journal that is still set aside beside a data file: *if you moved
  `FILE.rollback` back to `FILE`, move `FILE.rollback-wal` to `FILE-wal`. If not,
  move `FILE.rollback-wal` to another folder.*

**The data file behind a link.** To move it to another disk and leave a link in
its place, stop the app and move the file *and its `-wal`* (and `-journal`, when
there is one): SQLite reads them beside the file the link leads to, not beside
the link. A `LINK-wal` that was left behind stops the start, or is warned of,
with what to do.

Never copy a log or journal beside a data file it does not belong to: SQLite
plays it into whatever file has the name.
