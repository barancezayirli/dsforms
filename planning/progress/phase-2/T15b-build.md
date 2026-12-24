# T15, second half: 3,000 organizations (build)

Branch `phase-2/t15-many`. Tests: e4274c92. Built, a commit each: 821c896a (agent servers),
0f2ce674 (one write), bbf847c0 (the note of an email), b2c41d9d and eff746fc (memory; the commands
keep their connections, or a restore misjudges a broken database), 93bc6ba8 (the round),
1daf69f5 (the places behind).
T2-same against 4bc36a6: 1505 answers, 0 not the same.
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

| crowd test, at the last source commit | time | files | memory |
|---|---|---|---|
| asked at once, at 200 and at 1,000 held open | 46 s | 2,293 and 5,327 | 366 and 554 MB |
| through a stop and a kill | 23 s | | |
| a night, 500 over their limit | 42 s | 2,151 | 370 MB |
| a round on a slow disk | 74 s | 2,171 | 385 MB |

- Together 185 s here, 244 s in a busier run; GitHub gives the sixth part ten minutes.
- With the places behind (`orgs.Limits.Behind`) the night ends in time.
- Gate: all but 5/6, where one untouched test is over 10 s on this busy computer
  (`TestNobodyIsThankedWhileTheMainDatabaseCanNotBeRead`); every package passed.

## For whoever goes on
- `internal/underway/gathered.go`: `waiting` is what `Gathered` and `Latest` are made of.
- The round writes tallies by the hundred: `talliesAtOnce`, `service.Main.CopyTallies`.
- `internal/hosted/background.go`, `mailNote`: what one organization's lock is for. `none` holds
  only while `Queue` is the one maker of notes (`MailDue`).
- A sender sends only where `orgs.Org.Stays`: a usual place, or `UseToStay`'s one place behind; and
  `haveLook` holds that one until its sender has looked.
- `go test -race ./internal/hosted` took 479 s here; no run from before to compare with.
