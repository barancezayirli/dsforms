# T10 · tests stage

Commits: the two with `Tests: T10`. Not pushed. Stubs (`panic("todo")`): all of `internal/sender`, `letter.Render`, `letter.Fill`, `(*mail.Mailer).SendLetter`, `(*store.Store).DeliveryRecipient`.
Every new test went green on a rough build in a throwaway copy; each of some 60 breaks there turned a named test red. What is green today went red on a broken line.

| Item | Test | Now |
|---|---|---|
| AC36, D14, D15, R14 | internal/mail/new_message_test.go: few, many, long; the title; the order; 10 and 11 fields; 1,000 and 1,001 characters; the time and IP line | red |
| AC36, D16, R14 | internal/handler/digest_test.go: few, 50, 51, 128; one reason unreadable; the form of each row; nothing held (green); not set up (green) | red |
| AC36, AC47, R21, D9, D10 | internal/handler/confirmation_test.go, internal/broadcaster/broadcast_email_test.go, broadcaster_test.go (a waitlist that can't be read), internal/store/recipient_test.go | red |
| AC36, R21, R14 | email_test.go, the whole program: the button opens the message after signing in, also one that was held; confirmation and broadcast alike; without a mail server all is kept (green) | red |
| AC37 | internal/letter/letter_test.go: every field of a `Letter` in both versions, in one order (by reflection, so a new field counts) | red |
| AC38, D17, E8 | letter_test.go (each field, and random text), and in each kind of email | red |
| T10-AC1, E7 | internal/mail/headers_test.go, new_message_test.go (parts, 64 KB); each kind of email in its own file | red |
| D23, AC20 | internal/sender: who wrote, the text, the cut; no second rule anywhere. digest_test.go: named as on the pages, never the text | red |
| AC36, R3 | upgrade_test.go: the broadcast 1.3.0 left half sent goes on in the new look, each with their own name | red |
| one place | internal/mail/only_here_test.go: no email is put together elsewhere (green), one function writes the headers | red |

`internal/postbox` (tests only): a mail server that keeps every byte, and a strict reader of what came. A failure names the rule that the email breaks. The upgrade tests and `make.go` use it too.

## For the builder

- The interfaces already ask for `SendLetter`; the three callers hand on their old text as one span, for now. `SendMail`, `buildMail`, `buildMessage`, `substituteVars` go.
- `Fill` gives spans: only the owner's words are `Own`. Position 0 (no longer on the list) is empty. The title is the filled subject. Make the letter of a waitlist in one function in `internal/letter`, for both callers: name, subject, text and person in.
- `DeliveryRecipient`: the name is the field `name`, as in the confirmation. An unreadable row is no name; an unknown delivery is `ErrNotFound`.
- `internal/sender`: move internal/handler/submissions_sender.go there whole, with `Field` (an alias stands in submissions_reader.go until then). The stubs name only what tests call. `mail` also needs to ask it which field is the name and which the email, for the title and the order: a list of such names in `mail` fails `TestTheRulesAreInOnePlace`.
- The daily list: `Label` of the fields without the text (`Split`). So a field `comment` can still name a sender, as on the pages. `DigestStore` needs the names of the forms.
- `Letter.FootLink`: "Change it", to `/admin/forms/<form>/edit`; the plain text has its address.
- An address in the owner's text with a blank to fill in inside it is no link, before or after the blank, also when the blank stays empty: `Fill` keeps an empty span there.
- Headers: Go's `mime` leaves long ASCII and a typed `=?…?=` as they are, so a subject needs its own cutting into encoded words. SMTP_FROM may be `Acme, Inc. <a@b>` without quotes, or already encoded. The server is told the bare address, quoted where it must be; with SMTP_USER set, that, as today.
- The styled version keeps line breaks by `<br>` or `white-space:pre-wrap` in the element's own style. No hidden preview text: it would be said twice.
- To do beside the code: `letter` and `sender` in `sensitive=`, `internal/postbox/` in `tooling=` (.claude/workflow.conf), the three packages in AGENTS.md §3 and §8, `docs/` on what the emails show now.

## For the ui-checker

Pictures: planning/design/batch-3 `email.message.*`, batch-4 `email.digest.*`, batch-5 `email.waitlist.*`; light and dark, 1280 and 390. No test looks at colours, sizes or dark mode. Known differences: "waiting" for "held today", the app's words for the reasons, no "Leave the list", no "Made with Formward", "at boxworks.example" is left out.
