# fix-end: build

- R1: `Store.CopyFrom` ends, in the file it copies, the emails that are under way
  (`endWaitingEmails`), after `Usable` and before the one write. It is there and not a
  method of its own, so that no caller copies in a file that still sends.
  `MarkDeliveryFailed` changes only a delivery that waits or is under way.
- R2, R3, R9: `internal/webhook/chat.go`. Limits are named numbers with their pages:
  docs.slack.dev and docs.discord.com, read 2026-12-22. `webhook` now imports `sender`
  for the cut between letters (`Excerpt`) and `MoreFields`, which the email uses too.
- R4: `MarkRead`, `MarkUnread` say `ErrNotFound`; the tools answer "no submission with id".
- R5, R7, R8: done.
- `chat.go` calls `sortedKeys` of `webhook.go`: join with phase-1/fix-shared accordingly.
