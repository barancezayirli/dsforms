# T42: the tests, before the build

Commits with `Tests: T42`: 2d95f319 (what a typed name may say), 95ec0db0 (the email, once), e58f4bfb (who got it), a579c242 (the service), 96fb7a98 (the lists), f2d62563 (browser).
New tests are red at an assertion or the one stub, and pass on a rough build in a throwaway copy; wrong builds are named at the end. Only the drawing of the email (`e2e/email.spec.ts`) and `TestANameWithADotIsKept` pass already.

## Where the tests are
- ACT-AC34 to AC36: `freebie_email_test.go`, `freebie_stop_test.go` (a kill). ACT-AC37: `internal/letter/{name,fill}_test.go`, and `freebie_names_test.go` for every email to a stranger. ACT-AC38: `freebie_recipients_test.go`. ACT-R17, R18: `hosted_freebie_email_test.go`. One driver: `freebie_email_support_test.go`.
- Browser: `e2e/freebie.spec.ts` ("by email"), the states in `e2e/support/{pages,service-pages,actions,today}.ts`.
- Stub: `letter.Name` (`internal/letter/name.go`). Every email to a stranger asks it, so also a waitlist's.

## They wait for
- T41's pages (part 2): all that opens `/admin/forms/{id}/freebie` or the page of thanks. T39 (ready-made form) and T44 ("Made with Formward") are in no test here. `email.freebie.nobrand` is T44's.
- Yours in older lists, since the shape is: `TestEveryTableIsInTheFileOrLeftOutForAReason` (keys stay out of the file), `TestEverySchemaTableIsClassified`, the two `…GainsOnlyWhatTheDesignNames`, `TestEverySubmissionReadUsesTheSharedColumnList`, and the page's data in `internal/handler/{templates,name}_test.go`.

## What a build has to answer to (defaults)
- `GET /admin/forms/{id}/freebie/recipients?page=`, at most 100 lines; `POST …/recipients/{message}/again`. Both for who may change the form. "Who got it" on the freebie's page leads there, "Freebie" back.
- One line for a person: capitals and what is behind a "+" make no other address. The latest first, with the latest name and time; the time is when it was let in. Tags "page", "email", "email failed" or "email not sent" with the reason and "Send again"; "page email" for who has it by an earlier email. No address: "No address". Held, spam or deleted takes the line away; removing the freebie takes none.
- The email has a key of its own, for 30 days from the letting in. An address that asks again gets no second email of the same freebie while that key works, and a new one once it is over, or for another freebie. It gives what is given when it goes.
- "Send again" is one try with a new key, and no try follows by itself. The first key goes on working. Pressed by two it is one email.
- Subject and text may not be empty, and say so at their field. A subject that comes to nothing is the form's name. The button is "Download <name>" or "Open <name>", always to our address.
- A few emails a day for an address (3 of an organization, 10 of all, with the confirmations of waitlists; "+" counts as the same). A restore sends nothing by itself.
- An install: 3 in any 24 hours for an address that a stranger typed, one count over freebies, first and later sign-ups, owed confirmations and the waitlist step of a submit (`stranger_day_test.go`; the step's row runs once T35 is merged). What the owner sends is not counted. `ratelimit.Daily` does it; a start forgets the count, as on hosted (default). `freebie_mail.go Do` is the name in the build of today.
- A name that says more than a name is left out: a link, a line break, a "/", many digits, over 60 characters.

- "See the email" (`freebie_seen_test.go`): `GET /admin/forms/{id}/freebie/email`, the email itself, for who may change the form; 404 where nothing is given. It has the words that a visitor of its made-up name and address (at `example.com`) gets, and its button leads to the page of thanks without a key. It is there also with no mail server or no email in the plan.
- "Send again" for a message that is held, spam, deleted, of another form or never there: 404 and "not in the inbox any more", as "Try again" does (`messageGone`), and nothing changes. The claim's own check stays.

## Not drawn, so the owner sees a picture first
"Email not sent" and "on its way" as tags, and their reasons; "No address"; the answer after "Send again"; the freebie's line on a message; a long list in pages; the error at subject and text.

## Hints
- Decide "has it already" in the transaction that claims the run, not when the message is stored: only there do two programs see each other. `takeUpRuns` has to renew the key's time.
- `sender.OneAddress` before the address is written: 5,000 signs make a head no server reads. A mail server's answer may quote the key: `TestTheLogHasNoKeyOfAnEmail`.
- The few emails of a day are counted in `oneOfTheDay`; a freebie goes the same way, never a second one. The try goes on behind the page that is shown first, so tests load it again.
- A file name without a blank needs a place to break on both pages, and a tall field with an error may not end under the head at Shift+Tab.
- T36 (messages by agents), T37 and T45 meet it in `steps.go`, `told.go` and `plan_mail.go`.

## Wrong builds, and what was not run
- 34 wrong builds of the rough one, each run by name: 33 are caught. The other takes away a second guard in the store, which the refusal at the press hides.
- Two gaps they showed are closed: whoever was spam for nine days has 30 days from being let in again, and an email the mail server refuses is not counted by the month.
- Not run: whole suites, `-race`, `TestSlow_`, the browser specs that name no freebie. The state "no subject and no text" (`e2e/support/pages.ts`) passed on the rough build but for its look: the field stood 4 px under the head at Shift+Tab.
