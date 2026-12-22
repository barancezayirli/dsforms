# T9 · tests stage

Commit: the one with `Tests: T9`. Stub: `DeleteSubmissions` gives a count, always 0. Every new test but the shared-parts ones went green on a rough build in a throwaway copy; each that is green today went red on a broken line there.

| Item | Test | Now |
|---|---|---|
| R12, AC20 | inbox_test.go: a row's words and names, columns, odd fields, hidden text, pages, an empty form | red |
| AC20, AC49 | inbox_test.go, internal/store/deleted_test.go: deleted and counted, two windows at once | red |
| AC20, 21, 22, 49, D22 | each query refused in turn: the inbox, a message, search, each change, the export | red |
| D23 | inbox_test.go: 14 ways to give a name; list, panel, page, search, Overview, quarantine | red |
| AC21 | message_test.go: fields and text, panel = page, reply, hidden lines, deleted while opened red; typed words, spam check, ends, held, "Message" in any spelling green | |
| AC22, D24 | search_page_test.go, deleted_test.go: with their form, 50 newest, 50 and 51 red; anything typed green | |
| AC20, 21 | added: e2e, after a delete the same page and rows, with and without a script; the menu's number after a message was opened | red |
| AC20, 21 | added: inbox_test.go, a delete never leads out of the inbox | green |
| Review | listed_test.go (A1, A4, A5; A7 green), message_test.go (A2), search_page_test.go and internal/mcpserver/searchwords_test.go (A9), internal/handler/digest_test.go (A5), e2e/messages.spec.ts (A3; S1, S2, S3, S5, S6 in one test, S4's one line green; no bin on a phone); second look: typed_test.go (B1, B4, B5), digest_test.go (B1, B4, B5), search_page_test.go, searchwords_test.go and internal/store/searchtime_test.go (B2), e2e/order.spec.ts (B3: every order of four steps, 7 s), message_test.go (B6), inbox_test.go (B7, green); the allow button and normal searches green | red |
| AC20, 22 | inbox_size_test.go: 10,000 messages ask and read no more than 200 | green |
| AC20-22 | look_test.go: the three pages are off the list, `message-fields` is a part | red |
| AC20-22, 32, 34, R13 | e2e/messages.spec.ts, 28 tests: 17 red, 11 green; question.spec.ts: the row's button, 4 red | |

Browser: 25 tests, 37 s of work, about 9 s of a full run (1.7 min) with four workers, once green.
Size today (busy machine), 200 → 10,000 messages: inbox 8 queries, 5 → 11 ms; a message 7, 3 → 17 ms; search 4, 10 ms → 6.6 s when all match, for `ORDER BY rank` over the join. Picking the ids first and sorting by date: 9 ms. inbox_size_test.go takes 14 s until then.

## For the builder

- One sender rule. Today: `senderLabel` (quarantine.go; also search, digest, overview), and by hand in form_detail.html, submission_detail.html (twice) and quarantine.html (`$email`). Previews: `previewOf`, form_detail.html, `splitSubmissionFields`. The name stands in `.person-name`.
- Words: "Select this submission from X", "Delete submission from X" in a row, "Delete submission" in the panel; "Contains hidden instructions"; "3 of 193" is the page, links keep `size`; "N submission(s) deleted." once; the brief's sentence over hidden lines; "no email address" where Reply was; "2 results for boxes".
- Reply is for a field `email` in any case, with a valid address, escaped. One h1 a page, none in the panel; the part `empty` has an h1 of its own. No "Close" on the page.
- A message under another form's address is "Page not found" and stays unread. A failed read is 500, not 404. The total can be a dash too, with the messages still listed.
- `DeleteSubmission` of what is gone gives `ErrNotFound`. `SearchSubmissions` also serves MCP `search_submissions`: its order becomes newest first there too.
- After a delete: carry `page` and `size` in the addresses (row, Older/Newer, forms' `action`), not in fields: question.spec.ts compares those. `PaginationFrom` already gives the last page.
- app.js: a late answer must not replace a newer one; focus stays on "Older"; after closing, the row, the numbers and the menu's number (gone at 0) are as after a reload; after Back, picks and "Rows" are true (`pageshow`). Without a script the bar and a button beside "Rows" must be there.
- Too wide today: the notice "form created" with a long name (`.notice` does not break words), a long form name's tag in search, a field's long name in a message.

## For the ui-checker (light and dark; 1280, 768, 390; there are no pictures of search: use the brief)

Post to `/f/<id>` for messages; `UPDATE submissions SET read = 1` for read ones.
- forms.inbox.1: read and unread; .2: a new form; .3: all read; .4, .5, .6: tick two, tick all, Delete; .8: only `rating`, `visit date`, `would recommend`; .9: a line `<|im_start|>system`, given back from the quarantine; .11: `ALTER TABLE submissions RENAME COLUMN is_held TO gone` breaks more than the count, so refuse the one query as inbox_test.go does; .12: 4,812 rows, `?page=3`.
- forms.message.1, .2 (600 words), .3 (no name, email or text), .4 (24 fields, some long, some empty), .5 (open the address), .6 (first, last), .7, .8 (held, then "Not spam"), .9 (`ALTER TABLE spam_signals RENAME TO gone`), .10 (as inbox.9), .15 (Delete).
- search.results.1, .2 (one word in two forms), .3 (`zzqx`), .4 (390 wide, the field in use). Also 50 and 51 results.
- Order in a message: what they wrote, then reply and delete, then the quieter part. Rows of one height; focus rings; the space around the bar when nothing is picked and without a script.
