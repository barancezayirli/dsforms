# T15, second half: 3,000 organizations (build)

Branch `phase-2/t15-many`. Tests: e4274c92. Built, a commit each: 821c896a (agent servers),
0f2ce674 (one write), bbf847c0 (the note of an email), b2c41d9d and the commit after 93bc6ba8
(memory; the commands keep their connections, or a restore misjudges a broken database), 93bc6ba8
(the round).
T2-same against 4bc36a6: 1511 answers, 0 not the same.

## Numbers (the computer was busy, load 40 to 150 on 16 cores)
| | 500 open | 1,000 open |
|---|---|---|
| memory, before step 4 | 439 MB | 657 and 672 MB |
| memory, after | 371 MB, later run 389 | 537 MB, later run 538 |
| files, after | 2,272 to 2,312 | 4,800 to 4,870 |

- One write waits for tallies, last uses and last organizations, however many organizations.
- Memory by part, with 500 open and before step 4: Go heap about 150 MB (routes of each
  organization about half), SQLite about 250. One kept connection saved about 55 MB, the static
  files read once about 15. A smaller page cache saved nothing. `GOGC=50` would give about 18 more
  and costs CPU: not done. The aim of 350 MB is not reached.
- `TestSlow_` asked at once 63 s, stop and kill 32 s: both pass at 93bc6ba8.

## Not done
- The night and the round on a slow disk with 3,000 were not run to their end: the night was
  stopped after 11 minutes with about half of the round done. Their sizes are as they were.
  Where its time goes is in the builder's report, for the lead to decide.
- The gate (`run-gates.sh`) was not run.
- Change from the brief: `Latest` lost `needless` (no user left).

## For whoever goes on
- `internal/underway/gathered.go`: `waiting` is what `Gathered` and `Latest` are made of.
- The round writes tallies by the hundred: `talliesAtOnce`, `service.Main.CopyTallies`.
- `internal/hosted/background.go`, `mailNote`: what one organization's lock is for. `none` holds
  only while `Queue` is the one maker of notes (`MailDue`).
- `go test -race ./internal/hosted` took 479 s here; no run from before to compare with.
