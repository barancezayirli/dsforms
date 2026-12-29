# T32 · where the memory goes

Measured on 2026-12-28 on a busy Mac, in a copy of the program with a probe, by
`TestSlow_ANightInWhichFiveHundredAreOverTheirLimit`: 500 databases open, 100 visitors at once.
`collecting_test.go` holds what came of the first part.

## At the peak of the service with the round, 496 MB
| Where | MB |
|---|---|
| outside Go, nearly all SQLite | about 229 |
| Go: heap in use 159, kept free 21, stacks 26, the rest about 15 | about 220 |
| the program's file, shared files and the rest | about 47 |

- Of the heap about 84 MB is really held: routes and handlers of each open organization 43 (88 KB
  each), templates 19, tallies and notes about 3. The rest waits to be collected.
- Collecting at 50 percent instead of 100, over the first 3.5 minutes: 491 to 436 MB with the
  round, 557 to 479 without. What it costs in answer time was not measured.
- SQLite's allocator gives slots in powers of two. A cached page asks for 4.4 KB and takes 8: about
  105 MB of slots for 60 MB, the largest part of what is outside Go.

## Why one service had about 90 MB more outside Go
It opened hundreds of connections to the main database in the same two seconds, and the allocator
keeps what it once had: a page of 64 KB goes back only when nothing at all is left in it.

| the second service, 21:27 | before | at the top | 2 s later | 3 min later |
|---|---|---|---|---|
| in use, MB | 155 | 251 | 161 | 154 |
| taken from the system, MB | 226 | 324 | 306 | 297 |

- The goroutines at that moment: over 400 inside `service.Main.LimitsDue`, called by
  `Background.tellLimits` from `sendNoted` (`internal/hosted/limit_mail.go`), nearly all of them
  opening a connection. `sendNoted` waits for its turn, gives it back, and only then reads what is
  due: whoever waited in the line reads at once with all the others. Nothing bounds how many
  connections the main database has; 16 are kept, and the others are closed again.
- The service with the round did it too, with fewer: over 130, and 20 MB that stayed.
- It is neither the test's order nor the first service. Connections to the organizations' databases
  were about 500 in both all along, and what is in use is the same before and after.
- It is a matter of chance: in 80 seconds with a service alone, 700 or 1,500 organizations, it did
  not come (with 1,500, 102 connections to the main database at most; with 700 they weren't counted). A mail server that answers at once lets
  the line go faster, which is what the second service has.
- Linux uses the same allocator by its source. It was not tried there.
