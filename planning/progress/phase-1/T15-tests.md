# T15 · tests stage, first part
No stub. Red until the build: `cover_test.go`; signed_in_failure_test.go and auth_test.go (503, the session is kept); empty_address_test.go
(GRD-D27; screened in domain_test.go, new_rule_test.go); `TestATokenThatCantBeCheckedKeepsWhatWasTicked` (500); `mark_spam` in refused_test.go.
| Package | Before | After | New files |
|---|---|---|---|
| internal/handler | 74.4 | 96.2 | the driver inside_test.go, and refused, parts, turned_away, quarantine_answers, broadcast_page, rules_page, try_chat, small_answers, gone, oauth_failure |
| internal/auth | 86.1 | 97.2 | in auth_test.go |
| internal/mcpserver | 87.4 | 98.0 | harness_test.go (moved), refused_test.go |
| internal/screen, addr, rules | 64.9, 55.9, 79.2 | 98.6, 91.5, 99.1 | new_rule_test.go, domain_test.go, dead_test.go |
| internal/sender, internal/flash | 85.3, 76.5 | 99.3, 91.2 | reply_test.go; in flash_test.go |

- **AC1**, `cover_test.go`, for the builder: main.go's package (".") is held to 80 and not 90; tooling is read from
  `tooling=` in workflow.conf, where `Makefile$` must not make "." tooling; an output with a `FAIL` line fails the check;
  a package without tests counts as 0; the line stays `under  <dir> …`. "The same check runs on GitHub" has no test yet: second part.
- **AC2**, the general rule: `TestAPageIsWholeOrSaysThatItIsNot` (24 pages, 113 queries), `TestNothingIsSaidToBeDoneThatIsNot`
  (28 actions), `TestAnAgentIsToldThatARequestFailedWhicheverQueryFails` and the two of oauth_failure_test.go refuse each
  query of a request in turn, through `internal/dbfail` (test-only, beside postbox). `Keep` puts the rows back between two tries.

## Lines broken in a throwaway copy to see a test fail (the first line of each)
- handler: 103 error checks switched off one by one, 55 found by the new tests and 14 more by the older ones. The 34
  that stay green only write a log line, say again what another line says too, or are in "Can't happen" below.
- quarantine.go 113, 180, 260, 265, 276, 278, 281, 291, 292, 363; quarantine_actions.go 59, 83, 150, 154, 176, 203, 232, 242, 259, 268, 276, 278, 300, 320;
  quarantine_rules.go 40, 42, 53, 61, 69, 82, 155, 163, 173; waitlist_broadcast.go 117, 120, 185, 187, 199, 216, 224, 243, 245, 251, 254, 258, 260, 262, 271, 274, 287;
  forms.go 155, 263, 446, 452, 465, 471, 478, 493, 496; submit.go 388; submit_fields.go 84, 91, 104, 111, 122, 139, 152, 158, 163; submit_refused.go 27, 103, 106, 113;
  waitlist_people.go 101, 106, 139; waitlist_submit.go 82, 85, 101, 105, 108, 134, 173; submissions.go 191, 202; submissions_reader.go 145; search.go 70;
  overview.go 143, 263, 297, 306, 308; tokens.go 403, 475; tokens_made.go 41, 44, 65, 68; users.go 147, 194; oauth.go 264, 386; admin.go 59; page.go 275, 389
- mcpserver: tools.go, 31 error checks, 16 checks of what a token may do, 6 of pages, limits and names
- auth, flash, sender, screen, addr, rules: each new case
## Third round: the review's C1 to C4, red until they are built
- C1 `signing_out_test.go`; in new_token_test.go signing out while nothing can be read is now 302 and not 503.
- C2 `cover_test.go`: the saved outputs of the older cases name every package now. C3 is pinned in empty_address_test.go (green).
- C4 `token_unread_test.go`. No older test pinned 401 for tokens that can't be read; the text for a locked-out address differs today.
- The sweeps copy one filled data file, run a page each in parallel, and put rows back only after a write.

Can't happen, may stay: chart.go 84 and 87, overview.go 341, tokens.go 617, submit.go 242 and 290, waitlist_submit.go 114 and 170, oauth.go 134 and 316, submissions_reader.go 69.

## Second part, after the merges
- backup, store, sqlfile, broadcaster, dirstate, ratelimit, root; handler/backup.go and digest.go.
- data_failure_test.go in the root has an older refuser of queries: it moves onto `dbfail`, whose `Keep` can serve `everything` too.
- Left to store: a stored message that can't be decoded, and a held one saved half way.
