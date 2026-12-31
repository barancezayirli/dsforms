# Organizations and plans: technical design

Status: Approved (owner, 2026-12-22)
Phase: 2 · Boards: `design/batch-2/` (`auth.*`, `org.*` without export, delete and suspended, `plan.usage`, `limit.*`, `email.account` verify, reset, invite, near, over), `design/batch-4/` (`settings.account.hosted` without delete, `settings.approve.org`, `settings.tokens.plan`) · Code map: auditor at 8efc910, 2026-12-22
The owner approved every choice below on 2026-12-22, the ones marked (default) included.

## 1. What changes, in one paragraph

A hosted service is many self-hosted installs in one program. Each organization has a database of its own, with the tables an install has today, and runs the same pages, agent tools and background work on it. In front of them stands one **main database**: accounts, organizations, members, invites, tokens, plans, the month's counts, and which form belongs to whom. It never holds a message. A front door reads who is asking and for which organization, and hands the request on. A self-hosted install has no front door and no main database, and stays one file as today.

## 2. Data model

**The main database** (`service.db`, hosted only, owned by `internal/service`):

| Table | Holds |
|---|---|
| `users`, `sessions`, `api_tokens`, `oauth_*` | as today, moved here from an install's database: the email is the user name; a token and a grant also name their organization |
| `email_links` | a verify, reset or change-of-email link: the hash, whom, what for, until when, used or not |
| `terms_accepted` | who, which version, when |
| `organizations` | id, name, plan, made when and by whom |
| `members` | organization, user, role (`owner`, `admin`, `member`), since when |
| `invites` | organization, email, role, by whom, hash of the link, until when |
| `addresses` | a form's or waitlist's id → its organization. Kept when the form is deleted, so that a visitor gets the right page |
| `plans` | id, name, the limits and features as settings, the default for new organizations |
| `exceptions` | an organization's own limits and features beside its plan, why, until when |
| `leavers`, `former_emails` | whose address an organization's forms may still write to after they left or changed it, until that is looked at |
| `notice_addresses` | an address outside of the organization that its forms write to: organization, email, hash of the link, until when, when it said yes |
| `rounds`, `to_look_at`, `mail_due` | when the last whole nightly round was; whose plan was changed and not yet looked at; who has emails to a waitlist to send, and from when |
| `usage` | organization, month (UTC), accepted, held: copied from the organization's own tally |
| `limit_emails` | which owner was told of which limit: organization, month (UTC), near or over, the limit in force, the owner; until when a sending is claimed, how many failed, whether it is settled, and whether it was sent (or may have arrived): only a number that was settled without a send can be noted again |

**An organization's database** (`orgs/<id>.db`): the tables of an install without the ones above. New for every install, self-hosted too: `submissions.waits_until` and `waitlist_entries.waits_until`; `submissions.held_until`, how long a held one is kept, set when it is held; `submissions.unread_text`, set when a held one came above the allowance; and `tally`, the month's accepted and held; what a notice or a confirmation still owes, `submissions.chat_notice`, `chat_tries`, `chat_until`, `send_tries`, `sending_until` and `waitlist_entries.confirm_owed`, `send_tries`, `sending_until`; `forms.came_in` and `waitlists.came_in`, how many came in after more room and who was told of it (with T12); and one index each of what waits. An install's database gains these columns, the empty table and the two indexes, and nothing else. It fills only three of them: `chat_notice`, so that a chat is told of a message once, and `chat_until` and `sending_until` while a notice is on its way.

A write to two files can't be one step. So: an address is written before its form; an organization's tally is written in the same step as the message, and copied to the main database right after; a nightly round copies what a crash left (§4, E4).

## 3. Modules

| Package | What it adds or changes |
|---|---|
| `internal/dbconn` (new, from `store` by moving) | opening a database, its queue of writers, the copy a restore makes |
| `internal/access` (new, from `store` by moving) | users, passwords, sessions, tokens, OAuth grants. `store.Store` keeps them in an install's file; `service.Main` in the main database. One code for both |
| `internal/plan` (new leaf) | `Plan{Name, Forms, Users, Messages, HeldDays int; Notices, WaitlistMail, Agents bool}`, `Effective(plan, exception)`, `Usage`, and the answers: may this be made, does this message wait, is a limit near. No database |
| `internal/service` (new) | the main database and every statement on it |
| `internal/orgs` (new) | opens an organization's database when it is asked for, keeps it while it is used, closes it when it has been idle; `Use(ctx, id, func(*Org) error)`, `Each(ctx, func(*Org) error)` |
| `internal/hosted` (new) | the pages only the service has: accounts, organizations, members, plan and usage, waiting messages |
| `internal/handler` | `Base.Root`, what stands before `/admin` in every link; `Limits`, an interface it declares: self-hosted gets `NoLimits`. `Base.Can(action)` asks the role; self-hosted: always yes |
| `internal/store` | reads leave out what waits; `Waiting`, `ReleaseWaiting`, `DropWaiting`; the days a held message is kept are given to it |
| `internal/mcpserver` | a tool asks the role and the plan as a page does; a waiting text is hidden from it |
| `internal/webhook` | `Guard`, on hosted: refuses an address of a private, loopback, link-local or metadata network after the name was looked up, at the moment of connecting, for each redirect; also the service's own address; uses no proxy; one general sentence as the reason |
| `internal/broadcaster` | one for each open organization with something to send; the main database notes who has, so a restart opens only those |
| `internal/cli` | `plan list`, `plan set`, `org list`, `org plan`, `org extra`; `backup create` copies the main database and every organization's; `org restore` puts one organization back from such a copy, with the service stopped or running |
| `main.go`, `hosted.go` (new) | `HOSTED_DIR` set: the front door and `routes()` once for each open organization. Not set: as today |

**The way in**

| Request | How the organization is found |
|---|---|
| `POST /f/{id}`, `/w/{id}` | `addresses` |
| `/o/{org}/admin/…` | from the address, and only for its members; for anybody else the page is not there |
| `/admin/…` (old links) | on to the organization used last |
| `/mcp` | the token |
| OAuth | the person picks one on the consent page |
| a link in an email | carries `/o/{org}` |

The organization is in the address, never remembered beside it: two tabs can show two organizations, and "Empty quarantine" can't hit the wrong one.

**Rules of `AGENTS.md` that change (decision records 0004 to 0006):** every SQL statement lives in `store`, `access` or `service`; the list of packages and what each imports; hosted-only pages live in `internal/hosted`, and nothing of an install imports it.

## 4. Behaviour at the edges

| | Case | What happens |
|---|---|---|
| E1 | A record's id of another organization, on any page or tool | not found, the same as an id that never was. What can be pressed twice answers the second press as that button always has: removing a member, taking an invite back and leaving say that it is done; letting in or deleting a held message, and deleting a rule, lead on and say that it is no longer there; deleting anything else is not found. An id of another organization gets exactly the answer of one that never was: nothing changes and nothing is told (lead, 2026-12-24, from the walkthrough) |
| E2 | A session, token or invite whose person was removed a moment ago | refused at the next request; roles are read each time, never kept |
| E3 | An organization's database can't be opened | only that one answers "Something went wrong"; a visitor's message gets a 503 and is not told "ok" |
| E4 | The program dies between saving and copying the count | the message and its organization's tally are there, written in one step; the next message or the nightly round copies the tally. It only goes up within a month |
| E5 | Two messages arrive for the last free place of the month | one is accepted, one waits: decided one after another for each organization |
| E6 | The first message over the limit | kept, the owners are told once for this limit (once more after a bigger one is reached), the visitor is thanked as always |
| E7 | A message that waits | counted on the page of the form, never its text: not in the inbox, search, export, an agent's answer, an email or a chat notice |
| E8 | A held message above the allowance for spam | in the quarantine with its score and the kinds of reasons; its text, its fields and the words that matched are hidden. Decided when it comes: deleting others opens none. "Not spam" makes it a waiting one when the month is full |
| E9 | The plan gets bigger, or an exception is given | the oldest waiting ones go to the inbox up to the new limit, and what was not sent is sent |
| E10 | The plan gets smaller than what is in use | nothing is deleted or switched off; nothing new can be made until it fits. Fewer days for held messages count for the ones held from then on |
| E11 | A waiting message is a month old | deleted by the nightly round; the owners were told on the first day and see it on the page seven days before |
| E12 | Many organizations | a database is opened when needed (about 1 ms measured, also with 20,000 messages) and closed after 10 minutes unused (default); at most 500 open at once, 2 connections each (default), and one with work under way is never closed. When all 500 are in use a visitor's is opened all the same, up to 1,000; past that they wait five seconds and are asked to try again. The round and the emails have 13 places of their own beside these, one for each thing they can do at once, and take one only where there is no place among the 500; a list of emails is sent only from a usual place or from one of the 13. With 500 open: under 3,500 open files and under 600 MB (500 until phase 6: an organization has 79 tables, indexes and triggers by then instead of 42, whose description each connection keeps, so one open database takes about 280 kB instead of 210); with 1,000: under 6,000 and under 1,000 MB (800 until phase 6, for the same reason: measured then up to 485 and 785 MB. Measured in phase 2 with 3,000 organizations: 390 and 540 MB; the test of T15 holds the program to it). Tallies, last uses and last organizations that a write as a whole could not write go with the next one, and are tried once more at a stop. What somebody sends is read before its organization is opened, so that whoever sends slowly keeps none of these places, and one place has at most 20 unfinished posts of visitors (the next is asked to try again). What is kept of it meanwhile is bounded, to 64 MB of what visitors send and at most 20 requests of the members and agents of one organization; beyond that it is read with its organization open, for 10 seconds in all, and nobody is refused for the bound. Once it is read, it is dealt with even where its sender has gone |
| E13 | The program is stopped | as today, for all open organizations together, in the same 20 seconds |
| E15 | The main database can't be read | a visitor gets a 503, never "ok"; nobody comes in by a rule that could not be read. Missing beside organizations' databases: the service does not start |
| E16 | Limits on the whole service (app registrations, tokens just made, addresses that send too fast) | each is for one organization, one person or one place. App registrations have a number for the whole service beside it: when it is full, room is taken from the place that has the most. An organization sends at most 10 test messages a minute to its chat addresses, and one address gets at most 10 confirmations of sign-ups a day from all organizations together, at most 3 of them from one organization (the sign-up is kept all the same; a confirmation that surely was not sent is not counted) |
| E17 | A form's emails go to an address of nobody in the organization | none is sent until somebody says yes at the link (7 days, once, newest only). What comes meanwhile is only in the inbox, and is not sent later. The yes is for the address in this organization, whatever form names it; it ends when that person leaves the organization. Asked in one place, where every email about a message passes on hosted (`hosted`, beside the plan's emails); when it can't be read, the email is owed and tried again. The links count with the other emails that one address can be sent by strangers |
| E14 | An older organization database is opened by a newer program | brought up to date then; the nightly round reaches the ones nobody opened. One that fails is named in the log and stops no other |

## 5. Risks

| Risk | How we know | Then |
|---|---|---|
| One customer sees another's data | a test walks every route and every tool with the session of one organization and the ids of another, made from the route table, so a new route is in it by itself | the phase does not end |
| Self-hosted changes by accident | phase 1's upgrade test and all browser tests run unchanged against a self-hosted build | the task is not done |
| A database left open too long or closed too early | a test with 3,000 organizations and random requests: memory, open files, and no answer lost | the limits of E12 change |
| Moving code out of `store` breaks something | by moving only, no name lost, compared piece by piece as in phase 1's T4 | – |

## 6. Decisions

| Decision | Choice | Who |
|---|---|---|
| Where data lives | one database for each organization, one main database | (owner, 2026-12-22) "yes, one database per org" |
| Where counts live | the main database | (owner, 2026-12-22) "tracking the counts under the main db" |
| Measuring first | no; one test with thousands of organizations | (owner, 2026-12-22) |
| Which organization a page shows | in the address | (default) |
| Sessions, tokens | one code in `access`, for both kinds | (default) |
| Turning it on | `HOSTED_DIR`; without it nothing of this exists | (default) |
