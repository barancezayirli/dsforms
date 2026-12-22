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
- mcpserver: tools.go, 31 error checks, 16 checks of what a token may do, 6 of pages, limits and names; handler's, one by one: this note at a433ab7; auth, flash, sender, screen, addr, rules: each new case
Can't happen, may stay: chart.go 84 and 87, overview.go 341, tokens.go 617, submit.go 242 and 290, waitlist_submit.go 114 and 170, oauth.go 134 and 316, submissions_reader.go 69.

## Second part
| Package | Before | After | New files |
|---|---|---|---|
| internal/backup | 85.7 | 93.2 | damaged_test.go, sweep_test.go |
| internal/sqlfile | 80.8 | 96.8 | follow_test.go |
| internal/ratelimit | 87.5 | 88.6 | in ratelimit_test.go; its two loops wait for F7, which replaces them |
| internal/handler (digest.go) | 96.9 | 97.0 | in digest_test.go; `Start` waits for F7 |

- Green since cc0f2eb: `TestTheSweepIsOfThisFolderWhateverItsName`, `TestADatabaseInTroubleDoesNotBlameTheUpload`. Red until the build: `TestAnEmptyDatabaseThatCantBeMadeDoesNotBlameTheUpload` (store.go, `Usable`).
- Broken, and found: backup.go 74, 81, 138, 231, 235, 297, 391; restore.go 38; sqlfile.go 95, 164, 178, 188, 194, 198, 200; beside.go 25, 106; ratelimit.go 74, 134, 228; digest.go 60, 69, 108, 116.
- `TestABackupOfEveryKindIsRestored`: 14 kinds, 28 restores and the same checks before and after. Each kind has a process of its own (`internal/ownprocess`): SQLite's memory
  has one lock in a process. With -race at a load of 75 to 116, the slowest kind: 15.2 to 18.4 s before, 3.9 to 5.8 s now. So also the killed restore and four of the root.

## Last part, after F7
| Package | Before | After | New files |
|---|---|---|---|
| . (main.go, stop.go) | 61.7 | 90 | start_test.go; program_test.go: a program with settings of its own is this test binary, so it counts |
| internal/store | 75.4 | 91.4 | failing_test.go (every method, each query and each table refused; a new method needs a case), stored_test.go, a rule in invariants_test.go |
| internal/broadcaster | 58.7 | 95.0 | worker_test.go, unwritten_test.go |
| internal/underway, internal/ratelimit | 74.7, 95.1 | 98.9, 100 | in their test files, on a virtual clock; the digest's `Start` in digest_test.go |

- **Red until the build**, F7's last look: three tests of unwritten_test.go, `TestAnEmailWhoseAnswerCanNotBeWrittenIsCountedAtAStop`.
- Broken, each seen red: 15 lines of broadcaster.go, 15 of the loops, 34 of the store, 7 of main.go.
- A start is tried with the disk full at 72 places. No test of the root but `TestSlow_` takes 10 s; no test file has 750 lines.
