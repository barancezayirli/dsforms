# T15, second half: 3,000 organizations (build)

Branch `phase-2/t15-many`. Tests: e4274c92. Built, a commit each: 821c896a (agent servers),
0f2ce674 (one write), bbf847c0 (the note of an email), b2c41d9d and eff746fc (memory; the commands
keep their connections, or a restore misjudges a broken database), 93bc6ba8 (the round),
1daf69f5 (the places behind).
T2-same against 4bc36a6: 1511 answers, 0 not the same.

## Numbers (the computer was busy, load 40 to 150 on 16 cores)
| | 500 open | 1,000 open |
|---|---|---|
| memory, before and after step 4 | 439 and 371-389 MB | 657-672 and 537-538 MB |
| files, after | 2,272 to 2,312 | 4,800 to 4,870 |

- One write waits for tallies, last uses and last organizations, however many organizations. A
  `Gathered` write takes out what it wrote or never can; what it leaves is kept (gathered.go).
- Memory by part, with 500 open and before step 4: Go heap about 150 MB (routes of each
  organization about half), SQLite about 250. One kept connection saved about 55 MB, the static
  files read once about 15. A smaller page cache saved nothing. `GOGC=50` would give about 18 more
  and costs CPU: not done. The aim of 350 MB is not reached.

| crowd test, at 1daf69f5 | time | files | memory |
|---|---|---|---|
| asked at once, at 200 and at 1,000 held open | 94 s | 2,318 and 4,866 | 369 and 536 MB |
| through a stop and a kill | 32 s | | |
| a night, 500 over their limit | 64 s | 2,048 | 407 MB |
| a round on a slow disk | 82 s | 2,163 | 395 MB |

- With the places behind (`orgs.Limits.Behind`) the night ends in time.
- Asked at once failed once in the run of all four, at load 130: a connection reset as 1,100
  were dialled together (`kern.ipc.somaxconn` here is 128). It passed alone.
- Gate at 83a8089c: 1/6 lists the harness change, 5/6 one test over 10 s that took 0.45 s alone
  (every package passed). The rest ok.
## For whoever goes on
- `internal/underway/gathered.go`: `waiting` is what `Gathered` and `Latest` are made of.
- The round writes tallies by the hundred: `talliesAtOnce`, `service.Main.CopyTallies`.
- `internal/hosted/background.go`, `mailNote`: what one organization's lock is for. `none` holds
  only while `Queue` is the one maker of notes (`MailDue`).
- A sender sends only where `orgs.Org.Stays`: a usual place, or `UseToStay`'s one place behind; and
  `haveLook` holds that one until its sender has looked.
- `go test -race ./internal/hosted` took 479 s here; no run from before to compare with.
