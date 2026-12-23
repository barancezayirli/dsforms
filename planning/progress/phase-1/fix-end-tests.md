# fix-end · tests stage
Commit: the one with `Tests: phase-1/fix-end`. All were green together on a rough build in a throwaway copy, and its breaks turned them red.

| Item | Test | Now |
|---|---|---|
| R1 | internal/backup/waiting_test.go: each state an email can have in the file; the data file of 1.3.0; a refused restore | red; the last green |
| R1 | restored_email_test.go: the real worker, mail server and Backups page; the restore after the round, during the last send, and before its answer is written | red |
| R2 | internal/webhook/limits_test.go: every limit of Slack and Discord, one below and one above, in seven kinds of letters; fields with no value; fields with no name; the plain format stays whole | red; the last green |
| R9 | limits_test.go: what a visitor typed, and a form's name, shows in a chat notice as it was typed; every notice of R2 is read as the chat shows it | red |
| R3 | limits_test.go (all formats), quarantine_release_test.go (a released message), internal/handler/try_chat_test.go ("Test webhook") | red |
| R4 | internal/mcpserver/gone_test.go: every tool that changes one message | red for delete and mark_read; mark_spam green |
| Q1, Q4 | limits_test.go: each sign of formatting, where a line starts, in and around a word; a plain address stays whole on Discord; an ordinary name is bold on Slack; the blocks of a Slack notice have 10,000 characters | red; address and bold green |
| Q2, Q3 | internal/handler/gone_test.go; waiting_test.go: a file whose emails can't be ended, and a computer that can't write | red; the last green |
| R6 | internal/backup/backup_test.go `TestTheOperationsPageNamesAllThatIsNotInASnapshot` | red |
| R7 | the score tests ask `DetailFields` (`asks`, `holds`); config asks `SPAM_THRESHOLD` | green, also with the six functions gone |

What the tests hold where the brief left it open:
- An email that was with the mail server in the backup may keep "The mail server did not confirm this email, so it may have arrived." or get the new reason. One that 1.3.0 knew was sent stays known as sent.
- After a restore an answer that comes late, or that was kept because it could not be written, never makes an email wait again (`MarkDeliveryFailed`).
- The number of tries stays as the file has it.
- Neither service's page says how it counts an emoji: lengths are UTF-16 halves, the larger number.
- Left-out fields are said as in the email, "And 2 more fields."; a cut text as "goes on" or "first N characters"; a cut name ends in "…". A field with no value is left out without a word.
- A field with no name is "no name", in any phrase; the message's page says that. Blank is what `strings.TrimSpace` empties.
- Two older webhook tests count characters now, not bytes.
- Slack: the three signs as entities in every text, plain_text too, and `plain_text` or `"verbatim": true` in sections (docs.slack.dev, automatic parsing). Discord: a backslash before a sign, read as docs.discord.com and its client do: an address goes on to the next blank or `<`, and a backslash in it would show. So one with other signs is escaped at its `:` too.
