# The hosted mode

One program serves many organizations, each with a database of its own. Whoever runs
Formward for themselves needs none of this.

## Settings

`HOSTED_DIR` turns the mode on. It is the folder that holds every database, and it
takes the place of `DB_PATH`, which must not be set beside it. The program does not
start until all of these are set, and it names everything that is missing at once:

| Setting | What it is |
|---|---|
| `HOSTED_DIR` | The folder for the main database and one for each organization. Make it first (`mkdir -m 700`): a path that is not there is refused, so that a disk that isn't mounted never starts an empty service |
| `SECRET_KEY` | Signs what a browser is given back: `openssl rand -hex 32` |
| `BASE_URL` | The address people reach the service at, with `https://` |
| `SMTP_HOST`, `SMTP_FROM` | The mail server and the sender: nobody can sign up without email. `SMTP_PORT`, `SMTP_USER` and `SMTP_PASS` as for an install |
| `TERMS_URL`, `PRIVACY_URL` | The two pages somebody accepts at sign-up |
| `TERMS_VERSION` | Which version of both that is, such as `2027-01`. It is kept with each account |
| `CONTACT_EMAIL` | Where an owner writes who needs more than their plan has. The email to an old address, after an account got a new one, names it too |
| `OWN_ADDRESSES` | The service's own public addresses and ranges, separated by commas. No webhook or chat notice goes there, nor to any private or local network |

The other settings of an install hold too, but for `DIGEST_TO`, which is left out: it
would send what every organization holds to one address. Agents need `MCP_ENABLED=true`, and a
`BASE_URL` with `https://`.

Payments through Stripe take two more, both or neither. Without them the service runs
as before, with plans set by command.

| Setting | What it is |
|---|---|
| `STRIPE_KEY` | Stripe's secret or restricted key: it starts with `sk_` or `rk_`, then `test_` or `live_` |
| `STRIPE_WEBHOOK_SECRET` | The secret Stripe signs its news with: it starts with `whsec_` |

With only one of them, a value that isn't such a key or secret, or a blank anywhere in
one, the service does not start. It names the setting and never the value. Nothing is
sold yet: the pages for choosing and paying are still to come.

## The first start

New organizations get the plan that is marked as the first one. Until there is one, the
sign-up page says that the service isn't open for new accounts yet, and it opens with
the plan, without a restart. The numbers here are made up:

```bash
formward plan set start name=Start forms=5 users=3 messages=500 held-days=14 \
  emails=200 agents=yes first=yes
```

Run every command with the same settings as the service, inside the container for
example. The service can be running: a plan holds from the next request on.

## Plans and exceptions

```bash
formward plan list
formward plan set <plan> <setting=value>...
formward org list
formward org plan <organization> <plan>
formward org exception <organization> <setting=value>... until=<last day> why=<reason>
formward org exception <organization> none
```

| Setting | What it allows |
|---|---|
| `forms`, `users` | How many forms, and how many people with the invites that wait |
| `messages` | How many messages and waitlist sign-ups in a month. Held ones don't count, and as many of them can be read |
| `held-days` | How long a held message is kept |
| `emails` | How many emails go out in a month, about new messages and to the people on a waitlist, each to one address |
| `agents` | Access tokens and connected apps (yes or no) |

- `plan set` changes only what it names. A new plan needs every setting but `first`.
- It says how many organizations are over the plan now. Nothing of theirs is deleted:
  what is there keeps working, and they can't add more.
- What comes over the month's number is kept for a month and comes in when there is
  more room.
- `org exception` gives one organization more, or less, up to and including a last
  day, in place of what its plan has. Its reason stands in `org list`.

## Emails of a month

A plan's `emails` is how many go out in one calendar month (UTC): the emails about new
messages, the confirmations of sign-ups and each email to a waitlist. The emails the
service sends for itself (sign-up, password, invite, limits, the link that asks an
address for its yes) are not counted.

- With all of them used, new messages and sign-ups still arrive, and no email is sent
  about them, also not later. Chat and webhook notices go on.
- An email to a waitlist stops at the last one and goes on by itself in the next month,
  or as soon as there are more.
- The owners are written to when four fifths are used and when all are.
- One that was surely not handed to the mail server is not counted.
- A plan with `emails=0` sends none, and asks no address for its yes.

A database from before gets 1,000 for each plan that had either of the two kinds of
email, and 0 for one that had neither. Set your own number with `plan set`.

## Everything of an organization as one file

An owner can prepare it under Organization, Data: a zip of files that a spreadsheet
opens, with the forms, messages, held messages, waitlists, sign-ups, filter rules,
members and what was sent to waitlists. Of what waits, and of held messages over the
plan, it has the numbers alone. Webhook addresses, passwords, tokens and connected apps
are not in it.

- It is made behind the page, two at a time in the whole service. Whoever asked gets an
  email, and only an owner can download it.
- It is there for seven days after the day it was made, in UTC.
- The files are in `HOSTED_DIR/exports/`, for the account that runs the service alone.
  No copy of the service has them: after a restore an owner prepares a new one.
- A file needs as much free room as the organization's database takes, and 100 MB
  beside it. With less the page says that it stopped.

## Deleting an account

Somebody deletes their own account on the page of their account, or on "Name your
organization" when they are in none, with their password. The only owner of an
organization has to make somebody else an owner first.

- They leave every organization: their sign-ins, access tokens, connected apps, links
  and the invites they sent end at once. The last account of the service can go too.
- No message goes to their address from that moment. It is taken off the forms right
  after, and at night where that failed.
- The address can sign up again, as one that never had an account. An invite that
  somebody else sent to it stays.
- A copy of the service that was made before still has the account. Whoever puts the
  whole service back from one brings it back with its password, memberships and
  roles, and it has to be deleted again.
- An export that was prepared before names them among the members until it goes,
  seven days after the day it was made at the latest.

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
- An address on a form of the copy is taken off where it is neither a member's,
  now or before, nor one from outside that was asked for its yes. So the address
  of an account that was deleted since does not come back. The command says for
  how many forms.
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
