# Phase 4 end, batch 2: pages, visitors, the export (build)

Branch `phase-4/end-pages-build`. P1 to P19 are built, each in a commit that names its point.

## Red by design: entries that tests keep (tried in a scratch copy, each turns green)
- `look_test.go` templateParts: `pay-shut`, `card-note`, `cost-unknown`, `change-waits`.
- `layout_test.go` ofARun: `internal/takeout/steps.go`.
- `hosted_addresses_test.go` may: `internal/handler/submit_chosen.go refuseFields` (labels of refused fields, to who sent them).
- `install_questions_test.go`: forms/{id} and ?page 10, submissions/{subID} 11, quarantine (three) 36, backups/export 4.
- `hosted_plan_test.go` TestAFormAsksForItsNewsAlone: its own database 9 at most.
- `internal/store/failing_test.go` reads: `LinksAtWork([]string{"s0"}, time.Now())`, `HeldLinksAtWork(time.Now())`.
- `internal/store/long_lists_test.go` byIDs: `LinksAtWork`.
- `e2e/support/hosted.ts`, a `parts.html` entry of `partsOf`: the two sentences "We cannot say what it costs right now..." and
  "You type your card...", which moved there (P11). pages.spec GRD-R11 is the one browser test that is red without it.

## Older than this batch
- `TestEveryFileOfTheStoreAndTheHandlersKeepsItsStrictReview`: `internal/handler/ready.go` (T39) is in neither list of `.claude/workflow.conf`.

## Left for the test author (P14)
- `gotByEmail` (unused, in `freebie_email_support_test.go`) goes.
- `plan.Room.Unlimited` and `hosted.Accounts.MayInvite` are used by tests of their own package alone.
- `service.NoteDeleted` stays: tests of `internal/cli` and `internal/hosted` call it.

## Not done
- No type check of the browser tests: the packages have no `typescript`.
- S3's second half in the visitors' findings (the lost-key notice after a refused new key) is not in P5.
