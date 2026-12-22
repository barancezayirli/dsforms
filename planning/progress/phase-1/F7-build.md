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
