# T13 · tests stage

Commits: those with `Tests: T13`. No stubs. The findings after the reviews (L, A, C, D, N and E) were built roughly in a throwaway copy, where every test was green together.

| Finding | Test |
|---|---|
| A1, C7 | new_token_test.go, internal/handler/new_token_test.go (a minute), e2e/back.spec.ts and back-kept.spec.ts (a browser that keeps pages for "Back") |
| A2, A7, A8, C1, C14 | e2e/names.spec.ts (every page and question, 200 letters and right to left), typed_direction_test.go |
| L1, L2, L3, A3, A5, C8 | waitlist_sent_test.go, internal/store/removed_person_test.go, internal/broadcaster |
| A4, C2, C3, L4 | waitlist_write_test.go, e2e/settings.spec.ts, question.spec.ts |
| A6, C5, C9, C10, C11, C15 | e2e/settings.spec.ts |
| A10 | static_files_test.go, look_test.go |
| A11, A12, C13 | tokens_page_test.go, waitlist_pages_test.go |
| C4, C6, N1 | backups_page_test.go, settings_done_test.go |
| N2, N3; N8; N4; N5 | waitlist_sent_test.go; waitlist_write_test.go; blank_test.go and e2e/settings.spec.ts; typed_direction_test.go and e2e/settings.spec.ts |
| D1, E1, E2, E3, E5; E4 | e2e/names.spec.ts, now also at 768 and 320; e2e/settings.spec.ts |

## For the builder

- Words are the pictures' (D21; b4.py, b5.py), today's where there is no picture. New: "Type a user name.", "Type a text.", the sentence on Account ("A new password signs you out on every other device. This one stays signed in."), "Messages that came in before the restore began are replaced too.".
- A1: a browser can keep a page with `no-store` for "Back" too, so the page itself has to load anew or drop the token. A `TokensHandler{…}` written out by hand works without a set-up of the memory.
- A4: a hidden field has the number; without one nothing is sent. "everyone" when it can't be read.
- A8: U+2068 and U+2069 around a name in `data-confirm*`, also around `{}`. C1: a cell, row or label has no `dir`, a text cut with "…" may; so on Home, the inbox and the rules too.
- E3: `@<wbr>` is enough, and the tests read it as nothing. E2: the yes-button has the whole text and, when cut, the same `title`; the pressed button's name may have the marks of A8.
- N3, P2: with nobody left the page says only that everyone was removed: no "0 of 0", no tag "sent" or "sending", not whether it reached them; the list "Sent before" says it too. N4: U+FEFF and U+0085 are blank for both.
- A mail server of a test gets its answers before it listens: `postbox.Open(t, &postbox.Box{…})`, also through `mailRouter`.
- N6, N7, A9 and the one helper for a delete of A10 are for the review. A new file of the handlers has to be named in workflow.conf.
- The sent page: the first 100 in a whole order (a time alone is not one), a reason cut by letters and not bytes (a mail server's may be a megabyte), the page under 1 MB. The tries are `BROADCAST_MAX_ATTEMPTS`; 0 is 3, as in the worker. A rough sent page passed all its tests together.
- Without a mail server the page to write says so before sending: "Email is not set up on this server, … `SMTP_HOST` …", also after a mistake and with nobody on the list. The button stays.
- In the browser tests the shared app has a mail server that never answers (e2e/support/mailserver.ts), so the seeded email is always on its way.
- Direction: the nearest element with a `dir` is `auto` (or a `<bdi>`) and its first letter is the typed text's; fields too.
- Static files: base.html is where their order is written; `bare-start` and any page with its own head load all of them.

## For the ui-checker (light and dark; 1280, 768, 390)

- waitlist.*: `POST /w/<id>` for people; 54 for the numbers; `UPDATE deliveries SET status='failed', error='550 no such mailbox', attempts=3` for some; no mail server set keeps an email "sending".
- Not drawn: Unsubscribed, This week, roles, the choice "Until", plans.
- settings.tokens.off: start again on the same folder without MCP_ENABLED. Expired: `UPDATE api_tokens SET expires_at='2020-01-01 00:00:00'`. settings.approve: MCP_ENABLED and MCP_OAUTH, then register an app as e2e/support/seed.ts does; not trusted: `/oauth/authorize?client_id=nobody`.
- After the findings: the weight of names (C12), on a phone the label at the left and a long reason (C9), "Open" beside its title (C11), a yes-button with a long or Hebrew name.
- Look at: a name of 60 letters, the strength bar beside the ring, a Hebrew name in a list, the drop zone by keyboard.
