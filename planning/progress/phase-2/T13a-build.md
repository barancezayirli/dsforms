# T13, first half: the build

The nightly round, letting in after more room, and emails to waitlists of organizations
nobody opened. The contract and the tests are in T13a-tests.md.

## Where it is

- `internal/handler/owed.go`: `Telling`, the one way a given-back or let-in message is told
  of, for a click, the look and the round. It claims one way of one message right before
  handing it over; the claim alone decides whether that way is still owed.
- `internal/store/owed.go`: what is owed, the claims (ten minutes), and the tries of each way.
- `internal/store/waiting_next.go`: who goes in next, read through two indexes.
- `internal/hosted/background.go`: the round, the look at changes, telling, the senders.
- `internal/service/background.go` and triggers in `schema.go`: `rounds`, `to_look_at`,
  `mail_due`.
- `internal/orgs`: how many databases are open (`Use`, `UseBehind`, `Limits.Most`).

## What holds

- A mail server that may have taken an email counts as done and is "unsure" in the night's
  line. A send a stop cut off gives its claim back and counts no try. A webhook or chat
  notice that fails is tried again.
- Letting in waits for no notice. Telling takes turns between organizations.
- A round deletes when the one before it is between 12 hours and 8 days back, or there was
  none; otherwise its line says "nothing deleted".
- Other clean-ups of the hosted service by the clock are listed in T13a-tests.md. None
  takes away anything a visitor or a member typed, so none is changed.
- No change for a hosted service of an earlier version: none has run. No change for an older
  program beside a newer database: it leaves no note, and the night finds what it left.
- An install claims a way while it sends it and gives the claim back; it counts no tries.

## Lines no test notices

- Waking a sender, `freed`, and `lookAgain` in `orgs`: a delay of a minute at most.
- Which of two failures of one organization's telling is logged: one line either way.
- The look that is already telling an organization is not begun again: the claims keep two
  from sending one, so this only saves the second its work.
- The call of `fewFiles` in `serveHosted`: it needs a computer with a low limit.

## What the service's log has (T14 keeps to it)

- No words of a panic: `underway.Work.HideWords`, set once in `newDoor`; a part of the work
  logs as its whole does.
- No email address: a line names a message, sign-up, delivery, invite or account by its id.
  Another server's answer goes through `Work.Cleaned` (`sender.WithoutAddresses`).
- An email of an account is sent by `Accounts.mail` with whom to name as its last argument.
  `TestEveryLineThatCanHoldAnAddressIsKnown` lists each function that may write such a line.

## For T9 and T14

- `SettleLeavers` is wired: the `ofservice.Nightly` named "who left", given where `newDoor`
  (hosted.go) calls `NewBackground`. It still runs at once after a removal or a leave.
- The emails about a limit are to be one more `ofservice.Nightly{Name, Do}` there.
- `Do` runs once a night for one organization, after letting in and deleting. An error or a
  panic of it is logged with the name and stops no other task and no other organization.
- What opens an organization with nobody waiting for it uses `orgs.UseBehind`.

## For the second half of T13 (backup)

- The main database has three more tables: `rounds`, `to_look_at`, `mail_due`.
- An organization's database has new columns: `submissions.chat_notice`, `send_tries`,
  `sending_until`, `chat_tries`, `chat_until`, and `waitlist_entries.confirm_owed`,
  `send_tries`, `sending_until`; and the indexes `idx_submissions_waiting` and
  `idx_waitlist_entries_waiting`.
- A restored copy still holds what was owed when it was taken, and the round would send it.
  A restore has to settle it and clear the claims; `endWaitingEmails` (store/broadcasts.go)
  does so for the emails to waitlists alone.
