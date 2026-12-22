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

## The findings of the review and the screen check

Stub: `(*mail.Mailer).limits`, with `Limits{Step, Confirm}` beside it (0 is the program's own: 30 seconds and 5 minutes). Every test below went green on a rough build, and each decision undone there turned one red.

| Finding | Test | Now |
|---|---|---|
| N1 | internal/letter/fill_test.go (addresses, names with a dot, 100 characters: subject, title and body); confirmation_test.go, broadcast_email_test.go; email_test.go: the owner's export has what was typed | red |
| N2 | internal/mail/limits_test.go (each step held, endless or ended; after the text; QUIT), mail_test.go (the two limits), broadcast_email_test.go (not sent again, the rest get theirs) | red |
| N2 | email_test.go: closing the app; limits_test.go: a refusal, longer to confirm than for a step, the login only in private | green |
| N3 | internal/sender/cut_test.go, sender_address_test.go (a second "@": green) | red |
| T10-1, T10-3, D2 | internal/mail/sender_address_test.go: the table, and random text | red |
| T10-2 | sender_address_test.go, digest_test.go | red |
| T10-4, T10-7, S4 | sender_address_test.go and both waitlist emails; digest_test.go; new_message_test.go | green |
| T10-5, T10-6, S3, S5, S6 | new_message_test.go, cut_test.go, digest_test.go, fill_test.go | red |
| S1, S2 | e2e/email.spec.ts (testdata/letter writes the pages), letter_test.go for `dir` | red |

For the builder:

- `smtp.SendMail` has no limits, so its steps move here: keep its STARTTLS with the certificate checked, and its AUTH. A limit is for a whole step, not for each line: a server can go on talking. An error of QUIT is none: the email is sent.
- Unconfirmed is no answer after the text, also when the connection ends there. An answer that says no is a failed try as today.
- `letter` may import `sender` for the cut, and nothing else (AGENTS.md §3 says it imports nothing).
- S5: a line break before `{{name}}` stays. "https://… {{name}}" with an empty name is still a link: the empty span must not stand right behind the address.
- T10-3: in a name, an encoded word may only hold letters, digits and `!*+-/=_`. One in UTF-8 can be read and written again, as now.
- D2: an address with accents goes out as it is. Seen with 1.3.0's mail.go: "hallo@müller.example" stood bare in `From:` or `To:` and in MAIL FROM or RCPT TO (with a login, MAIL FROM had SMTP_USER). A server that offers 8BITMIME and SMTPUTF8 was asked for `BODY=8BITMIME SMTPUTF8`, by `(*smtp.Client).Mail` itself; one that doesn't got the same without it. A name beside it is still encoded.
- S1: the wrapper's `text-align:left` has to go too, or `dir` alone moves nothing.
- S2: at 195 it is the button "Open quarantine" that sticks out (121 px, for its longest word and its padding). The score fits.
- S3 needs places of their own in `Letter`; `TestBothVersionsSayEveryPartOfALetterInTheSameOrder` counts them by itself.
- `e2e_reach=` in .claude/workflow.conf has no `letter` yet, so a change of letter.html alone runs no browser test.

## The last round: N4 to N8

No stubs. All green on a rough build, both fuzz tests for 40 seconds too; each decision undone there turned one red.

| Finding | Test | Now |
|---|---|---|
| N4 | internal/handler/waitlist_address_test.go (table and `FuzzTheAddressOnTheListIsTheOneThatGetsTheEmail`); email_test.go: the pages, the confirmation, an email to everyone | red |
| N4 | a form's address (email_test.go, sender_address_test.go), DIGEST_TO (digest_test.go) | green |
| N5 | internal/letter/fill_test.go (tables and `FuzzANameLeadsNowhere`), one name each in both waitlist emails | red |
| N6 | fill_test.go, confirmation_test.go, broadcast_email_test.go | red |
| N8, which takes N7 back | internal/mail/hello_test.go: with a login set, nothing of an email is told before it is taken, and the reason in plain words (red); without a login (green) | red |

For the builder:

- N4: ask `mail`, which reads the address when it sends, so that there is one reading. An address it refuses, such as one with a second "@" or a tab inside its quotes, is "invalid email" at the door too.
- N5: an accent belongs to its letter, also when it is a character of its own. The selector of an emoji (U+FE0F) and the letters of a flag (U+E0020 to U+E007F behind U+1F3F4) stay with it: they are seen. The blanks come after the cut, so they don't count to the 100.
- N6: a subject of blanks alone is empty. The title is the subject.
- N8: HELO alone and EHLO without AUTH are one case again, "the mail server takes no login". A refused login has the server's own answer after "the mail server refused the login"; the words for an open line are in the test.
- docs/waitlists.md says how a name is changed.

## T10-8 to T10-12

No stubs. Green on a rough build, both fuzz tests for 40 seconds too; each of 20 breaks there turned one red.

| Finding | Test | Now |
|---|---|---|
| T10-8, T10-9 | internal/mail/sender_spelling_test.go: 341 values of SMTP_FROM, with a login that is an address, a word and none, beside what 1.3.0 did (its own mail.go was run for them); `FuzzTheSenderIsTheAddressInTheSetting`; quotes around the whole | red |
| T10-9 | internal/handler/digest_test.go: DIGEST_TO | red |
| T10-10 | internal/mail/limits_test.go: every 2xx; a 1xx or 3xx is still a no | red |
| T10-11 | internal/letter/fill_test.go: tables and `FuzzANameLeadsNowhere` | red |
| T10-12 | with the check in `WaitlistSubmitHandler.Handle` taken out, these fail: the table and the fuzz test in waitlist_address_test.go, and `TestAnEmailGoesToTheAddressOnThePage` | shown |

For the builder:

- One "<" in the whole text: the address behind it, whatever stands before or after. Only with several "<" is it a list, and there the parts end at "," and ";". That one rule replaces the search by words. "hello@acme.example two@acme.example" is still the first.
- A `"` without its pair is a character like any other.
- The quotes around the whole come off first: `'a@b.example'` reads as an address with them, too. DIGEST_TO loses them in `Digest`, a login and a form's address keep theirs.
- F2: "Acme hello@acme.example" is the name and the address, only when no word before is an address: of several the first still counts. Only SMTP_FROM; a stored "john doe@b.example" stays one address.
- F3: the same function for a form's address and DIGEST_TO, with "<...>" at the end. With two "<" it is still refused. The door of a waitlist stays as strict as it is.
- F4: a blank behind a dot only before a letter, a digit, an accent or a symbol, so "evil.…" stays as the cut leaves it.
