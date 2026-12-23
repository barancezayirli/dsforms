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
- S1 and U1: no schema change. Under way is `status='failed'` with a reason of its own (`reasonUnderWay`), so an
  older version shows it as one that may have arrived and never sends it again. This version counts it as waiting.
  An answer the data does not take is kept by the worker (one at most, `Worker.unwritten`) and written before
  anything else; `SettleDeliveries` then gives up what nobody knows (after a kill or a restore), and marks as sent
  what an older version left waiting though it was sent.
- A waitlist email is now 2 writes (under way, answer); it was 1. Each round also reads once.
- S2 and U2: `paced` in `stop.go`: 32 KB a deadline, and little kept: on Linux `TCP_NOTSENT_LOWAT` 128 KB
  (`stop_linux.go`), elsewhere, or where that can't be set, a send buffer of 128 KB.
- S3: `underway.GiveUp`: who is cut off says so; requests are those there were when the time was up.
- S6: `listenForStop` begins the stop from the signal, also while the program still starts.
- Two tests that depended on the computer's speed were repaired after the build (F7-tests.md, S2 and S6); the program was not at fault.
