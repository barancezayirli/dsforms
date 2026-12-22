# T11 · tests stage

Commits: the two with `Tests: T11`; the second adds decisions 7, 8 and 9. No stubs. All new tests went green on a rough build in a throwaway copy, `quarantine` in look.spec.ts too. Thirteen breaks on purpose there were each seen.

| Item | Test | Now |
|---|---|---|
| R18, D2, AC43, AC44 | quarantine_page_test.go: fields, then the text, beside the reasons; the same HTML after "Not spam" (7 kinds); text for an agent; second page; no longer held | red |
| AC23 | the same file: numbers, emptying names 128, each query refused, one heading, named columns, 25 of 60 KB (it is under 1 MB today; red for the missing text); the reasons (green) | red |
| D18, AC23 | the same file: what "Not spam" says with an email address, a chat address, both and none; pressed in two windows, one email | red |
| R20, AC46, D8 | quarantine_actions_test.go: six buttons at four places, also after the list changed; which buttons are there; rules made; picked rows; two people; gone; refused queries. quarantine_page_test.go: the choice of rows, kept by the bar | red |
| AC24 | rules_page_test.go: all of today's page (green); a wrong rule; quarantine_actions_test.go: a rule that is there already | red |
| R19, AC45, AC48, D19, A3 | e2e/quarantine.spec.ts, 16 tests: 13 red, 3 green (both empty pages and the rules fit); 50 rows with and without a script | red |
| AC23, D8 | e2e/question.spec.ts: the open message's Delete, and emptying; look.spec.ts with today.ts: the new words | red |
| D23 | inbox_test.go, typed_test.go: the quarantine names the sender with the part `person` | red |
| T5 | look_test.go: both pages are off the list | red |

Time: the Go tests 2 s; the browser about 15 s of a run with four workers for quarantine.spec.ts, and 8 more in question.spec.ts.

## What the tests take for given

- `#held-panel` holds the open message (also when nothing is held: it says "no longer held" there); the name is `.person-name`, in rows too; the row's link has `aria-current="true"` while its message is open. The tick box: "Select this submission from X".
- Links to a message: `sel`, `from`, `size`; to a page: `page`, `size`. A place on the page (`#…`) may follow. After every button the answer leads back to the quarantine, on that page, or the last when it is gone. After a block, an allow or a report the message is still open.
- The bar, `.bar`, has "Not spam" and "Delete", also without a script. `formaction` is refused by question_test.go: one form, and a named button. A new address goes into `needNoQuestion`, with a `Test change:` line.
- "Delete all 128 held submissions? This cannot be undone.", "… 1 held submission …", without a heading. The other two questions keep their words.
- Notices: "… Contact … unread … notification … on its way"; "already … in the inbox"; "no longer held" (or exists, there); "2 submissions …"; "already exists" for a rule, also from the quarantine.
- After "Not spam", and after "Delete" and its question, by keyboard the focus is on the next row, or the one before when it was the last.
- The choice of rows is the pager's (`Rows`), for the quarantine's address.
- "Back to the list" is a link that works without a script, for a phone; a wider screen may hide it.
- A failed read is 500 in the look; "Held (30d)" that can't be read is a dash; "oldest" is that of all pages.

## For the builder

- The screener takes no sender from two fields called email, also when one is empty (`addr.SenderAddress`, not exported by `screen`); `senderEmail` gives the first. Nor is a button there for an email that is none ("call me").
- `AddRule` shows the database's own words when saving fails; a wrong value is 200 with what was typed still in the fields.
- The 25 to 52 messages of a browser test are sent at once. In one run of eleven on a busy machine the program answered some with 500; not seen again, cause not known.
- app.css still names T11 in two comments (478, 664): look_test.go wants them gone.
