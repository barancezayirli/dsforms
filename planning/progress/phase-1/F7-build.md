# F7 · build stage

## What it is
- `internal/underway`: `Go`, `InTurn`, `Begin`, `Every`, `Whenever`, `Round`, `Stop`, `Wait`. A nil `*Work` counts
  nothing. A worker's own round is counted under the name "", which the log leaves out.
- `stop.go`: `newServer`, the time for a body, `listenUntilAsked` (the stop). `main.go` wires it.
- `mail.Mailer.Until`: ends every send; the error is `context.Canceled`, and an `Unconfirmed` stays one.

## Decided in the build
- A stop waits `stopWithin` x 7/8 (7 s), then ends the emails, and has 1 s (`recordWithin`) to record.
- The upload of a backup and `/mcp` lift the time only after the sign-in or token is checked, so a stranger's post
  there has 5 minutes too (`stop_auth_test.go`, new; broken on purpose once, it went red).
- Messages given back: emails one after another, webhooks beside them in their own line; all counted at once.
- Every webhook and chat notice is counted as "webhook".
- A chat notice or webhook under way at the end is not ended, only left.
- A second signal is `signal.Reset`: the program ends as any other does.

## Left for the lead
- `.claude/workflow.conf` `sensitive=` has neither `stop.go` nor `internal/underway/` (not changed).

## The review's findings (S1 to S8)
- S1 is no schema change. Under way is `status='failed'` with a reason of its own (`reasonUnderWay` in
  `store/broadcasts.go`; behind the reason of one that was sent and not recorded). So an older version shows it as
  one that may have arrived and never sends it again, and an upgrade or an older backup needs nothing. This
  version counts it as waiting; the worker gives it up (`SettleDeliveries`) before each round: after a kill, a
  restore, or an answer that could not be written. A column or a table would have needed edits to other tests.
- A waitlist email is now 2 writes (under way, answer); it was 1. Each round also reads once.
- S2: `paced` in `stop.go`: 32 KB a deadline, and a send buffer of 128 KB. Without the buffer
  `TestASlowReaderGetsAllOfAnAnswer` fails every time on Linux (it keeps megabytes, and a waiting write goes on
  only when a third is free); passing with it in `golang:1.25.4-bookworm`. A far reader gets about 1 MB/s or more.
- S3: `underway.GiveUp`: who is cut off says so; requests are those there were when the time was up.
- S6: `listenForStop` begins the stop from the signal, also while the program still starts.
- Thin: on macOS one piece of that test waits up to 1.3 s of its 1.5 s whatever the buffer; it failed in 2 full
  runs under load. On Linux `TestAStopWhileTheProgramStarts` failed once in about 11 full runs, cause not found.
