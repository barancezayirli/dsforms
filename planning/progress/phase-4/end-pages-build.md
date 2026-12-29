# Phase 4 end, batch 2: pages, visitors, the export (build)

Branch `phase-4/end-pages-build`. P1 to P19 and N1 to N8 are built, each in a commit of its own.
The entries that tests keep are in their lists.

## Red, and not of this build
- `make fmt-check`: `internal/pay/standing_test.go` (N4) is as a newer gofmt has it. The gate's, of
  go.mod's toolchain, wants the two lines as they were before.
- `TestEveryFileOfTheStoreAndTheHandlersKeepsItsStrictReview`: `internal/handler/ready.go` (T39) is in
  neither list of `.claude/workflow.conf`.

## Left for the test author
- N3: `plan.Room.Unlimited` and `hosted.Accounts.MayInvite` stay exported, because tests call them.
- N6: no test of the margin of free room, which came after the tests (`sharesDisk`).

`service.NoteDeleted` stays: tests of `internal/cli` and `internal/hosted` call it.
