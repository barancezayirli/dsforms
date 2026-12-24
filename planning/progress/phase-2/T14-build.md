# T14 · build

Commits: 6394af90 (table, owe writes), 46e9cd59 (emails of a limit, the one place, names), 5b923c0e (pages) and one of white space after it. Brief's five steps are in three: they share code.

Gate: stops at test-check (the `Test change:` lines); self-test, fmt, lint, test-changed (0) and e2e-changed (815 passed) ran by hand. T2-same 4bc36a6: 0.

## What is where

- `limit_emails` and its writes: `internal/service/limit_emails.go`. The look and the sending: `internal/hosted/limit_mail.go` (`noteLimits` notes, `tellLimit` claims, reads anew, sends). The night has it as a `Nightly` added in `NewBackground`.
- The one place: `internal/hosted/plan_mail.go` (`mayMail`); the sender of waitlists asks it as `Worker.May`. It answers `handler.ErrLeftOut` or `handler.ErrHeldBack`; `handler.Answered` (owed.go) is what notes any answer, for a message, a confirmation and a limit's email.
- Names: `letter.NameInASentence`, `hosted.quoted`. Boxes: `internal/handler/limits_mail.go`.

## Decisions

- A new message or sign-up whose plan can't be read at the send is made owed by a second write (`OweEmail`, `OweConfirmation`). A crash between storing and that write loses the email. It is the window every new message has today (stored as told, sent from memory): closing it means storing each new hosted message as owed and claimed, which changes retries for all of them. Not done: the lead's choice.
- `inTurn` still stops while the plan can't be read (an older test holds that nothing of the next message goes then). A new message's chat goes at once all the same.
- A month that has ended is noted only if nothing of it was noted at all: else a changed plan would tell it again.
- Of an earlier month, a changed number that is still used up does not stop a retry.
- A refused post on the page to write shows the box and keeps the form with what was typed, button included: it works once emails are back.
- A sender that may not send gives up its place at once, and `SendMail` does not open such an organization.

## Not done

- Nothing new pinned by tests of mine; the lists of methods asked in trouble got the new ones.
- Not by hand: 3,000 organizations in one night.
