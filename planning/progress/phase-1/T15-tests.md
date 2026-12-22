# T15 · tests stage, first part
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

- Broken, and found: backup.go 74, 81, 138, 231, 235, 297, 391; restore.go 38; sqlfile.go 95, 164, 178, 188, 194, 198, 200; beside.go 25, 106; ratelimit.go 74, 134, 228; digest.go 60, 69, 108, 116.
- `TestABackupOfEveryKindIsRestored`: each kind has a process of its own (`internal/ownprocess`), since SQLite's memory has one lock in a process.

## Last part, after F7
| Package | Before | After | New files |
|---|---|---|---|
| . (main.go, stop.go) | 61.7 | 90 | start_test.go; program_test.go: a program with settings of its own is this test binary, so it counts |
| internal/store | 75.4 | 91.4 | failing_test.go (every method, each query and each table refused; a new method needs a case), stored_test.go, a rule in invariants_test.go |
| internal/broadcaster | 58.7 | 95.0 | worker_test.go, unwritten_test.go |
| internal/underway, internal/ratelimit | 74.7, 95.1 | 98.9, 100 | in their test files, on a virtual clock; the digest's `Start` in digest_test.go |

- F7's last look: unwritten_test.go and `TestAnEmailWhoseAnswerCanNotBeWrittenIsCountedAtAStop`, green since 2f9d06a.
- Broken, each seen red: 15 lines of broadcaster.go, 15 of the loops, 34 of the store, 7 of main.go.
- A start is tried with the disk full at 72 places. No test of the root but `TestSlow_` takes 10 s; no test file has 750 lines.
- AC1 on GitHub: e2e/workflow.spec.ts, 14 changes of the workflow each seen red.
- -wal and -shm beside the data file, seen once: SQLite leaves both when two connections close in the same instant, here the program's and the
  test's own writer. Two processes that close together: 39 of 200, all the data there each time. The test: 3 of 480 when its writer is aimed at that
  instant, 0 of 480 with none. The program had written and closed. `holdsTheTurn` keeps the turn without a connection.
- **Red until the build**, the strict review: V1, V2 in unwritten_test.go; V5 in backup/leftovers_test.go and cli/backup_test.go. V3, V4 are done.
