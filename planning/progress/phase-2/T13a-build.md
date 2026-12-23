# T13, first half: the build

The nightly round, letting in after more room, and emails to waitlists of organizations
nobody opened. The contract and the tests are in T13a-tests.md.

## Where it is

- `internal/hosted/background.go`: the round, the look at changes, the senders, the queue.
- `internal/handler/owed.go`: what a given-back or let-in message is still owed, and what
  became of each try. The hand restore and the round both go through it.
- `internal/store/owed.go`: what is owed, and the claim that keeps two from sending it.
- `internal/service/background.go` and triggers in `schema.go`: `rounds`, `to_look_at`,
  `mail_due`.

## What was decided in the build

- A mail server that may have taken an email counts as done, is never sent again, and is
  "unsure" in the night's line. A webhook or chat notice that fails is tried again.
- At most half of the databases that may be open are open for their emails at one moment.
- A note of an email stays while a call of `Queue` for that organization is under way.

## For T9 and T14

- `SettleLeavers` and the emails about a limit are each one `ofservice.Nightly{Name, Do}`,
  given in `BackgroundOptions.Nightly` where `newDoor` (hosted.go) calls `NewBackground`.
- `Do` runs once a night for one organization, after letting in and deleting. An error or a
  panic of it is logged with the name and stops nothing of any other organization.

## For the second half of T13 (backup)

- The main database has three more tables: `rounds`, `to_look_at`, `mail_due`.
- An organization's database has new columns: `submissions.chat_notice`, `send_tries`,
  `sending_until`, and `waitlist_entries.confirm_owed`, `send_tries`, `sending_until`.
- A restored copy still holds what was owed when it was taken, and the round would send it.
  A restore has to settle it; `endWaitingEmails` (store/broadcasts.go) does so for the
  emails to waitlists alone.
